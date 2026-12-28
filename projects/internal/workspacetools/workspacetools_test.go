// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package workspacetools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/mustafaturan/monoflake"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/agentrq/agentrq-pro/internal/columns/columnstest"
	"github.com/agentrq/agentrq-pro/internal/people/peopletest"
	"github.com/agentrq/agentrq-pro/projects/internal/coremodel"
	"github.com/agentrq/agentrq-pro/projects/internal/issue"
	"github.com/agentrq/agentrq-pro/projects/internal/project"
	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq-pro/projects/internal/projectevent"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq-pro/projects/internal/projectrepo"
	"github.com/agentrq/agentrq-pro/projects/internal/reach"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq-pro/teams/teamtest"
	"github.com/agentrq/agentrq/backend/addon"
)

// The workspace's project and issue tools on the real controllers and a
// real repository. Alice owns every workspace but docs. core (ENG) has
// Launch and an archived project, both on backend, and Other, on docs only;
// web (WEB) has Site; ops (OPS) is Carol's alone.
const (
	wpAlice = int64(11)
	wpBob   = int64(12)
	wpCarol = int64(13)

	wpCore = int64(1)
	wpWeb  = int64(2)
	wpOps  = int64(3)
	wpNew  = int64(4) // Alice's, no issue key yet

	wpBackend = int64(22) // shared with core, on Launch and Old
	wpDocs    = int64(23) // Bob's, shared with core, on Other
	wpFork    = int64(24) // a fork of backend
	wpHidden  = int64(25) // shared with core with its tasks held back, on Launch
	wpLone    = int64(26) // shared with no team
	wpBoth    = int64(27) // shared with core and web, on Launch and Site
	wpBare    = int64(28) // shared with core, on no project
	wpOldOnly = int64(29) // shared with core, on Old only
	wpFresh   = int64(30) // shared with the keyless team

	wpLaunch = int64(31)
	wpOld    = int64(32) // archived
	wpOpsP   = int64(33)
	wpOther  = int64(34)
	wpSite   = int64(35)

	// wpAgent is the agent calling.
	wpAgent = int64(77)
)

var wpT0 = time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)

type wpSequence struct{ n atomic.Int64 }

func (s *wpSequence) NextID() int64 { return 1000 + s.n.Add(1) }

type wpLimiter struct{ projects, issues int }

func (l *wpLimiter) AllowProject(int64) bool { l.projects--; return l.projects >= 0 }
func (l *wpLimiter) AllowIssue(int64) bool   { l.issues--; return l.issues >= 0 }

// wpEvents drops every change's event.
type wpEvents struct{}

func (wpEvents) Publish(context.Context, projectevent.Event) {}

// wpShares is the repository's shares, teams and tasks' issues; each err
// fails its read.
type wpShares struct {
	projectrepo.Repository
	sharesErr, teamsErr, taskErr error
}

func (s *wpShares) ListWorkspaceShares(ctx context.Context, userID, workspaceID int64) ([]projectmodel.ShareRow, error) {
	if s.sharesErr != nil {
		return nil, s.sharesErr
	}
	return s.Repository.ListWorkspaceShares(ctx, userID, workspaceID)
}

func (s *wpShares) ListUserTeams(ctx context.Context, userID int64) ([]projectmodel.TeamRow, error) {
	if s.teamsErr != nil {
		return nil, s.teamsErr
	}
	return s.Repository.ListUserTeams(ctx, userID)
}

func (s *wpShares) TaskIssue(ctx context.Context, taskID int64) (int64, error) {
	if s.taskErr != nil {
		return 0, s.taskErr
	}
	return s.Repository.TaskIssue(ctx, taskID)
}

type callerKey struct{}

// callerOf is who makes the change ctx carries, as AgentRQ sets it for a
// tool's call: the agent of the workspace called.
func callerOf(ctx context.Context) addon.Caller {
	c, _ := ctx.Value(callerKey{}).(addon.Caller)
	return c
}

type wpRig struct {
	db      *gorm.DB
	repo    projectrepo.Repository
	limiter *wpLimiter
	shares  *wpShares
	parts   TeamParts
	ids     *wpSequence
	tools   []addon.Tool
	get     addon.WorkspaceGet
}

func newWorkspaceProjectsRig(t *testing.T) *wpRig {
	t.Helper()
	db, err := columnstest.Open(sqlite.Open("file:"+filepath.Join(t.TempDir(), "a.db")+"?_pragma=busy_timeout(5000)"),
		&gorm.Config{TranslateError: true, Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	if err := teamtest.Migrate(db); err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(projectmodel.Models()...); err != nil {
		t.Fatal(err)
	}
	share := func(id, team, ws, user int64, hide bool) *teammodel.WorkspaceShare {
		return &teammodel.WorkspaceShare{ID: id, TeamID: team, WorkspaceID: ws, UserID: user, TeamWorkspaceID: 50 + id, HideTasks: hide}
	}
	on := func(id, team, p, ws, user int64) *projectmodel.ProjectWorkspace {
		return &projectmodel.ProjectWorkspace{ID: id, TeamID: team, ProjectID: p, WorkspaceID: ws, UserID: user, CreatedAt: wpT0}
	}
	beta := wpT0.AddDate(0, 1, 0)
	for _, row := range []any{
		&teammodel.Team{ID: wpCore, Name: "core", Version: 1, CreatedAt: wpT0},
		&teammodel.Team{ID: wpWeb, Name: "web", Version: 1, CreatedAt: wpT0},
		&teammodel.Team{ID: wpOps, Name: "ops", Version: 1, CreatedAt: wpT0},
		&teammodel.Team{ID: wpNew, Name: "new", Version: 4, CreatedAt: wpT0},
		&teammodel.TeamMember{ID: 1, TeamID: wpCore, UserID: wpAlice},
		&teammodel.TeamMember{ID: 2, TeamID: wpCore, UserID: wpBob},
		&teammodel.TeamMember{ID: 3, TeamID: wpWeb, UserID: wpAlice},
		&teammodel.TeamMember{ID: 4, TeamID: wpOps, UserID: wpCarol},
		&teammodel.TeamMember{ID: 5, TeamID: wpNew, UserID: wpAlice},
		&coremodel.Workspace{ID: wpBackend, UserID: wpAlice, Name: "backend"},
		&coremodel.Workspace{ID: wpDocs, UserID: wpBob, Name: "docs"},
		&coremodel.Workspace{ID: wpFork, UserID: wpAlice, Name: "backend-fork", ForkOfID: wpBackend},
		&coremodel.Workspace{ID: wpHidden, UserID: wpAlice, Name: "hidden"},
		&coremodel.Workspace{ID: wpLone, UserID: wpAlice, Name: "lone"},
		&coremodel.Workspace{ID: wpBoth, UserID: wpAlice, Name: "both"},
		&coremodel.Workspace{ID: wpBare, UserID: wpAlice, Name: "bare"},
		&coremodel.Workspace{ID: wpOldOnly, UserID: wpAlice, Name: "old-only"},
		&coremodel.Workspace{ID: wpFresh, UserID: wpAlice, Name: "fresh"},
		share(1, wpCore, wpBackend, wpAlice, false),
		share(2, wpCore, wpDocs, wpBob, false),
		share(3, wpCore, wpHidden, wpAlice, true),
		share(4, wpCore, wpBoth, wpAlice, false),
		share(5, wpWeb, wpBoth, wpAlice, false),
		share(6, wpCore, wpBare, wpAlice, false),
		share(7, wpCore, wpOldOnly, wpAlice, false),
		share(8, wpNew, wpFresh, wpAlice, false),
		&projectmodel.Project{ID: wpLaunch, TeamID: wpCore, Name: "Launch", NameKey: "launch", Status: projectmodel.ProjectStatusOngoing, Version: 1, CreatedByUserID: wpAlice, SortOrder: 1},
		&projectmodel.Project{ID: wpOld, TeamID: wpCore, Name: "Old", NameKey: "old", Status: projectmodel.ProjectStatusArchived, Version: 1, CreatedByUserID: wpAlice, SortOrder: 2},
		&projectmodel.Project{ID: wpOther, TeamID: wpCore, Name: "Other", NameKey: "other", Status: projectmodel.ProjectStatusOngoing, Version: 1, CreatedByUserID: wpBob, SortOrder: 3},
		&projectmodel.Project{ID: wpOpsP, TeamID: wpOps, Name: "Ops plan", NameKey: "ops plan", Status: projectmodel.ProjectStatusOngoing, Version: 1, CreatedByUserID: wpCarol},
		&projectmodel.Project{ID: wpSite, TeamID: wpWeb, Name: "Site", NameKey: "site", Status: projectmodel.ProjectStatusOngoing, Version: 1, CreatedByUserID: wpAlice},
		&projectmodel.ProjectMilestone{ID: 61, TeamID: wpCore, ProjectID: wpLaunch, Name: "Beta", TargetDate: &beta, Version: 1, SortOrder: 1},
		on(71, wpCore, wpLaunch, wpBackend, wpAlice),
		on(72, wpCore, wpOld, wpBackend, wpAlice),
		on(73, wpCore, wpOther, wpDocs, wpBob),
		on(74, wpCore, wpLaunch, wpHidden, wpAlice),
		on(75, wpCore, wpLaunch, wpBoth, wpAlice),
		on(76, wpWeb, wpSite, wpBoth, wpAlice),
		on(77, wpCore, wpOld, wpOldOnly, wpAlice),
		&projectmodel.Issue{ID: 41, TeamID: wpCore, Number: 7, ProjectID: wpOld, Title: "Old login", TitleKey: "old login", Status: projectmodel.IssueStatusBacklog, Version: 1, CreatorUserID: wpAlice, SortOrder: 1},
		&projectmodel.Issue{ID: 42, TeamID: wpOps, Number: 1, ProjectID: wpOpsP, Title: "Ops login", TitleKey: "ops login", Status: projectmodel.IssueStatusBacklog, Version: 1, CreatorUserID: wpCarol, SortOrder: 1},
		&projectmodel.Issue{ID: 43, TeamID: wpCore, Number: 8, ProjectID: wpOther, Title: "Other login", TitleKey: "other login", Status: projectmodel.IssueStatusBacklog, Version: 1, CreatorUserID: wpBob, SortOrder: 2},
		&projectmodel.Issue{ID: 44, TeamID: wpCore, Number: 9, ProjectID: wpLaunch, Title: "Launch login", TitleKey: "launch login", Status: projectmodel.IssueStatusBacklog, Version: 1, CreatorUserID: wpAlice, SortOrder: 3},
		&projectmodel.Issue{ID: 45, TeamID: wpWeb, Number: 1, ProjectID: wpSite, Title: "Site login", TitleKey: "site login", Status: projectmodel.IssueStatusBacklog, Version: 1, CreatorUserID: wpAlice, SortOrder: 1},
		&coremodel.Task{ID: 91, UserID: wpAlice, WorkspaceID: wpBackend, Title: "Work on ENG-9", Status: "ongoing", Assignee: "agent", CreatedAt: wpT0, UpdatedAt: wpT0},
		&projectmodel.IssueTask{TaskID: 91, IssueID: 44, CreatedAt: wpT0},
		&projectmodel.TeamKey{TeamID: wpCore, IssueKey: "ENG", LastNumber: 9},
		&projectmodel.TeamKey{TeamID: wpOps, IssueKey: "OPS", LastNumber: 1},
		&projectmodel.TeamKey{TeamID: wpWeb, IssueKey: "WEB", LastNumber: 1},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	repo := projectrepo.New(func(context.Context) *gorm.DB { return db }, callerOf)
	g := &wpRig{db: db, repo: repo, limiter: &wpLimiter{projects: 100, issues: 100}, shares: &wpShares{Repository: repo}, ids: &wpSequence{}}
	g.setCaps(project.Caps{MaxProjectsPerTeam: 10, MaxActiveProjectsPerTeam: 10, MaxIssuesPerProject: 100, MaxMilestonesPerProject: 10,
		MaxLinksPerProject: 10, MaxWorkspacesPerProject: 5, MaxLinksPerIssue: 10})
	return g
}

// setCaps builds the rig's project and issue controllers with the caps of
// the admin's projects settings, and the tools on them.
func (g *wpRig) setCaps(caps project.Caps) {
	now := func() time.Time { return wpT0 }
	accounts := peopletest.Users(addon.User{ID: wpAlice, Name: "Alice"}, addon.User{ID: wpBob, Name: "Bob"}, addon.User{ID: wpCarol, Name: "Carol"})
	projects := project.New(project.Params{Repository: g.repo, NextID: g.ids.NextID, Events: wpEvents{}, Caller: callerOf,
		Limiter: g.limiter, Caps: caps, Users: accounts, Origin: "https://agentrq.example", Now: now})
	issues := issue.New(issue.Params{Repository: g.repo, NextID: g.ids.NextID, Events: wpEvents{}, Caller: callerOf,
		Limiter: g.limiter, Users: accounts, Origin: "https://agentrq.example", Now: now,
		Caps: issue.Caps{MaxIssuesPerProject: caps.MaxIssuesPerProject, MaxWorkspacesPerProject: caps.MaxWorkspacesPerProject,
			MaxLinksPerIssue: caps.MaxLinksPerIssue}})
	g.setParts(TeamParts{Projects: projects, Issues: issues, Workspace: reach.NewWorkspace(projects, issues, g.shares)})
}

// setParts makes the tools, and workspace get's part, on parts.
func (g *wpRig) setParts(parts TeamParts) {
	g.parts, g.tools, g.get = parts, Tools(parts), Get(parts)
}

// wpServer is a call on a workspace's server, its agent calling in task:
// a fork's content is its parent's.
type wpServer struct {
	g    *wpRig
	call addon.ToolCall
}

// server is workspace's server, its agent working on no task.
func (g *wpRig) server(workspace int64) wpServer {
	content := workspace
	if workspace == wpFork {
		content = wpBackend
	}
	return wpServer{g: g, call: addon.ToolCall{UserID: wpAlice, WorkspaceID: workspace, ContentID: content}}
}

// inTask is s with its agent working on task.
func (s wpServer) inTask(task int64) wpServer {
	s.call.TaskID = task
	return s
}

// ctx is a call's context, as AgentRQ sets it: the workspace's agent's
// change.
func (s wpServer) ctx() context.Context {
	return context.WithValue(context.Background(), callerKey{}, addon.Caller{Origin: "mcp", WorkspaceID: s.call.WorkspaceID, AgentID: wpAgent})
}

// action is tool's action, or nil.
func action(tools []addon.Tool, tool, name string) *addon.ToolAction {
	for _, t := range tools {
		if t.Name != tool {
			continue
		}
		for i := range t.Actions {
			if t.Actions[i].Name == name {
				return &t.Actions[i]
			}
		}
	}
	return nil
}

type wpResult struct {
	text    string
	isError bool
}

// wpCall runs tool's action on the payload, decoded as AgentRQ decodes it:
// a field the payload type lacks is refused.
func wpCall(s wpServer, tool, name string, payload map[string]any) wpResult {
	a := action(s.g.tools, tool, name)
	if a == nil {
		return wpResult{text: "no action " + tool + "." + name, isError: true}
	}
	b, _ := json.Marshal(payload)
	v := reflect.New(a.Payload())
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v.Interface()); err != nil {
		return wpResult{text: err.Error(), isError: true}
	}
	text, err := a.Run(s.ctx(), s.call, v.Elem().Interface())
	if err != nil {
		return wpResult{text: err.Error(), isError: true}
	}
	return wpResult{text: text}
}

func wpOK(t *testing.T, s wpServer, tool, name string, payload map[string]any) map[string]any {
	t.Helper()
	res := wpCall(s, tool, name, payload)
	if res.isError {
		t.Fatalf("%s.%s %v: %s", tool, name, payload, res.text)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(res.text), &out); err != nil {
		t.Fatalf("%s.%s answered %q: %v", tool, name, res.text, err)
	}
	return out
}

func wpRefused(t *testing.T, s wpServer, tool, name string, payload map[string]any, want string) {
	t.Helper()
	res := wpCall(s, tool, name, payload)
	if !res.isError || !strings.Contains(res.text, want) {
		t.Errorf("%s.%s %v answered %q (error %v), want %q", tool, name, payload, res.text, res.isError, want)
	}
}

// getText is what workspace get adds on s.
func getText(t *testing.T, s wpServer) string {
	t.Helper()
	text, err := s.g.get.Text(s.ctx(), s.call)
	if err != nil {
		t.Fatal(err)
	}
	return text
}

func wpID(id int64) string { return monoflake.ID(id).String() }

func wpIdentifiers(page map[string]any) []string {
	var out []string
	rows, _ := page["issues"].([]any)
	for _, r := range rows {
		out = append(out, r.(map[string]any)["identifier"].(string))
	}
	return out
}

// workspace get lists the projects the workspace is on that are not
// archived, with their milestones; a fork lists its parent's, and a
// workspace whose share holds its tasks back, or on none, lists nothing.
func TestWorkspaceProjects_WorkspaceGetListsTheWorkspacesOpenProjects(t *testing.T) {
	t.Parallel()
	g := newWorkspaceProjectsRig(t)
	got := getText(t, g.server(wpBackend))
	list, ok := strings.CutPrefix(got, "\n\nProjects (the project and issue tools work on these):\n")
	if !ok {
		t.Fatalf("workspace get lists no projects:\n%s", got)
	}
	var projects []map[string]any
	if err := json.Unmarshal([]byte(list), &projects); err != nil {
		t.Fatal(err)
	}
	want := `[{"id":"` + wpID(wpLaunch) + `","milestones":[{"id":"` + wpID(61) + `","name":"Beta","targetDate":"2027-01-07"}],"name":"Launch","status":"ongoing","teamKey":"ENG"}]`
	if b, _ := json.Marshal(projects); string(b) != want {
		t.Errorf("projects = %s, want %s", b, want)
	}
	if fork := getText(t, g.server(wpFork)); !strings.Contains(fork, `"name":"Launch"`) {
		t.Errorf("a fork lists its parent's projects; got:\n%s", fork)
	}
	for _, ws := range []int64{wpHidden, wpLone, wpOldOnly} {
		if got := getText(t, g.server(ws)); got != "" {
			t.Errorf("workspace %d lists projects:\n%s", ws, got)
		}
	}
	g.db.Exec("DROP TABLE addon_projects_project_workspaces")
	if got := getText(t, g.server(wpBackend)); got != "" {
		t.Errorf("a failed read still adds to workspace get:\n%s", got)
	}
}

// Only the workspace's own projects are reached; any other is not found,
// as for someone outside the team, by id and in every action.
func TestWorkspaceProjects_AProjectTheWorkspaceIsNotOnIsNotFound(t *testing.T) {
	t.Parallel()
	g := newWorkspaceProjectsRig(t)
	backend := g.server(wpBackend)
	got := wpOK(t, backend, "project", "get", map[string]any{"projectId": wpID(wpLaunch)})
	if got["project"].(map[string]any)["name"] != "Launch" {
		t.Errorf("get = %v", got)
	}
	wpOK(t, backend, "project", "get", map[string]any{"projectId": wpID(wpOld)}) // archived, still read
	for _, p := range []int64{wpOther, wpOpsP, wpSite, 999} {
		wpRefused(t, backend, "project", "get", map[string]any{"projectId": wpID(p)}, "not found")
		wpRefused(t, backend, "project", "update", map[string]any{"projectId": wpID(p), "version": 1, "name": "x"}, "not found")
		wpRefused(t, backend, "project", "addMilestone", map[string]any{"projectId": wpID(p), "name": "x"}, "not found")
		wpRefused(t, backend, "project", "updateMilestone", map[string]any{"projectId": wpID(p), "milestoneId": wpID(61), "version": 1}, "not found")
	}
	wpRefused(t, backend, "project", "get", map[string]any{"projectId": "!!"}, `projectId "!!" is not an id`)
	// Held back from the team, it reaches nothing, though its row is there.
	wpRefused(t, g.server(wpHidden), "project", "get", map[string]any{"projectId": wpID(wpLaunch)}, "not found: this workspace is on no project and shared with no team")
	wpRefused(t, g.server(wpLone), "project", "get", map[string]any{"projectId": wpID(wpLaunch)}, "not found: this workspace is on no project and shared with no team: share it")
	wpRefused(t, g.server(wpBare), "project", "get", map[string]any{"projectId": wpID(wpLaunch)}, "not found: this workspace is on no project: create one")
	wpRefused(t, g.server(wpHidden), "issue", "get", map[string]any{"issueId": "ENG-9"}, "not found: this workspace is on no project and shared with no team")
	// A fork reaches its parent's.
	wpOK(t, g.server(wpFork), "project", "get", map[string]any{"projectId": wpID(wpLaunch)})
	// Unshared, the mapping row's projects are gone at once.
	g.db.Exec("DELETE FROM addon_teams_workspace_shares WHERE id = 1")
	wpRefused(t, backend, "project", "get", map[string]any{"projectId": wpID(wpLaunch)}, "shared with no team")
}

// A call is refused when the workspace's shares cannot be read.
func TestWorkspaceProjects_AFailedShareReadIsRefused(t *testing.T) {
	t.Parallel()
	g := newWorkspaceProjectsRig(t)
	g.shares.sharesErr = errors.New("shares down")
	wpRefused(t, g.server(wpLone), "project", "get", map[string]any{"projectId": wpID(wpLaunch)}, "shares down")
	wpRefused(t, g.server(wpBackend), "project", "create", map[string]any{"name": "x"}, "shares down")
}

// A call on a project is refused when the workspace's projects cannot be read.
func TestWorkspaceProjects_AFailedProjectsReadIsRefused(t *testing.T) {
	t.Parallel()
	g := newWorkspaceProjectsRig(t)
	g.db.Exec("DROP TABLE addon_projects_project_workspaces")
	wpRefused(t, g.server(wpBackend), "project", "get", map[string]any{"projectId": wpID(wpLaunch)}, "addon_projects_project_workspaces")
}

// A project created here is in the team the workspace is shared with, with
// the workspace on it and its owner as lead; the change names the
// workspace.
func TestWorkspaceProjects_CreateIsInTheSharedTeamWithTheWorkspaceOnIt(t *testing.T) {
	t.Parallel()
	g := newWorkspaceProjectsRig(t)
	backend := g.server(wpBackend)
	d := wpOK(t, backend, "project", "create", map[string]any{"name": "Docs site", "status": "notstarted"})
	p := d["project"].(map[string]any)
	if p["teamId"] != wpID(wpCore) || p["lead"].(map[string]any)["userId"] != wpID(wpAlice) || p["createdByWorkspaceId"] != wpID(wpBackend) {
		t.Errorf("created %v", p)
	}
	ws := d["workspaces"].([]any)
	if len(ws) != 1 || ws[0].(map[string]any)["workspaceId"] != wpID(wpBackend) {
		t.Errorf("workspaces = %v, want backend", ws)
	}
	// It reaches what it made at once.
	wpOK(t, backend, "project", "get", map[string]any{"projectId": p["id"]})
	// A lead it names stays.
	d = wpOK(t, backend, "project", "create", map[string]any{"name": "Bob's", "leadUserId": wpID(wpBob)})
	if d["project"].(map[string]any)["lead"].(map[string]any)["userId"] != wpID(wpBob) {
		t.Errorf("lead = %v", d["project"])
	}
	wpRefused(t, backend, "project", "create", map[string]any{"name": "x", "leadUserId": "!!"}, "leadUserId is not a user id")
	// Nor is it made archived: archiving is left to people.
	var before int64
	g.db.Model(&projectmodel.Project{}).Count(&before)
	wpRefused(t, backend, "project", "create", map[string]any{"name": "Shelved", "status": "archived"}, "archiving a project is left to people")
	var after int64
	if g.db.Model(&projectmodel.Project{}).Count(&after); after != before {
		t.Errorf("an archived create made a project: %d, then %d", before, after)
	}

	// A fork's project is put on its parent, and names the fork.
	d = wpOK(t, g.server(wpFork), "project", "create", map[string]any{"name": "From the fork"})
	if ws := d["workspaces"].([]any); len(ws) != 1 || ws[0].(map[string]any)["workspaceId"] != wpID(wpBackend) {
		t.Errorf("a fork's project is on %v, want its parent", ws)
	}
	if d["project"].(map[string]any)["createdByWorkspaceId"] != wpID(wpFork) {
		t.Errorf("a fork's project names %v", d["project"])
	}
}

// The team is the one share with tasks visible; with two, teamId picks it,
// and a team the workspace is not shared with is not found.
func TestWorkspaceProjects_CreatePicksTheSharedTeam(t *testing.T) {
	t.Parallel()
	g := newWorkspaceProjectsRig(t)
	both := g.server(wpBoth)
	wpRefused(t, both, "project", "create", map[string]any{"name": "x"}, "this workspace is shared with 2 teams: send teamId, one of core ("+wpID(wpCore)+"), web ("+wpID(wpWeb)+")")
	d := wpOK(t, both, "project", "create", map[string]any{"name": "Web two", "teamId": wpID(wpWeb)})
	if d["project"].(map[string]any)["teamId"] != wpID(wpWeb) {
		t.Errorf("created in %v", d["project"])
	}
	wpRefused(t, both, "project", "create", map[string]any{"name": "x", "teamId": wpID(wpOps)}, "not found")
	wpRefused(t, both, "project", "create", map[string]any{"name": "x", "teamId": "!!"}, `teamId "!!" is not an id`)
	wpRefused(t, g.server(wpBackend), "project", "create", map[string]any{"name": "x", "teamId": wpID(wpWeb)}, "not found")
	wpRefused(t, g.server(wpLone), "project", "create", map[string]any{"name": "x"}, "shared with no team with its tasks visible")
	wpRefused(t, g.server(wpHidden), "project", "create", map[string]any{"name": "x"}, "shared with no team with its tasks visible")
}

// The caps, the rate limit and the issue key hold as on the page; the key
// needs no team version.
func TestWorkspaceProjects_CreateKeepsTheLimits(t *testing.T) {
	t.Parallel()
	g := newWorkspaceProjectsRig(t)
	fresh := g.server(wpFresh)
	wpRefused(t, fresh, "project", "create", map[string]any{"name": "First"}, "set the team's issue key first")
	wpRefused(t, fresh, "project", "create", map[string]any{"name": "First"}, "The team has no issue key yet: send issueKey, 3 capital letters set once for good")
	if res := wpCall(fresh, "project", "create", map[string]any{"name": "First"}); strings.Contains(res.text, "teamVersion") {
		t.Errorf("a refusal asks for the team's version: %s", res.text)
	}
	wpRefused(t, fresh, "project", "create", map[string]any{"name": "First", "issueKey": "NEW", "teamVersion": 4}, `unknown field "teamVersion"`)
	d := wpOK(t, fresh, "project", "create", map[string]any{"name": "First", "issueKey": "NEW"})
	if _, ok := d["teamVersion"]; ok || d["project"].(map[string]any)["name"] != "First" {
		t.Errorf("created %v", d)
	}
	wpRefused(t, fresh, "project", "create", map[string]any{"name": "x", "issueKey": "NOPE"}, "exactly 3 capital letters")
	// A team with its key is not told of it.
	if res := wpCall(fresh, "project", "create", map[string]any{"name": "x", "issueKey": "NOPE"}); strings.Contains(res.text, "no issue key yet") {
		t.Errorf("a keyed team is told it has no key: %s", res.text)
	}

	g.limiter.projects = 0
	wpRefused(t, g.server(wpBackend), "project", "create", map[string]any{"name": "x"}, "too many projects created at once")
	g.limiter.projects = 100
	for i := range 7 {
		g.db.Create(&projectmodel.Project{ID: 500 + int64(i), TeamID: wpCore, Name: "filler", NameKey: "filler", Version: 1, CreatedByUserID: wpBob})
	}
	wpRefused(t, g.server(wpBackend), "project", "create", map[string]any{"name": "x"}, "10")

	// A failed team list leaves the refusal as it was.
	g2 := newWorkspaceProjectsRig(t)
	g2.shares.teamsErr = errors.New("teams down")
	res := wpCall(g2.server(wpFresh), "project", "create", map[string]any{"name": "First"})
	if !res.isError || !strings.Contains(res.text, "set the team's issue key first") || strings.Contains(res.text, "no issue key yet") {
		t.Errorf("a failed team list answered %q", res.text)
	}
}

// Every cap's 0 is no cap: a team past the old caps still gets a project,
// a milestone, an issue and the workspace on the project.
func TestWorkspaceProjects_ZeroCapsAreNoCaps(t *testing.T) {
	t.Parallel()
	g := newWorkspaceProjectsRig(t)
	g.setCaps(project.Caps{})
	for i := range 12 {
		g.db.Create(&projectmodel.Project{ID: 500 + int64(i), TeamID: wpCore, Name: "filler", NameKey: "filler", Version: 1, CreatedByUserID: wpBob,
			Status: projectmodel.ProjectStatusOngoing})
	}
	backend := g.server(wpBackend)
	p := wpOK(t, backend, "project", "create", map[string]any{"name": "Past the caps"})["project"].(map[string]any)
	m := wpOK(t, backend, "project", "addMilestone", map[string]any{"projectId": p["id"], "name": "GA"})
	if m["name"] != "GA" {
		t.Errorf("milestone = %v", m)
	}
	iss := wpOK(t, backend, "issue", "create", map[string]any{"title": "Filed", "projectId": p["id"]})["issue"].(map[string]any)
	if iss["projectId"] != p["id"] {
		t.Errorf("issue = %v", iss)
	}
	var made projectmodel.Project
	if err := g.db.Where("name = ?", "Past the caps").First(&made).Error; err != nil {
		t.Fatal(err)
	}
	if n := g.db.Where("project_id = ? AND workspace_id = ?", made.ID, wpBackend).Find(&[]projectmodel.ProjectWorkspace{}).RowsAffected; n != 1 {
		t.Errorf("the workspace is on the new project %d times", n)
	}
}

// update changes the fields sent, never archives, and tells a stale write
// the version now; milestones are added and changed.
func TestWorkspaceProjects_UpdateAndMilestones(t *testing.T) {
	t.Parallel()
	g := newWorkspaceProjectsRig(t)
	backend := g.server(wpBackend)
	launch := wpID(wpLaunch)
	p := wpOK(t, backend, "project", "update", map[string]any{"projectId": launch, "version": 1, "status": "blocked", "summary": "Ship it"})
	if p["status"] != "blocked" || p["summary"] != "Ship it" || p["version"] != float64(2) {
		t.Errorf("updated %v", p)
	}
	wpRefused(t, backend, "project", "update", map[string]any{"projectId": launch, "version": 1, "name": "x"}, "(version now 2)")
	wpRefused(t, backend, "project", "update", map[string]any{"projectId": launch, "version": 2, "status": "archived"}, "archiving a project is left to people")
	wpRefused(t, backend, "project", "update", map[string]any{"projectId": launch, "version": 2, "leadUserId": "!!"}, "leadUserId is not a user id")
	wpRefused(t, backend, "project", "update", map[string]any{"projectId": launch, "version": 2, "sortOrder": 3}, `unknown field "sortOrder"`)
	if g.db.Where("id = ? AND status = ?", wpLaunch, projectmodel.ProjectStatusArchived).Find(&[]projectmodel.Project{}).RowsAffected != 0 {
		t.Error("the project was archived")
	}

	m := wpOK(t, backend, "project", "addMilestone", map[string]any{"projectId": launch, "name": "GA", "targetDate": "2027-03-01"})
	if m["name"] != "GA" || m["targetDate"] != "2027-03-01" {
		t.Errorf("milestone = %v", m)
	}
	m = wpOK(t, backend, "project", "updateMilestone", map[string]any{"projectId": launch, "milestoneId": m["id"], "version": 1, "name": "GA 1", "sortOrder": 0.5})
	if m["name"] != "GA 1" || m["sortOrder"] != 0.5 {
		t.Errorf("milestone = %v", m)
	}
	wpRefused(t, backend, "project", "updateMilestone", map[string]any{"projectId": launch, "milestoneId": "!!", "version": 1}, `milestoneId "!!" is not an id`)
	wpRefused(t, backend, "project", "updateMilestone", map[string]any{"projectId": launch, "milestoneId": wpID(61), "version": 9, "name": "x"}, "(version now 1)")
	wpRefused(t, backend, "project", "addMilestone", map[string]any{"projectId": launch, "name": ""}, "milestone")

	// An archived project is read here, never changed or brought back.
	old := wpID(wpOld)
	wpOK(t, backend, "project", "get", map[string]any{"projectId": old})
	for _, c := range []struct {
		action  string
		payload map[string]any
	}{
		{"update", map[string]any{"projectId": old, "version": 1, "status": "ongoing"}},
		{"update", map[string]any{"projectId": old, "version": 1, "name": "Back"}},
		{"addMilestone", map[string]any{"projectId": old, "name": "Later"}},
		{"updateMilestone", map[string]any{"projectId": old, "milestoneId": wpID(61), "version": 1, "name": "x"}},
	} {
		wpRefused(t, backend, "project", c.action, c.payload, "this project is archived")
	}
	if g.db.Where("id = ? AND status = ? AND name <> ?", wpOld, projectmodel.ProjectStatusArchived, "Back").Find(&[]projectmodel.Project{}).RowsAffected != 1 {
		t.Error("the archived project changed")
	}
}

// Search reads only the workspace's open projects, an identifier included:
// another project's issue of the same team is not listed.
func TestWorkspaceIssues_SearchStaysInTheWorkspacesProjects(t *testing.T) {
	t.Parallel()
	g := newWorkspaceProjectsRig(t)
	backend := g.server(wpBackend)
	if got := wpIdentifiers(wpOK(t, backend, "issue", "search", map[string]any{"q": "login"})); !slices.Equal(got, []string{"ENG-9"}) {
		t.Errorf("search = %v, want only Launch's ENG-9", got)
	}
	for _, q := range []string{"ENG-8", "OPS-1", "WEB-1"} {
		if got := wpIdentifiers(wpOK(t, backend, "issue", "search", map[string]any{"q": q})); len(got) != 0 {
			t.Errorf("search %s = %v, want none", q, got)
		}
	}
	if got := wpIdentifiers(wpOK(t, backend, "issue", "search", map[string]any{"q": "ENG-9"})); !slices.Equal(got, []string{"ENG-9"}) {
		t.Errorf("search ENG-9 = %v", got)
	}
	if got := wpIdentifiers(wpOK(t, backend, "issue", "search", map[string]any{"projectId": wpID(wpLaunch)})); !slices.Equal(got, []string{"ENG-9"}) {
		t.Errorf("search Launch = %v", got)
	}
	wpRefused(t, backend, "issue", "search", map[string]any{"projectId": wpID(wpOld)}, "search never lists the issues of an archived project")
	wpRefused(t, backend, "issue", "search", map[string]any{"projectId": wpID(wpOther)}, "not found")
	wpRefused(t, backend, "issue", "search", map[string]any{"projectId": "!!"}, `projectId "!!" is not an id`)
	wpRefused(t, backend, "issue", "search", map[string]any{"status": "nope"}, "a filter is not valid")

	both := g.server(wpBoth)
	wpRefused(t, both, "issue", "search", map[string]any{"q": "login"}, "this workspace works on projects of 2 teams: send projectId, one of Launch ("+wpID(wpLaunch)+"), Site ("+wpID(wpSite)+")")
	if got := wpIdentifiers(wpOK(t, both, "issue", "search", map[string]any{"q": "WEB-1"})); !slices.Equal(got, []string{"WEB-1"}) {
		t.Errorf("both: search WEB-1 = %v", got)
	}
	if got := wpIdentifiers(wpOK(t, both, "issue", "search", map[string]any{"projectId": wpID(wpSite)})); !slices.Equal(got, []string{"WEB-1"}) {
		t.Errorf("both: search Site = %v", got)
	}

	wpRefused(t, g.server(wpOldOnly), "issue", "search", map[string]any{}, "every project of this workspace is archived")
	wpRefused(t, g.server(wpLone), "issue", "search", map[string]any{}, "shared with no team")
	wpRefused(t, g.server(wpBare), "issue", "search", map[string]any{}, "this workspace is on no project")
	g.db.Exec("DROP TABLE addon_projects_project_workspaces")
	wpRefused(t, backend, "issue", "search", map[string]any{}, "addon_projects_project_workspaces")
}

// get and search carry the read-only blocker fields REST gives, and search
// takes the blocked filter; a blocker in a project the workspace is not on
// keeps its identifier and status but not its title. There is no write.
func TestWorkspaceIssues_BlockersAreReadOnly(t *testing.T) {
	t.Parallel()
	g := newWorkspaceProjectsRig(t)
	for _, row := range []any{
		&projectmodel.Issue{ID: 46, TeamID: wpCore, Number: 10, ProjectID: wpLaunch, Title: "Launch signup", TitleKey: "launch signup", Status: projectmodel.IssueStatusBacklog, Version: 1, CreatorUserID: wpAlice, SortOrder: 4},
		&projectmodel.IssueBlocker{IssueID: 44, BlockerID: 46, TeamID: wpCore, CreatedAt: wpT0}, // ENG-9 waits on ENG-10
		&projectmodel.IssueBlocker{IssueID: 44, BlockerID: 43, TeamID: wpCore, CreatedAt: wpT0}, // and on Other's ENG-8
	} {
		if err := g.db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	backend := g.server(wpBackend)
	got := wpOK(t, backend, "issue", "get", map[string]any{"issueId": "ENG-9"})
	by, _ := got["blockedBy"].([]any)
	titles := map[string]any{}
	for _, b := range by {
		m := b.(map[string]any)
		titles[m["identifier"].(string)] = m["title"]
		if m["status"] != "backlog" {
			t.Errorf("blocker %v: status %v", m["identifier"], m["status"])
		}
	}
	if len(by) != 2 || titles["ENG-10"] != "Launch signup" || titles["ENG-8"] != "" {
		t.Errorf("get ENG-9 blockedBy = %v, want ENG-10 titled and ENG-8 untitled", by)
	}
	blocks := wpOK(t, backend, "issue", "get", map[string]any{"issueId": "ENG-10"})["blocks"].([]any)
	if len(blocks) != 1 || blocks[0].(map[string]any)["identifier"] != "ENG-9" || blocks[0].(map[string]any)["title"] != "Launch login" {
		t.Errorf("get ENG-10 blocks = %v", blocks)
	}

	page := wpOK(t, backend, "issue", "search", map[string]any{"blocked": true})
	if got := wpIdentifiers(page); !slices.Equal(got, []string{"ENG-9"}) {
		t.Fatalf("search blocked = %v, want ENG-9", got)
	}
	row := page["issues"].([]any)[0].(map[string]any)
	if row["blockedByOpen"] != float64(2) || !slices.Equal(row["openBlockers"].([]any), []any{"ENG-8", "ENG-10"}) {
		t.Errorf("row = blockedByOpen %v, openBlockers %v", row["blockedByOpen"], row["openBlockers"])
	}
	if got := wpIdentifiers(wpOK(t, backend, "issue", "search", map[string]any{"blocked": false})); !slices.Equal(got, []string{"ENG-10"}) {
		t.Errorf("search not blocked = %v, want ENG-10", got)
	}
	if action(g.tools, "issue", "addBlocker") != nil {
		t.Error("the issue tool adds blockers")
	}
}

// get reads an issue of the workspace's projects, by id or identifier, an
// archived project's included; any other is not found.
func TestWorkspaceIssues_GetReadsOnlyTheWorkspacesIssues(t *testing.T) {
	t.Parallel()
	g := newWorkspaceProjectsRig(t)
	backend := g.server(wpBackend)
	for _, ref := range []string{"ENG-9", wpID(44)} {
		if got := wpOK(t, backend, "issue", "get", map[string]any{"issueId": ref}); got["issue"].(map[string]any)["identifier"] != "ENG-9" {
			t.Errorf("get %s = %v", ref, got)
		}
	}
	wpOK(t, backend, "issue", "get", map[string]any{"issueId": "ENG-7"}) // archived project
	for _, ref := range []string{"ENG-8", wpID(43), "OPS-1", wpID(42), "WEB-1", wpID(45), "ENG-99"} {
		wpRefused(t, backend, "issue", "get", map[string]any{"issueId": ref}, "not found")
	}
	wpRefused(t, backend, "issue", "get", map[string]any{"issueId": "!!"}, "neither an issue's id nor an identifier")
	wpRefused(t, g.server(wpLone), "issue", "get", map[string]any{"issueId": "ENG-9"}, "shared with no team")
	// The fork reads its parent's.
	wpOK(t, g.server(wpFork), "issue", "get", map[string]any{"issueId": "ENG-9"})
	// A workspace in two teams finds an id in either.
	wpOK(t, g.server(wpBoth), "issue", "get", map[string]any{"issueId": wpID(45)})
	g.db.Exec("DROP TABLE addon_projects_issue_activities")
	g.db.Exec("DROP TABLE addon_projects_issues")
	wpRefused(t, backend, "issue", "get", map[string]any{"issueId": "ENG-9"}, "addon_projects_issues")
}

// Two of the workspace's teams sharing a key cannot tell an identifier's
// team: the id is asked for.
func TestWorkspaceIssues_AKeyTwoTeamsShareIsRefused(t *testing.T) {
	t.Parallel()
	g := newWorkspaceProjectsRig(t)
	g.db.Exec("UPDATE addon_projects_team_keys SET issue_key = 'ENG' WHERE team_id = ?", wpWeb)
	both := g.server(wpBoth)
	wpRefused(t, both, "issue", "get", map[string]any{"issueId": "ENG-1"}, "the key ENG is used by more than one team this workspace works with")
	wpRefused(t, both, "issue", "search", map[string]any{"q": "ENG-1"}, "the key ENG is used by more than one team")
}

// create files in the project named, else the project of the task's issue,
// else the workspace's only open project.
func TestWorkspaceIssues_CreateFindsItsProject(t *testing.T) {
	t.Parallel()
	g := newWorkspaceProjectsRig(t)
	backend := g.server(wpBackend)
	d := wpOK(t, backend, "issue", "create", map[string]any{"title": "No project named"})
	iss := d["issue"].(map[string]any)
	if iss["projectId"] != wpID(wpLaunch) || iss["identifier"] != "ENG-10" {
		t.Errorf("created %v, want ENG-10 in Launch, the only open project", iss)
	}
	sub := wpOK(t, backend, "issue", "create", map[string]any{"title": "Sub", "parentId": iss["id"], "projectId": wpID(wpLaunch)})["issue"].(map[string]any)
	if sub["parentId"] != iss["id"] {
		t.Errorf("sub-issue = %v", sub)
	}
	wpRefused(t, backend, "issue", "create", map[string]any{"title": "x", "projectId": wpID(wpOther)}, "not found")
	wpRefused(t, backend, "issue", "create", map[string]any{"title": "x", "projectId": wpID(wpOld)}, "archived")
	wpRefused(t, backend, "issue", "create", map[string]any{"title": "x", "assigneeUserId": "!!"}, "are ids")

	// Two projects: the task's issue says which.
	both := g.server(wpBoth)
	wpRefused(t, both, "issue", "create", map[string]any{"title": "x"}, "this workspace works on 2 projects: send projectId, one of Launch")
	for _, row := range []any{
		&projectmodel.IssueTask{TaskID: 92, IssueID: 45, CreatedAt: wpT0},
		&projectmodel.IssueTask{TaskID: 93, IssueID: 43, CreatedAt: wpT0},
	} {
		if err := g.db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	if got := wpOK(t, both.inTask(92), "issue", "create", map[string]any{"title": "On the site"})["issue"].(map[string]any); got["projectId"] != wpID(wpSite) {
		t.Errorf("created in %v, want the task's issue's project", got["projectId"])
	}
	// A task's issue the workspace cannot read is not found.
	wpRefused(t, both.inTask(93), "issue", "create", map[string]any{"title": "x"}, "not found")
	// A task on no issue leaves it to the workspace's projects.
	wpRefused(t, both.inTask(94), "issue", "create", map[string]any{"title": "x"}, "send projectId")
	g.shares.taskErr = errors.New("tasks down")
	wpRefused(t, both.inTask(92), "issue", "create", map[string]any{"title": "x"}, "tasks down")
	g.shares.taskErr = nil

	wpRefused(t, g.server(wpOldOnly), "issue", "create", map[string]any{"title": "x"}, "every project of this workspace is archived")
	wpRefused(t, g.server(wpLone), "issue", "create", map[string]any{"title": "x"}, "shared with no team")
	wpRefused(t, g.server(wpBare), "issue", "create", map[string]any{"title": "x"}, "this workspace is on no project")
	g.limiter.issues = 0
	wpRefused(t, backend, "issue", "create", map[string]any{"title": "x"}, "too many")
	g.db.Exec("DROP TABLE addon_projects_project_workspaces")
	wpRefused(t, both, "issue", "create", map[string]any{"title": "x"}, "addon_projects_project_workspaces")
}

// update changes the fields sent; the status is refused while a task is
// open on the issue, and an issue never moves.
func TestWorkspaceIssues_UpdateRefusesTheStatusOfAnIssueWithAnOpenTask(t *testing.T) {
	t.Parallel()
	g := newWorkspaceProjectsRig(t)
	backend := g.server(wpBackend)
	wpRefused(t, backend, "issue", "update", map[string]any{"issueId": "ENG-9", "version": 1, "status": "completed"}, "a task is working on the issue: its status follows the task")
	got := wpOK(t, backend, "issue", "update", map[string]any{"issueId": "ENG-9", "version": 1, "priority": "high", "assigneeUserId": wpID(wpBob)})
	if got["priority"] != "high" || got["version"] != float64(2) {
		t.Errorf("updated %v", got)
	}
	wpRefused(t, backend, "issue", "update", map[string]any{"issueId": "ENG-9", "version": 1, "title": "x"}, "version now 2")
	wpRefused(t, backend, "issue", "update", map[string]any{"issueId": "ENG-9", "version": 2, "projectId": wpID(wpOld)}, `unknown field "projectId"`)
	wpRefused(t, backend, "issue", "update", map[string]any{"issueId": "ENG-9", "version": 2, "parentId": "!!"}, "are ids")
	wpRefused(t, backend, "issue", "update", map[string]any{"issueId": "ENG-8", "version": 1, "title": "x"}, "not found")
	g.db.Exec("UPDATE tasks SET status = 'completed' WHERE id = 91")
	if got := wpOK(t, backend, "issue", "update", map[string]any{"issueId": "ENG-9", "version": 2, "status": "completed"}); got["status"] != "completed" {
		t.Errorf("status = %v", got["status"])
	}
}

// A write runs in the call's context, which AgentRQ makes the agent's: the
// issue's history and the project name the workspace and the agent.
func TestWorkspaceIssues_HistoryNamesTheAgentAndTheWorkspace(t *testing.T) {
	t.Parallel()
	g := newWorkspaceProjectsRig(t)
	backend := g.server(wpBackend)
	wpOK(t, backend, "issue", "create", map[string]any{"title": "Filed by the agent"})
	var rows []projectmodel.IssueActivity
	g.db.Joins("JOIN addon_projects_issues ON addon_projects_issues.id = addon_projects_issue_activities.issue_id").
		Where("addon_projects_issues.title = ?", "Filed by the agent").Find(&rows)
	if len(rows) == 0 {
		t.Fatal("no history")
	}
	for _, r := range rows {
		if r.ByWorkspaceID != wpBackend || r.AgentID != wpAgent || r.ActorUserID != wpAlice {
			t.Errorf("history row %+v, want Alice's agent %d in backend", r, wpAgent)
		}
	}
	wpOK(t, backend, "project", "create", map[string]any{"name": "Agent's"})
	var p projectmodel.Project
	g.db.Where("name = ?", "Agent's").First(&p)
	if p.CreatedByWorkspaceID != wpBackend {
		t.Errorf("project created by workspace %d", p.CreatedByWorkspaceID)
	}
}

// The tools are project and issue, their reads marked as such, adding but
// never replacing what is there; workspace get tells of team projects.
func TestWorkspaceProjects_ToolsAreListedWithTheirHints(t *testing.T) {
	t.Parallel()
	g := newWorkspaceProjectsRig(t)
	want := map[string]string{"project": "This workspace's team projects", "issue": "Issues of this workspace's projects"}
	if len(g.tools) != len(want) {
		t.Fatalf("tools = %d, want %d", len(g.tools), len(want))
	}
	// A change says whose it is: anyone's, so that an agent of an account
	// several people work in makes it too, or, marked OwnAccountOnly, the
	// account's own person's. A new one is listed here or marked.
	anyones := map[string]bool{
		"project.create": true, "project.update": true, "project.addMilestone": true, "project.updateMilestone": true,
		"issue.create": true, "issue.update": true,
	}
	for _, tool := range g.tools {
		for _, a := range tool.Actions {
			if name := tool.Name + "." + a.Name; !a.Reads && a.OwnAccountOnly == anyones[name] {
				t.Errorf("%s: list it as anyone's here, or mark it OwnAccountOnly", name)
			}
		}
		if tool.Title != want[tool.Name] || tool.Overwrites || tool.Summary == "" || tool.Setup != "" || !strings.HasPrefix(tool.Reference, "# "+tool.Name+"\n") {
			t.Errorf("tool %+v", tool)
		}
		for _, a := range tool.Actions {
			if reads := a.Name == "get" || a.Name == "search"; a.Reads != reads {
				t.Errorf("%s.%s reads = %v", tool.Name, a.Name, a.Reads)
			}
			if a.Summary == "" || !json.Valid([]byte(a.Example)) {
				t.Errorf("%s.%s summary %q, example %q", tool.Name, a.Name, a.Summary, a.Example)
			}
		}
	}
	if !strings.Contains(g.get.Summary, "team projects") {
		t.Errorf("get summary = %q", g.get.Summary)
	}
}

// A failed read answers its error, after access is settled.
func TestWorkspaceProjects_AFailedReadIsAnswered(t *testing.T) {
	t.Parallel()
	g := newWorkspaceProjectsRig(t)
	backend := g.server(wpBackend)
	g.db.Exec("DROP TABLE addon_projects_issues")
	wpRefused(t, backend, "project", "get", map[string]any{"projectId": wpID(wpLaunch)}, "addon_projects_issues")
	wpRefused(t, backend, "issue", "search", map[string]any{}, "addon_projects_issues")
	g.db.Exec("DROP TABLE addon_projects_project_workspaces")
	wpRefused(t, backend, "issue", "get", map[string]any{"issueId": "ENG-9"}, "addon_projects_project_workspaces")
}

// growingReach answers the workspace's projects without one the first
// time, and with it after: a teammate adds the workspace to it meanwhile.
type growingReach struct {
	TeamProjects
	calls int
	added int64
}

func (g *growingReach) WorkspaceProjects(ctx context.Context, userID, workspaceID int64, milestones bool) ([]projectentity.WorkspaceProject, error) {
	out, err := g.TeamProjects.WorkspaceProjects(ctx, userID, workspaceID, milestones)
	if g.calls++; g.calls == 1 {
		out = slices.DeleteFunc(out, func(p projectentity.WorkspaceProject) bool { return p.Project.ID == g.added })
	}
	return out, err
}

// A search answers from the one list of projects it read: a project the
// workspace is put on while the call runs is not found, never a crash.
func TestWorkspaceIssues_SearchReadsTheWorkspacesProjectsOnce(t *testing.T) {
	t.Parallel()
	g := newWorkspaceProjectsRig(t)
	parts := g.parts
	parts.Workspace = reach.NewWorkspace(&growingReach{TeamProjects: g.parts.Projects, added: wpLaunch}, g.parts.Issues.(reach.WorkspaceIssues), g.shares)
	g.setParts(parts)
	wpRefused(t, g.server(wpBackend), "issue", "search", map[string]any{"projectId": wpID(wpLaunch)}, "not found")
}

// The tools and their references say when to use them: work on an issue
// goes through its task, an issue is filed for a finding outside the task
// after a search, one per finding, and projects and milestones are made
// only when a task asks. None asks for the team's version.
func TestWorkspaceProjects_TheToolsSayWhenToUseThem(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ where, text, says string }{
		{"the issue tool", IssueToolDescription, "through the task on it"},
		{"the issue tool", IssueToolDescription, "a finding outside your task: search for it first, and file one issue per finding"},
		{"issue.md", issueReference, "through the task on it"},
		{"issue.md", issueReference, "a finding outside your task, after a `search` finds none like it: one issue per finding"},
		{"the project tool", ProjectToolDescription, "only when your task asks for one"},
		{"project.md", projectReference, "only when your task asks for one"},
	} {
		if !strings.Contains(c.text, c.says) {
			t.Errorf("%s does not say %q", c.where, c.says)
		}
	}
	for _, d := range []string{ProjectToolDescription, IssueToolDescription, projectReference, issueReference} {
		if len(d) >= 4096 {
			t.Errorf("a description is %d bytes: %q", len(d), d)
		}
		if strings.Contains(d, "teamVersion") || strings.Contains(d, "ommercial edition") {
			t.Errorf("a description tells of what is gone: %q", d)
		}
	}
	for _, d := range []string{ProjectToolDescription, IssueToolDescription} {
		if len(d) >= 2048 {
			t.Errorf("a description is %d bytes, over 2 KB: %q", len(d), d)
		}
	}
}

// The workspace skill's copies in the pinned agentrq: its plugins' and the
// server's own.
var workspaceSkills = []string{
	"plugins/claude/agentrq-workspace/skills/agentrq-workspace",
	"plugins/cursor/agentrq-workspace/skills/agentrq-workspace",
	"backend/internal/controller/mcp/skills/agentrq",
}

// The plugins agentrq publishes teach agents these tools from a copy of
// their references, under references/pro/, which must stay the tools' own
// word for word. Before the pinned agentrq has any copy, there is nothing to
// hold.
func TestPluginsCopyTheReferences(t *testing.T) {
	refs := map[string]string{"project.md": projectReference, "issue.md": issueReference}
	var found, want int
	for _, dir := range workspaceSkills {
		for name, ref := range refs {
			want++
			b, err := os.ReadFile(filepath.Join("../../../agentrq", dir, "references/pro", name))
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			found++
			if err != nil || string(b) != ref {
				t.Errorf("%s/references/pro/%s is not the tool's reference (%v): copy projects/internal/workspacetools/references/%s there", dir, name, err, name)
			}
		}
	}
	if found == 0 {
		t.Skip("the pinned agentrq's plugins have no copy of the references yet")
	}
	if found != want {
		t.Errorf("%d of the %d references are copied into the workspace skills", found, want)
	}
}

// A project id that is not one is refused by a write too.
func TestWorkspaceProjects_AProjectIDThatIsNotOne(t *testing.T) {
	t.Parallel()
	g := newWorkspaceProjectsRig(t)
	backend := g.server(wpBackend)
	wpRefused(t, backend, "project", "update", map[string]any{"projectId": "!", "version": 1}, `projectId "!" is not an id`)
	wpRefused(t, backend, "issue", "create", map[string]any{"projectId": "!", "title": "x"}, `projectId "!" is not an id`)
}
