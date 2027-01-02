// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectrepo

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/projects/internal/coredb"
	"github.com/agentrq/agentrq-pro/projects/internal/coremodel"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq/backend/addon"
)

// What the add-on reads of AgentRQ's teams.
func TestCoreReadsOfTheTeams(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r testRepo) {
		projectSeed(t, db, "ENG")
		ctx := context.Background()
		if m, err := r.GetTeamMember(ctx, 1, pjBob); err != nil || m.UserID != pjBob {
			t.Errorf("Bob's membership: %+v, %v", m, err)
		}
		if _, err := r.GetTeamMember(ctx, 1, pjCarol); !errors.Is(err, coredb.ErrNotFound) {
			t.Errorf("Carol's membership of team 1: %v", err)
		}
		for name, c := range map[string]struct {
			user, ws int64
			want     bool
		}{
			"shared":                {pjAlice, pjBackend, true},
			"a fork of one shared":  {pjAlice, pjFork, true},
			"read by a teammate":    {pjBob, pjBackend, true},
			"holding its tasks":     {pjAlice, pjHidden, false},
			"archived":              {pjAlice, pjArchived, false},
			"not shared":            {pjAlice, pjPrivate, false},
			"by someone outside it": {pjCarol, pjBackend, false},
		} {
			if got, err := r.CanReadTasksInTeam(ctx, c.user, 1, c.ws); err != nil || got != c.want {
				t.Errorf("%s: %v, %v; want %v", name, got, err, c.want)
			}
		}
		w, err := r.TeamWorkspaceInfo(ctx, pjFork)
		if err != nil || w.Name != "backend-fork" || w.SharedName != "backend" || w.ForkOfID != pjBackend || w.UserID != pjAlice {
			t.Errorf("the fork: %+v, %v", w, err)
		}
		if w, err := r.TeamWorkspaceInfo(ctx, pjBobs); err != nil || w.SharedName != "docs" || w.UserID != pjBob {
			t.Errorf("Bob's: %+v, %v", w, err)
		}
		if _, err := r.TeamWorkspaceInfo(ctx, 999); !errors.Is(err, coredb.ErrNotFound) {
			t.Errorf("a workspace that is gone: %v", err)
		}
		if ids, err := r.ListTeamMemberIDs(ctx, 1); err != nil || len(ids) != 2 || ids[0] != pjAlice || ids[1] != pjBob {
			t.Errorf("team 1's members: %v, %v", ids, err)
		}
		if err := db.Create(&teammodel.TeamMember{ID: 30, TeamID: 2, UserID: pjAlice}).Error; err != nil {
			t.Fatal(err)
		}
		teams, err := r.ListUserTeams(ctx, pjAlice)
		if err != nil || len(teams) != 2 || teams[0] != (projectmodel.TeamRow{ID: 1, Name: "core", IssueKey: "ENG"}) || teams[1] != (projectmodel.TeamRow{ID: 2, Name: "ops", IssueKey: "OPS"}) {
			t.Errorf("Alice's teams: %+v, %v", teams, err)
		}
		if err := db.Create(&teammodel.Team{ID: 3, Name: "a-team", Version: 1}).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&teammodel.TeamMember{ID: 31, TeamID: 3, UserID: pjAlice}).Error; err != nil {
			t.Fatal(err)
		}
		if teams, err := r.ListUserTeams(ctx, pjAlice); err != nil || len(teams) != 3 || teams[0] != (projectmodel.TeamRow{ID: 3, Name: "a-team"}) {
			t.Errorf("a team with no key: %+v, %v", teams, err)
		}
		if err := db.Create(&teammodel.WorkspaceShare{ID: 31, TeamID: 3, WorkspaceID: pjHidden, UserID: pjAlice}).Error; err != nil {
			t.Fatal(err)
		}
		shares, err := r.ListWorkspaceShares(ctx, pjAlice, pjHidden)
		if err != nil || len(shares) != 2 || shares[0] != (projectmodel.ShareRow{TeamID: 3, TeamName: "a-team"}) || shares[1] != (projectmodel.ShareRow{TeamID: 1, TeamName: "core", HideTasks: true}) {
			t.Errorf("the hidden workspace's shares: %+v, %v", shares, err)
		}
		if shares, err := r.ListWorkspaceShares(ctx, pjBob, pjHidden); err != nil || len(shares) != 0 {
			t.Errorf("someone else's: %+v, %v", shares, err)
		}
	})
}

// A task's issue is read from the add-on's own rows.
func TestCoreTaskIssue(t *testing.T) {
	forEachIssueDB(t, func(t *testing.T, g issueRig) {
		ctx := context.Background()
		iss := g.issue(t, g.p.ID, "Work", nil)
		task := g.mustWorkOn(t, ctx, iss.ID, pjBackend, pjAlice)
		if id, err := g.r.TaskIssue(ctx, task.ID); err != nil || id != iss.ID {
			t.Errorf("TaskIssue = %d, %v", id, err)
		}
		if id, err := g.r.TaskIssue(ctx, 424242); err != nil || id != 0 {
			t.Errorf("a task on no issue: %d, %v", id, err)
		}
		if g.db.Dialector.Name() != "sqlite" {
			return
		}
		failTeamStatement(t, g.db, "query", "addon_projects_issue_tasks", 0)
		if _, err := g.r.TaskIssue(ctx, task.ID); !errors.Is(err, errTeamDB) {
			t.Errorf("a failing read: %v", err)
		}
	})
}

// A task started on an issue is stored with it in the transaction that
// saves the task: a failure of either leaves neither, and the issue's
// team is told only once it commits.
func TestCoreStoreIssueTaskInTheTasksTransaction(t *testing.T) {
	forEachIssueDB(t, func(t *testing.T, g issueRig) {
		ctx := context.Background()
		iss := g.issue(t, g.p.ID, "Work", nil)
		taskID := testIDs()
		failed := errors.New("the task's save failed")
		err := g.r.change(ctx, func(tx *gorm.DB) error {
			task := coremodel.Task{ID: taskID, UserID: pjAlice, WorkspaceID: pjBackend, Title: "t", Status: "notstarted", CreatedAt: teamT0, UpdatedAt: teamT0}
			if err := tx.Create(&task).Error; err != nil {
				return err
			}
			res, err := g.r.StoreIssueTask(tx.Statement.Context, tx, taskOf(task), IssueWork{TeamID: 1, IssueID: iss.ID, MapID: testIDs(), At: teamT0})
			if err != nil || res.Task.ID != taskID || res.ProjectID != g.p.ID {
				t.Errorf("stored %+v, %v", res, err)
			}
			return failed
		})
		if !errors.Is(err, failed) || g.taskIssue(taskID) != 0 || g.now(t, iss.ID).TaskID != 0 {
			t.Errorf("a rolled back save left the task on its issue: %v", err)
		}
		// Someone outside the team, and an issue of no team of theirs.
		res, err := g.r.CreateIssueTask(ctx, coremodel.Task{ID: testIDs(), UserID: pjCarol, WorkspaceID: pjBobs, Status: "notstarted"},
			IssueWork{TeamID: 1, IssueID: iss.ID, MapID: testIDs(), At: teamT0})
		if !errors.Is(err, coredb.ErrNotFound) {
			t.Errorf("Carol working on team 1's issue: %+v, %v", res, err)
		}
		if _, err := g.workOn(ctx, 424242, pjBackend, pjAlice); !errors.Is(err, coredb.ErrNotFound) {
			t.Errorf("an issue that is gone: %v", err)
		}
		if _, err := g.r.CreateIssueTask(ctx, coremodel.Task{ID: testIDs(), UserID: pjAlice, WorkspaceID: pjBackend, Status: "notstarted"},
			IssueWork{TeamID: 9, IssueID: iss.ID, MapID: testIDs(), At: teamT0}); !errors.Is(err, coredb.ErrNotFound) {
			t.Errorf("a team that is gone: %v", err)
		}
	})
}

// Each hook takes part in AgentRQ's change, and tells the team's open pages
// only once it commits.
func TestCoreHooksTellAfterCommit(t *testing.T) {
	forEachIssueDB(t, func(t *testing.T, g issueRig) {
		ctx := context.Background()
		iss := g.issue(t, g.p.ID, "Work", nil)
		task := g.mustWorkOn(t, ctx, iss.ID, pjBackend, pjAlice)
		g.r.told.take()
		failed := errors.New("rolled back")
		for name, hook := range map[string]func(tx *gorm.DB) error{
			"a task changed": func(tx *gorm.DB) error {
				return g.r.hooks.TaskChanged(tx, addon.Task{ID: task.ID, UserID: pjAlice, Status: "ongoing"})
			},
			"a member leaving":     func(tx *gorm.DB) error { return g.r.teamHooks.MemberLeaving(tx, 1, pjAlice, pjAlice, teamT0) },
			"a workspace unshared": func(tx *gorm.DB) error { return g.r.teamHooks.WorkspaceUnshared(tx, 1, pjBackend, pjAlice, teamT0) },
			"a doc unshared":       func(tx *gorm.DB) error { return g.r.teamHooks.PanoDocUnshared(tx, 1, pjSpec) },
			"a doc deleted":        func(tx *gorm.DB) error { return g.r.hooks.PanoDocDeleted(tx, pjSpec) },
		} {
			err := g.r.change(ctx, func(tx *gorm.DB) error {
				if err := hook(tx); err != nil {
					return err
				}
				return failed
			})
			if issues, teams := g.r.told.take(); !errors.Is(err, failed) || len(issues) != 0 || len(teams) != 0 {
				t.Errorf("%s rolled back: %v, told %v and %v", name, err, issues, teams)
			}
		}
		if _, err := g.r.UpdateTask(withCaller(ctx, addon.Caller{WorkspaceID: pjBackend}), coremodel.Task{ID: task.ID, Status: "ongoing", UpdatedAt: teamT0.Add(time.Minute)}); err != nil {
			t.Fatal(err)
		}
		if issues, teams := g.r.told.take(); len(issues) != 1 || issues[0] != iss.ID || len(teams) != 0 {
			t.Errorf("a task's change told %v and %v", issues, teams)
		}
		// A doc deleted names no team: its owner's teams are told from its
		// own event.
		if err := g.r.DeletePanoDoc(ctx, pjSpec); err != nil {
			t.Fatal(err)
		}
		if _, teams := g.r.told.take(); len(teams) != 0 {
			t.Errorf("a doc deleted told the teams %v", teams)
		}
		// A task on no issue is followed for nothing.
		plain, err := g.r.CreateTask(ctx, coremodel.Task{ID: testIDs(), UserID: pjAlice, WorkspaceID: pjBackend, Status: "notstarted", CreatedAt: teamT0, UpdatedAt: teamT0})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := g.r.UpdateTask(ctx, coremodel.Task{ID: plain.ID, Status: "ongoing", UpdatedAt: teamT0}); err != nil {
			t.Fatal(err)
		}
		if issues, _ := g.r.told.take(); len(issues) != 0 {
			t.Errorf("a task on no issue told %v", issues)
		}
		// A workspace's id reset moves its place on the projects.
		if err := g.r.change(ctx, func(tx *gorm.DB) error { return g.r.hooks.WorkspaceIDReset(tx, pjAlice, pjBackend, 777) }); err != nil {
			t.Fatal(err)
		}
		var n int64
		g.db.Model(&projectmodel.ProjectWorkspace{}).Where("workspace_id = ?", 777).Count(&n)
		if n != 1 {
			t.Errorf("%d places moved", n)
		}
		// Merged into a workspace that is on the same projects, its place goes.
		if err := errors.Join(
			g.db.Model(&projectmodel.ProjectWorkspace{}).Where("workspace_id = ?", pjBackend).Delete(nil).Error,
			g.db.Create(&projectmodel.ProjectWorkspace{ID: 900, TeamID: 1, ProjectID: g.p.ID, WorkspaceID: pjBackend, UserID: pjAlice}).Error,
			g.r.change(ctx, func(tx *gorm.DB) error { return g.r.hooks.WorkspaceMerged(tx, pjAlice, pjBackend, 777) }),
		); err != nil {
			t.Fatal(err)
		}
		if got := g.places(t); got != fmt.Sprintf("[900: %d on %d]", pjBackend, g.p.ID) {
			t.Errorf("merged, its places are %s", got)
		}
	})
}

// With the add-on off, Build never ran and the slot is empty: the hooks
// keep its rows true to AgentRQ's all the same, name no agent and tell
// nobody.
func TestCoreHooksRunWithTheAddOnOff(t *testing.T) {
	forEachIssueDB(t, func(t *testing.T, g issueRig) {
		ctx := context.Background()
		iss := g.issue(t, g.p.ID, "Off", func(i *projectmodel.Issue) { i.AssigneeUserID = pjAlice })
		task := g.mustWorkOn(t, ctx, iss.ID, pjBackend, pjAlice)
		g.r.told.take()
		off := g.r
		off.hooks, off.teamHooks = Hooks(&HookSlot{}), TeamHooks(&HookSlot{})
		if _, err := off.UpdateTask(withCaller(ctx, addon.Caller{Origin: "mcp", WorkspaceID: pjBackend, AgentID: 77}),
			coremodel.Task{ID: task.ID, Status: "ongoing", UpdatedAt: teamT0.Add(time.Minute)}); err != nil {
			t.Fatal(err)
		}
		var a projectmodel.IssueActivity
		g.db.Where("issue_id = ?", iss.ID).Order("id DESC").Take(&a)
		if now := g.now(t, iss.ID); now.Status != projectmodel.IssueStatusOngoing || a.Action != projectmodel.IssueActionStatusChanged ||
			a.ByWorkspaceID != 0 || a.AgentID != 0 {
			t.Errorf("the issue did not follow its task, or named the agent: %+v, %+v", now, a)
		}
		if err := off.DeleteWorkspace(ctx, pjBackend, pjAlice); err != nil {
			t.Fatal(err)
		}
		if err := off.RemoveTeamMember(ctx, 1, pjAlice, pjAlice); err != nil {
			t.Fatal(err)
		}
		var places int64
		g.db.Model(&projectmodel.ProjectWorkspace{}).Where("workspace_id = ?", pjBackend).Count(&places)
		if now := g.now(t, iss.ID); now.TaskID != 0 || now.AssigneeUserID != 0 || g.taskIssue(task.ID) != 0 || places != 0 {
			t.Errorf("rows left naming what went: %+v, task on %d, %d places", now, g.taskIssue(task.ID), places)
		}
		if issues, teams := g.r.told.take(); len(issues) != 0 || len(teams) != 0 {
			t.Errorf("told %v and %v with the add-on off", issues, teams)
		}
	})
}

// A hook whose work fails fails AgentRQ's change, and tells nothing.
func TestCoreHookFailures(t *testing.T) {
	ctx := context.Background()
	for name, c := range map[string]struct {
		kind, table string
		run         func(g issueRig, task coremodel.Task) error
	}{
		"a task changed": {"query", "addon_projects_issue_tasks", func(g issueRig, task coremodel.Task) error {
			_, err := g.r.UpdateTask(ctx, coremodel.Task{ID: task.ID, Status: "ongoing", UpdatedAt: teamT0})
			return err
		}},
		"a task changed, its issue's row": {"query", "addon_projects_issues", func(g issueRig, task coremodel.Task) error {
			_, err := g.r.UpdateTask(ctx, coremodel.Task{ID: task.ID, Status: "ongoing", UpdatedAt: teamT0})
			return err
		}},
		"a task deleting": {"row", "addon_projects_issue_tasks", func(g issueRig, task coremodel.Task) error {
			return g.r.DeleteTask(ctx, task.WorkspaceID, task.ID, pjAlice)
		}},
		"tasks deleted": {"delete", "addon_projects_issue_tasks", func(g issueRig, task coremodel.Task) error {
			return g.r.change(ctx, func(tx *gorm.DB) error { return g.r.hooks.TasksDeleted(tx, []int64{task.ID}) })
		}},
		"tasks deleted, their links": {"delete", "addon_projects_issue_links", func(g issueRig, task coremodel.Task) error {
			return g.r.change(ctx, func(tx *gorm.DB) error { return g.r.hooks.TasksDeleted(tx, []int64{task.ID}) })
		}},
		"tasks deleted, projects' links to them": {"delete", "addon_projects_project_links", func(g issueRig, task coremodel.Task) error {
			return g.r.change(ctx, func(tx *gorm.DB) error { return g.r.hooks.TasksDeleted(tx, []int64{task.ID}) })
		}},
		"a workspace archived": {"delete", "addon_projects_project_workspaces", func(g issueRig, task coremodel.Task) error {
			_, err := g.r.ArchiveWorkspace(ctx, coremodel.Workspace{ID: pjBackend, UserID: pjAlice})
			return err
		}},
		"a workspace archived, its tasks": {"row", "addon_projects_issue_tasks", func(g issueRig, task coremodel.Task) error {
			_, err := g.r.ArchiveWorkspace(ctx, coremodel.Workspace{ID: pjBackend, UserID: pjAlice})
			return err
		}},
		"a workspace deleting": {"row", "addon_projects_issue_tasks", func(g issueRig, task coremodel.Task) error {
			return g.r.DeleteWorkspace(ctx, pjBackend, pjAlice)
		}},
		"a member leaving": {"row", "addon_projects_issue_tasks", func(g issueRig, task coremodel.Task) error {
			return g.r.RemoveTeamMember(ctx, 1, pjAlice, pjAlice)
		}},
		"a workspace's id reset": {"update", "addon_projects_projects", func(g issueRig, task coremodel.Task) error {
			return g.r.change(ctx, func(tx *gorm.DB) error { return g.r.hooks.WorkspaceIDReset(tx, pjAlice, pjBackend, 777) })
		}},
		"a workspace merged": {"delete", "addon_projects_project_workspaces", func(g issueRig, task coremodel.Task) error {
			return g.r.change(ctx, func(tx *gorm.DB) error { return g.r.hooks.WorkspaceMerged(tx, pjAlice, 777, pjBackend) })
		}},
	} {
		t.Run(name, func(t *testing.T) {
			g := freshIssueRig(t)
			db := g.db
			iss := g.issue(t, g.p.ID, "Work", nil)
			task := g.mustWorkOn(t, ctx, iss.ID, pjBackend, pjAlice)
			g.r.told.take()
			failTeamStatement(t, db, c.kind, c.table, 0)
			if err := c.run(g, task); !errors.Is(err, errTeamDB) {
				t.Errorf("returned %v, want the failure", err)
			}
			if issues, teams := g.r.told.take(); len(issues) != 0 || len(teams) != 0 {
				t.Errorf("told %v and %v", issues, teams)
			}
		})
	}
}
