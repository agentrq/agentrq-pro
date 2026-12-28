// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectmcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq-pro/projects/internal/reach"
	"github.com/agentrq/agentrq/backend/addon"
)

// Alice is in core (ENG) and web (WEB), Bob only in core; ops uses ENG too.
const (
	alice = int64(11)
	bob   = int64(12)

	core = int64(1)
	web  = int64(2)
	ops  = int64(3)
)

func id62(id int64) string { return monoflake.ID(id).String() }

var (
	coreRow = projectmodel.TeamRow{ID: core, Name: "core", IssueKey: "ENG"}
	webRow  = projectmodel.TeamRow{ID: web, Name: "web", IssueKey: "WEB"}
	opsRow  = projectmodel.TeamRow{ID: ops, Name: "ops", IssueKey: "ENG"}
)

// fakeTeams lists each account's teams, or fails with err.
type fakeTeams struct {
	of  map[int64][]projectmodel.TeamRow
	err error
}

func (f *fakeTeams) ListUserTeams(_ context.Context, userID int64) ([]projectmodel.TeamRow, error) {
	return f.of[userID], f.err
}

// fakeProjects records what each call asked, and answers err.
type fakeProjects struct {
	err     error
	status  projectentity.ProjectStatus
	search  projectentity.SearchProjectsRequest
	ref     projectentity.ProjectRef
	create  projectentity.CreateProjectRequest
	update  projectentity.UpdateProjectRequest
	fields  projectentity.MilestoneFields
	addLink projectentity.AddProjectLinkRequest
}

func (f *fakeProjects) SearchProjects(_ context.Context, rq projectentity.SearchProjectsRequest) (projectentity.ProjectPage, error) {
	f.search = rq
	return projectentity.ProjectPage{Projects: []projectentity.Project{{ID: 31, Name: "Launch"}}}, f.err
}

func (f *fakeProjects) GetProject(_ context.Context, ref projectentity.ProjectRef) (projectentity.ProjectDetail, error) {
	f.ref = ref
	return projectentity.ProjectDetail{Project: projectentity.Project{ID: ref.ProjectID, Name: "Launch", Status: f.status}}, f.err
}

func (f *fakeProjects) CreateProject(_ context.Context, rq projectentity.CreateProjectRequest) (projectentity.ProjectDetail, error) {
	f.create = rq
	return projectentity.ProjectDetail{Project: projectentity.Project{ID: 33, Name: *rq.Fields.Name}}, f.err
}

func (f *fakeProjects) UpdateProject(_ context.Context, rq projectentity.UpdateProjectRequest) (projectentity.Project, error) {
	f.update = rq
	return projectentity.Project{ID: rq.ProjectID, Version: rq.Version + 1}, f.err
}

func (f *fakeProjects) CreateMilestone(_ context.Context, ref projectentity.ProjectRef, m projectentity.MilestoneFields) (projectentity.ProjectMilestone, error) {
	f.ref, f.fields = ref, m
	return projectentity.ProjectMilestone{ID: 51, Name: "Beta"}, f.err
}

func (f *fakeProjects) UpdateMilestone(_ context.Context, ref projectentity.ProjectRef, m projectentity.MilestoneFields) (projectentity.ProjectMilestone, error) {
	f.ref, f.fields = ref, m
	return projectentity.ProjectMilestone{ID: ref.ID, Name: "Beta 1"}, f.err
}

func (f *fakeProjects) AddLink(_ context.Context, rq projectentity.AddProjectLinkRequest) (projectentity.ProjectLink, error) {
	f.addLink = rq
	return projectentity.ProjectLink{ID: 61, URL: rq.URL}, f.err
}

func (f *fakeProjects) RemoveLink(_ context.Context, ref projectentity.ProjectRef) error {
	f.ref = ref
	return f.err
}

// fakeIssues records what each call asked, and answers err; GetIssue reads
// an identifier as issue 42 unless getErr fails it.
type fakeIssues struct {
	err     error
	getErr  error
	search  projectentity.SearchIssuesRequest
	ref     projectentity.IssueRef
	create  projectentity.CreateIssueRequest
	update  projectentity.UpdateIssueRequest
	work    projectentity.WorkOnIssueRequest
	addLink projectentity.AddIssueLinkRequest
	blocker projectentity.IssueBlockerRequest
	removed bool
}

func (f *fakeIssues) SearchIssues(_ context.Context, rq projectentity.SearchIssuesRequest) (projectentity.IssuePage, error) {
	f.search = rq
	return projectentity.IssuePage{Issues: []projectentity.Issue{{ID: 42, Identifier: "ENG-8"}}}, f.err
}

func (f *fakeIssues) GetIssue(_ context.Context, ref projectentity.IssueRef) (projectentity.IssueDetail, error) {
	f.ref = ref
	if f.getErr != nil {
		return projectentity.IssueDetail{}, f.getErr
	}
	return projectentity.IssueDetail{Issue: projectentity.Issue{ID: 42, Identifier: "ENG-8"}}, f.err
}

func (f *fakeIssues) CreateIssue(_ context.Context, rq projectentity.CreateIssueRequest) (projectentity.IssueDetail, error) {
	f.create = rq
	return projectentity.IssueDetail{Issue: projectentity.Issue{ID: 43, Identifier: "ENG-9"}}, f.err
}

func (f *fakeIssues) UpdateIssue(_ context.Context, rq projectentity.UpdateIssueRequest) (projectentity.Issue, error) {
	f.update = rq
	return projectentity.Issue{ID: rq.IssueID, Identifier: "ENG-8"}, f.err
}

func (f *fakeIssues) WorkOnIssue(_ context.Context, rq projectentity.WorkOnIssueRequest) (projectentity.WorkOnIssueResponse, error) {
	f.work = rq
	return projectentity.WorkOnIssueResponse{Task: projectentity.Task{ID: 71, Title: "Fix login"}, MappedWorkspace: rq.WorkspaceID}, f.err
}

func (f *fakeIssues) ListHistory(_ context.Context, ref projectentity.IssueRef) (projectentity.IssueActivityPage, error) {
	f.ref = ref
	return projectentity.IssueActivityPage{}, f.err
}

func (f *fakeIssues) AddLink(_ context.Context, rq projectentity.AddIssueLinkRequest) (projectentity.IssueLink, error) {
	f.addLink = rq
	return projectentity.IssueLink{ID: 81, URL: rq.URL}, f.err
}

func (f *fakeIssues) RemoveLink(_ context.Context, ref projectentity.IssueRef) error {
	f.ref, f.removed = ref, true
	return f.err
}

func (f *fakeIssues) AddBlocker(_ context.Context, rq projectentity.IssueBlockerRequest) (projectentity.IssueDetail, error) {
	f.blocker = rq
	return projectentity.IssueDetail{Issue: projectentity.Issue{ID: rq.Ref.IssueID}}, f.err
}

func (f *fakeIssues) RemoveBlocker(_ context.Context, rq projectentity.IssueBlockerRequest) (projectentity.IssueDetail, error) {
	f.blocker = rq
	return projectentity.IssueDetail{Issue: projectentity.Issue{ID: rq.Ref.IssueID}}, f.err
}

type rig struct {
	tools    []addon.Tool
	projects *fakeProjects
	issues   *fakeIssues
	teams    *fakeTeams
}

func newRig() *rig {
	g := &rig{projects: &fakeProjects{}, issues: &fakeIssues{},
		teams: &fakeTeams{of: map[int64][]projectmodel.TeamRow{alice: {coreRow, webRow}, bob: {coreRow}}}}
	g.tools = Tools(Parts{Projects: g.projects, Issues: g.issues, Account: reach.NewAccount(g.projects, g.issues, g.teams)})
	return g
}

// find is one of a tool's actions.
func find(t *testing.T, tools []addon.Tool, tool, action string) addon.ToolAction {
	t.Helper()
	for _, tl := range tools {
		if tl.Name != tool {
			continue
		}
		for _, a := range tl.Actions {
			if a.Name == action {
				return a
			}
		}
	}
	t.Fatalf("no %s.%s", tool, action)
	return addon.ToolAction{}
}

// call runs an action as AgentRQ does: the payload decoded into its type.
func (g *rig) call(t *testing.T, user int64, tool, action string, payload map[string]any) (string, error) {
	t.Helper()
	a := find(t, g.tools, tool, action)
	b, _ := json.Marshal(payload)
	v := reflect.New(a.Payload())
	if err := json.Unmarshal(b, v.Interface()); err != nil {
		t.Fatalf("%s.%s payload %v: %v", tool, action, payload, err)
	}
	return a.Run(context.Background(), addon.ToolCall{UserID: user}, v.Elem().Interface())
}

// ok runs an action that must succeed and decodes what it answered.
func (g *rig) ok(t *testing.T, user int64, tool, action string, payload map[string]any) map[string]any {
	t.Helper()
	text, err := g.call(t, user, tool, action, payload)
	if err != nil {
		t.Fatalf("%s.%s %v: %v", tool, action, payload, err)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("%s.%s answered %q: %v", tool, action, text, err)
	}
	return out
}

// refused runs an action that must fail with a message holding want.
func (g *rig) refused(t *testing.T, user int64, tool, action string, payload map[string]any, want string) {
	t.Helper()
	text, err := g.call(t, user, tool, action, payload)
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("%s.%s %v answered %q, %v; want %q", tool, action, payload, text, err, want)
	}
}

func TestTools(t *testing.T) {
	tools := Tools(Parts{})
	if len(tools) != 2 || tools[0].Name != "project" || tools[1].Name != "issue" {
		t.Fatalf("tools %+v", tools)
	}
	reading := map[string]bool{"project.search": true, "project.get": true, "issue.search": true, "issue.get": true, "issue.history": true}
	// A change says whose it is: anyone's, so that an agent of an account
	// several people work in makes it too, or, marked OwnAccountOnly, the
	// account's own person's. A new one is listed here or marked.
	anyones := map[string]bool{
		"project.create": true, "project.update": true, "project.addMilestone": true, "project.updateMilestone": true,
		"project.addLink": true, "project.removeLink": true,
		"issue.create": true, "issue.update": true, "issue.workOn": true, "issue.addLink": true,
		"issue.removeLink": true, "issue.addBlocker": true, "issue.removeBlocker": true,
	}
	for _, tl := range tools {
		for _, a := range tl.Actions {
			if name := tl.Name + "." + a.Name; !a.Reads && a.OwnAccountOnly == anyones[name] {
				t.Errorf("%s: list it as anyone's here, or mark it OwnAccountOnly", name)
			}
		}
		if tl.Title == "" || !tl.Overwrites || tl.Setup == "" || tl.Summary == "" || !strings.Contains(tl.Description, "Two inputs") ||
			!strings.HasPrefix(tl.Reference, "# The "+tl.Name+" tool") {
			t.Errorf("tool %s: %+v", tl.Name, tl)
		}
		if strings.Contains(tl.Description+tl.Reference, "teamVersion") {
			t.Errorf("%s still asks for the team's version", tl.Name)
		}
		for _, a := range tl.Actions {
			var payload map[string]any
			if err := json.Unmarshal([]byte(a.Example), &payload); err != nil || a.Summary == "" {
				t.Errorf("%s.%s: example %q, %v", tl.Name, a.Name, a.Example, err)
			}
			if a.Reads != reading[tl.Name+"."+a.Name] || strings.Contains(a.Details, "teamVersion") {
				t.Errorf("%s.%s: %+v", tl.Name, a.Name, a)
			}
		}
	}
	if !strings.Contains(Instructions, "`project`, `issue`") {
		t.Errorf("instructions %q", Instructions)
	}
}

// The account's teams decide what a call without teamId means.
func TestTeamOfACall(t *testing.T) {
	g := newRig()
	g.refused(t, alice, "project", "search", nil, "this account is in 2 teams: send teamId, one of core ("+id62(core)+"), web ("+id62(web)+")")
	g.refused(t, alice, "project", "search", map[string]any{"teamId": "!"}, `teamId "!" is not an id`)
	g.refused(t, 99, "project", "search", nil, "this account is in no team")
	g.ok(t, bob, "project", "search", nil)
	if g.projects.search.TeamID != core || g.projects.search.UserID != bob {
		t.Errorf("Bob's search: %+v", g.projects.search)
	}
	g.ok(t, alice, "project", "search", map[string]any{"teamId": id62(web)})
	if g.projects.search.TeamID != web {
		t.Errorf("a named team: %+v", g.projects.search)
	}
	g.teams.err = errors.New("teams are down")
	g.refused(t, bob, "project", "search", nil, "teams are down")
	g.refused(t, bob, "issue", "get", map[string]any{"issueId": "ENG-7"}, "teams are down")
	g.refused(t, bob, "issue", "search", map[string]any{"q": "ENG-7"}, "teams are down")
}

func TestProjects(t *testing.T) {
	g := newRig()
	c := id62(core)

	g.refused(t, bob, "project", "search", map[string]any{"status": "archived"}, "never lists archived projects")
	g.refused(t, bob, "project", "search", map[string]any{"status": "done"}, "status names a status")
	if got := g.ok(t, bob, "project", "search", map[string]any{"q": "laun", "status": "active", "limit": 5}); len(got["projects"].([]any)) != 1 ||
		g.projects.search.Q != "laun" || g.projects.search.Limit != 5 {
		t.Errorf("search %v, asked %+v", got, g.projects.search)
	}

	g.refused(t, bob, "project", "get", map[string]any{"projectId": "!"}, `projectId "!" is not an id`)
	if d := g.ok(t, bob, "project", "get", map[string]any{"projectId": id62(31)}); d["project"].(map[string]any)["name"] != "Launch" || g.projects.ref.ProjectID != 31 {
		t.Errorf("get %v", d)
	}

	g.refused(t, alice, "project", "create", map[string]any{"name": "Beta"}, "send teamId")
	g.refused(t, alice, "project", "create", map[string]any{"teamId": c, "name": "Beta", "leadUserId": "!"}, "leadUserId is not a user id")
	if d := g.ok(t, alice, "project", "create", map[string]any{"teamId": c, "name": "Beta", "issueKey": "ENG"}); d["project"].(map[string]any)["name"] != "Beta" ||
		g.projects.create.TeamID != core || g.projects.create.IssueKey != "ENG" || g.projects.create.UserID != alice {
		t.Errorf("create %v, asked %+v", d, g.projects.create)
	}

	g.refused(t, alice, "project", "update", map[string]any{"projectId": id62(31), "version": 1}, "send teamId")
	g.refused(t, alice, "project", "update", map[string]any{"teamId": c, "projectId": id62(31), "version": 1, "leadUserId": "!"}, "leadUserId is not a user id")
	if up := g.ok(t, alice, "project", "update", map[string]any{"teamId": c, "projectId": id62(31), "version": 1, "status": "ongoing"}); up["version"] != float64(2) ||
		g.projects.update.Version != 1 || g.projects.update.ProjectID != 31 {
		t.Errorf("update %v, asked %+v", up, g.projects.update)
	}

	g.refused(t, alice, "project", "addMilestone", map[string]any{"projectId": id62(31), "name": "x"}, "send teamId")
	if m := g.ok(t, bob, "project", "addMilestone", map[string]any{"projectId": id62(31), "name": "Beta"}); m["name"] != "Beta" || *g.projects.fields.Name != "Beta" {
		t.Errorf("milestone %v", m)
	}
	g.refused(t, alice, "project", "updateMilestone", map[string]any{"projectId": id62(31), "milestoneId": id62(51), "version": 1}, "send teamId")
	g.refused(t, bob, "project", "updateMilestone", map[string]any{"projectId": id62(31), "milestoneId": "!", "version": 1}, `milestoneId "!" is not an id`)
	if m := g.ok(t, bob, "project", "updateMilestone", map[string]any{"projectId": id62(31), "milestoneId": id62(51), "version": 1, "name": "Beta 1"}); m["name"] != "Beta 1" ||
		g.projects.ref.ID != 51 || g.projects.ref.Version != 1 {
		t.Errorf("milestone after %v, asked %+v", m, g.projects.ref)
	}

	g.refused(t, alice, "project", "addLink", map[string]any{"projectId": id62(31), "url": "https://x.io"}, "send teamId")
	g.refused(t, bob, "project", "addLink", map[string]any{"projectId": id62(31), "docId": "!"}, `docId "!" is not an id`)
	if l := g.ok(t, bob, "project", "addLink", map[string]any{"projectId": id62(31), "url": "https://github.com/o/r/pull/12"}); l["url"] != "https://github.com/o/r/pull/12" {
		t.Errorf("link %v", l)
	}
	g.refused(t, alice, "project", "removeLink", map[string]any{"projectId": id62(31), "linkId": id62(61)}, "send teamId")
	g.refused(t, bob, "project", "removeLink", map[string]any{"projectId": id62(31), "linkId": "!"}, `linkId "!" is not an id`)
	if text, err := g.call(t, bob, "project", "removeLink", map[string]any{"projectId": id62(31), "linkId": id62(61)}); err != nil || text != "link removed" || g.projects.ref.ID != 61 {
		t.Errorf("remove the link: %q, %v", text, err)
	}

	// The controller's refusals are told as they are; a stale write names
	// the version now.
	g.projects.err = &projectentity.TeamVersionError{Version: 3, Of: "project"}
	for _, a := range []struct {
		action  string
		payload map[string]any
	}{
		{"search", nil},
		{"get", map[string]any{"projectId": id62(31)}},
		{"update", map[string]any{"projectId": id62(31), "version": 1}},
		{"addMilestone", map[string]any{"projectId": id62(31), "name": "x"}},
		{"updateMilestone", map[string]any{"projectId": id62(31), "milestoneId": id62(51), "version": 1}},
		{"addLink", map[string]any{"projectId": id62(31), "url": "https://x.io"}},
		{"removeLink", map[string]any{"projectId": id62(31), "linkId": id62(61)}},
	} {
		g.refused(t, bob, "project", a.action, a.payload, "someone changed this project: reload it and try again (version now 3)")
	}
}

// A team's first project needs its issue key, which the refusal asks for.
func TestFirstProjectOfATeamWithoutAKey(t *testing.T) {
	g := newRig()
	g.teams.of[bob] = []projectmodel.TeamRow{{ID: core, Name: "core"}}
	g.projects.err = &projectentity.TeamError{Kind: projectentity.TeamInvalid, Message: "set the team's issue key first: 3 capital letters, like ENG"}
	g.refused(t, bob, "project", "create", map[string]any{"name": "Site"},
		"set the team's issue key first: 3 capital letters, like ENG. The team has no issue key yet: send issueKey, 3 capital letters set once for good")
	// A team with its key is refused as it is, and so is one whose teams
	// cannot be read.
	g.teams.of[bob] = []projectmodel.TeamRow{coreRow}
	if _, err := g.call(t, bob, "project", "create", map[string]any{"name": "Site"}); err == nil || strings.Contains(err.Error(), "no issue key") {
		t.Errorf("a team with its key: %v", err)
	}
	g.teams.of[bob] = []projectmodel.TeamRow{{ID: core, Name: "core"}}
	g.teams.err = errors.New("down")
	if _, err := g.call(t, bob, "project", "create", map[string]any{"teamId": id62(core), "name": "Site"}); err == nil || strings.Contains(err.Error(), "no issue key") {
		t.Errorf("teams unreadable: %v", err)
	}
	g.teams.err = nil
	g.projects.err = &projectentity.TeamVersionError{Version: 4, Of: "project"}
	g.refused(t, bob, "project", "create", map[string]any{"name": "Site"}, "(version now 4)")
}

func TestIssues(t *testing.T) {
	g := newRig()

	// Search: an identifier finds its team by key; a key no team uses finds
	// nothing; words search the team named, or the only one.
	if got := g.ok(t, alice, "issue", "search", map[string]any{"q": "eng-8"}); len(got["issues"].([]any)) != 1 || g.issues.search.TeamID != core {
		t.Errorf("by identifier: %v, asked %+v", got, g.issues.search)
	}
	g.issues.search = projectentity.SearchIssuesRequest{}
	if got := g.ok(t, alice, "issue", "search", map[string]any{"q": "XYZ-8"}); len(got["issues"].([]any)) != 0 || g.issues.search.TeamID != 0 {
		t.Errorf("a key no team uses: %v", got)
	}
	g.refused(t, alice, "issue", "search", map[string]any{"q": "login"}, "send teamId")
	g.refused(t, bob, "issue", "search", map[string]any{"status": "done"}, "a filter is not valid")
	g.ok(t, bob, "issue", "search", map[string]any{"q": "login", "projectId": id62(31), "blocked": true, "limit": 5})
	if g.projects.ref.ProjectID != 31 || g.issues.search.ProjectID != 31 {
		t.Errorf("a project's search read %+v, asked %+v", g.projects.ref, g.issues.search)
	}
	g.projects.status = projectentity.ProjectStatusArchived
	g.refused(t, bob, "issue", "search", map[string]any{"projectId": id62(32)}, "never lists the issues of an archived project")
	g.projects.err = projectentity.ErrNotFound
	g.refused(t, bob, "issue", "search", map[string]any{"projectId": id62(33)}, "not found")
	g.projects.err = nil

	// Get, by identifier or by id with the team.
	g.refused(t, alice, "issue", "get", map[string]any{"issueId": ""}, "neither an issue's id nor an identifier")
	g.refused(t, alice, "issue", "get", map[string]any{"issueId": "XYZ-1"}, "not found")
	g.refused(t, alice, "issue", "get", map[string]any{"issueId": id62(42)}, "send teamId")
	if d := g.ok(t, alice, "issue", "get", map[string]any{"issueId": "ENG-8"}); d["issue"].(map[string]any)["identifier"] != "ENG-8" ||
		g.issues.ref.Key != "ENG" || g.issues.ref.Number != 8 || g.issues.ref.TeamID != core {
		t.Errorf("ENG-8: %v, asked %+v", d, g.issues.ref)
	}
	g.ok(t, alice, "issue", "get", map[string]any{"issueId": "ENG-8", "teamId": id62(web)})
	if g.issues.ref.TeamID != web {
		t.Errorf("an identifier with its team: %+v", g.issues.ref)
	}

	// Create.
	g.refused(t, alice, "issue", "create", map[string]any{"projectId": id62(31), "title": "x"}, "send teamId")
	g.refused(t, bob, "issue", "create", map[string]any{"projectId": "!", "title": "x"}, "are ids")
	if d := g.ok(t, bob, "issue", "create", map[string]any{"projectId": id62(31), "title": "Fix login"}); d["issue"].(map[string]any)["identifier"] != "ENG-9" ||
		g.issues.create.TeamID != core || g.issues.create.UserID != bob {
		t.Errorf("create %v, asked %+v", d, g.issues.create)
	}

	// Update: an identifier is read first, since a write names its row.
	g.refused(t, bob, "issue", "update", map[string]any{"issueId": "ENG-8", "version": 1, "assigneeUserId": "!"}, "are ids")
	g.refused(t, alice, "issue", "update", map[string]any{"issueId": id62(42), "version": 1}, "send teamId")
	if up := g.ok(t, bob, "issue", "update", map[string]any{"issueId": "ENG-8", "version": 2, "priority": "urgent"}); up["identifier"] != "ENG-8" ||
		g.issues.update.IssueID != 42 || g.issues.update.Version != 2 || g.issues.update.TeamID != core {
		t.Errorf("update %v, asked %+v", up, g.issues.update)
	}
	g.ok(t, bob, "issue", "update", map[string]any{"issueId": id62(44), "version": 2})
	if g.issues.update.IssueID != 44 {
		t.Errorf("an update by id: %+v", g.issues.update)
	}

	// Work on it, as the supervisor.
	g.refused(t, bob, "issue", "workOn", map[string]any{"issueId": "", "workspaceId": id62(22)}, "neither")
	g.refused(t, bob, "issue", "workOn", map[string]any{"issueId": "ENG-8", "workspaceId": "!"}, `workspaceId "!" is not an id`)
	work := g.ok(t, bob, "issue", "workOn", map[string]any{"issueId": "ENG-8", "workspaceId": id62(22), "assignee": "human", "allowAllCommands": true, "chosenModel": "opus"})
	if work["mappedWorkspaceId"] != id62(22) || !g.issues.work.BySupervisor || g.issues.work.Task.Assignee != "human" ||
		!g.issues.work.Task.AllowAllCommands || g.issues.work.Task.ChosenModel != "opus" || g.issues.work.Ref.IssueID != 42 {
		t.Errorf("work on it: %v, asked %+v", work, g.issues.work)
	}

	// History, paged.
	g.refused(t, bob, "issue", "history", map[string]any{"issueId": ""}, "neither")
	g.refused(t, bob, "issue", "history", map[string]any{"issueId": "ENG-8", "cursor": "!"}, `cursor "!" is not an id`)
	g.ok(t, bob, "issue", "history", map[string]any{"issueId": "ENG-8", "limit": 2, "cursor": id62(90)})
	if g.issues.ref.Limit != 2 || g.issues.ref.Cursor != 90 || g.issues.ref.IssueID != 42 {
		t.Errorf("history asked %+v", g.issues.ref)
	}
	g.ok(t, bob, "issue", "history", map[string]any{"issueId": "ENG-8"})

	// Links.
	g.refused(t, bob, "issue", "addLink", map[string]any{"issueId": "", "url": "https://x.io"}, "neither")
	g.refused(t, bob, "issue", "addLink", map[string]any{"issueId": "ENG-8", "docId": "!"}, `docId "!" is not an id`)
	if l := g.ok(t, bob, "issue", "addLink", map[string]any{"issueId": "ENG-8", "url": "https://x.io"}); l["url"] != "https://x.io" || g.issues.addLink.Ref.IssueID != 42 {
		t.Errorf("link %v", l)
	}
	g.refused(t, bob, "issue", "removeLink", map[string]any{"issueId": "", "linkId": id62(81)}, "neither")
	g.refused(t, bob, "issue", "removeLink", map[string]any{"issueId": "ENG-8", "linkId": "!"}, `linkId "!" is not an id`)
	if text, err := g.call(t, bob, "issue", "removeLink", map[string]any{"issueId": "ENG-8", "linkId": id62(81)}); err != nil || text != "link removed" || g.issues.ref.ID != 81 {
		t.Errorf("remove the link: %q, %v", text, err)
	}

	// Blockers, by id or identifier.
	for _, a := range []string{"addBlocker", "removeBlocker"} {
		g.refused(t, bob, "issue", a, map[string]any{"issueId": "", "blockerId": "ENG-3"}, "neither")
		g.refused(t, bob, "issue", a, map[string]any{"issueId": "ENG-8", "blockerId": "!"}, `blockerId "!" is neither an id nor an identifier`)
		g.blockerOK(t, a)
	}

	// The controller's refusals are told as they are; a stale write names
	// the version now.
	g.issues.err = &projectentity.TeamVersionError{Version: 5, Of: "issue"}
	for _, a := range []struct {
		action  string
		payload map[string]any
	}{
		{"search", nil},
		{"get", map[string]any{"issueId": "ENG-8"}},
		{"create", map[string]any{"projectId": id62(31), "title": "x"}},
		{"update", map[string]any{"issueId": id62(42), "version": 1}},
		{"workOn", map[string]any{"issueId": id62(42), "workspaceId": id62(22)}},
		{"history", map[string]any{"issueId": id62(42)}},
		{"addLink", map[string]any{"issueId": id62(42), "url": "https://x.io"}},
		{"removeLink", map[string]any{"issueId": id62(42), "linkId": id62(81)}},
		{"addBlocker", map[string]any{"issueId": id62(42), "blockerId": "ENG-3"}},
		{"removeBlocker", map[string]any{"issueId": id62(42), "blockerId": "ENG-3"}},
	} {
		g.refused(t, bob, "issue", a.action, a.payload, "someone changed this issue: reload it and try again (version now 5)")
	}

	// AgentRQ's refusal to create the task is its message alone.
	g.issues.err = fmt.Errorf("create task: %w", &addon.Refusal{Status: 429, Message: "rate limit exceeded"})
	if _, err := g.call(t, bob, "issue", "workOn", map[string]any{"issueId": id62(42), "workspaceId": id62(22)}); err == nil || err.Error() != "rate limit exceeded" {
		t.Errorf("AgentRQ's refusal told as %v", err)
	}

	// A write by identifier whose issue is not found is refused before it
	// writes.
	g.issues.err, g.issues.getErr = nil, projectentity.ErrNotFound
	g.issues.removed = false
	g.refused(t, bob, "issue", "removeLink", map[string]any{"issueId": "ENG-99", "linkId": id62(81)}, "not found")
	if g.issues.removed {
		t.Error("a link was removed from an issue not found")
	}
}

// blockerOK runs an edge change by identifier and checks both issues.
func (g *rig) blockerOK(t *testing.T, action string) {
	t.Helper()
	g.issues.blocker = projectentity.IssueBlockerRequest{}
	d := g.ok(t, bob, "issue", action, map[string]any{"issueId": "ENG-8", "blockerId": "eng-3"})
	if d["issue"].(map[string]any)["id"] != id62(42) || g.issues.blocker.Ref.IssueID != 42 || g.issues.blocker.Blocker.Key != "ENG" ||
		g.issues.blocker.Blocker.Number != 3 {
		t.Errorf("%s: %v, asked %+v", action, d, g.issues.blocker)
	}
}

// Two of Alice's teams use ENG: an identifier alone is refused, naming
// both; teamId says which.
func TestAKeyTwoTeamsUse(t *testing.T) {
	g := newRig()
	g.teams.of[alice] = []projectmodel.TeamRow{coreRow, opsRow}
	both := "core (" + id62(core) + "), ops (" + id62(ops) + ")"
	g.refused(t, alice, "issue", "get", map[string]any{"issueId": "ENG-1"}, "the key ENG is used by more than one of this account's teams, "+both)
	g.refused(t, alice, "issue", "search", map[string]any{"q": "ENG-1"}, both)
	g.refused(t, alice, "issue", "update", map[string]any{"issueId": "ENG-1", "version": 1}, both)
	g.ok(t, alice, "issue", "search", map[string]any{"q": "ENG-1", "teamId": id62(ops)})
	if g.issues.search.TeamID != ops {
		t.Errorf("ops' ENG-1 searched: %+v", g.issues.search)
	}
}

// The supervisor skill's copies in the pinned agentrq: its plugins' and the
// server's own.
var supervisorSkills = []string{
	"plugins/claude/agentrq/skills/agentrq",
	"plugins/claude/agentrq-custom-supervisor/skills/agentrq",
	"plugins/cursor/agentrq/skills/agentrq",
	"backend/internal/handler/coremcp/skills/agentrq",
}

// The plugins agentrq publishes teach agents these tools from a copy of
// their references, under references/pro/, which must stay the tools' own
// word for word. Before the pinned agentrq has any copy, there is nothing to
// hold.
func TestPluginsCopyTheReferences(t *testing.T) {
	refs := map[string]string{"project.md": projectReference, "issue.md": issueReference}
	var found, want int
	for _, dir := range supervisorSkills {
		for name, ref := range refs {
			want++
			b, err := os.ReadFile(filepath.Join("../../../agentrq", dir, "references/pro", name))
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			found++
			if err != nil || string(b) != ref {
				t.Errorf("%s/references/pro/%s is not the tool's reference (%v): copy projects/internal/projectmcp/references/%s there", dir, name, err, name)
			}
		}
	}
	if found == 0 {
		t.Skip("the pinned agentrq's plugins have no copy of the references yet")
	}
	if found != want {
		t.Errorf("%d of the %d references are copied into the supervisor skills", found, want)
	}
}

// A team id that is not one is refused before any team is read.
func TestATeamIDThatIsNotOne(t *testing.T) {
	g := newRig()
	for _, action := range []string{"search", "get"} {
		g.refused(t, alice, "issue", action, map[string]any{"issueId": "ENG-8", "teamId": "!"}, `teamId "!" is not an id`)
	}
}
