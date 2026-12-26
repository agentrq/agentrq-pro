// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectrepo

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/projects/internal/coremodel"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq/backend/addon"
)

// The resets a server without Projects made put each workspace back on its
// project by the id it has, though it was added again since; but not one
// whose tasks its team reads no more: held back, archived, unshared or
// deleted meanwhile. Teams runs it for Projects, off or on.
func TestMoveWorkspaceIDs(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r testRepo) {
		projectSeed(t, db, "ENG")
		p := newProject(t, r, "Launch", projectmodel.ProjectStatusOngoing)
		resets := []addon.WorkspaceIDReset{{OldID: 9001, NewID: pjBackend}}
		place := func(id, workspace int64, at time.Time) {
			t.Helper()
			if err := db.Create(&projectmodel.ProjectWorkspace{ID: id, TeamID: 1, ProjectID: p.ID, WorkspaceID: workspace, UserID: pjAlice, CreatedAt: at}).Error; err != nil {
				t.Fatal(err)
			}
		}
		place(1, 9001, teamT0)
		place(2, pjBackend, teamT0.Add(time.Hour)) // again, by its new id
		place(3, pjBobs, teamT0)                   // never reset
		for i, gone := range []int64{pjHidden, pjArchived, pjPrivate, 9999} {
			old := int64(9002 + i)
			place(old, old, teamT0)
			resets = append(resets, addon.WorkspaceIDReset{OldID: old, NewID: gone})
		}
		move := TeamHooks(&HookSlot{}).WorkspaceIDResets
		for range 2 {
			if err := db.Transaction(func(tx *gorm.DB) error { return move(tx, resets) }); err != nil {
				t.Fatal(err)
			}
			var ids []int64
			if err := db.Model(&projectmodel.ProjectWorkspace{}).Where("project_id = ?", p.ID).Order("id").Pluck("id", &ids).Error; err != nil || !slices.Equal(ids, []int64{2, 3}) {
				t.Errorf("on the project are the places %v (%v), want the later and Bob's", ids, err)
			}
		}
		rows, err := r.ListProjectWorkspaces(context.Background(), p.ID)
		if err != nil || len(rows) != 2 || !slices.ContainsFunc(rows, func(w ProjectWorkspaceRow) bool { return w.ID == 2 && w.WorkspaceID == pjBackend }) {
			t.Errorf("the project lists %+v, %v", rows, err)
		}

		failTeamStatement(t, db, "query", "addon_projects_projects", 0)
		if err := MoveWorkspaceIDs(db, resets); !errors.Is(err, errTeamDB) {
			t.Errorf("a table that cannot be read gave %v", err)
		}
	})
}

// A workspace that leaves its projects at the catch-up takes its task, or
// its fork's, off the issue it works on, as archiving it would have: the
// issue is worked out again and is free for other work. One still shared
// keeps working on it.
func TestMoveWorkspaceIDsFreesTheIssuesOfOneNoLongerRead(t *testing.T) {
	const old = int64(9001)
	for _, c := range []struct {
		name  string
		since func(db *gorm.DB) error
		stays bool
	}{
		{"still shared", func(*gorm.DB) error { return nil }, true},
		{"archived", func(db *gorm.DB) error {
			return db.Model(&coremodel.Workspace{}).Where("id = ?", pjBackend).UpdateColumn("archived_at", teamT0).Error
		}, false},
		{"its tasks held back", func(db *gorm.DB) error {
			return db.Model(&teammodel.WorkspaceShare{}).Where("workspace_id = ?", pjBackend).UpdateColumn("hide_tasks", true).Error
		}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			forEachIssueDB(t, func(t *testing.T, g issueRig) {
				ctx := context.Background()
				own, forks := g.issue(t, g.p.ID, "Own", nil), g.issue(t, g.p.ID, "Fork's", nil)
				task, forked := g.mustWorkOn(t, ctx, own.ID, pjBackend, pjAlice), g.mustWorkOn(t, ctx, forks.ID, pjFork, pjAlice)
				// On a second project of the team too.
				q := newProject(t, g.r, "Q", projectmodel.ProjectStatusOngoing)
				if err := g.db.Create(&projectmodel.ProjectWorkspace{ID: testIDs(), TeamID: 1, ProjectID: q.ID, WorkspaceID: pjBackend, UserID: pjAlice}).Error; err != nil {
					t.Fatal(err)
				}
				if err := g.db.Model(&projectmodel.ProjectWorkspace{}).Where("workspace_id = ?", pjBackend).UpdateColumn("workspace_id", old).Error; err != nil {
					t.Fatal(err)
				}
				if err := c.since(g.db); err != nil {
					t.Fatal(err)
				}
				if err := g.db.Transaction(func(tx *gorm.DB) error {
					return MoveWorkspaceIDs(tx, []addon.WorkspaceIDReset{{OldID: old, NewID: pjBackend}})
				}); err != nil {
					t.Fatal(err)
				}
				var places int64
				if err := g.db.Model(&projectmodel.ProjectWorkspace{}).Where("workspace_id = ?", pjBackend).Count(&places).Error; err != nil || (places == 2) != c.stays || (places == 0) == c.stays {
					t.Errorf("it is on %d projects, %v", places, err)
				}
				for id, on := range map[int64]int64{task.ID: own.ID, forked.ID: forks.ID} {
					unlinked := slices.Contains(g.history(on), fmt.Sprintf("%s %d>0", projectmodel.IssueActionTaskUnlinked, id))
					if stays := g.taskIssue(id) == on; stays != c.stays || unlinked == c.stays {
						t.Errorf("task %d works on %d, history %q", id, g.taskIssue(id), g.history(on))
					}
				}
			})
		})
	}
}

// Each part of it failing fails it, and leaves every row as it was.
func TestMoveWorkspaceIDsPassesOnWhatFails(t *testing.T) {
	const old = int64(9001)
	for _, c := range []struct {
		op, table string
		skip      int
	}{
		{"query", "addon_projects_project_workspaces", 0}, // the ids it holds
		{"query", "addon_projects_project_workspaces", 1}, // the places by them
		{"raw", "", 0}, // the team held
		{"query", "workspaces", 0},
		{"query", "workspace_shares", 0},
		{"query", "tasks", 0},
		{"query", "addon_projects_projects", 0}, // the ids it holds
		{"query", "addon_projects_issues", 1},   // held
		{"update", "addon_projects_issues", 0},
		{"delete", "addon_projects_issue_tasks", 0}, {"delete", "addon_projects_project_workspaces", 1}, // after the later place's
	} {
		forEachIssueDB(t, func(t *testing.T, g issueRig) {
			iss := g.issue(t, g.p.ID, "Own", nil)
			task := g.mustWorkOn(t, context.Background(), iss.ID, pjBackend, pjAlice)
			for _, err := range []error{
				g.db.Model(&projectmodel.ProjectWorkspace{}).Where("workspace_id = ?", pjBackend).UpdateColumn("workspace_id", old).Error,
				g.db.Model(&projectmodel.Issue{}).Where("id = ?", iss.ID).UpdateColumn("created_by_workspace_id", old).Error,
				g.db.Model(&coremodel.Workspace{}).Where("id = ?", pjBackend).UpdateColumn("archived_at", teamT0).Error,
			} {
				if err != nil {
					t.Fatal(err)
				}
			}
			failTeamStatement(t, g.db, c.op, c.table, c.skip)
			err := g.db.Transaction(func(tx *gorm.DB) error {
				return MoveWorkspaceIDs(tx, []addon.WorkspaceIDReset{{OldID: old, NewID: pjBackend}})
			})
			if !errors.Is(err, errTeamDB) || g.taskIssue(task.ID) != iss.ID {
				t.Errorf("%s %d of %s failing: %v, and the task works on %d", c.op, c.skip, c.table, err, g.taskIssue(task.ID))
			}
		})
	}
}
