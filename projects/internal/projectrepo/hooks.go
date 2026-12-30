// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectrepo

import (
	"context"
	"sync/atomic"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq-pro/teams"
	"github.com/agentrq/agentrq/backend/addon"
)

// Notifier tells the teams' open pages of what AgentRQ's changes did to
// their projects and issues on the way, once the change commits.
type Notifier interface {
	// IssuesChanged tells of issues worked out again.
	IssuesChanged(ctx context.Context, issueIDs []int64)
	// PartsDropped tells a team's open project pages to read again: a
	// change may have taken parts off its projects.
	PartsDropped(ctx context.Context, teamID int64)
}

// HookHost is whom the hooks tell, and who they learn made a change from:
// the add-on's Host.Caller and its live updates, once Build has run.
type HookHost struct {
	Caller func(ctx context.Context) addon.Caller
	Notify Notifier
}

// HookSlot holds the hooks' HookHost, which Build sets. The hooks run
// whether the add-on is on or not, its tables there either way; with the
// slot empty, while it is off, they make the same changes, tell nobody and
// name no agent.
type HookSlot struct{ host atomic.Pointer[HookHost] }

// Set makes h the host the hooks use from now on.
func (s *HookSlot) Set(h HookHost) { s.host.Store(&h) }

// hooks are the add-on's part in AgentRQ's changes.
type hooks struct{ slot *HookSlot }

// caller is who makes the change ctx carries; no one while the add-on is
// off.
func (h hooks) caller(ctx context.Context) addon.Caller {
	if host := h.slot.host.Load(); host != nil {
		return host.Caller(ctx)
	}
	return addon.Caller{}
}

// tell calls f with the notifier once the change commits, read then: none
// while the add-on is off.
func (h hooks) tell(tx *gorm.DB, f func(ctx context.Context, n Notifier)) {
	addon.AfterCommit(tx, func(ctx context.Context) {
		if host := h.slot.host.Load(); host != nil {
			f(ctx, host.Notify)
		}
	})
}

// Hooks are what projects and issues add to AgentRQ's own changes, in
// their transactions: an issue follows its tasks, and a task, workspace or
// Pano doc that goes takes its part of the projects with it. The issues
// worked out again on the way are told through slot once the change
// commits. Teams' own changes are TeamHooks'.
func Hooks(slot *HookSlot) addon.Hooks {
	h := hooks{slot: slot}
	return addon.Hooks{
		TaskChanged: h.touching(func(tx *gorm.DB, t addon.Task) error { return h.followTaskChange(tx, t) }),
		TaskMoved: func(tx *gorm.DB, t addon.Task, _ int64) error {
			// A fork works for its parent: moved into one, the task stays.
			return h.touch(tx, func(tx *gorm.DB) error { return leaveIssueOnMove(tx, t) })
		},
		TaskDeleting: func(tx *gorm.DB, tasks *gorm.DB, userID int64, at time.Time) error {
			// Off its issue first, the task's row before the issue's, so the
			// issue is worked out from the tasks left.
			return h.touch(tx, func(tx *gorm.DB) error {
				_, err := unlinkTasks(tx, tasks, issueActor{UserID: userID, At: at})
				return err
			})
		},
		TasksDeleted: func(tx *gorm.DB, taskIDs any) error {
			if err := dropIssueTasks(tx, taskIDs); err != nil {
				return err
			}
			return deleteTaskLinks(tx, taskIDs)
		},
		WorkspaceArchived: func(tx *gorm.DB, workspaceID, userID int64, at time.Time) error {
			// Teammates can no longer read it, so it leaves the projects,
			// and its tasks and its forks' their issues.
			return h.touch(tx, func(tx *gorm.DB) error {
				if err := unlinkWorkspaceTasks(tx, workspaceID, 0, issueActor{UserID: userID, At: at}); err != nil {
					return err
				}
				return deleteWorkspaceProjects(tx, workspaceID)
			})
		},
		WorkspaceDeleting: func(tx *gorm.DB, workspaceID, userID int64, at time.Time) error {
			// Its tasks and its forks' leave the issues they work on, which
			// are worked out again: a fork works for its parent on a project.
			return h.touch(tx, func(tx *gorm.DB) error {
				return unlinkWorkspaceTasks(tx, workspaceID, 0, issueActor{UserID: userID, At: at})
			})
		},
		// After the workspace's row, whose lock a project's add waits on: one
		// added before that is deleted here, and none can be after.
		WorkspaceDeleted: deleteWorkspaceProjects,
		WorkspaceIDReset: resetWorkspaceID,
		AccountDeleted:   forgetImportedNames,
		AccountIDReset:   MoveAccountID,
		// After the doc's row, whose lock a link's add waits on: its links in
		// every team go, Teams on or off. Its owner's teams are told from its
		// pano.deleted event, the shares that named them gone.
		PanoDocDeleted: func(tx *gorm.DB, docID int64) error {
			return h.touch(tx, func(tx *gorm.DB) error { return dropPanoDocLinks(tx, 0, docID) })
		},
	}
}

// TeamHooks are what projects and issues add to Teams' own changes, in
// their transactions: a team, member or share that goes takes its part of
// the team's projects with it, and a doc unshared its links there. The
// issues worked out again on the way, and the teams whose projects lost a
// part, are told through slot once the change commits.
func TeamHooks(slot *HookSlot) teams.Hooks {
	h := hooks{slot: slot}
	return teams.Hooks{
		TeamDeleting: deleteTeamProjects,
		MemberLeaving: func(tx *gorm.DB, teamID, callerID, userID int64, at time.Time) error {
			return h.dropping(tx, teamID, func(tx *gorm.DB) error { return dropMemberProjects(tx, teamID, callerID, userID, at) })
		},
		WorkspaceUnshared: func(tx *gorm.DB, teamID, workspaceID, userID int64, at time.Time) error {
			return h.dropping(tx, teamID, func(tx *gorm.DB) error { return dropWorkspaceProjects(tx, teamID, workspaceID, userID, at) })
		},
		PanoDocUnshared: func(tx *gorm.DB, teamID, docID int64) error {
			return h.dropping(tx, teamID, func(tx *gorm.DB) error { return dropPanoDocLinks(tx, teamID, docID) })
		},
		MemberLinked: func(tx *gorm.DB, teamID, fileID, userID int64, at time.Time) error {
			return h.dropping(tx, teamID, func(tx *gorm.DB) error { return linkMember(tx, teamID, fileID, userID, at) })
		},
		AccountIDReset: MoveAccountID,
	}
}

// touch runs fn on tx collecting the issues it works out again, and tells
// of them once the change commits.
func (h hooks) touch(tx *gorm.DB, fn func(tx *gorm.DB) error) error {
	ctx, touched := WithTouchedIssues(tx.Statement.Context)
	if err := fn(tx.WithContext(ctx)); err != nil {
		return err
	}
	if ids := touched.IDs(); len(ids) > 0 {
		h.tell(tx, func(ctx context.Context, n Notifier) { n.IssuesChanged(ctx, ids) })
	}
	return nil
}

// touching is a TaskChanged hook that tells of the issue it worked out.
func (h hooks) touching(fn func(tx *gorm.DB, t addon.Task) error) func(tx *gorm.DB, t addon.Task) error {
	return func(tx *gorm.DB, t addon.Task) error {
		return h.touch(tx, func(tx *gorm.DB) error { return fn(tx, t) })
	}
}

// dropping is touch for a change that may take parts off the team's
// projects, or say anew who leads one, which the team's open project pages are told of too.
func (h hooks) dropping(tx *gorm.DB, teamID int64, fn func(tx *gorm.DB) error) error {
	if err := h.touch(tx, fn); err != nil {
		return err
	}
	h.tell(tx, func(ctx context.Context, n Notifier) { n.PartsDropped(ctx, teamID) })
	return nil
}

// deleteTaskLinks deletes issues' and projects' links naming the tasks: links
// to tasks that are gone.
func deleteTaskLinks(tx *gorm.DB, taskIDs any) error {
	if err := tx.Where("target_id <> 0 AND kind = ? AND target_id IN (?)", projectmodel.LinkKindTask, taskIDs).Delete(&projectmodel.ProjectLink{}).Error; err != nil {
		return err
	}
	return tx.Where("target_id <> 0 AND kind = ? AND target_id IN (?)", projectmodel.LinkKindTask, taskIDs).Delete(&projectmodel.IssueLink{}).Error
}

// deleteWorkspaceProjects takes the workspace off every project.
func deleteWorkspaceProjects(tx *gorm.DB, workspaceID int64) error {
	return tx.Where("workspace_id = ?", workspaceID).Delete(&projectmodel.ProjectWorkspace{}).Error
}

// resetWorkspaceID moves what the workspace's agent created, and the
// changes it made, in any team, to its new id, and the workspace's place on
// projects. The id alone finds them: while the add-on is off, a row may still
// name its account by an id the server reset.
func resetWorkspaceID(tx *gorm.DB, _, oldID, newID int64) error {
	for _, update := range []func() *gorm.DB{
		// Its place on projects.
		func() *gorm.DB {
			return tx.Model(&projectmodel.ProjectWorkspace{}).Where("workspace_id = ?", oldID).UpdateColumn("workspace_id", newID)
		},
		// The projects its agent created, and the links it added.
		func() *gorm.DB {
			return tx.Model(&projectmodel.Project{}).Where("created_by_workspace_id = ?", oldID).UpdateColumn("created_by_workspace_id", newID)
		},
		func() *gorm.DB {
			return tx.Model(&projectmodel.ProjectLink{}).Where("by_workspace_id = ?", oldID).UpdateColumn("by_workspace_id", newID)
		},
		// The issues its agent created, and the changes it made to any.
		func() *gorm.DB {
			return tx.Model(&projectmodel.Issue{}).Where("created_by_workspace_id = ?", oldID).UpdateColumn("created_by_workspace_id", newID)
		},
		func() *gorm.DB {
			return tx.Model(&projectmodel.IssueActivity{}).Where("by_workspace_id = ?", oldID).UpdateColumn("by_workspace_id", newID)
		},
		func() *gorm.DB {
			return tx.Model(&projectmodel.IssueLink{}).Where("by_workspace_id = ?", oldID).UpdateColumn("by_workspace_id", newID)
		},
		func() *gorm.DB {
			return tx.Model(&projectmodel.IssueBlocker{}).Where("created_by_workspace_id = ?", oldID).UpdateColumn("created_by_workspace_id", newID)
		},
	} {
		if err := update().Error; err != nil {
			return err
		}
	}
	return nil
}
