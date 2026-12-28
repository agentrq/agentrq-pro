// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package issue

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/agentrq/agentrq-pro/projects/internal/coredb"
	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq-pro/projects/internal/projectevent"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmapper"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq-pro/projects/internal/projectrepo"
)

// An issue can wait on ("is blocked by") other issues of its team, and the
// edges never close a loop: the controller refuses one that would, naming
// the chain already there, which the repository walks. A blocker is open while it is not completed or
// rejected; the waiting issue's own status never changes by itself.

// blockerEntities are edge rows as their members see them, open ones
// first, each group by number.
func blockerEntities(key string, rows []projectrepo.IssueBlockerRow) []projectentity.IssueBlocker {
	out := make([]projectentity.IssueBlocker, len(rows))
	for i, r := range rows {
		out[i] = projectentity.IssueBlocker{ID: r.ID, Identifier: projectmapper.IssueIdentifier(key, r.Number), Title: r.Title,
			Status: projectmapper.FromIssueStatusModelToEntity(r.Status), ProjectID: r.ProjectID}
	}
	// The rows come by number: a stable sort keeps that within each group.
	slices.SortStableFunc(out, func(a, b projectentity.IssueBlocker) int {
		switch {
		case a.Open() == b.Open():
			return 0
		case a.Open():
			return -1
		}
		return 1
	})
	return out
}

// blockers are what the issue waits on and the issues waiting on it.
func (c *controller) blockers(ctx context.Context, r projectrepo.IssueRow) ([]projectentity.IssueBlocker, []projectentity.IssueBlocker, error) {
	by, blocks, err := c.repo.ListIssueBlockers(ctx, r.ID)
	if err != nil {
		return nil, nil, err
	}
	return blockerEntities(r.TeamKey, by), blockerEntities(r.TeamKey, blocks), nil
}

// blockerOf is the id of the blocker a request names, an issue of the
// waiting issue r's team: by its id, or by its identifier, which must carry
// the team's key.
func (c *controller) blockerOf(ctx context.Context, userID int64, r projectrepo.IssueRow, ref projectentity.IssueRef) (int64, error) {
	if ref.IssueID != 0 {
		return ref.IssueID, nil
	}
	name := strings.ToUpper(ref.Key) + "-" + itoa(ref.Number)
	if !strings.EqualFold(ref.Key, r.TeamKey) {
		return 0, invalid(name + " is not an issue of this team: an issue waits only on issues of its own team")
	}
	b, err := c.repo.GetIssueByNumber(ctx, userID, r.TeamID, ref.Number)
	if errors.Is(err, coredb.ErrNotFound) {
		return 0, invalid("this team has no issue " + name)
	}
	if err != nil {
		return 0, err
	}
	return b.ID, nil
}

// cycleError names the chain an edge would close: the blocker waits, maybe
// through others, on the issue that would wait on it.
func cycleError(key string, numbers []int64) error {
	path := make([]string, len(numbers))
	for i, n := range numbers {
		path[i] = projectmapper.IssueIdentifier(key, n)
	}
	from, to := path[0], path[len(path)-1]
	msg := from + " already waits on " + to
	if through := path[1 : len(path)-1]; len(through) > 0 {
		msg += " (through " + list(through) + ")"
	}
	return &projectentity.IssueCycleError{Message: msg + ", so " + to + " can't wait on " + from, Path: path}
}

// list names items as a sentence does: "A", "A and B", "A, B and C".
func list(items []string) string {
	if len(items) == 1 {
		return items[0]
	}
	return strings.Join(items[:len(items)-1], ", ") + " and " + items[len(items)-1]
}

// changeBlocker runs an edge change, add or remove, on the issue the
// request names by its id, and answers the issue as it is now. Both issues'
// pages are told: the waiting issue by action, which telemetry counts, the
// blocker's by a sync, which it does not.
func (c *controller) changeBlocker(ctx context.Context, req projectentity.IssueBlockerRequest, action projectevent.Action,
	write func(ch projectrepo.IssueChange, blockerID int64) error) (projectentity.IssueDetail, error) {
	r, err := c.get(ctx, req.Ref)
	if err != nil {
		return projectentity.IssueDetail{}, err
	}
	blockerID, err := c.blockerOf(ctx, req.Ref.UserID, r, req.Blocker)
	if err != nil {
		return projectentity.IssueDetail{}, err
	}
	if err := write(c.change(ctx, req.Ref.UserID, r.TeamID, r.ID, 0), blockerID); err != nil {
		var cycle *projectrepo.IssueBlockerCycle
		if errors.As(err, &cycle) {
			return projectentity.IssueDetail{}, cycleError(r.TeamKey, cycle.Path)
		}
		return projectentity.IssueDetail{}, fromRepo(err, "")
	}
	c.emit(ctx, action, req.Ref.UserID, r.TeamID, r.ID, 0)
	c.emit(ctx, projectevent.ActionIssueSync, req.Ref.UserID, r.TeamID, blockerID, 0)
	if r, err = c.repo.GetIssue(ctx, req.Ref.UserID, r.TeamID, r.ID); err != nil {
		return projectentity.IssueDetail{}, err
	}
	return c.detail(ctx, req.Ref.UserID, r)
}

func (c *controller) AddBlocker(ctx context.Context, req projectentity.IssueBlockerRequest) (projectentity.IssueDetail, error) {
	return c.changeBlocker(ctx, req, projectevent.ActionIssueBlockerAdd, func(ch projectrepo.IssueChange, blockerID int64) error {
		return c.addBlocker(ctx, ch, blockerID)
	})
}

func (c *controller) RemoveBlocker(ctx context.Context, req projectentity.IssueBlockerRequest) (projectentity.IssueDetail, error) {
	return c.changeBlocker(ctx, req, projectevent.ActionIssueBlockerRemove, func(ch projectrepo.IssueChange, blockerID int64) error {
		return c.removeBlocker(ctx, ch, blockerID)
	})
}

// lockEdge holds an edge's two issues, in id order, and the team's counter
// row, which every edge write of the team takes, so two adds at once cannot
// close a loop together. As a member of the issue's team: not found for an
// issue not in it, ErrIssueBlockerTeam for a blocker not in it.
func lockEdge(ctx context.Context, tx projectrepo.Repository, ch projectrepo.IssueChange, blockerID int64) (map[int64]projectmodel.Issue, error) {
	if _, err := tx.GetTeamMember(ctx, ch.TeamID, ch.UserID); err != nil {
		return nil, err
	}
	if ch.IssueID == blockerID {
		return nil, projectrepo.ErrIssueBlockerSelf
	}
	locked, err := tx.LockIssues(ctx, slices.Sorted(slices.Values([]int64{ch.IssueID, blockerID})))
	if err != nil {
		return nil, err
	}
	if iss, ok := locked[ch.IssueID]; !ok || iss.TeamID != ch.TeamID {
		return nil, coredb.ErrNotFound
	}
	if b, ok := locked[blockerID]; !ok || b.TeamID != ch.TeamID {
		return nil, projectrepo.ErrIssueBlockerTeam
	}
	return locked, tx.LockIssueCounter(ctx, ch.TeamID)
}

// addBlocker makes a team's issue, ch.IssueID, wait on blockerID. The edge
// is refused when it exists, when the issue waits on as many as the cap
// already (0 is none), and when the blocker waits on the issue, directly or
// through others. A history row goes on each issue. No version changes, so no
// one's edit conflicts.
func (c *controller) addBlocker(ctx context.Context, ch projectrepo.IssueChange, blockerID int64) error {
	return c.repo.Transaction(ctx, func(tx projectrepo.Repository) error {
		locked, err := lockEdge(ctx, tx, ch, blockerID)
		if err != nil {
			return err
		}
		has, err := tx.HasIssueBlocker(ctx, ch.IssueID, blockerID)
		if err != nil {
			return err
		}
		if has {
			return projectrepo.ErrIssueBlockerExists
		}
		if max := int64(c.caps.MaxBlockersPerIssue); max > 0 {
			n, err := tx.CountIssueBlockers(ctx, ch.IssueID)
			if err != nil {
				return err
			}
			if n >= max {
				return &projectrepo.ProjectCapReached{Cap: projectrepo.CapIssueBlockers, Limit: max}
			}
		}
		path, err := tx.IssueBlockerPath(ctx, blockerID, ch.IssueID)
		if err != nil {
			return err
		}
		if path != nil {
			return &projectrepo.IssueBlockerCycle{Path: path}
		}
		if err := tx.CreateIssueBlocker(ctx, projectmodel.IssueBlocker{IssueID: ch.IssueID, BlockerID: blockerID, TeamID: ch.TeamID,
			CreatedByUserID: ch.UserID, CreatedByWorkspaceID: ch.ByWorkspaceID, CreatedAt: ch.At}); err != nil {
			return err
		}
		if err := c.logEdge(ctx, tx, ch, locked[ch.IssueID], projectmodel.IssueActionBlockedByAdded, 0, blockerID); err != nil {
			return err
		}
		return c.logEdge(ctx, tx, ch, locked[blockerID], projectmodel.IssueActionBlocksAdded, 0, ch.IssueID)
	})
}

// removeBlocker stops a team's issue, ch.IssueID, waiting on blockerID, under
// the same locks as addBlocker, with a history row on each. Not found when it
// does not wait on it.
func (c *controller) removeBlocker(ctx context.Context, ch projectrepo.IssueChange, blockerID int64) error {
	return c.repo.Transaction(ctx, func(tx projectrepo.Repository) error {
		locked, err := lockEdge(ctx, tx, ch, blockerID)
		if err != nil {
			return err
		}
		was, err := tx.DeleteIssueBlocker(ctx, ch.IssueID, blockerID)
		if err != nil {
			return err
		}
		if !was {
			return coredb.ErrNotFound
		}
		if err := c.logEdge(ctx, tx, ch, locked[ch.IssueID], projectmodel.IssueActionBlockedByRemoved, blockerID, 0); err != nil {
			return err
		}
		return c.logEdge(ctx, tx, ch, locked[blockerID], projectmodel.IssueActionBlocksRemoved, ch.IssueID, 0)
	})
}

// logEdge writes on iss's history what ch did to an edge.
func (c *controller) logEdge(ctx context.Context, tx projectrepo.Repository, ch projectrepo.IssueChange, iss projectmodel.Issue, action projectmodel.IssueAction, from, to int64) error {
	return tx.AddIssueActivity(ctx, projectmodel.IssueActivity{
		TeamID: iss.TeamID, IssueID: iss.ID, ActorUserID: ch.UserID, ByWorkspaceID: ch.ByWorkspaceID, AgentID: c.caller(ctx).AgentID,
		Action: action, FromValue: from, ToValue: to, CreatedAt: ch.At,
	})
}
