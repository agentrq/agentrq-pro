// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectrepo

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/agentrq/agentrq-pro/projects/internal/coremodel"

	"github.com/agentrq/agentrq-pro/projects/internal/coredb"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/addons/teams/teammodel"
)

// theirIssue is team 2's project and issue, with Alice a member of team 2
// too, and a task of Alice's in her backend working on that issue.
func theirIssue(t *testing.T, g issueRig) (projectmodel.Project, projectmodel.Issue, coremodel.Task) {
	t.Helper()
	p := projectmodel.Project{ID: testIDs(), TeamID: 2, Name: "Ops", NameKey: "ops", Status: projectmodel.ProjectStatusOngoing, Version: 1}
	iss := projectmodel.Issue{ID: testIDs(), TeamID: 2, ProjectID: p.ID, Number: 1, Title: "Theirs", TitleKey: "theirs", Version: 1}
	task := coremodel.Task{ID: testIDs(), UserID: pjAlice, WorkspaceID: pjBackend, Title: "t", Status: "ongoing", CreatedAt: teamT0, UpdatedAt: teamT0}
	for _, row := range []any{&teammodel.TeamMember{ID: 9, TeamID: 2, UserID: pjAlice, CreatedAt: teamT0}, &p, &iss, &task,
		&projectmodel.IssueTask{TaskID: task.ID, IssueID: iss.ID},
		&teammodel.WorkspaceShare{ID: 9, TeamID: 2, WorkspaceID: pjBackend, UserID: pjAlice, TeamWorkspaceID: 59}} {
		if err := g.db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	return p, iss, task
}

// Another team's issue, named under team 1, is never read nor changed, even
// by a member of both teams.
func TestIssueOfAnotherTeamUnderOurs(t *testing.T) {
	forEachIssueDB(t, func(t *testing.T, g issueRig) {
		ctx := context.Background()
		g.issue(t, g.p.ID, "Ours", nil)
		theirs, other, task := theirIssue(t, g)
		if _, err := g.r.GetIssue(ctx, pjAlice, 1, other.ID); !errors.Is(err, coredb.ErrNotFound) {
			t.Errorf("team 2's issue under team 1: %v", err)
		}
		if rows, err := g.r.SearchIssues(ctx, IssueFilter{TeamID: 1, ProjectID: theirs.ID, Limit: 9}); err != nil || len(rows) != 0 {
			t.Errorf("team 1's search in team 2's project: %+v, %v", rows, err)
		}
		if rows, err := g.r.SearchIssues(ctx, IssueFilter{TeamID: 1, After: other.ID, Limit: 9}); err != nil || len(rows) != 0 {
			t.Errorf("team 1's search after team 2's issue: %+v, %v", rows, err)
		}
		title := "Mine now"
		ch := IssueChange{TeamID: 1, UserID: pjAlice, IssueID: other.ID, Version: 1, At: teamT0}
		if _, err := g.r.UpdateIssue(ctx, ch, IssueUpdate{Title: &title}, 0); !errors.Is(err, coredb.ErrNotFound) {
			t.Errorf("team 2's issue updated under team 1: %v", err)
		}
		if err := g.r.UnlinkIssueTask(ctx, ch, task.ID); !errors.Is(err, coredb.ErrNotFound) {
			t.Errorf("a task unlinked from team 2's issue under team 1: %v", err)
		}
		if err := g.r.DeleteIssue(ctx, ch); !errors.Is(err, coredb.ErrNotFound) {
			t.Errorf("team 2's issue deleted under team 1: %v", err)
		}
		if _, err := g.workOn(ctx, other.ID, pjBackend, pjAlice); !errors.Is(err, coredb.ErrNotFound) {
			t.Errorf("work on team 2's issue under team 1: %v", err)
		}
		var still int64
		g.db.Model(&projectmodel.Issue{}).Where("id = ? AND title = ?", other.ID, "Theirs").Count(&still)
		if still != 1 || g.taskIssue(task.ID) != other.ID || g.taskCount(other.ID) != 1 {
			t.Errorf("team 2's issue changed: %d, its task on %d", still, g.taskIssue(task.ID))
		}
	})
}

// A task is unlinked only from the issue it works on.
func TestIssueUnlinkNamesTheTasksIssue(t *testing.T) {
	forEachIssueDB(t, func(t *testing.T, g issueRig) {
		ctx := context.Background()
		a := g.issue(t, g.p.ID, "A", nil)
		b := g.issue(t, g.p.ID, "B", nil)
		task := g.mustWorkOn(t, ctx, a.ID, pjBackend, pjAlice)
		if err := g.r.UnlinkIssueTask(ctx, IssueChange{TeamID: 1, UserID: pjAlice, IssueID: b.ID, At: teamT0}, task.ID); !errors.Is(err, coredb.ErrNotFound) {
			t.Errorf("unlinked through another issue: %v", err)
		}
		if g.taskIssue(task.ID) != a.ID {
			t.Errorf("the task left its issue: %d", g.taskIssue(task.ID))
		}
	})
}

// Ending a workspace's share with team 1 takes its tasks off team 1's
// issues only: its task on team 2's issue stays.
func TestIssueShareEndingKeepsOtherTeamsTasks(t *testing.T) {
	forEachIssueDB(t, func(t *testing.T, g issueRig) {
		ctx := context.Background()
		ours := g.mustWorkOn(t, ctx, g.issue(t, g.p.ID, "Ours", nil).ID, pjBackend, pjAlice)
		_, other, theirs := theirIssue(t, g)
		if err := g.r.DeleteWorkspaceShare(ctx, pjBackend, 1, pjAlice); err != nil {
			t.Fatal(err)
		}
		if g.taskIssue(ours.ID) != 0 || g.taskIssue(theirs.ID) != other.ID {
			t.Errorf("after the share ended: ours on %d, theirs on %d", g.taskIssue(ours.ID), g.taskIssue(theirs.ID))
		}
	})
}

// Work on it maps only a workspace its owner shares with this team, with its
// tasks, and takes no task in an archived one already on the project.
func TestIssueWorkOnItShareCheck(t *testing.T) {
	forEachIssueDB(t, func(t *testing.T, g issueRig) {
		ctx := context.Background()
		iss := g.issue(t, g.p.ID, "Work", nil)
		g.db.Create(&teammodel.WorkspaceShare{ID: 8, TeamID: 2, WorkspaceID: pjPrivate, UserID: pjAlice, TeamWorkspaceID: 59})
		g.db.Create(&projectmodel.ProjectWorkspace{ID: testIDs(), TeamID: 1, ProjectID: g.p.ID, WorkspaceID: pjArchived, UserID: pjAlice, CreatedAt: teamT0})
		for name, ws := range map[string]int64{"shared by someone else": pjBobs, "shared with another team": pjPrivate, "archived, on the project": pjArchived} {
			if _, err := g.workOn(ctx, iss.ID, ws, pjAlice); !errors.Is(err, ErrWorkspaceTasksHidden) {
				t.Errorf("%s: %v, want ErrWorkspaceTasksHidden", name, err)
			}
		}
		if n := g.taskCount(iss.ID); n != 0 {
			t.Errorf("%d tasks started", n)
		}
	})
}

// An agent is put on the issue only when it changed the task the issue
// follows; closing an older task leaves the agent as it was, and an agent
// moving the current one is put on it.
func TestIssueAgentOfTheCurrentTask(t *testing.T) {
	forEachIssueDB(t, func(t *testing.T, g issueRig) {
		ctx := context.Background()
		g.db.Create(&coremodel.Agent{ID: 77, Name: "claude"})
		iss := g.issue(t, g.p.ID, "Work", nil)
		old := g.mustWorkOn(t, ctx, iss.ID, pjBackend, pjAlice)
		g.status(t, ctx, old.ID, "completed", 1)
		cur := g.mustWorkOn(t, ctx, iss.ID, pjBackend, pjAlice)
		byAgent := withCaller(ctx, addon.Caller{Origin: "mcp", AgentID: 77})
		g.status(t, byAgent, old.ID, "rejected", 2)
		if now := g.now(t, iss.ID); now.AgentID != 0 || now.TaskID != cur.ID {
			t.Errorf("an older task closed by an agent: %+v", now)
		}
		g.status(t, byAgent, cur.ID, "blocked", 3)
		if now := g.now(t, iss.ID); now.AgentID != 77 {
			t.Errorf("the agent moved the current task: %+v", now)
		}
	})
}

// A task moved into a fork of a workspace on the project still works on
// its issue, and so does one moved back to the parent as the fork merges.
func TestIssueTaskMovedIntoAForkStays(t *testing.T) {
	forEachIssueDB(t, func(t *testing.T, g issueRig) {
		ctx := context.Background()
		iss := g.issue(t, g.p.ID, "Work", nil)
		task := g.mustWorkOn(t, ctx, iss.ID, pjBackend, pjAlice)
		g.status(t, ctx, task.ID, "completed", 1)
		forked := g.mustWorkOn(t, ctx, iss.ID, pjFork, pjAlice)
		g.r.told.take()
		if err := g.r.MoveTask(ctx, task.ID, pjFork); err != nil {
			t.Fatal(err)
		}
		if g.taskIssue(task.ID) != iss.ID {
			t.Errorf("moved into the fork, the task left its issue")
		}
		if err := g.r.MergeFork(ctx, pjFork, pjBackend, pjAlice); err != nil {
			t.Fatal(err)
		}
		if g.taskIssue(task.ID) != iss.ID || g.taskIssue(forked.ID) != iss.ID {
			t.Errorf("the fork merged, its tasks left the issue")
		}
		if issues, _ := g.r.told.take(); len(issues) != 0 {
			t.Errorf("told of %v", issues)
		}
	})
}

// A task moved to a workspace not on the issue's project leaves the issue,
// which follows the tasks left and is told of; one on no issue moves alone.
func TestIssueTaskMovedOffItsProjectLeaves(t *testing.T) {
	forEachIssueDB(t, func(t *testing.T, g issueRig) {
		ctx := context.Background()
		iss := g.issue(t, g.p.ID, "Work", nil)
		task := g.mustWorkOn(t, ctx, iss.ID, pjBackend, pjAlice)
		g.r.told.take()
		if err := g.r.MoveTask(ctx, task.ID, pjPrivate); err != nil {
			t.Fatal(err)
		}
		if g.taskIssue(task.ID) != 0 || g.now(t, iss.ID).TaskID != 0 {
			t.Errorf("moved off the project, the task is still on its issue")
		}
		if h := g.history(iss.ID); h[len(h)-1] != fmt.Sprintf("taskUnlinked %d>0", task.ID) {
			t.Errorf("history %v", h)
		}
		if issues, _ := g.r.told.take(); len(issues) != 1 || issues[0] != iss.ID {
			t.Errorf("told of %v", issues)
		}
		if err := g.r.MoveTask(ctx, task.ID, pjBackend); err != nil || g.taskIssue(task.ID) != 0 {
			t.Errorf("a task on no issue moved: %v, on %d", err, g.taskIssue(task.ID))
		}
	})
}

// An issue that has sub-issues is given no parent: sub-issues are one level.
func TestIssueWithSubIssuesTakesNoParent(t *testing.T) {
	forEachIssueDB(t, func(t *testing.T, g issueRig) {
		ctx := context.Background()
		top := g.issue(t, g.p.ID, "Top", nil)
		mid := g.issue(t, g.p.ID, "Mid", nil)
		g.issue(t, g.p.ID, "Leaf", func(i *projectmodel.Issue) { i.ParentID = mid.ID })
		ch := IssueChange{TeamID: 1, UserID: pjAlice, IssueID: mid.ID, Version: mid.Version, At: teamT0}
		if _, err := g.r.UpdateIssue(ctx, ch, IssueUpdate{ParentID: &top.ID}, 0); !errors.Is(err, ErrIssueParent) {
			t.Errorf("parent for an issue with sub-issues: %v", err)
		}
	})
}
