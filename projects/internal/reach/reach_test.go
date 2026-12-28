// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package reach

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq/backend/addon"
)

var errDown = errors.New("down")

// store is the storage: the account's teams, the workspace's shares and the
// task's issue; each err fails its read.
type store struct {
	teams                        []projectmodel.TeamRow
	shares                       []projectmodel.ShareRow
	task                         int64
	teamsErr, sharesErr, taskErr error
}

func (s *store) ListUserTeams(context.Context, int64) ([]projectmodel.TeamRow, error) {
	return append([]projectmodel.TeamRow(nil), s.teams...), s.teamsErr
}

func (s *store) ListWorkspaceShares(context.Context, int64, int64) ([]projectmodel.ShareRow, error) {
	return append([]projectmodel.ShareRow(nil), s.shares...), s.sharesErr
}

func (s *store) TaskIssue(context.Context, int64) (int64, error) { return s.task, s.taskErr }

// controllers are the project and issue controllers, keeping what they were
// asked.
type controllers struct {
	on       []projectentity.WorkspaceProject
	project  projectentity.Project
	issues   map[int64]projectentity.IssueDetail // by team
	err      error
	issueErr error
	created  projectentity.CreateProjectRequest
	searched projectentity.SearchIssuesRequest
}

func (c *controllers) SearchProjects(context.Context, projectentity.SearchProjectsRequest) (projectentity.ProjectPage, error) {
	return projectentity.ProjectPage{NextCursor: 3}, c.err
}

func (c *controllers) GetProject(context.Context, projectentity.ProjectRef) (projectentity.ProjectDetail, error) {
	return projectentity.ProjectDetail{Project: c.project}, c.err
}

func (c *controllers) CreateProject(_ context.Context, req projectentity.CreateProjectRequest) (projectentity.ProjectDetail, error) {
	c.created = req
	return projectentity.ProjectDetail{Project: c.project}, c.err
}

func (c *controllers) WorkspaceProjects(context.Context, int64, int64, bool) ([]projectentity.WorkspaceProject, error) {
	return c.on, c.err
}

func (c *controllers) SearchIssues(_ context.Context, req projectentity.SearchIssuesRequest) (projectentity.IssuePage, error) {
	c.searched = req
	return projectentity.IssuePage{}, c.issueErr
}

func (c *controllers) GetIssue(_ context.Context, ref projectentity.IssueRef) (projectentity.IssueDetail, error) {
	if c.issueErr != nil {
		return projectentity.IssueDetail{}, c.issueErr
	}
	d, ok := c.issues[ref.TeamID]
	if !ok {
		return d, projectentity.ErrNotFound
	}
	d.BlockedBy = append([]projectentity.IssueBlocker(nil), d.BlockedBy...)
	return d, nil
}

// refused checks that err says want.
func refused(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("err = %v, want %q", err, want)
	}
}

func TestTheTeamOfACall(t *testing.T) {
	ctx := context.Background()
	s := &store{}
	a := NewAccount(&controllers{}, &controllers{}, s)
	if id, err := a.Team(ctx, 1, 9); err != nil || id != 9 {
		t.Errorf("the team named: %d, %v", id, err)
	}
	_, err := a.Team(ctx, 1, 0)
	refused(t, err, "this account is in no team")
	s.teams = []projectmodel.TeamRow{{ID: 1, Name: "core", IssueKey: "ENG"}}
	if id, err := a.Team(ctx, 1, 0); err != nil || id != 1 {
		t.Errorf("the only team: %d, %v", id, err)
	}
	s.teams = append(s.teams, projectmodel.TeamRow{ID: 2, Name: "web", IssueKey: "WEB"}, projectmodel.TeamRow{ID: 3, Name: "ops", IssueKey: "ENG"})
	_, err = a.Team(ctx, 1, 0)
	refused(t, err, "this account is in 3 teams: send teamId, one of core (")

	// A search: the team named, else the one of the identifier's key.
	if team, none, err := a.SearchTeam(ctx, 1, 9, "WEB"); err != nil || none || team != 9 {
		t.Errorf("named: %d, %v, %v", team, none, err)
	}
	if team, none, err := a.SearchTeam(ctx, 1, 0, "WEB"); err != nil || none || team != 2 {
		t.Errorf("by key: %d, %v, %v", team, none, err)
	}
	if _, none, err := a.SearchTeam(ctx, 1, 0, "XYZ"); err != nil || !none {
		t.Errorf("a key no team uses: %v, %v", none, err)
	}
	_, _, err = a.SearchTeam(ctx, 1, 0, "ENG")
	refused(t, err, "the key ENG is used by more than one of this account's teams, core (")

	// An issue a call names.
	if ref, err := a.IssueTeam(ctx, projectentity.IssueRef{Key: "WEB"}, 0); err != nil || ref.TeamID != 2 {
		t.Errorf("by key: %+v, %v", ref, err)
	}
	if ref, err := a.IssueTeam(ctx, projectentity.IssueRef{Key: "WEB"}, 9); err != nil || ref.TeamID != 9 {
		t.Errorf("by key with its team: %+v, %v", ref, err)
	}

	s.teamsErr = errDown
	for _, err := range []error{
		func() error { _, err := a.Team(ctx, 1, 0); return err }(),
		func() error { _, _, err := a.SearchTeam(ctx, 1, 0, "ENG"); return err }(),
	} {
		refused(t, err, "down")
	}
}

func TestTheAccountsRefusals(t *testing.T) {
	ctx := context.Background()
	c := &controllers{issues: map[int64]projectentity.IssueDetail{1: {Issue: projectentity.Issue{ID: 42}}}}
	s := &store{teams: []projectmodel.TeamRow{{ID: 1, Name: "core"}, {ID: 2, Name: "web", IssueKey: "WEB"}}}
	a := NewAccount(c, c, s)

	if page, err := a.SearchProjects(ctx, projectentity.SearchProjectsRequest{}); err != nil || page.NextCursor != 3 {
		t.Errorf("search: %+v, %v", page, err)
	}
	_, err := a.SearchProjects(ctx, projectentity.SearchProjectsRequest{Statuses: []projectentity.ProjectStatus{projectentity.ProjectStatusArchived}})
	refused(t, err, "search never lists archived projects")

	// An archived project's issues are never searched.
	if _, err := a.SearchIssues(ctx, projectentity.SearchIssuesRequest{}); err != nil {
		t.Errorf("a search: %v", err)
	}
	c.project.Status = projectentity.ProjectStatusOngoing
	if _, err := a.SearchIssues(ctx, projectentity.SearchIssuesRequest{ProjectID: 5}); err != nil || c.searched.ProjectID != 5 {
		t.Errorf("a project's search: %v", err)
	}
	c.project.Status = projectentity.ProjectStatusArchived
	if _, err := a.SearchIssues(ctx, projectentity.SearchIssuesRequest{ProjectID: 5}); !errors.Is(err, ErrArchivedIssues) {
		t.Errorf("searchable(archived) = %v", err)
	}
	if err := searchable(projectentity.Project{Status: projectentity.ProjectStatusOngoing}); err != nil {
		t.Errorf("searchable(ongoing) = %v", err)
	}
	c.err = errDown
	_, err = a.SearchIssues(ctx, projectentity.SearchIssuesRequest{ProjectID: 5})
	refused(t, err, "down")

	// A refused create names the key a team without one needs.
	_, err = a.CreateProject(ctx, projectentity.CreateProjectRequest{UserID: 1, TeamID: 1})
	refused(t, err, "down. The team has no issue key yet: send issueKey")
	_, err = a.CreateProject(ctx, projectentity.CreateProjectRequest{UserID: 1, TeamID: 2})
	if err != errDown {
		t.Errorf("a keyed team's refusal: %v", err)
	}
	s.teamsErr = errors.New("teams down")
	if _, err = a.CreateProject(ctx, projectentity.CreateProjectRequest{UserID: 1, TeamID: 1}); err != errDown {
		t.Errorf("a refusal whose teams cannot be read: %v", err)
	}
	c.err = nil
	if _, err := a.CreateProject(ctx, projectentity.CreateProjectRequest{}); err != nil {
		t.Errorf("create: %v", err)
	}

	// A write names the row: an identifier is read first.
	if ref, err := a.IssueID(ctx, projectentity.IssueRef{IssueID: 7}); err != nil || ref.IssueID != 7 {
		t.Errorf("by id: %+v, %v", ref, err)
	}
	if ref, err := a.IssueID(ctx, projectentity.IssueRef{UserID: 1, TeamID: 1, Key: "ENG", Number: 8}); err != nil || !reflect.DeepEqual(ref, projectentity.IssueRef{UserID: 1, TeamID: 1, IssueID: 42}) {
		t.Errorf("by identifier: %+v, %v", ref, err)
	}
	_, err = a.IssueID(ctx, projectentity.IssueRef{TeamID: 2, Key: "WEB"})
	refused(t, err, "not found")
}

// on is a project of team, with its team's key.
func on(id, team int64, key string, status projectentity.ProjectStatus) projectentity.WorkspaceProject {
	p := projectentity.WorkspaceProject{TeamKey: key}
	p.Project = projectentity.Project{ID: id, TeamID: team, Name: "p", Status: status}
	return p
}

func TestWhatAWorkspaceReaches(t *testing.T) {
	ctx := context.Background()
	call := projectentity.AgentCall{UserID: 1, WorkspaceID: 2, ContentID: 2}
	c := &controllers{}
	s := &store{}
	w := NewWorkspace(c, c, s)
	open, archived := projectentity.ProjectStatusOngoing, projectentity.ProjectStatusArchived

	// On nothing: how to get a project depends on whether a team reads it.
	_, err := w.Project(ctx, call, 5)
	refused(t, err, "not found: this workspace is on no project and shared with no team")
	s.shares = []projectmodel.ShareRow{{TeamID: 1, TeamName: "core", HideTasks: true}}
	_, err = w.SearchReach(ctx, call)
	if !errors.Is(err, ErrNoProjects) {
		t.Errorf("shared with its tasks held back: %v", err)
	}
	s.shares = []projectmodel.ShareRow{{TeamID: 1, TeamName: "core"}}
	_, err = w.IssueProject(ctx, call, 0)
	if !errors.Is(err, ErrNoProject) {
		t.Errorf("shared: %v", err)
	}
	_, _, err = w.Issue(ctx, call, projectentity.IssueRef{IssueID: 1})
	refused(t, err, "not found: this workspace is on no project")
	s.sharesErr = errDown
	_, err = w.OpenProject(ctx, call, 5)
	if err != errDown {
		t.Errorf("shares down: %v", err)
	}
	s.sharesErr = nil

	// On some: any other is not found, and an archived one is not written.
	c.on = []projectentity.WorkspaceProject{on(5, 1, "ENG", open), on(6, 1, "ENG", archived)}
	if ref, err := w.Project(ctx, call, 6); err != nil || ref.TeamID != 1 || ref.ProjectID != 6 || ref.UserID != 1 {
		t.Errorf("an archived one read: %+v, %v", ref, err)
	}
	if _, err := w.OpenProject(ctx, call, 6); !errors.Is(err, ErrArchived) {
		t.Errorf("an archived one written: %v", err)
	}
	if _, err := w.OpenProject(ctx, call, 7); !errors.Is(err, projectentity.ErrNotFound) {
		t.Errorf("another: %v", err)
	}
	if got := w.Listed(ctx, call); len(got) != 1 || got[0].Project.ID != 5 {
		t.Errorf("listed: %+v", got)
	}
	if err := w.MayStatus(projectentity.ProjectStatusArchived); !errors.Is(err, ErrArchiving) {
		t.Errorf("archiving: %v", err)
	}
	if w.MayStatus(projectentity.ProjectStatusOngoing) != nil || w.MayStatus(projectentity.ProjectStatusUnknown) != nil {
		t.Error("a status an agent may give is refused")
	}
	c.err = errDown
	if w.Listed(ctx, call) != nil {
		t.Error("projects that cannot be read were listed")
	}
	for _, err := range []error{
		func() error { _, err := w.Project(ctx, call, 5); return err }(),
		func() error { _, err := w.SearchReach(ctx, call); return err }(),
		func() error { _, _, err := w.Issue(ctx, call, projectentity.IssueRef{IssueID: 1}); return err }(),
		func() error { _, err := w.IssueProject(ctx, call, 0); return err }(),
	} {
		refused(t, err, "down")
	}
}

func TestAWorkspacesNewProject(t *testing.T) {
	ctx := context.Background()
	call := projectentity.AgentCall{UserID: 1, WorkspaceID: 2, ContentID: 3}
	c := &controllers{}
	s := &store{}
	w := NewWorkspace(c, c, s)
	create := func(team int64, f projectentity.ProjectFields) error {
		_, err := w.CreateProject(ctx, call, team, f, "ENG")
		return err
	}
	refused(t, create(0, projectentity.ProjectFields{}), "this workspace is shared with no team with its tasks visible")
	s.shares = []projectmodel.ShareRow{{TeamID: 1, TeamName: "core"}}
	if err := create(0, projectentity.ProjectFields{}); err != nil || c.created.TeamID != 1 || c.created.WorkspaceID != 2 ||
		c.created.IssueKey != "ENG" || *c.created.Fields.LeadUserID != 1 {
		t.Errorf("in the only team, the owner leading: %+v, %v", c.created, err)
	}
	s.shares = append(s.shares, projectmodel.ShareRow{TeamID: 2, TeamName: "web"})
	refused(t, create(0, projectentity.ProjectFields{}), "this workspace is shared with 2 teams: send teamId, one of core (")
	lead := int64(9)
	if err := create(2, projectentity.ProjectFields{LeadUserID: &lead}); err != nil || c.created.TeamID != 2 || *c.created.Fields.LeadUserID != 9 {
		t.Errorf("in the team named: %+v, %v", c.created, err)
	}
	if err := create(3, projectentity.ProjectFields{}); !errors.Is(err, projectentity.ErrNotFound) {
		t.Errorf("a team it is not shared with: %v", err)
	}
	s.teams = []projectmodel.TeamRow{{ID: 1, Name: "core"}}
	c.err = errDown
	refused(t, create(1, projectentity.ProjectFields{}), "The team has no issue key yet")
	s.sharesErr = errDown
	if err := create(1, projectentity.ProjectFields{}); err != errDown {
		t.Errorf("shares down: %v", err)
	}
}

func TestAWorkspacesSearch(t *testing.T) {
	open, archived := projectentity.ProjectStatusOngoing, projectentity.ProjectStatusArchived
	all := Reached{on(5, 1, "ENG", open), on(6, 1, "ENG", archived), on(7, 2, "WEB", open)}

	if scope, err := all.Scope(5, ""); err != nil || !reflect.DeepEqual(scope, projectentity.SearchScope{TeamID: 1, ProjectIDs: []int64{5}}) {
		t.Errorf("a project: %+v, %v", scope, err)
	}
	if scope, err := all.Scope(0, "WEB"); err != nil || !reflect.DeepEqual(scope, projectentity.SearchScope{TeamID: 2, ProjectIDs: []int64{7}}) {
		t.Errorf("by key: %+v, %v", scope, err)
	}
	if scope, err := all.Scope(0, "XYZ"); err != nil || scope.TeamID != 0 {
		t.Errorf("a key none has: %+v, %v", scope, err)
	}
	if _, err := all.Scope(9, ""); !errors.Is(err, projectentity.ErrNotFound) {
		t.Errorf("another: %v", err)
	}
	_, err := all.Scope(6, "")
	refused(t, err, "never lists the issues of an archived project")
	_, err = all.Scope(0, "")
	refused(t, err, "this workspace works on projects of 2 teams: send projectId, one of p (")
	_, err = Reached{all[1]}.Scope(0, "")
	refused(t, err, "every project of this workspace is archived: get an issue")
	_, err = Reached{on(5, 1, "ENG", open), on(7, 2, "ENG", open)}.Scope(0, "ENG")
	refused(t, err, "the key ENG is used by more than one team")

	c := &controllers{}
	w := NewWorkspace(c, c, &store{})
	scope := projectentity.SearchScope{TeamID: 1, ProjectIDs: []int64{5}}
	if _, err := w.SearchIssues(context.Background(), scope, projectentity.SearchIssuesRequest{}); err != nil || !reflect.DeepEqual(c.searched.ProjectIDs, []int64{5}) {
		t.Errorf("in the scope: %+v, %v", c.searched, err)
	}
	if _, err := w.SearchIssues(context.Background(), scope, projectentity.SearchIssuesRequest{ProjectID: 5}); err != nil || c.searched.ProjectIDs != nil {
		t.Errorf("a project named: %+v, %v", c.searched, err)
	}
	c.on = all
	if got, err := w.SearchReach(context.Background(), projectentity.AgentCall{}); err != nil || len(got) != 3 {
		t.Errorf("reach: %d, %v", len(got), err)
	}
}

func TestAWorkspacesIssue(t *testing.T) {
	ctx := context.Background()
	call := projectentity.AgentCall{UserID: 1}
	open, archived := projectentity.ProjectStatusOngoing, projectentity.ProjectStatusArchived
	c := &controllers{on: []projectentity.WorkspaceProject{on(5, 1, "ENG", open), on(7, 2, "WEB", open)}, issues: map[int64]projectentity.IssueDetail{
		2: {Issue: projectentity.Issue{ID: 42, TeamID: 2, ProjectID: 7},
			BlockedBy: []projectentity.IssueBlocker{{ProjectID: 7, Title: "ours"}, {ProjectID: 9, Title: "theirs"}}},
	}}
	s := &store{}
	w := NewWorkspace(c, c, s)

	ref, d, err := w.Issue(ctx, call, projectentity.IssueRef{IssueID: 42})
	if err != nil || ref.TeamID != 2 || ref.IssueID != 42 || d.BlockedBy[0].Title != "ours" || d.BlockedBy[1].Title != "" {
		t.Errorf("in the second team, a stranger's title left out: %+v %+v, %v", ref, d.BlockedBy, err)
	}
	if _, _, err := w.Issue(ctx, call, projectentity.IssueRef{Key: "ENG"}); !errors.Is(err, projectentity.ErrNotFound) {
		t.Errorf("not in the key's team: %v", err)
	}
	c.issues[1] = projectentity.IssueDetail{Issue: projectentity.Issue{ID: 43, ProjectID: 9}}
	if _, _, err := w.Issue(ctx, call, projectentity.IssueRef{Key: "ENG"}); !errors.Is(err, projectentity.ErrNotFound) {
		t.Errorf("an issue of another project: %v", err)
	}
	c.issueErr = errDown
	_, _, err = w.Issue(ctx, call, projectentity.IssueRef{IssueID: 42})
	refused(t, err, "down")
	c.on = append(c.on, on(8, 3, "ENG", open))
	_, _, err = w.Issue(ctx, call, projectentity.IssueRef{Key: "ENG"})
	refused(t, err, "the key ENG is used by more than one team")
	c.on, c.issueErr = c.on[:2], nil

	// Where a new issue is filed.
	if ref, err := w.IssueProject(ctx, call, 5); err != nil || ref.ProjectID != 5 {
		t.Errorf("the project named: %+v, %v", ref, err)
	}
	_, err = w.IssueProject(ctx, call, 0)
	refused(t, err, "this workspace works on 2 projects: send projectId, one of p (")
	call.TaskID = 77
	_, err = w.IssueProject(ctx, call, 0)
	refused(t, err, "this workspace works on 2 projects")
	s.task = 42
	if ref, err := w.IssueProject(ctx, call, 0); err != nil || ref.TeamID != 2 || ref.ProjectID != 7 {
		t.Errorf("the task's issue's project: %+v, %v", ref, err)
	}
	s.task = 99
	c.issues = nil
	_, err = w.IssueProject(ctx, call, 0)
	refused(t, err, "not found")
	s.taskErr = errDown
	_, err = w.IssueProject(ctx, call, 0)
	refused(t, err, "down")
	call.TaskID = 0
	c.on = []projectentity.WorkspaceProject{on(5, 1, "ENG", open), on(6, 1, "ENG", archived)}
	if ref, err := w.IssueProject(ctx, call, 0); err != nil || ref.ProjectID != 5 {
		t.Errorf("the only open one: %+v, %v", ref, err)
	}
	c.on = c.on[1:]
	if _, err := w.IssueProject(ctx, call, 0); !errors.Is(err, ErrNowhereToFile) {
		t.Errorf("all archived: %v", err)
	}
}

func TestLinkReaderIsThePersonNeverAnAgent(t *testing.T) {
	for name, c := range map[string]struct {
		caller addon.Caller
		want   int64
	}{
		"a person":                       {addon.Caller{Origin: "api"}, 7},
		"a workspace's agent":            {addon.Caller{Origin: "mcp", WorkspaceID: 100}, 0},
		"a supervisor with no workspace": {addon.Caller{Origin: "mcp"}, 0},
		"a workspace alone":              {addon.Caller{WorkspaceID: 100}, 0},
	} {
		if got := LinkReader(7, c.caller); got != c.want {
			t.Errorf("%s: %d, want %d", name, got, c.want)
		}
	}
}
