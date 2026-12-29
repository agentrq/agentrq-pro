// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectmapper

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq-pro/projects/internal/linkclass"
	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq-pro/projects/internal/projectview"
)

func id(n int64) string { return monoflake.ID(n).String() }

func ptr[T any](v T) *T { return &v }

// A path names an issue by its id, or by its identifier where one is read,
// in any case; anything else names none.
func TestFromPathToIssueRefEntity(t *testing.T) {
	if got := FromPathToIssueRefEntity("eng-42", 1, 2, true); got == nil || got.Key != "ENG" || got.Number != 42 || got.UserID != 1 || got.TeamID != 2 {
		t.Errorf("identifier = %+v", got)
	}
	if got := FromPathToIssueRefEntity("ENG-42", 1, 2, false); got != nil {
		t.Errorf("an identifier where none is read = %+v", got)
	}
	if got := FromPathToIssueRefEntity(id(7), 1, 2, false); got == nil || got.IssueID != 7 {
		t.Errorf("id = %+v", got)
	}
	if got := FromPathToIssueRefEntity("-", 1, 2, true); got != nil {
		t.Errorf("neither = %+v", got)
	}
}

// A search reads every filter, me as the caller, and refuses one that is
// not valid.
func TestFromHTTPRequestToSearchIssuesRequestEntity(t *testing.T) {
	read := func(q map[string]string) *projectentity.SearchIssuesRequest {
		return FromHTTPRequestToSearchIssuesRequestEntity(func(k string) string { return q[k] }, 1, 2)
	}
	got := read(map[string]string{"q": "ENG-4", "project": id(3), "milestone": id(4), "cursor": id(5), "status": "ongoing, ,blocked",
		"priority": "high", "assignee": "me", "workedBy": id(9), "parent": id(6), "blocked": "true", "limit": "7"})
	want := &projectentity.SearchIssuesRequest{UserID: 1, TeamID: 2, Q: "ENG-4", ProjectID: 3, MilestoneID: 4, Cursor: 5,
		Statuses:   []projectentity.IssueStatus{projectentity.IssueStatusOngoing, projectentity.IssueStatusBlocked},
		Priorities: []projectentity.IssuePriority{projectentity.IssuePriorityHigh}, Assignee: projectentity.IssueAssignee{UserID: 1},
		WorkedBy: 9, ParentID: 6, Blocked: ptr(true), Limit: 7}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("search = %+v, want %+v", got, want)
	}
	got = read(map[string]string{"assignee": "unassigned", "workedBy": "me", "parent": "none", "blocked": "false"})
	if got == nil || !got.Assignee.Unassigned || got.WorkedBy != 1 || !got.TopLevel || got.Blocked == nil || *got.Blocked {
		t.Errorf("search = %+v", got)
	}
	if got = read(map[string]string{"assignee": id(8)}); got == nil || got.Assignee.UserID != 8 {
		t.Errorf("search = %+v", got)
	}
	for _, q := range []map[string]string{
		{"project": "-"}, {"status": "done"}, {"priority": "p1"}, {"assignee": "-"}, {"workedBy": "-"},
		{"parent": "-"}, {"blocked": "maybe"}, {"limit": "0"}, {"limit": "x"},
	} {
		if got := read(q); got != nil {
			t.Errorf("%v read as %+v", q, got)
		}
	}
}

// A body's ids are ids, or "" to clear one; any other is refused.
func TestFromIssueRequestViewToIssueFieldsEntity(t *testing.T) {
	f := FromIssueRequestViewToIssueFieldsEntity(projectview.IssueRequest{Title: ptr("T"), ProjectID: ptr(id(3)), MilestoneID: ptr("")})
	if f == nil || *f.Title != "T" || *f.ProjectID != 3 || *f.MilestoneID != 0 || f.ParentID != nil || f.AssigneeUserID != nil {
		t.Errorf("fields = %+v", f)
	}
	if f := FromIssueRequestViewToIssueFieldsEntity(projectview.IssueRequest{ParentID: ptr("-")}); f != nil {
		t.Errorf("a bad id read as %+v", f)
	}
}

// A work on an issue carries the New Task form's choices, in a workspace
// named by its id.
func TestFromWorkOnIssueRequestViewToWorkOnIssueRequestEntity(t *testing.T) {
	ref := projectentity.IssueRef{UserID: 1, TeamID: 2, IssueID: 3}
	got := FromWorkOnIssueRequestViewToWorkOnIssueRequestEntity(projectview.WorkOnIssueRequest{WorkspaceID: id(4), Assignee: "human",
		AllowAllCommands: true, ClearContext: true, ChosenAgent: "a", ChosenModel: "m", ChosenEffort: "e", Title: "T", Body: ptr("B")}, ref)
	want := &projectentity.WorkOnIssueRequest{Ref: ref, WorkspaceID: 4, Task: projectentity.TaskChoices{Assignee: "human",
		AllowAllCommands: true, ClearContext: true, ChosenAgent: "a", ChosenModel: "m", ChosenEffort: "e"}, Title: "T", Body: ptr("B")}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("work = %+v, want %+v", got, want)
	}
	if got := FromWorkOnIssueRequestViewToWorkOnIssueRequestEntity(projectview.WorkOnIssueRequest{WorkspaceID: "-"}, ref); got != nil {
		t.Errorf("a bad workspace read as %+v", got)
	}
}

var at = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

func decode[T any](t *testing.T, b []byte) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatalf("%s: %v", b, err)
	}
	return v
}

// An issue shows its ids in base62, its people, its workspace and its open
// blockers, [] for none; its detail its parent, sub-issues, tasks, links
// and edges.
func TestIssueViews(t *testing.T) {
	bob := projectentity.TeamOwner{UserID: 2, Name: "Bob", Picture: "b"}
	iss := projectentity.Issue{ID: 1, TeamID: 10, Number: 4, Identifier: "ENG-4", ProjectID: 3, MilestoneID: 5, ParentID: 6,
		Status: projectentity.IssueStatusOngoing, Priority: projectentity.IssuePriorityHigh, CreatedBy: bob, Assignee: &bob,
		Workspace: &projectentity.IssueWorkspace{WorkspaceID: 7, TeamWorkspaceID: 8, Name: "w"}, OpenBlockers: []string{"ENG-1"},
		StatusByHand: true, Tasks: 5, TasksCompleted: 2, TasksRejected: 1}
	v := FromIssueEntityToView(iss)
	if v.ID != id(1) || v.MilestoneID != id(5) || v.Status != "ongoing" || v.Assignee == nil || v.Assignee.UserID != id(2) || v.Worker != nil ||
		v.Workspace == nil || v.Workspace.TeamWorkspaceID != id(8) || len(v.OpenBlockers) != 1 ||
		!v.StatusByHand || v.Tasks != 5 || v.TasksCompleted != 2 || v.TasksRejected != 1 {
		t.Errorf("issue = %+v", v)
	}
	if v := FromIssueEntityToView(projectentity.Issue{ID: 1}); v.Workspace != nil || v.OpenBlockers == nil || len(v.OpenBlockers) != 0 {
		t.Errorf("a bare issue = %+v", v)
	}
	if got := decode[projectview.Issue](t, FromIssueEntityToHTTPResponse(iss)); got.Identifier != "ENG-4" {
		t.Errorf("rendered = %+v", got)
	}
	d := projectentity.IssueDetail{Issue: iss, Parent: &projectentity.Issue{ID: 6}, SubIssues: []projectentity.Issue{{ID: 9}},
		Tasks:     []projectentity.IssueTask{{TaskID: 11, Title: "t", Status: "ongoing", Owner: bob, Workspace: projectentity.IssueWorkspace{WorkspaceID: 7}, CreatedAt: at}},
		Links:     []projectentity.IssueLink{{ID: 12, IssueID: 1, Kind: projectentity.LinkKindPano, DocID: 13, AddedBy: bob, Source: projectentity.IssueLinkSourceAuto, FromTaskID: 11}},
		BlockedBy: []projectentity.IssueBlocker{{ID: 14, Identifier: "ENG-1", Status: projectentity.IssueStatusBlocked, ProjectID: 3}},
		Blocks:    []projectentity.IssueBlocker{{ID: 15, Identifier: "ENG-9", Status: projectentity.IssueStatusCompleted, ProjectID: 3}}}
	r := decode[projectview.IssueResponse](t, FromIssueDetailEntityToHTTPResponse(d))
	if r.Parent == nil || r.Parent.ID != id(6) || len(r.SubIssues) != 1 || r.Tasks[0].TaskID != id(11) || r.Links[0].DocID != id(13) ||
		r.Links[0].Source != "auto" || r.Links[0].FromTaskID != id(11) || r.BlockedBy[0].Status != "blocked" || r.Blocks[0].ID != id(15) {
		t.Errorf("detail = %+v", r)
	}
	if r := FromIssueDetailEntityToView(projectentity.IssueDetail{Issue: iss}); r.Parent != nil || r.Tasks == nil || r.BlockedBy == nil {
		t.Errorf("a bare detail = %+v", r)
	}
	page := decode[projectview.SearchIssuesResponse](t, FromIssuePageEntityToHTTPResponse(projectentity.IssuePage{Issues: []projectentity.Issue{iss}, NextCursor: 1}))
	if len(page.Issues) != 1 || page.NextCursor != id(1) {
		t.Errorf("page = %+v", page)
	}
	if b := FromIssuePageEntityToHTTPResponse(projectentity.IssuePage{}); !strings.Contains(string(b), `"issues":[],"nextCursor":""`) {
		t.Errorf("an empty page = %s", b)
	}
	link := decode[projectview.IssueLink](t, FromIssueLinkEntityToHTTPResponse(d.Links[0]))
	if link.ID != id(12) || link.Kind != "pano" || link.AddedBy.Name != "Bob" {
		t.Errorf("link = %+v", link)
	}
	// The event's page leaves the descriptions out.
	if got := FromEventIssueEntitiesToViews([]projectentity.Issue{{ID: 1, Description: "d", Title: "T"}}); len(got) != 1 || got[0].Description != "" || got[0].Title != "T" {
		t.Errorf("event issues = %+v", got)
	}
}

// A history row shows a status or a priority by name, and only an id as an
// id; a link's kind only for a link.
func TestFromIssueActivityPageEntityToHTTPResponse(t *testing.T) {
	p := projectentity.IssueActivityPage{NextCursor: 9, Activities: []projectentity.IssueActivity{
		{ID: 1, IssueID: 2, Action: projectentity.IssueActionStatusChanged, From: "backlog", To: "ongoing", FromID: 3, ToID: 4},
		{ID: 5, IssueID: 2, Action: projectentity.IssueActionAssigneeChanged, From: "Ann", To: "Bob", FromID: 3, ToID: 4},
		{ID: 6, IssueID: 2, Action: projectentity.IssueActionLinkAdded, LinkID: 7, LinkKind: projectentity.LinkKindPullRequest, LinkTitle: "pr", LinkURL: "https://x"},
	}}
	got := decode[projectview.IssueHistoryResponse](t, FromIssueActivityPageEntityToHTTPResponse(p))
	if got.NextCursor != id(9) || got.Activities[0].Action != "statusChanged" || got.Activities[0].FromID != "" ||
		got.Activities[1].FromID != id(3) || got.Activities[1].ToID != id(4) || got.Activities[0].LinkKind != "" ||
		got.Activities[2].LinkKind != "pullRequest" || got.Activities[2].LinkID != id(7) {
		t.Errorf("history = %+v", got)
	}
}

// A work on an issue answers the issue, the new task as the team sees it,
// its workspace, the workspace put on the project, and the issue's open
// blockers.
func TestFromWorkOnIssueResponseEntityToHTTPResponse(t *testing.T) {
	r := projectentity.WorkOnIssueResponse{
		Issue: projectentity.IssueDetail{Issue: projectentity.Issue{ID: 1}, BlockedBy: []projectentity.IssueBlocker{
			{ID: 2, Identifier: "ENG-2", Status: projectentity.IssueStatusOngoing}, {ID: 3, Identifier: "ENG-3", Status: projectentity.IssueStatusCompleted}}},
		Task: projectentity.Task{ID: 4, UserID: 5, WorkspaceID: 6, Title: "T", Status: "notstarted", Assignee: "agent", CreatedAt: at, UpdatedAt: at},
		Workspace: projectentity.TeamWorkspace{ID: 6, Name: "w", ForkOfID: 8, SharedName: "W", OwnerID: 5, OwnerName: "Ann", OwnerPicture: "a",
			TeamWorkspaceID: 9},
		MappedWorkspace: 6,
	}
	got := decode[projectview.WorkOnIssueResponse](t, FromWorkOnIssueResponseEntityToHTTPResponse(r))
	want := projectview.TeamTask{ID: id(4), WorkspaceID: id(6), Title: "T", Status: "notstarted", Assignee: "agent", CreatedAt: at, UpdatedAt: at,
		Owner: projectview.TeamOwner{UserID: id(5), Name: "Ann", Picture: "a"}, SharedName: "W"}
	if got.Task != want {
		t.Errorf("task = %+v, want %+v", got.Task, want)
	}
	ws := projectview.TeamWorkspace{ID: id(6), Name: "w", SharedName: "W", Owner: want.Owner, ForkOfID: id(8), TeamWorkspaceID: id(9)}
	if got.Workspace != ws || got.MappedWorkspaceID != id(6) || len(got.OpenBlockers) != 1 || got.OpenBlockers[0].Identifier != "ENG-2" || got.Issue.Issue.ID != id(1) {
		t.Errorf("answer = %+v", got)
	}
}

// A link request trims its URL and reads its doc's id; an edge names its
// blocker by id or identifier.
func TestIssueLinkAndBlockerRequests(t *testing.T) {
	ref := projectentity.IssueRef{UserID: 1, TeamID: 2, IssueID: 3}
	if got := FromIssueLinkRequestViewToAddIssueLinkRequestEntity(projectview.IssueLinkRequest{URL: " https://x ", Title: "t", DocID: id(4)}, ref); got == nil ||
		got.URL != "https://x" || got.DocID != 4 || got.Ref != ref {
		t.Errorf("link = %+v", got)
	}
	if got := FromIssueLinkRequestViewToAddIssueLinkRequestEntity(projectview.IssueLinkRequest{DocID: "-"}, ref); got != nil {
		t.Errorf("a bad doc read as %+v", got)
	}
	if got := FromIssueBlockerRequestViewToIssueBlockerRequestEntity(projectview.IssueBlockerRequest{BlockerID: " eng-5 "}, ref); got == nil ||
		got.Blocker.Key != "ENG" || got.Blocker.Number != 5 || got.Blocker.TeamID != 2 || got.Ref != ref {
		t.Errorf("edge = %+v", got)
	}
	if got := FromIssueBlockerRequestViewToIssueBlockerRequestEntity(projectview.IssueBlockerRequest{BlockerID: "-"}, ref); got != nil {
		t.Errorf("a bad blocker read as %+v", got)
	}
	b := FromIssueCycleErrorToHTTPResponse(&projectentity.IssueCycleError{Message: "a loop", Path: []string{"ENG-1", "ENG-2"}})
	if string(b) != `{"error":{"message":"a loop","code":"cycle","path":["ENG-1","ENG-2"]}}` {
		t.Errorf("cycle = %s", b)
	}
}

// A stored issue is its entity, named by its team's key; a stored link
// names its doc or task by its target.
func TestIssueModels(t *testing.T) {
	due := time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)
	e := FromIssueModelToIssueEntity(projectmodel.Issue{ID: 1, TeamID: 2, Number: 42, ProjectID: 3, Status: projectmodel.IssueStatusBlocked,
		Priority: projectmodel.IssuePriorityLow, CreatorUserID: 4, DueDate: &due, TaskID: 5, Version: 6}, "ENG")
	if e.StatusByHand || !FromIssueModelToIssueEntity(projectmodel.Issue{HeldOverStatus: projectmodel.IssueStatusOngoing}, "ENG").StatusByHand {
		t.Error("a status is by hand only while it stands over the tasks'")
	}
	if e.Identifier != "ENG-42" || e.Status != projectentity.IssueStatusBlocked || e.Priority != projectentity.IssuePriorityLow ||
		e.CreatedBy.UserID != 4 || e.DueDate != "2027-01-02" || e.TaskID != 5 || e.Version != 6 {
		t.Errorf("issue = %+v", e)
	}
	for kind, want := range map[projectmodel.LinkKind][2]int64{projectmodel.LinkKindPano: {7, 0}, projectmodel.LinkKindTask: {0, 7}, projectmodel.LinkKindRun: {0, 0}} {
		l := FromIssueLinkModelToEntity(projectmodel.IssueLink{ID: 1, Kind: kind, TargetID: 7, Source: projectmodel.IssueLinkSourceManual, AddedByUserID: 2},
			"Bob", "b", "agent", "ws", "task")
		if l.DocID != want[0] || l.TaskID != want[1] || l.Source != projectentity.IssueLinkSourceManual || l.AddedBy.Name != "Bob" || l.Agent != "agent" ||
			l.Workspace != "ws" || l.FromTaskTitle != "task" {
			t.Errorf("%v link = %+v", kind, l)
		}
	}
	for src, want := range map[projectmodel.IssueLinkSource]projectentity.IssueLinkSource{projectmodel.IssueLinkSourceManual: projectentity.IssueLinkSourceManual,
		projectmodel.IssueLinkSourceAuto: projectentity.IssueLinkSourceAuto, projectmodel.IssueLinkSource(99): projectentity.IssueLinkSourceUnknown} {
		if got := FromIssueLinkSourceModelToEntity(src); got != want {
			t.Errorf("source %v = %v", src, got)
		}
	}
}

// What the classifier read is stored as the link's kind and provider; a
// kind or provider it does not name is external, or other.
func TestFromLinkClass(t *testing.T) {
	for k, want := range map[linkclass.Kind]projectmodel.LinkKind{linkclass.KindTask: projectmodel.LinkKindTask, linkclass.KindPullRequest: projectmodel.LinkKindPullRequest,
		linkclass.KindIssue: projectmodel.LinkKindIssue, linkclass.KindRun: projectmodel.LinkKindRun, linkclass.KindPano: projectmodel.LinkKindPano,
		linkclass.KindExternal: projectmodel.LinkKindExternal} {
		if got := FromLinkClassKindToLinkKindModel(k); got != want {
			t.Errorf("kind %v = %v, want %v", k, got, want)
		}
	}
	for p, want := range map[linkclass.Provider]projectmodel.LinkProvider{linkclass.ProviderAgentRQ: projectmodel.LinkProviderAgentRQ,
		linkclass.ProviderGitHub: projectmodel.LinkProviderGitHub, linkclass.ProviderGitLab: projectmodel.LinkProviderGitLab,
		linkclass.ProviderOther: projectmodel.LinkProviderOther} {
		if got := FromLinkClassProviderToLinkProviderModel(p); got != want {
			t.Errorf("provider %v = %v, want %v", p, got, want)
		}
	}
}

// A page lists its projects.
func TestFromProjectPageListsItsProjects(t *testing.T) {
	got := decode[projectview.SearchProjectsResponse](t, FromProjectPageEntityToHTTPResponse(projectentity.ProjectPage{Projects: []projectentity.Project{{ID: 1, Name: "P"}}}))
	if len(got.Projects) != 1 || got.Projects[0].ID != id(1) || got.Projects[0].Name != "P" {
		t.Errorf("page = %+v", got)
	}
}
