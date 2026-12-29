// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectrepo

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/agentrq/agentrq-pro/projects/internal/coredb"
	"github.com/agentrq/agentrq-pro/projects/internal/coremodel"
	"github.com/agentrq/agentrq-pro/projects/internal/linkclass"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq-pro/teams"
	"github.com/mustafaturan/monoflake"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ErrIssueLinkExists is a link added by hand to an issue that shows it.
var ErrIssueLinkExists = errors.New("the issue already has this link")

// CapIssueLinks names the cap on an issue's links, as ProjectCapReached
// does.
const CapIssueLinks = "issueLinks"

// IssueLinkRow is an issue's link with who added it, the agent and the team
// workspace that wrote it, and the title of the task it was found in while
// that task still works on the issue. A Pano doc's title is the doc's now,
// and a linked task's is the task's (taskTitled).
type IssueLinkRow struct {
	projectmodel.IssueLink
	AdderName     string
	AdderPicture  string
	AgentName     string
	WorkspaceName string
	FromTaskTitle string
	// TaskTitle is a linked task's title while the reader may read it, their
	// own or one the team may read, '' otherwise.
	TaskTitle string
}

// taskTitled is a link's title: the linked task's, taskTitle, when the
// link was given none and so stores the task's id, or nothing; the stored
// one otherwise, as whoever named it chose it.
func taskTitled(title, taskTitle string, taskID int64) string {
	if taskTitle != "" && (title == "" || title == monoflake.ID(taskID).String()) {
		return taskTitle
	}
	return title
}

func (l *IssueLinkRow) titled() { l.Title = taskTitled(l.Title, l.TaskTitle, l.TargetID) }

// IssueLinkCopy is what a task working on an issue gives it from a message
// or its body: the links found there, each with its kind, provider, URL or
// target, key, title and writer set. At most Max links per issue, removed
// ones included (0 is no cap).
type IssueLinkCopy struct {
	IssueID int64
	Links   []projectmodel.IssueLink
	Max     int64
	At      time.Time
	// Again is whether these links, by their ids, were sent before and the
	// answer was a failure: the database may have kept them all the same.
	Again bool
}

// issueLinkTask joins a task link's task, lt, with lts, its workspace's
// share with the link's team while the team may read its tasks (a fork's
// by its parent's), as Teams' CanReadTasksInTeam reads it. Its arguments
// are LinkKindTask, Teams' workspace shares and false.
const issueLinkTask = "LEFT JOIN tasks AS lt ON lt.id = addon_projects_issue_links.target_id AND addon_projects_issue_links.target_id <> 0 AND addon_projects_issue_links.kind = ? " +
	"LEFT JOIN workspaces AS ltw ON ltw.id = lt.workspace_id AND ltw.archived_at IS NULL " +
	"LEFT JOIN (?) AS lts ON lts.team_id = addon_projects_issue_links.team_id AND lts.hide_tasks = ? AND " +
	"lts.workspace_id = CASE WHEN ltw.fork_of_id <> 0 THEN ltw.fork_of_id ELSE ltw.id END " +
	"LEFT JOIN workspaces AS ltsw ON ltsw.id = lts.workspace_id AND ltsw.archived_at IS NULL"

// linkTaskTitle selects task_title: a linked task's title, when
// issueLinkTask found it readable by the team, or it is the reader's own;
// empty otherwise. Its argument is the reader's id, 0 for the team alone: no
// task has owner 0.
const linkTaskTitle = "COALESCE(CASE WHEN ltsw.id IS NOT NULL OR lt.user_id = ? THEN lt.title END, '') AS task_title"

// issueLinkRows selects an issue's links as the page shows them to readerID
// (linkTaskTitle): not removed, and no Pano doc that is gone or expired at
// now.
func issueLinkRows(tx *gorm.DB, readerID int64, now time.Time) *gorm.DB {
	return tx.Model(&projectmodel.IssueLink{}).
		Select("addon_projects_issue_links.id, addon_projects_issue_links.team_id, addon_projects_issue_links.issue_id, addon_projects_issue_links.kind, addon_projects_issue_links.provider, "+
			"addon_projects_issue_links.url, addon_projects_issue_links.target_id, addon_projects_issue_links.key_hash, COALESCE(pano_docs.title, addon_projects_issue_links.title) AS title, "+linkTaskTitle+", "+
			"addon_projects_issue_links.source, addon_projects_issue_links.from_task_id, addon_projects_issue_links.added_by_user_id, addon_projects_issue_links.by_workspace_id, "+
			"addon_projects_issue_links.agent_id, addon_projects_issue_links.removed_at, addon_projects_issue_links.created_at, "+
			"COALESCE(agents.name, '') AS agent_name, COALESCE(btw.name, '') AS workspace_name, "+
			"COALESCE(ft.title, '') AS from_task_title", readerID).
		Joins("LEFT JOIN pano_docs ON pano_docs.id = addon_projects_issue_links.target_id AND addon_projects_issue_links.kind = ?", projectmodel.LinkKindPano).
		Joins(issueLinkTask, projectmodel.LinkKindTask, teams.WorkspaceShares(tx), false).
		Joins("LEFT JOIN agents ON agents.id = addon_projects_issue_links.agent_id AND addon_projects_issue_links.agent_id <> 0").
		Joins("LEFT JOIN workspaces AS bw ON bw.id = addon_projects_issue_links.by_workspace_id AND addon_projects_issue_links.by_workspace_id <> 0").
		Joins("LEFT JOIN (?) AS bws ON bws.team_id = addon_projects_issue_links.team_id AND "+
			"bws.workspace_id = CASE WHEN bw.fork_of_id <> 0 THEN bw.fork_of_id ELSE bw.id END", teams.WorkspaceShares(tx)).
		Joins("LEFT JOIN (?) AS btw ON btw.id = bws.team_workspace_id", teams.TeamWorkspaces(tx)).
		Joins("LEFT JOIN addon_projects_issue_tasks AS fit ON fit.task_id = addon_projects_issue_links.from_task_id AND addon_projects_issue_links.from_task_id <> 0 AND fit.issue_id = addon_projects_issue_links.issue_id").
		Joins("LEFT JOIN tasks AS ft ON ft.id = fit.task_id").
		Where("addon_projects_issue_links.removed_at IS NULL AND (addon_projects_issue_links.kind <> ? OR pano_docs.expires_at > ?)", projectmodel.LinkKindPano, now)
}

// ListIssueLinks is an issue's links as readerID reads them (0 for the team
// alone), oldest first, without removed ones or docs gone or expired by now.
func (r *repository) ListIssueLinks(ctx context.Context, issueID, readerID int64, now time.Time) ([]IssueLinkRow, error) {
	rows := []IssueLinkRow{}
	err := issueLinkRows(r.conn(ctx), readerID, now).Where("addon_projects_issue_links.issue_id = ?", issueID).
		Order("addon_projects_issue_links.created_at ASC, addon_projects_issue_links.id ASC").Scan(&rows).Error
	for i := range rows {
		rows[i].titled()
	}
	return rows, err
}

// titleTaskLinks gives the history rows of an added or removed task link the
// title the Links list gives it, for readerID. It reads nothing when no row
// is a task link's.
func titleTaskLinks(tx *gorm.DB, rows []IssueActivityRow, readerID int64) error {
	var ids []int64
	for _, a := range rows {
		if a.LinkKind == projectmodel.LinkKindTask {
			ids = append(ids, a.linkID())
		}
	}
	if len(ids) == 0 {
		return nil
	}
	var links []IssueLinkRow
	if err := tx.Model(&projectmodel.IssueLink{}).
		Select("addon_projects_issue_links.id, addon_projects_issue_links.target_id, addon_projects_issue_links.title, "+linkTaskTitle, readerID).
		Joins(issueLinkTask, projectmodel.LinkKindTask, teams.WorkspaceShares(tx), false).
		Where("addon_projects_issue_links.id IN ?", ids).Scan(&links).Error; err != nil {
		return err
	}
	titles := make(map[int64]string, len(links))
	for _, l := range links {
		l.titled()
		titles[l.ID] = l.Title
	}
	for i, a := range rows {
		if a.LinkKind == projectmodel.LinkKindTask {
			rows[i].LinkTitle = titles[a.linkID()]
		}
	}
	return nil
}

// issueSelf is what names an issue's own page: its team's key and its
// number.
type issueSelf struct {
	ID      int64
	TeamID  int64
	Number  int64
	TeamKey string
}

// ownLinkHash is the key hash of a link to the issue's own page.
func (s issueSelf) ownLinkHash() int64 {
	return linkclass.KeyHash(linkclass.IssueKey(monoflake.ID(s.TeamID).String(), s.TeamKey+"-"+strconv.FormatInt(s.Number, 10)))
}

// sharedDocs locks the Pano docs among links that have not expired at now,
// and returns the titles of those shared with the team, by id. The team's
// row is taken first, as a share's end takes it, so a doc unshared at the
// same time either goes first, and is left out, or waits for this.
func sharedDocs(tx *gorm.DB, teamID int64, links []projectmodel.IssueLink, now time.Time) (map[int64]string, error) {
	var ids []int64
	for _, l := range links {
		if l.Kind == projectmodel.LinkKindPano {
			ids = append(ids, l.TargetID)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	if err := teams.LockTeam(tx, teamID); err != nil {
		return nil, err
	}
	if err := tx.Model(&coremodel.PanoDoc{}).Where("id IN ? AND expires_at > ?", ids, now).UpdateColumn("id", gorm.Expr("id")).Error; err != nil {
		return nil, err
	}
	var rows []struct {
		ID    int64
		Title string
	}
	if err := tx.Table("(?) AS pano_doc_shares", teams.PanoDocShares(tx)).Select("pano_docs.id, pano_docs.title").
		Joins("JOIN pano_docs ON pano_docs.id = pano_doc_shares.doc_id AND pano_docs.expires_at > ?", now).
		Where("pano_doc_shares.team_id = ? AND pano_doc_shares.doc_id IN ?", teamID, ids).Scan(&rows).Error; err != nil {
		return nil, err
	}
	titles := make(map[int64]string, len(rows))
	for _, d := range rows {
		titles[d.ID] = d.Title
	}
	return titles, nil
}

// CopyIssueLinks adds to an issue the links a message or a body of one of
// its tasks holds, and returns the issue's team and how many were new. A
// link the issue has, removed or not, stays as it is (ON CONFLICT DO
// NOTHING), so a removed link stays removed; a link to the issue's own page
// is skipped, and so is a Pano doc not shared with the team. The cap counts
// under the issue's row lock, after the team's when a doc is among them.
// Each new link writes a history row, put down to its writer. Sent Again, a
// link stored the first time counts as new: nobody was told of it.
func (r *repository) CopyIssueLinks(ctx context.Context, c IssueLinkCopy) (teamID int64, added int, err error) {
	err = r.conn(ctx).Transaction(func(tx *gorm.DB) error {
		self, err := coredb.First[issueSelf](tx.Model(&projectmodel.Issue{}).Select("addon_projects_issues.id, addon_projects_issues.team_id, addon_projects_issues.number, COALESCE(addon_projects_team_keys.issue_key, '') AS team_key").
			Joins("LEFT JOIN addon_projects_team_keys ON addon_projects_team_keys.team_id = addon_projects_issues.team_id").Where("addon_projects_issues.id = ?", c.IssueID))
		if err != nil {
			return err
		}
		teamID = self.TeamID
		docs, err := sharedDocs(tx, self.TeamID, c.Links, c.At)
		if err != nil {
			return err
		}
		if _, err := lockIssue(tx, self.ID); err != nil {
			return err
		}
		room := int64(-1)
		if c.Max > 0 {
			var n int64
			if err := tx.Model(&projectmodel.IssueLink{}).Where("issue_id = ?", self.ID).Count(&n).Error; err != nil {
				return err
			}
			// An issue over a cap the admin lowered has no room left.
			room = max(c.Max-n, 0)
		}
		own := self.ownLinkHash()
		for _, l := range c.Links {
			if room == 0 {
				break
			}
			if l.KeyHash == own {
				continue
			}
			if l.Kind == projectmodel.LinkKindPano {
				title, ok := docs[l.TargetID]
				if !ok {
					continue
				}
				l.Title = title
			}
			l.TeamID, l.IssueID, l.Source, l.CreatedAt = self.TeamID, self.ID, projectmodel.IssueLinkSourceAuto, c.At
			res := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&l)
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected == 0 {
				continue
			}
			added++
			room--
			who := issueActor{UserID: l.AddedByUserID, WorkspaceID: l.ByWorkspaceID, AgentID: l.AgentID, At: c.At}
			if err := writeIssueActivity(tx, projectmodel.Issue{ID: self.ID, TeamID: self.TeamID}, who, projectmodel.IssueActionLinkAdded, 0, l.ID); err != nil {
				return err
			}
		}
		if !c.Again || added > 0 {
			return nil
		}
		ids := make([]int64, len(c.Links))
		for i, l := range c.Links {
			ids[i] = l.ID
		}
		var kept int64
		err = tx.Model(&projectmodel.IssueLink{}).Where("issue_id = ? AND id IN ?", self.ID, ids).Count(&kept).Error
		added = int(kept)
		return err
	})
	if err != nil {
		return 0, 0, err
	}
	return teamID, added, nil
}

// LockIssue holds the issue until the transaction ends and returns it.
func (r *repository) LockIssue(ctx context.Context, issueID int64) (projectmodel.Issue, error) {
	return lockIssue(r.conn(ctx), issueID)
}

// GetIssueLinkByKey is the issue's link with this key, removed or not;
// ErrNotFound when it never had it.
func (r *repository) GetIssueLinkByKey(ctx context.Context, issueID, keyHash int64) (projectmodel.IssueLink, error) {
	return coredb.First[projectmodel.IssueLink](r.conn(ctx).Where("issue_id = ? AND key_hash = ?", issueID, keyHash))
}

// RestoreIssueLink shows a removed link again, as l's adder added it; its
// title is l's when l has one.
func (r *repository) RestoreIssueLink(ctx context.Context, l projectmodel.IssueLink) error {
	back := map[string]any{
		"removed_at": (*time.Time)(nil), "source": l.Source, "added_by_user_id": l.AddedByUserID,
		"by_workspace_id": l.ByWorkspaceID, "agent_id": l.AgentID, "from_task_id": int64(0),
	}
	// The title given now, as for a new link.
	if l.Title != "" {
		back["title"] = l.Title
	}
	return r.conn(ctx).Model(&projectmodel.IssueLink{}).Where("id = ?", l.ID).Updates(back).Error
}

// CountIssueLinks is how many links the issue has had, removed ones too.
func (r *repository) CountIssueLinks(ctx context.Context, issueID int64) (int64, error) {
	var n int64
	err := r.conn(ctx).Model(&projectmodel.IssueLink{}).Where("issue_id = ?", issueID).Count(&n).Error
	return n, err
}

// CreateIssueLink stores a new link.
func (r *repository) CreateIssueLink(ctx context.Context, l projectmodel.IssueLink) (projectmodel.IssueLink, error) {
	err := r.conn(ctx).Create(&l).Error
	return l, err
}

// LogIssueLinkAdded writes in the issue's history that l was added at at.
func (r *repository) LogIssueLinkAdded(ctx context.Context, iss projectmodel.Issue, l projectmodel.IssueLink, at time.Time) error {
	who := issueActor{UserID: l.AddedByUserID, WorkspaceID: l.ByWorkspaceID, AgentID: l.AgentID, At: at}
	return writeIssueActivity(r.conn(ctx), iss, who, projectmodel.IssueActionLinkAdded, 0, l.ID)
}

// GetIssueLinkRow is a link as it is listed to readerID at now.
func (r *repository) GetIssueLinkRow(ctx context.Context, linkID, readerID int64, now time.Time) (IssueLinkRow, error) {
	out, err := coredb.First[IssueLinkRow](issueLinkRows(r.conn(ctx), readerID, now).Where("addon_projects_issue_links.id = ?", linkID))
	out.titled()
	return out, err
}

// RemoveIssueLink hides a link of a team's issue, as a member: its row
// stays, so the next mention of the link does not bring it back. A history
// row records it. ErrNotFound for a link the issue does not show.
func (r *repository) RemoveIssueLink(ctx context.Context, ch IssueChange, linkID int64) error {
	return r.conn(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := teams.Member(tx, ch.TeamID, ch.UserID); err != nil {
			return err
		}
		iss, err := lockIssue(tx, ch.IssueID)
		if err != nil {
			return err
		}
		if iss.TeamID != ch.TeamID {
			return coredb.ErrNotFound
		}
		res := tx.Model(&projectmodel.IssueLink{}).Where("id = ? AND issue_id = ? AND removed_at IS NULL", linkID, iss.ID).UpdateColumn("removed_at", ch.At)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return coredb.ErrNotFound
		}
		return writeIssueActivity(tx, iss, issueActor{UserID: ch.UserID, WorkspaceID: ch.ByWorkspaceID, AgentID: r.caller(ctx).AgentID, At: ch.At},
			projectmodel.IssueActionLinkRemoved, linkID, 0)
	})
}
