// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectmapper

import (
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq/backend/addon"

	"github.com/agentrq/agentrq-pro/internal/accountdata/accountdatatest"
	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq-pro/teams/teamentity"
)

// What the rows say is what the importing server reads: whoever has a name by
// their id, and the workspaces and tasks of all.
func TestTeamDataSurvivesTheFile(t *testing.T) {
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
	rows := projectmodel.TeamRows{
		Keys: []projectmodel.TeamKey{{TeamID: team, IssueKey: "CTX", LastNumber: 7}},
		Projects: []projectmodel.Project{{ID: pr, TeamID: team, Name: "Launch", Summary: "s", Description: "d", Icon: "i", Color: projectmodel.ProjectColorBlue, Status: projectmodel.ProjectStatusOngoing,
			Priority: projectmodel.IssuePriorityHigh, LeadUserID: bob, StartDate: &day, TargetDate: &day, SortOrder: 1, CreatedByUserID: me, CreatedByWorkspaceID: site, CreatedAt: at, UpdatedAt: at}},
		Milestones: []projectmodel.ProjectMilestone{{ID: beta, ProjectID: pr, Name: "Beta", Description: "b", TargetDate: &day, SortOrder: 2, CreatedAt: at, UpdatedAt: at}},
		Links: []projectmodel.ProjectLink{{ID: 1, ProjectID: pr, Kind: projectmodel.LinkKindPano, TargetID: doc, Title: "Plan", UserID: me, SortOrder: 1, CreatedAt: at},
			{ID: 2, ProjectID: pr, Kind: projectmodel.LinkKindIssue, URL: "own", UserID: gone, ByWorkspaceID: shop, CreatedAt: at}},
		Workspaces: []projectmodel.ProjectWorkspace{{ID: 7, ProjectID: pr, WorkspaceID: site, UserID: me, CreatedAt: at}, {ID: 8, ProjectID: pr, WorkspaceID: shop, UserID: bob, CreatedAt: at}},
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
		Tasks: []projectmodel.DataTask{{TaskID: task, IssueID: two, UserID: me, WorkspaceID: site, Status: "ongoing", CreatedAt: at}, {TaskID: bobsTask, IssueID: one, UserID: bob, WorkspaceID: shop, Status: "completed", CreatedAt: at},
			{TaskID: 6, IssueID: 404, UserID: me}},
	}
	if ids := TeamPeople(rows); !slices.Contains(ids, gone) || !slices.Contains(ids, bob) || slices.Contains(ids, task) || slices.Contains(ids, int64(projectmodel.IssueStatusCompleted)) {
		t.Errorf("the people are %v", ids)
	}
	const imported = 77 // Bob's id before he joined
	rows.Projects[0].LeadUserID = imported
	names := &TeamNames{Names: map[int64]string{me: "Me", bob: "", imported: ""}, Accounts: map[int64]int64{me: me, imported: bob}, OwnPage: func(u string) bool { return u == "own" }, Named: map[int64]string{}}
	d := FromTeamRowsModelToEntity(rows, names)
	issues := FromIssueRowsModelToEntity(rows, names)
	if want := map[int64]string{me: "Me", bob: ""}; !maps.Equal(names.Named, want) {
		t.Errorf("named %v, want %v", names.Named, want)
	}
	by := func(p int64) projectentity.DataMade { return projectentity.DataMade{By: p, At: at} }
	mine, lost := by(me), by(0)
	mine.WorkspaceID, lost.WorkspaceID = site, shop
	line := func(a projectentity.IssueAction, from, to int64) projectentity.DataActivity {
		return projectentity.DataActivity{Action: a, Made: by(bob), From: from, To: to}
	}
	want := projectentity.TeamData{
		Key: "CTX", LastNumber: 7, Projects: []projectentity.DataProject{{
			ID: pr, Name: "Launch", Summary: "s", Description: "d", Icon: "i", Color: "blue", Status: "ongoing", Priority: "high", Lead: bob, StartDate: "2027-01-02", TargetDate: "2027-01-02", SortOrder: 1, Made: mine, UpdatedAt: at,
			Milestones: []projectentity.DataMilestone{{ID: beta, Name: "Beta", Description: "b", TargetDate: "2027-01-02", SortOrder: 2, CreatedAt: at, UpdatedAt: at}},
			Links:      []projectentity.DataLink{{ID: 1, DocID: doc, Title: "Plan", SortOrder: 1, Made: by(me)}, {ID: 2, URL: "own", Own: true, Made: lost}},
			Workspaces: []projectentity.DataWorkspace{{ID: 7, WorkspaceID: site, Owner: me, At: at}, {ID: 8, WorkspaceID: shop, Owner: bob, At: at}},
			Issues: []projectentity.DataIssue{
				{ID: one, ProjectID: pr, Number: 1, Title: "Draw", Status: "completed", Priority: "none", StartedAt: &at, CompletedAt: &at, Assignee: bob, Worker: bob, Made: by(bob), UpdatedAt: at, DoneTasks: 1,
					Tasks: []projectentity.DataTask{{ID: bobsTask, Owner: bob, WorkspaceID: shop, Done: true, CreatedAt: at}}},
				{ID: two, ProjectID: pr, Number: 2, MilestoneID: beta, ParentID: one, Title: "Build", Description: "d", Status: "backlog", HeldOver: "ongoing", Priority: "none", SortOrder: 3, DueDate: "2027-01-02", Assignee: me, Made: by(me), UpdatedAt: at,
					Tasks:     []projectentity.DataTask{{ID: task, Owner: me, WorkspaceID: site, CreatedAt: at}},
					Links:     []projectentity.DataLink{{ID: 3, URL: "https://a.example", Title: "a", Auto: true, FromTaskID: task, Made: by(bob), RemovedAt: &at}, {ID: 5, URL: "https://b.example", FromTaskID: bobsTask, Made: by(0)}},
					BlockedBy: []projectentity.DataBlocker{{IssueID: one, Made: by(bob)}},
					History: []projectentity.DataActivity{line(projectentity.IssueActionCreated, 0, 0), line(projectentity.IssueActionStatusChanged, int64(projectentity.IssueStatusBacklog), int64(projectentity.IssueStatusCompleted)),
						line(projectentity.IssueActionPriorityChanged, int64(projectentity.IssuePriorityNone), int64(projectentity.IssuePriorityHigh)), line(projectentity.IssueActionAssigneeChanged, bob, me), line(projectentity.IssueActionAssigneeChanged, 0, 0), line(projectentity.IssueActionTaskLinked, 0, task), line(projectentity.IssueActionTaskUnlinked, bobsTask, 0)}},
			},
		}},
	}
	d.Projects[0].Issues = issues
	if !reflect.DeepEqual(d, want) {
		t.Errorf("of the rows\n%+v\nwant\n%+v", d, want)
	}
	file := &accountdatatest.File{}
	if err := errors.Join(WriteTeamProjects(file, d), WriteTeamIssues(file, issues[:1]), WriteTeamIssues(file, issues[1:])); err != nil {
		t.Fatal(err)
	}
	data := file.Data()
	got, err := ReadTeamData([]byte(data))
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("read back\n%+v, %v\nof %s", got, err, data)
	}
	// The names a file has are for ever: an older one has to be read.
	b62 := func(id int64) string { return monoflake.ID(id).String() }
	for _, name := range []string{`"issueKey":"CTX"`, `"lastNumber":7`, `"expiredDoneTasks":1`, `"tasksStatus":"ongoing"`, `"blockedBy":[{"issueId"`, `"own":true`, `"lead":"` + b62(bob) + `"`,
		`"workspaces":[{"id":"` + b62(7) + `","workspaceId":"` + b62(site) + `","owner":"` + b62(me) + `"`, `"tasks":[{"id":"` + b62(task) + `","owner":"` + b62(me) + `","workspaceId":"` + b62(site) + `"`,
		`"action":"statusChanged","by":"` + b62(bob) + `","at":"2026-12-01T09:00:00Z","from":"backlog","to":"completed"`, `"action":"assigneeChanged","by":"` + b62(bob) + `","at":"2026-12-01T09:00:00Z","from":"` + b62(bob) + `","to":"` + b62(me) + `"`} {
		if !strings.Contains(data, name) {
			t.Errorf("the file has no %s: %s", name, data)
		}
	}
	if strings.Contains(data, b62(gone)) {
		t.Errorf("the file has the id of somebody who is gone: %s", data)
	}
	full := errors.New("full")
	for _, name := range []string{"issueKey", "lastNumber", "projects"} {
		if err := WriteTeamProjects(&accountdatatest.File{Failing: name, Fails: full}, d); !errors.Is(err, full) {
			t.Errorf("%s written to nowhere: %v", name, err)
		}
	}
	for text, why := range map[string]string{`[]`: "cannot be read", `{"issues":[{"id":"1","title":"Lost"}]}`: `issue "Lost" is on no project of the file`} {
		var refused *addon.Refusal
		if _, err := ReadTeamData([]byte(text)); !errors.As(err, &refused) || !strings.Contains(refused.Message, why) {
			t.Errorf("%s: %v", text, err)
		}
	}
	if got, err := ReadTeamData([]byte(`{"projects":[{"id":"1","lead":"../x"}]}`)); err != nil || got.Projects[0].Lead != 0 {
		t.Errorf("a person who is none: %+v, %v", got, err)
	}
	for a := projectentity.IssueActionUnknown; a <= projectentity.IssueActionBlocksRemoved+1; a++ {
		if m := FromIssueActionEntityToModel(a); m.String() != a.String() {
			t.Errorf("the action %v is stored as %v", a, m)
		}
	}
}

// What Projects brings in is its own part of the file, and the rest as Teams
// says.
func TestFromTeamDataPartImportToEntity(t *testing.T) {
	in := teamentity.TeamDataPartImport{
		AccountID: 1, TeamID: 2, FileTeamID: 3, Me: 4, People: map[int64]string{4: "Alice"}, Workspaces: map[int64]int64{5: 6},
		SharedWorkspaces: map[int64]bool{6: true}, SharedDocs: map[int64]bool{7: true}, File: []byte(`{"issueKey":"CTX","lastNumber":8,"team":{}}`),
	}
	got, err := FromTeamDataPartImportToEntity(in)
	want := projectentity.TeamDataImport{AccountID: 1, TeamID: 2, FileTeamID: 3, Me: 4, Data: projectentity.TeamData{Key: "CTX", LastNumber: 8, People: in.People},
		Workspaces: in.Workspaces, SharedWorkspaces: in.SharedWorkspaces, SharedDocs: in.SharedDocs}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("read %+v, %v, want %+v", got, err, want)
	}
	in.File = []byte(`[]`)
	if _, err := FromTeamDataPartImportToEntity(in); !errors.As(err, new(*addon.Refusal)) {
		t.Errorf("what is no part: %v", err)
	}
}

func TestWhatAnImportDidForTeams(t *testing.T) {
	got := FromTeamDataImportedToPart(addon.DataFileResult{Unchanged: 1}, projectentity.TeamDataImported{Projects: 1, Issues: 2, Work: map[int64]projectentity.ImportedWork{7: {Issues: 1, Entries: 2, Chosen: 3}}})
	if got.Result.Unchanged != 1 || got.Projects != 1 || got.Issues != 2 || len(got.Work) != 1 || got.Work[7] != (teamentity.ImportedWork{Issues: 1, Entries: 2, Chosen: 3}) {
		t.Errorf("Teams reads %+v", got)
	}
}
