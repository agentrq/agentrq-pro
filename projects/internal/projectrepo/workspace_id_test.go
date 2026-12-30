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

	"github.com/agentrq/agentrq-pro/projects/internal/coremodel"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
)

const pjBackendNow = int64(777) // pjBackend's id after resetUnseen

// resetUnseen gives pjBackend a new id as a server without Projects does,
// whose hooks do not run, and moves its share as Teams' start does.
func (g issueRig) resetUnseen(t *testing.T) {
	t.Helper()
	if err := errors.Join(
		g.db.Table("workspaces").Where("id = ?", pjBackend).UpdateColumn("id", pjBackendNow).Error,
		g.db.Table("addon_teams_workspace_shares").Where("workspace_id = ?", pjBackend).UpdateColumn("workspace_id", pjBackendNow).Error,
	); err != nil {
		t.Fatal(err)
	}
}

// places are the projects and workspaces of every place on a project.
func (g issueRig) places(t *testing.T) string {
	t.Helper()
	var rows []projectmodel.ProjectWorkspace
	if err := g.db.Order("id").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, r := range rows {
		out = append(out, fmt.Sprintf("%d: %d on %d", r.ID, r.WorkspaceID, r.ProjectID))
	}
	return fmt.Sprint(out)
}

// A workspace reset where no hook ran keeps its place on a project, once, and
// what its agent made; it leaves the projects of a team that can no longer
// read its tasks.
func TestAWorkspaceMovesOnItsProjects(t *testing.T) {
	ctx := context.Background()
	for name, c := range map[string]struct {
		meanwhile func(g issueRig) error
		want      func(g issueRig) string
	}{
		"nothing else": {func(issueRig) error { return nil }, func(g issueRig) string { return fmt.Sprintf("[1: 777 on %d 2: 777 on 21]", g.p.ID) }},
		"put back on one": {func(g issueRig) error {
			return g.db.Create(&projectmodel.ProjectWorkspace{ID: 3, TeamID: 1, ProjectID: g.p.ID, WorkspaceID: pjBackendNow, UserID: pjAlice}).Error
		}, func(g issueRig) string { return fmt.Sprintf("[2: 777 on 21 3: 777 on %d]", g.p.ID) }},
		"unshared": {func(g issueRig) error {
			return g.db.Where("workspace_id = ?", pjBackendNow).Delete(&teammodel.WorkspaceShare{}).Error
		}, func(issueRig) string { return "[]" }},
		"its tasks held back": {func(g issueRig) error {
			return g.db.Model(&teammodel.WorkspaceShare{}).Where("workspace_id = ?", pjBackendNow).UpdateColumn("hide_tasks", true).Error
		}, func(issueRig) string { return "[]" }},
		"archived": {func(g issueRig) error {
			return g.db.Model(&coremodel.Workspace{}).Where("id = ?", pjBackendNow).UpdateColumn("archived_at", teamT0).Error
		}, func(issueRig) string { return "[]" }},
		"deleted": {func(g issueRig) error {
			return errors.Join(g.db.Where("workspace_id = ?", pjBackendNow).Delete(&teammodel.WorkspaceShare{}).Error, g.db.Delete(&coremodel.Workspace{}, pjBackendNow).Error)
		}, func(issueRig) string { return "[]" }},
	} {
		t.Run(name, func(t *testing.T) {
			forEachIssueDB(t, func(t *testing.T, g issueRig) {
				iss := g.issue(t, g.p.ID, "Theirs", func(i *projectmodel.Issue) { i.CreatedByWorkspaceID = pjBackend })
				if err := errors.Join(
					g.db.Model(&projectmodel.ProjectWorkspace{}).Where("workspace_id = ?", pjBackend).UpdateColumn("id", 1).Error,
					g.db.Create(&projectmodel.ProjectWorkspace{ID: 2, TeamID: 1, ProjectID: 21, WorkspaceID: pjBackend, UserID: pjAlice}).Error,
				); err != nil {
					t.Fatal(err)
				}
				if ids, err := g.r.NamedWorkspaces(ctx); err != nil || !slices.Contains(ids, pjBackend) {
					t.Fatalf("the rows name %v (%v)", ids, err)
				}
				g.resetUnseen(t)
				if err := c.meanwhile(g); err != nil {
					t.Fatal(err)
				}
				for range 2 {
					if err := g.r.MoveWorkspaceID(ctx, pjBackend, pjBackendNow); err != nil {
						t.Fatal(err)
					}
					if got, want := g.places(t), c.want(g); got != want {
						t.Errorf("the places are %s, want %s", got, want)
					}
				}
				if now := g.now(t, iss.ID); now.CreatedByWorkspaceID != pjBackendNow {
					t.Errorf("its agent's issue is of %d", now.CreatedByWorkspaceID)
				}
			})
		})
	}
}

// The tasks of a workspace that leaves a team's projects leave its issues,
// which no longer follow them; those of one that stays keep theirs.
func TestAWorkspaceThatLeavesTakesItsTasksOffTheIssues(t *testing.T) {
	ctx := context.Background()
	for _, unshared := range []bool{false, true} {
		t.Run(fmt.Sprint("unshared ", unshared), func(t *testing.T) {
			forEachIssueDB(t, func(t *testing.T, g issueRig) {
				iss := g.issue(t, g.p.ID, "Worked on", nil)
				task := g.mustWorkOn(t, ctx, iss.ID, pjBackend, pjAlice)
				g.resetUnseen(t)
				err := g.db.Table("tasks").Where("workspace_id = ?", pjBackend).UpdateColumn("workspace_id", pjBackendNow).Error
				if unshared {
					err = errors.Join(err, g.db.Where("workspace_id = ?", pjBackendNow).Delete(&teammodel.WorkspaceShare{}).Error)
				}
				if err := errors.Join(err, g.r.MoveWorkspaceID(ctx, pjBackend, pjBackendNow)); err != nil {
					t.Fatal(err)
				}
				want := iss.ID
				if unshared {
					want = 0
				}
				if got := g.taskIssue(task.ID); got != want {
					t.Errorf("the task works on %d, want %d", got, want)
				}
			})
		})
	}
}

// Two servers that start at once move a workspace once.
func TestTwoStartsMoveAWorkspaceOnce(t *testing.T) {
	forEachIssueDB(t, func(t *testing.T, g issueRig) {
		if g.db.Name() == "sqlite" {
			t.Skip("one writer at a time, and this file is opened without the server's _txlock")
		}
		g.resetUnseen(t)
		errs := make(chan error)
		for range 8 {
			go func() { errs <- g.r.MoveWorkspaceID(context.Background(), pjBackend, pjBackendNow) }()
		}
		for range 8 {
			if err := <-errs; err != nil {
				t.Error(err)
			}
		}
		var n int64
		if g.db.Model(&projectmodel.ProjectWorkspace{}).Where("workspace_id = ?", pjBackendNow).Count(&n); n != 1 {
			t.Errorf("%d places", n)
		}
	})
}

// Whichever statement fails, its error is returned and nothing moves.
func TestAWorkspaceThatCannotMoveStays(t *testing.T) {
	ctx := context.Background()
	forEachIssueDB(t, func(t *testing.T, g issueRig) {
		g.resetUnseen(t)
		if err := g.db.Where("workspace_id = ?", pjBackendNow).Delete(&teammodel.WorkspaceShare{}).Error; err != nil {
			t.Fatal(err)
		}
		before := g.places(t)
		for _, run := range []func() error{
			func() error { _, err := g.r.NamedWorkspaces(ctx); return err },
			func() error { return g.r.MoveWorkspaceID(ctx, pjBackend, pjBackendNow) },
		} {
			for n := 1; ; n++ {
				armed, seen := true, 0
				remove := failNthStatement(t, g.db, n, &armed, &seen)
				err := run()
				remove()
				if seen < n {
					if err != nil || n == 1 {
						t.Fatalf("with no failure = %v, after %d statements", err, seen)
					}
					break
				}
				if !errors.Is(err, errTeamDB) || g.places(t) != before {
					t.Errorf("with statement %d failing = %v, the places are %s", n, err, g.places(t))
				}
			}
		}
	})
}
