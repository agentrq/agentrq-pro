// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectrepo

import (
	"context"
	"errors"
	"slices"

	"github.com/agentrq/agentrq-pro/internal/byperson"
	"github.com/agentrq/agentrq-pro/projects/internal/coredb"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"gorm.io/gorm"
)

var (
	// ErrIssueBlockerExists is an issue already blocked by that one.
	ErrIssueBlockerExists = errors.New("the issue is already blocked by that one")
	// ErrIssueBlockerSelf is an issue blocked by itself.
	ErrIssueBlockerSelf = errors.New("an issue cannot wait on itself")
	// ErrIssueBlockerTeam is a blocker that is not an issue of the team.
	ErrIssueBlockerTeam = errors.New("a blocker is an issue of the same team")
)

// CapIssueBlockers names the cap on the issues one issue waits on, as
// ProjectCapReached does.
const CapIssueBlockers = "issueBlockers"

// IssueBlockerCycle refuses an edge that would close a loop: Path is the
// numbers of the issues from the blocker to the issue that would wait on
// it, each already waiting on the next.
type IssueBlockerCycle struct {
	Path []int64
}

func (e *IssueBlockerCycle) Error() string {
	return "the blocker already waits on the issue"
}

// IssueBlockerRow is an issue at the other end of an edge: a blocker of the
// issue read, or an issue waiting on it.
type IssueBlockerRow struct {
	ID        int64
	Number    int64
	Title     string
	Status    projectmodel.IssueStatus
	ProjectID int64
}

// OpenBlockerCount is how many open issues an issue waits on, and the
// numbers of the first MaxOpenBlockerNumbers of them.
type OpenBlockerCount struct {
	IssueID int64
	N       int64
	Numbers []int64
}

// lockIssueCounter holds the team's issue counter row, which every edge
// write of the team takes after the issues' rows: two adds at once cannot
// then close a loop together. The row exists once the team has an issue.
func lockIssueCounter(tx *gorm.DB, teamID int64) error {
	res := tx.Exec("UPDATE addon_projects_team_keys SET last_number = last_number WHERE team_id = ?", teamID)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return coredb.ErrNotFound
	}
	return nil
}

// blockerReach is every issue the start issue waits on, directly or
// through others. UNION keeps each issue once, so the walk ends after at
// most the team's issues, whatever the shape of the edges.
const blockerReach = "WITH RECURSIVE reach(id) AS (" +
	"SELECT blocker_id FROM addon_projects_issue_blockers WHERE issue_id = ? " +
	"UNION SELECT addon_projects_issue_blockers.blocker_id FROM addon_projects_issue_blockers JOIN reach ON addon_projects_issue_blockers.issue_id = reach.id) "

// blockerPath is the shortest chain of edges from from to to, each issue
// waiting on the next, as issue ids from from to to; nil when from does not
// wait on to.
func blockerPath(tx *gorm.DB, from, to int64) ([]int64, error) {
	var found []int64
	if err := tx.Raw(blockerReach+"SELECT id FROM reach WHERE id = ? LIMIT 1", from, to).Scan(&found).Error; err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, nil
	}
	var edges []projectmodel.IssueBlocker
	if err := tx.Raw(blockerReach+"SELECT issue_id, blocker_id FROM addon_projects_issue_blockers WHERE issue_id = ? OR issue_id IN (SELECT id FROM reach)", from, from).
		Scan(&edges).Error; err != nil {
		return nil, err
	}
	// The edges read after the walk always hold its path: they are under the
	// same lock.
	return shortestPath(edges, from, to), nil
}

// shortestPath is the shortest chain of edges from from to to, as issue
// ids from from to to, found breadth first; nil when there is none.
func shortestPath(edges []projectmodel.IssueBlocker, from, to int64) []int64 {
	next := map[int64][]int64{}
	for _, e := range edges {
		next[e.IssueID] = append(next[e.IssueID], e.BlockerID)
	}
	prev := map[int64]int64{from: 0}
	queue := []int64{from}
	for len(queue) > 0 {
		at := queue[0]
		queue = queue[1:]
		for _, n := range next[at] {
			if _, seen := prev[n]; seen {
				continue
			}
			prev[n] = at
			if n == to {
				path := []int64{to}
				for p := at; p != 0; p = prev[p] {
					path = append(path, p)
				}
				slices.Reverse(path)
				return path
			}
			queue = append(queue, n)
		}
	}
	return nil
}

// LockIssues holds the issues, in id order, until the transaction ends, and
// returns those there are by id.
func (r *repository) LockIssues(ctx context.Context, ids []int64) (map[int64]projectmodel.Issue, error) {
	return lockIssues(r.conn(ctx), ids)
}

// LockIssueCounter holds the team's issue counter row, as lockIssueCounter
// does.
func (r *repository) LockIssueCounter(ctx context.Context, teamID int64) error {
	return lockIssueCounter(r.conn(ctx), teamID)
}

// HasIssueBlocker reports whether the issue waits on the blocker itself.
func (r *repository) HasIssueBlocker(ctx context.Context, issueID, blockerID int64) (bool, error) {
	var n int64
	err := r.conn(ctx).Model(&projectmodel.IssueBlocker{}).Where("issue_id = ? AND blocker_id = ?", issueID, blockerID).Count(&n).Error
	return n > 0, err
}

// CountIssueBlockers is how many issues the issue waits on itself.
func (r *repository) CountIssueBlockers(ctx context.Context, issueID int64) (int64, error) {
	var n int64
	err := r.conn(ctx).Model(&projectmodel.IssueBlocker{}).Where("issue_id = ?", issueID).Count(&n).Error
	return n, err
}

// IssueBlockerPath is the shortest chain by which from waits on to, as issue
// numbers from from's to to's; nil when it does not.
func (r *repository) IssueBlockerPath(ctx context.Context, from, to int64) ([]int64, error) {
	db := r.conn(ctx)
	path, err := blockerPath(db, from, to)
	if err != nil || path == nil {
		return nil, err
	}
	numbers, err := issueNumbers(db, path)
	if err != nil {
		return nil, err
	}
	out := make([]int64, len(path))
	for i, id := range path {
		out[i] = numbers[id]
	}
	return out, nil
}

// CreateIssueBlocker stores an edge.
func (r *repository) CreateIssueBlocker(ctx context.Context, b projectmodel.IssueBlocker) error {
	return r.conn(ctx).Create(&b).Error
}

// DeleteIssueBlocker takes the edge away, and reports whether there was one.
func (r *repository) DeleteIssueBlocker(ctx context.Context, issueID, blockerID int64) (bool, error) {
	res := r.conn(ctx).Where("issue_id = ? AND blocker_id = ?", issueID, blockerID).Delete(&projectmodel.IssueBlocker{})
	return res.RowsAffected > 0, res.Error
}

// AddIssueActivity adds a row to an issue's history.
func (r *repository) AddIssueActivity(ctx context.Context, a projectmodel.IssueActivity) error {
	a.ByUserID = byperson.Of(ctx)
	return r.conn(ctx).Create(&a).Error
}

// issueNumbers are the issues' numbers, by id.
func issueNumbers(tx *gorm.DB, ids []int64) (map[int64]int64, error) {
	var rows []projectmodel.Issue
	if err := tx.Select("id, number").Where("id IN ?", ids).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[int64]int64, len(rows))
	for _, row := range rows {
		out[row.ID] = row.Number
	}
	return out, nil
}

// ListIssueBlockers is what an issue waits on (blockedBy) and the issues
// waiting on it (blocks), each by number.
func (r *repository) ListIssueBlockers(ctx context.Context, issueID int64) (blockedBy, blocks []IssueBlockerRow, err error) {
	blockedBy, blocks = []IssueBlockerRow{}, []IssueBlockerRow{}
	if err := r.conn(ctx).Model(&projectmodel.IssueBlocker{}).Select("addon_projects_issues.id, addon_projects_issues.number, addon_projects_issues.title, addon_projects_issues.status, addon_projects_issues.project_id").
		Joins("JOIN addon_projects_issues ON addon_projects_issues.id = addon_projects_issue_blockers.blocker_id").Where("addon_projects_issue_blockers.issue_id = ?", issueID).
		Order("addon_projects_issues.number ASC").Scan(&blockedBy).Error; err != nil {
		return nil, nil, err
	}
	if err := r.conn(ctx).Model(&projectmodel.IssueBlocker{}).Select("addon_projects_issues.id, addon_projects_issues.number, addon_projects_issues.title, addon_projects_issues.status, addon_projects_issues.project_id").
		Joins("JOIN addon_projects_issues ON addon_projects_issues.id = addon_projects_issue_blockers.issue_id").Where("addon_projects_issue_blockers.blocker_id = ?", issueID).
		Order("addon_projects_issues.number ASC").Scan(&blocks).Error; err != nil {
		return nil, nil, err
	}
	return blockedBy, blocks, nil
}

// MaxOpenBlockerNumbers is how many open blockers a search row names.
const MaxOpenBlockerNumbers = 3

// openBlockerRows are each issue's open blockers, the first
// MaxOpenBlockerNumbers by number, each row with the issue's count of them:
// one statement for a page, however many issues it holds.
const openBlockerRows = "SELECT issue_id, number, n FROM (SELECT addon_projects_issue_blockers.issue_id, addon_projects_issues.number, " +
	"COUNT(*) OVER (PARTITION BY addon_projects_issue_blockers.issue_id) AS n, " +
	"ROW_NUMBER() OVER (PARTITION BY addon_projects_issue_blockers.issue_id ORDER BY addon_projects_issues.number) AS rn " +
	"FROM addon_projects_issue_blockers JOIN addon_projects_issues ON addon_projects_issues.id = addon_projects_issue_blockers.blocker_id " +
	"WHERE addon_projects_issue_blockers.issue_id IN ? AND addon_projects_issues.status IN ?) AS open_blockers WHERE rn <= ? ORDER BY issue_id, number"

// CountOpenBlockers counts the open issues each issue waits on and names
// the first of them by number, in one statement for them all; an issue
// waiting on none has no row.
func (r *repository) CountOpenBlockers(ctx context.Context, issueIDs []int64) ([]OpenBlockerCount, error) {
	out := []OpenBlockerCount{}
	if len(issueIDs) == 0 {
		return out, nil
	}
	var rows []struct{ IssueID, Number, N int64 }
	if err := r.conn(ctx).Raw(openBlockerRows, issueIDs, projectmodel.OpenIssueStatuses, MaxOpenBlockerNumbers).Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		if len(out) == 0 || out[len(out)-1].IssueID != row.IssueID {
			out = append(out, OpenBlockerCount{IssueID: row.IssueID, N: row.N})
		}
		last := &out[len(out)-1]
		last.Numbers = append(last.Numbers, row.Number)
	}
	return out, nil
}

// openBlockers selects the issue's open blockers, for a search's filter.
const openBlockers = "EXISTS (SELECT 1 FROM addon_projects_issue_blockers JOIN addon_projects_issues AS ob ON ob.id = addon_projects_issue_blockers.blocker_id " +
	"WHERE addon_projects_issue_blockers.issue_id = addon_projects_issues.id AND ob.status IN ?)"

// deleteIssueBlockers deletes the edges of the issues, both ways, after
// the issues' own delete: an edge added meanwhile held their rows, so it
// committed before that delete and goes now. The issues at the other end
// are touched, so their pages read them again.
func deleteIssueBlockers(tx *gorm.DB, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	var others []int64
	if err := tx.Raw("SELECT blocker_id FROM addon_projects_issue_blockers WHERE issue_id IN ? UNION SELECT issue_id FROM addon_projects_issue_blockers WHERE blocker_id IN ?", ids, ids).
		Scan(&others).Error; err != nil {
		return err
	}
	if err := tx.Where("issue_id IN ?", ids).Delete(&projectmodel.IssueBlocker{}).Error; err != nil {
		return err
	}
	if err := tx.Where("blocker_id IN ?", ids).Delete(&projectmodel.IssueBlocker{}).Error; err != nil {
		return err
	}
	for _, id := range others {
		if !slices.Contains(ids, id) {
			TouchIssue(tx.Statement.Context, id)
		}
	}
	return nil
}
