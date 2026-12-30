// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectmapper

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq/backend/addon"

	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
)

// What the rows say is what the importing server reads, with others by their
// names alone.
func TestAccountDataSurvivesTheFile(t *testing.T) {
	const (
		me, bob, gone       = int64(482467435371298801), int64(482467435371298802), int64(482467435371298803)
		team, pr, one, two  = int64(482467435371298804), int64(482467435371298805), int64(482467435371298806), int64(482467435371298807)
		beta, site, shop    = int64(482467435371298808), int64(482467435371298809), int64(482467435371298810)
		doc, task, bobsTask = int64(482467435371298811), int64(482467435371298812), int64(482467435371298813)
	)
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	day := time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)
	act := func(issue int64, a projectmodel.IssueAction, from, to int64) projectmodel.IssueActivity {
		return projectmodel.IssueActivity{IssueID: issue, ActorUserID: bob, Action: a, FromValue: from, ToValue: to, CreatedAt: at}
	}
	rows := projectmodel.AccountRows{
		Keys: []projectmodel.TeamKey{{TeamID: team, IssueKey: "CTX", LastNumber: 7}},
		Projects: []projectmodel.Project{{ID: pr, TeamID: team, Name: "Launch", Summary: "s", Description: "d", Icon: "i", Color: projectmodel.ProjectColorBlue, Status: projectmodel.ProjectStatusOngoing,
			Priority: projectmodel.IssuePriorityHigh, LeadUserID: bob, StartDate: &day, TargetDate: &day, SortOrder: 1, CreatedByUserID: me, CreatedByWorkspaceID: site, CreatedAt: at, UpdatedAt: at}},
		Milestones: []projectmodel.ProjectMilestone{{ID: beta, ProjectID: pr, Name: "Beta", Description: "b", TargetDate: &day, SortOrder: 2, CreatedAt: at, UpdatedAt: at}},
		Links: []projectmodel.ProjectLink{{ID: 1, ProjectID: pr, Kind: projectmodel.LinkKindPano, TargetID: doc, Title: "Plan", UserID: me, SortOrder: 1, CreatedAt: at},
			{ID: 2, ProjectID: pr, Kind: projectmodel.LinkKindIssue, URL: "own", UserID: gone, ByWorkspaceID: shop, CreatedAt: at}},
		Workspaces: []projectmodel.ProjectWorkspace{{ProjectID: pr, WorkspaceID: site, UserID: me, CreatedAt: at}, {ProjectID: pr, WorkspaceID: shop, UserID: bob}},
		Issues: []projectmodel.Issue{
			{ID: one, TeamID: team, Number: 1, ProjectID: pr, Title: "Draw", Status: projectmodel.IssueStatusCompleted, CreatorUserID: bob, AssigneeUserID: bob, WorkerUserID: bob, ExpiredTasks: 1, CreatedAt: at, UpdatedAt: at, StartedAt: &at, CompletedAt: &at},
			{ID: two, TeamID: team, Number: 2, ProjectID: pr, MilestoneID: beta, ParentID: one, Title: "Build", Description: "d", Status: projectmodel.IssueStatusBacklog, HeldOverStatus: projectmodel.IssueStatusOngoing,
				DueDate: &day, SortOrder: 3, CreatorUserID: me, AssigneeUserID: me, CreatedAt: at, UpdatedAt: at},
		},
		IssueLinks: []projectmodel.IssueLink{{ID: 3, IssueID: two, Kind: projectmodel.LinkKindExternal, URL: "https://a.example", Title: "a", Source: projectmodel.IssueLinkSourceAuto, FromTaskID: task, AddedByUserID: bob, RemovedAt: &at, CreatedAt: at}, {ID: 4, IssueID: 404}, {ID: 5, IssueID: two, URL: "https://b.example", FromTaskID: bobsTask, CreatedAt: at}},
		Blockers:   []projectmodel.IssueBlocker{{IssueID: two, BlockerID: one, CreatedByUserID: bob, CreatedAt: at}, {IssueID: 404, BlockerID: one}},
		Activities: []projectmodel.IssueActivity{
			act(two, projectmodel.IssueActionCreated, 0, 0), act(two, projectmodel.IssueActionStatusChanged, int64(projectmodel.IssueStatusBacklog), int64(projectmodel.IssueStatusCompleted)),
			act(two, projectmodel.IssueActionPriorityChanged, int64(projectmodel.IssuePriorityNone), int64(projectmodel.IssuePriorityHigh)), act(two, projectmodel.IssueActionAssigneeChanged, bob, me),
			act(two, projectmodel.IssueActionAssigneeChanged, 0, gone), act(two, projectmodel.IssueActionTaskLinked, 0, task), act(two, projectmodel.IssueActionTaskUnlinked, bobsTask, 0), act(404, projectmodel.IssueActionCreated, 0, 0),
		},
		Tasks: []projectmodel.AccountIssueTask{{TaskID: task, IssueID: two, UserID: me, WorkspaceID: site, Status: "ongoing", CreatedAt: at}, {TaskID: bobsTask, IssueID: one, UserID: bob, WorkspaceID: shop, Status: "completed"},
			{TaskID: 5, IssueID: one, UserID: bob, Status: "ongoing"}, {TaskID: 6, IssueID: 404, UserID: me}},
	}
	if ids := AccountPeople(rows); !slices.Contains(ids, gone) || !slices.Contains(ids, bob) || slices.Contains(ids, task) || slices.Contains(ids, int64(projectmodel.IssueStatusCompleted)) {
		t.Errorf("the people are %v", ids)
	}
	d := FromAccountRowsModelToEntity(rows, AccountNames{Account: me, Names: map[int64]string{bob: "Bob"}, Workspaces: map[int64]bool{site: true}, Tasks: map[int64]bool{task: true}, OwnPage: func(u string) bool { return u == "own" }})
	by := func(p projectentity.PersonRef) projectentity.AccountMade {
		return projectentity.AccountMade{By: p, At: at}
	}
	mine := by(projectentity.RefAccount)
	mine.WorkspaceID = site
	line := func(a projectentity.IssueAction, from, to int64) projectentity.AccountActivity {
		return projectentity.AccountActivity{Action: a, Made: by(1), From: from, To: to}
	}
	want := projectentity.AccountData{
		People: []string{"Bob"},
		Teams: []projectentity.AccountTeam{{ID: team, Key: "CTX", LastNumber: 7, Projects: []projectentity.AccountProject{{
			ID: pr, Name: "Launch", Summary: "s", Description: "d", Icon: "i", Color: "blue", Status: "ongoing", Priority: "high", Lead: 1, StartDate: "2027-01-02", TargetDate: "2027-01-02", SortOrder: 1, Made: mine, UpdatedAt: at,
			Milestones: []projectentity.AccountMilestone{{ID: beta, Name: "Beta", Description: "b", TargetDate: "2027-01-02", SortOrder: 2, CreatedAt: at, UpdatedAt: at}},
			Links:      []projectentity.AccountLink{{ID: 1, DocID: doc, Title: "Plan", SortOrder: 1, Made: by(projectentity.RefAccount)}, {ID: 2, URL: "own", Own: true, Made: by(projectentity.RefNobody)}},
			Workspaces: []projectentity.AccountWorkspace{{ID: site, At: at}}, OtherWorkspaces: 1,
			Issues: []projectentity.AccountIssue{
				{ID: one, Number: 1, Title: "Draw", Status: "completed", Priority: "none", StartedAt: &at, CompletedAt: &at, Assignee: 1, Worker: 1, Made: by(1), UpdatedAt: at, DoneTasks: 2},
				{ID: two, Number: 2, MilestoneID: beta, ParentID: one, Title: "Build", Description: "d", Status: "backlog", HeldOver: "ongoing", Priority: "none", SortOrder: 3, DueDate: "2027-01-02", Assignee: projectentity.RefAccount, Made: by(projectentity.RefAccount), UpdatedAt: at,
					Tasks:     []projectentity.AccountIssueTask{{ID: task, WorkspaceID: site, CreatedAt: at}},
					Links:     []projectentity.AccountLink{{ID: 3, URL: "https://a.example", Title: "a", Auto: true, FromTaskID: task, Made: by(1), RemovedAt: &at}, {ID: 5, URL: "https://b.example", Made: by(projectentity.RefNobody)}},
					BlockedBy: []projectentity.AccountBlocker{{IssueID: one, Made: by(1)}},
					History: []projectentity.AccountActivity{line(projectentity.IssueActionCreated, 0, 0), line(projectentity.IssueActionStatusChanged, int64(projectentity.IssueStatusBacklog), int64(projectentity.IssueStatusCompleted)),
						line(projectentity.IssueActionPriorityChanged, int64(projectentity.IssuePriorityNone), int64(projectentity.IssuePriorityHigh)), line(projectentity.IssueActionAssigneeChanged, 1, -1), line(projectentity.IssueActionAssigneeChanged, 0, 0), line(projectentity.IssueActionTaskLinked, 0, task), line(projectentity.IssueActionTaskUnlinked, 0, 0)}},
			},
		}}}},
	}
	if !reflect.DeepEqual(d, want) {
		t.Errorf("of the rows\n%+v\nwant\n%+v", d, want)
	}
	section := FromAccountDataEntityToSection(d)
	in := addon.AccountDataImport{AccountID: 5, PersonID: 6, Data: section, Cutoff: at, Workspaces: map[int64]int64{site: 7}, HasTask: func(id int64) bool { return id == task }, Triggers: []addon.AccountDataTrigger{{ID: 40, EventID: 41, TargetID: 42}},
		NewID: func(name string, id int64) (int64, bool) { return id + 1, name == "teams" }}
	if strings.Contains(string(section), monoflake.ID(bobsTask).String()) {
		t.Errorf("the file has the id of Bob's task: %s", section)
	}
	got, err := FromSectionToAccountDataImportEntity(in)
	if err != nil || !reflect.DeepEqual(got.Data, want) || got.AccountID != 5 || !got.Cutoff.Equal(at) || got.Workspaces[site] != 7 || !got.HasTask(task) || !reflect.DeepEqual(got.Triggers, map[int64]int64{40: 42}) {
		t.Errorf("read back %+v, %v", got, err)
	}
	if here, ok := got.Team(team); here != team+1 || !ok {
		t.Errorf("the team is %d, %v", here, ok)
	}
	// The names a file has are for ever: an older one has to be read.
	for _, name := range []string{`"people":["Bob"]`, `"issueKey":"CTX"`, `"lastNumber":7`, `"otherWorkspaces":1`, `"otherDoneTasks":2`, `"tasksStatus":"ongoing"`, `"blockedBy":[{"issueId"`, `"own":true`,
		`"action":"statusChanged","by":1,"at":"2026-12-01T09:00:00Z","from":"backlog","to":"completed"`, `"action":"assigneeChanged","by":1,"at":"2026-12-01T09:00:00Z","from":"1","to":"-1"`} {
		if !strings.Contains(string(section), name) {
			t.Errorf("the file has no %s: %s", name, section)
		}
	}
	if FromAccountDataEntityToSection(projectentity.AccountData{}) != nil {
		t.Error("an account with no projects has a section")
	}
	var refused *addon.Refusal
	if _, err := FromSectionToAccountDataImportEntity(addon.AccountDataImport{Data: json.RawMessage(`[]`)}); !errors.As(err, &refused) {
		t.Errorf("no section: %v", err)
	}
	for a := projectentity.IssueActionUnknown; a <= projectentity.IssueActionBlocksRemoved+1; a++ {
		if m := FromIssueActionEntityToModel(a); m.String() != a.String() {
			t.Errorf("the action %v is stored as %v", a, m)
		}
	}
}
