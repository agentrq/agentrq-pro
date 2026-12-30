// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package project

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/golang/mock/gomock"
	"github.com/mustafaturan/monoflake"
	"github.com/rs/zerolog"
	zlog "github.com/rs/zerolog/log"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/agentrq/agentrq-pro/internal/columns/columnstest"
	"github.com/agentrq/agentrq-pro/internal/people/peopletest"
	"github.com/agentrq/agentrq-pro/projects/internal/coredb"
	"github.com/agentrq/agentrq-pro/projects/internal/coremodel"
	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq-pro/projects/internal/projectevent"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq-pro/projects/internal/projectrepo"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq-pro/teams/teamtest"
	"github.com/agentrq/agentrq/backend/addon"
)

// Alice and Bob are in team 1; Carol is in no team.
const (
	alice, bob, carol = int64(1), int64(2), int64(3)
	backend           = int64(100) // Alice's, shared with team 1 with its tasks
	plan              = int64(7)   // Alice's Pano doc
	origin            = "https://agentrq.example"
	// homeOrigin is this server's too: its home region answers at both.
	homeOrigin = "https://us.agentrq.example"
)

var t0 = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

var errDB = errors.New("database unavailable")

func sequence() func() int64 {
	var n atomic.Int64
	return func() int64 { return 1000 + n.Add(1) }
}

type callerKey struct{}

// withCaller is ctx made by c, as AgentRQ's Host.Caller reads it.
func withCaller(ctx context.Context, c addon.Caller) context.Context {
	return context.WithValue(ctx, callerKey{}, c)
}

func caller(ctx context.Context) addon.Caller {
	c, _ := ctx.Value(callerKey{}).(addon.Caller)
	return c
}

// resourceNames name what an event is to, in take's lines.
var resourceNames = map[projectevent.Resource]string{
	projectevent.ResourceTeam: "team", projectevent.ResourceTeamProject: "team_project", projectevent.ResourceTeamIssue: "team_issue",
}

// events records what was published.
type events struct {
	mu   sync.Mutex
	seen []projectevent.Event
}

func (e *events) Publish(_ context.Context, ev projectevent.Event) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.seen = append(e.seen, ev)
}

// take is what was published since the last take, one line each:
// "action resource:id actor".
func (e *events) take() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := []string{}
	for _, ev := range e.seen {
		out = append(out, fmt.Sprintf("%s %s:%d %s", ev.Action, resourceNames[ev.Resource], ev.ResourceID, ev.Actor))
	}
	e.seen = nil
	return out
}

// limiter lets n projects through, then none.
type limiter struct{ n int }

func (l *limiter) AllowProject(int64) bool { l.n--; return l.n >= 0 }

func caps() Caps {
	return Caps{MaxProjectsPerTeam: 10, MaxActiveProjectsPerTeam: 5, MaxIssuesPerProject: 100, MaxMilestonesPerProject: 3,
		MaxLinksPerProject: 4, MaxWorkspacesPerProject: 2, MaxLinksPerIssue: 7}
}

type fixture struct {
	ctx    context.Context
	db     *gorm.DB
	c      Controller
	events *events
}

// template is a SQLite file with AgentRQ's tables, as addontest makes
// them, and the add-on's, made once: each test opens a copy.
var template = sync.OnceValues(func() ([]byte, error) {
	dir, err := os.MkdirTemp("", "projects")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "t.db")
	db, err := columnstest.Open(sqlite.Open("file:"+path), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		return nil, err
	}
	if err = teamtest.Migrate(db); err == nil {
		err = db.AutoMigrate(projectmodel.Models()...)
	}
	if sqlDB, derr := db.DB(); derr == nil {
		_ = sqlDB.Close()
	}
	if err != nil {
		return nil, err
	}
	return os.ReadFile(path)
})

// openDB is a fresh copy of the template.
func openDB(t *testing.T) *gorm.DB {
	t.Helper()
	b, err := template()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "p.db")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := columnstest.Open(sqlite.Open("file:"+path+"?_pragma=busy_timeout(5000)"), &gorm.Config{TranslateError: true, Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	return db
}

// accounts are the server's.
var accounts = peopletest.Users(addon.User{ID: alice, Email: "a@x.io", Name: "Alice", Picture: "a.png"},
	addon.User{ID: bob, Email: "b@x.io", Name: "Bob"}, addon.User{ID: carol, Email: "c@x.io", Name: "Carol"})

// newFixture is team 1 with no issue key, its members, Alice's shared
// workspace and her doc, behind a controller with caps().
func newFixture(t *testing.T) *fixture {
	t.Helper()
	db := openDB(t)
	for _, row := range []any{
		&teammodel.Team{ID: 1, Name: "core", Version: 1, CreatedAt: t0},
		&teammodel.TeamMember{ID: 1, TeamID: 1, UserID: alice},
		&teammodel.TeamMember{ID: 2, TeamID: 1, UserID: bob},
		&coremodel.Workspace{ID: backend, UserID: alice, Name: "backend"},
		&teammodel.TeamWorkspace{ID: 50, TeamID: 1, Name: "Backend", NameKey: "backend"},
		&teammodel.WorkspaceShare{ID: 1, TeamID: 1, WorkspaceID: backend, UserID: alice, TeamWorkspaceID: 50},
		&coremodel.PanoDoc{ID: plan, UserID: alice, Title: "plan", ExpiresAt: t0.Add(time.Hour)},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	ev := &events{}
	repo := projectrepo.New(func(context.Context) *gorm.DB { return db }, caller)
	c := New(Params{Repository: repo, NextID: sequence(), Events: ev, Caller: caller, Limiter: &limiter{n: 100},
		Caps: caps(), Users: accounts, Origin: origin + "/", Origins: []string{origin, homeOrigin}, Now: func() time.Time { return t0 }})
	return &fixture{ctx: context.Background(), db: db, c: c, events: ev}
}

func ptr[T any](v T) *T { return &v }

// teamErr reports whether err is a TeamError of kind whose message holds
// want.
func teamErr(err error, kind projectentity.TeamErrorKind, want string) bool {
	var te *projectentity.TeamError
	return errors.As(err, &te) && te.Kind == kind && strings.Contains(te.Message, want)
}

// create makes a project in team 1 as Alice, setting the key ENG if the team
// has none.
func (f *fixture) create(t *testing.T, name, status string) projectentity.ProjectDetail {
	t.Helper()
	var key string
	if k, err := f.c.IssueKey(f.ctx, alice, 1); err != nil || k == "" {
		key = "ENG"
	}
	d, err := f.c.CreateProject(f.ctx, projectentity.CreateProjectRequest{UserID: alice, TeamID: 1, IssueKey: key,
		Fields: projectentity.ProjectFields{Name: ptr(name), Status: ptr(status)}})
	if err != nil {
		t.Fatalf("create %s: %v", name, err)
	}
	return d
}

func TestProjectRefusalsFromTheRepository(t *testing.T) {
	other := errors.New("other")
	for _, c := range []struct {
		in   error
		kind projectentity.TeamErrorKind
		want string
	}{
		{&projectrepo.ProjectCapReached{Cap: projectrepo.CapProjects, Limit: 3}, projectentity.TeamThrottled, "this team has reached its limit of 3 projects: delete one first"},
		{&projectrepo.ProjectCapReached{Cap: projectrepo.CapActiveProjects, Limit: 2}, projectentity.TeamThrottled, "this team has reached its limit of 2 active projects: complete or archive one first"},
		{&projectrepo.ProjectCapReached{Cap: projectrepo.CapActiveProjects, Limit: 1}, projectentity.TeamThrottled, "limit of 1 active project:"},
		{&projectrepo.ProjectCapReached{Cap: projectrepo.CapProjectMilestones, Limit: 4}, projectentity.TeamThrottled, "this project has reached its limit of 4 milestones: delete one first"},
		{&projectrepo.ProjectCapReached{Cap: projectrepo.CapProjectLinks, Limit: 5}, projectentity.TeamThrottled, "this project has reached its limit of 5 links: remove one first"},
		{&projectrepo.ProjectCapReached{Cap: projectrepo.CapProjectLinks, Limit: 1}, projectentity.TeamThrottled, "limit of 1 link:"},
		{&projectrepo.ProjectCapReached{Cap: projectrepo.CapProjectWorkspaces, Limit: 6}, projectentity.TeamThrottled, "this project has reached its limit of 6 workspaces: take one off it first"},
		{projectrepo.ErrNoIssueKey, projectentity.TeamInvalid, "issue key first"},
		{projectrepo.ErrIssueKeySet, projectentity.TeamConflict, "never changes"},
		{projectrepo.ErrLeadNotMember, projectentity.TeamInvalid, "lead is a member"},
		{projectrepo.ErrProjectLinkExists, projectentity.TeamConflict, "has this link already"},
		{projectrepo.ErrWorkspaceTasksHidden, projectentity.TeamInvalid, "tasks visible"},
		{projectrepo.ErrProjectWorkspaceInUse, projectentity.TeamConflict, "unlink it from the issue first"},
	} {
		if got := fromRepo(c.in); !teamErr(got, c.kind, c.want) {
			t.Errorf("fromRepo(%v) = %v, want a %v saying %q", c.in, got, c.kind, c.want)
		}
	}
	var ve *projectentity.TeamVersionError
	if got := fromRepo(&coredb.TeamVersionConflict{Current: 4, Of: "milestone"}); !errors.As(got, &ve) || ve.Version != 4 || ve.Of != "milestone" {
		t.Errorf("a conflict became %v", got)
	}
	if got := fromRepo(other); got != other {
		t.Errorf("another error became %v", got)
	}
}

func TestProjectFieldsAreChecked(t *testing.T) {
	f := newFixture(t)
	long := strings.Repeat("x", 129)
	for name, c := range map[string]struct {
		rq   projectentity.CreateProjectRequest
		want string
	}{
		"no name":            {projectentity.CreateProjectRequest{}, "needs a name"},
		"an empty name":      {projectentity.CreateProjectRequest{Fields: projectentity.ProjectFields{Name: ptr("  ")}}, "1 to 128 characters"},
		"a long name":        {projectentity.CreateProjectRequest{Fields: projectentity.ProjectFields{Name: ptr(long)}}, "1 to 128 characters"},
		"two lines":          {projectentity.CreateProjectRequest{Fields: projectentity.ProjectFields{Name: ptr("a\nb")}}, "one line"},
		"a bad key":          {projectentity.CreateProjectRequest{IssueKey: "eng", Fields: projectentity.ProjectFields{Name: ptr("a")}}, "3 capital letters"},
		"a short key":        {projectentity.CreateProjectRequest{IssueKey: "EN", Fields: projectentity.ProjectFields{Name: ptr("a")}}, "3 capital letters"},
		"a long summary":     {projectentity.CreateProjectRequest{Fields: projectentity.ProjectFields{Name: ptr("a"), Summary: ptr(strings.Repeat("s", 256))}}, "at most 255"},
		"a long description": {projectentity.CreateProjectRequest{Fields: projectentity.ProjectFields{Name: ptr("a"), Description: ptr(strings.Repeat("d", 64<<10+1))}}, "64 KiB"},
		"a NUL":              {projectentity.CreateProjectRequest{Fields: projectentity.ProjectFields{Name: ptr("a"), Description: ptr("a\x00b")}}, "NUL"},
		"a long icon":        {projectentity.CreateProjectRequest{Fields: projectentity.ProjectFields{Name: ptr("a"), Icon: ptr(strings.Repeat("i", 33))}}, "at most 32"},
		"a bad color":        {projectentity.CreateProjectRequest{Fields: projectentity.ProjectFields{Name: ptr("a"), Color: ptr("green")}}, "color"},
		"a bad status":       {projectentity.CreateProjectRequest{Fields: projectentity.ProjectFields{Name: ptr("a"), Status: ptr("done")}}, "status"},
		"a bad priority":     {projectentity.CreateProjectRequest{Fields: projectentity.ProjectFields{Name: ptr("a"), Priority: ptr("p1")}}, "priority"},
		"a bad start":        {projectentity.CreateProjectRequest{Fields: projectentity.ProjectFields{Name: ptr("a"), StartDate: ptr("tomorrow")}}, "start date is a calendar day"},
		"a bad target":       {projectentity.CreateProjectRequest{Fields: projectentity.ProjectFields{Name: ptr("a"), TargetDate: ptr("2027-13-01")}}, "target date is a calendar day"},
	} {
		c.rq.UserID, c.rq.TeamID = alice, 1
		if _, err := f.c.CreateProject(f.ctx, c.rq); !teamErr(err, projectentity.TeamInvalid, c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
	p := f.create(t, "P", "ongoing")
	ref := projectentity.ProjectRef{UserID: alice, TeamID: 1, ProjectID: p.Project.ID}
	if _, err := f.c.UpdateProject(f.ctx, projectentity.UpdateProjectRequest{UserID: alice, TeamID: 1, ProjectID: p.Project.ID, Fields: projectentity.ProjectFields{Name: ptr("x")}}); !teamErr(err, projectentity.TeamInvalid, "version") {
		t.Errorf("an update with no version: %v", err)
	}
	if _, err := f.c.UpdateProject(f.ctx, projectentity.UpdateProjectRequest{UserID: alice, TeamID: 1, ProjectID: p.Project.ID, Version: 1}); !teamErr(err, projectentity.TeamInvalid, "sets nothing") {
		t.Errorf("an update setting nothing: %v", err)
	}
	if _, err := f.c.UpdateProject(f.ctx, projectentity.UpdateProjectRequest{UserID: alice, TeamID: 1, ProjectID: p.Project.ID, Version: 1, Fields: projectentity.ProjectFields{Color: ptr("x")}}); !teamErr(err, projectentity.TeamInvalid, "color") {
		t.Errorf("an update with a bad color: %v", err)
	}
	if err := f.c.DeleteProject(f.ctx, ref); !teamErr(err, projectentity.TeamInvalid, "version") {
		t.Errorf("a delete with no version: %v", err)
	}
	for name, c := range map[string]struct {
		f    projectentity.MilestoneFields
		want string
	}{
		"no name":            {projectentity.MilestoneFields{}, "needs a name"},
		"an empty name":      {projectentity.MilestoneFields{Name: ptr("")}, "1 to 128"},
		"a long description": {projectentity.MilestoneFields{Name: ptr("m"), Description: ptr(strings.Repeat("d", 64<<10+1))}, "64 KiB"},
		"a NUL":              {projectentity.MilestoneFields{Name: ptr("m"), Description: ptr("a\x00b")}, "NUL"},
		"a bad date":         {projectentity.MilestoneFields{Name: ptr("m"), TargetDate: ptr("soon")}, "calendar day"},
	} {
		if _, err := f.c.CreateMilestone(f.ctx, ref, c.f); !teamErr(err, projectentity.TeamInvalid, c.want) {
			t.Errorf("milestone %s: %v, want %q", name, err, c.want)
		}
	}
	if _, err := f.c.UpdateMilestone(f.ctx, ref, projectentity.MilestoneFields{Name: ptr("m")}); !teamErr(err, projectentity.TeamInvalid, "version") {
		t.Errorf("a milestone update with no version: %v", err)
	}
	ref.Version = 1
	if _, err := f.c.UpdateMilestone(f.ctx, ref, projectentity.MilestoneFields{}); !teamErr(err, projectentity.TeamInvalid, "sets nothing") {
		t.Errorf("a milestone update setting nothing: %v", err)
	}
	if _, err := f.c.UpdateMilestone(f.ctx, ref, projectentity.MilestoneFields{Name: ptr("")}); !teamErr(err, projectentity.TeamInvalid, "1 to 128") {
		t.Errorf("a milestone update with no name: %v", err)
	}
	ref.Version = 0
	if err := f.c.DeleteMilestone(f.ctx, ref); !teamErr(err, projectentity.TeamInvalid, "version") {
		t.Errorf("a milestone delete with no version: %v", err)
	}
	for name, c := range map[string]struct {
		rq   projectentity.AddProjectLinkRequest
		want string
	}{
		"neither":               {projectentity.AddProjectLinkRequest{}, "a Pano doc or a URL"},
		"both":                  {projectentity.AddProjectLinkRequest{URL: "https://x.io", DocID: plan}, "a Pano doc or a URL"},
		"not http":              {projectentity.AddProjectLinkRequest{URL: "ftp://x.io/a"}, "http or https"},
		"a doc link with no id": {projectentity.AddProjectLinkRequest{URL: origin + "/pano/000"}, "names no Pano doc"},
		"a doc link past an id": {projectentity.AddProjectLinkRequest{URL: origin + "/pano/zzzzzzzzzzzzzzzzzzzz"}, "names no Pano doc"},
	} {
		c.rq.Ref = ref
		if _, err := f.c.AddLink(f.ctx, c.rq); !teamErr(err, projectentity.TeamInvalid, c.want) {
			t.Errorf("link %s: %v, want %q", name, err, c.want)
		}
	}
}

func TestProjectCreationIsThrottled(t *testing.T) {
	f := newFixture(t)
	f.c.(*controller).limiter = &limiter{n: 1}
	f.create(t, "first", "backlog")
	_, err := f.c.CreateProject(f.ctx, projectentity.CreateProjectRequest{UserID: alice, TeamID: 1, Fields: projectentity.ProjectFields{Name: ptr("second")}})
	if !teamErr(err, projectentity.TeamThrottled, "too many projects") {
		t.Errorf("a creation past the rate returned %v", err)
	}
}

func TestProjectLifecycle(t *testing.T) {
	f := newFixture(t)
	// An agent of Alice's workspace creates the first project, setting the
	// team's key.
	agent := withCaller(f.ctx, addon.Caller{Origin: "mcp", WorkspaceID: backend})
	d, err := f.c.CreateProject(agent, projectentity.CreateProjectRequest{UserID: alice, TeamID: 1, IssueKey: "ENG", Fields: projectentity.ProjectFields{
		Name: ptr(" Launch "), Summary: ptr("ship it"), Description: ptr("# Plan"), Icon: ptr("🚀"), Color: ptr("blue"),
		Priority: ptr("high"), LeadUserID: ptr(bob), StartDate: ptr("2027-01-04"), TargetDate: ptr("2027-02-01"),
	}})
	if err != nil {
		t.Fatal(err)
	}
	p := d.Project
	if p.Name != "Launch" || p.Status != projectentity.ProjectStatusBacklog || p.Color != projectentity.ProjectColorBlue || p.Priority != projectentity.IssuePriorityHigh ||
		p.Lead == nil || p.Lead.Name != "Bob" || p.StartDate != "2027-01-04" || p.TargetDate != "2027-02-01" || p.CreatedByWorkspaceID != backend ||
		p.Description != "# Plan" {
		t.Errorf("created %+v", p)
	}
	if k, err := f.c.IssueKey(f.ctx, bob, 1); err != nil || k != "ENG" {
		t.Errorf("the team's key = %q, %v", k, err)
	}
	if d.Caps != (projectentity.ProjectCaps{MaxMilestones: 3, MaxLinks: 4, MaxWorkspaces: 2, MaxIssues: 100, MaxLinksPerIssue: 7}) || len(d.Milestones)+len(d.Links)+len(d.Workspaces) != 0 {
		t.Errorf("the new project's parts: %+v", d)
	}
	if got := f.events.take(); fmt.Sprint(got) != fmt.Sprintf("[team_issue_key_set team:1 agent project_create team_project:%d agent]", p.ID) {
		t.Errorf("published %v", got)
	}

	// A second, by Alice; the key is set, so none is sent.
	f.create(t, "Docs", "completed")
	f.events.take()
	// The key the team has, sent again, changes nothing; another is refused.
	if _, err := f.c.CreateProject(f.ctx, projectentity.CreateProjectRequest{UserID: alice, TeamID: 1, IssueKey: "OPS",
		Fields: projectentity.ProjectFields{Name: ptr("Ops")}}); !teamErr(err, projectentity.TeamConflict, "never changes") {
		t.Errorf("another key: %v", err)
	}
	third, err := f.c.CreateProject(f.ctx, projectentity.CreateProjectRequest{UserID: alice, TeamID: 1, IssueKey: "ENG",
		Fields: projectentity.ProjectFields{Name: ptr("Third"), Status: ptr("archived")}})
	if err != nil {
		t.Fatalf("the key again: %v", err)
	}
	if got := f.events.take(); fmt.Sprint(got) != fmt.Sprintf("[project_create team_project:%d human]", third.Project.ID) {
		t.Errorf("the key again published %v", got)
	}
	if err := f.c.DeleteProject(f.ctx, projectentity.ProjectRef{UserID: alice, TeamID: 1, ProjectID: third.Project.ID, Version: 1}); err != nil {
		t.Fatal(err)
	}
	f.events.take()

	page, err := f.c.SearchProjects(f.ctx, projectentity.SearchProjectsRequest{UserID: bob, TeamID: 1, Limit: 1})
	if err != nil || len(page.Projects) != 1 || page.Projects[0].ID != p.ID || page.Projects[0].Description != "" || page.NextCursor != p.ID {
		t.Fatalf("the first page: %+v, %v", page, err)
	}
	if page.Caps != (projectentity.ProjectTeamCaps{MaxProjects: 10, MaxActiveProjects: 5, ProjectCount: 2, ActiveProjectCount: 1}) {
		t.Errorf("caps %+v", page.Caps)
	}
	page, err = f.c.SearchProjects(f.ctx, projectentity.SearchProjectsRequest{UserID: bob, TeamID: 1, Cursor: page.NextCursor, Q: " DOC "})
	if err != nil || len(page.Projects) != 1 || page.Projects[0].Name != "Docs" || page.NextCursor != 0 {
		t.Errorf("the next page: %+v, %v", page, err)
	}
	page, err = f.c.SearchProjects(f.ctx, projectentity.SearchProjectsRequest{UserID: bob, TeamID: 1, Limit: 500, Statuses: []projectentity.ProjectStatus{projectentity.ProjectStatusArchived}})
	if err != nil || len(page.Projects) != 0 {
		t.Errorf("archived: %+v, %v", page, err)
	}
	if _, err := f.c.SearchProjects(f.ctx, projectentity.SearchProjectsRequest{UserID: carol, TeamID: 1}); !errors.Is(err, coredb.ErrNotFound) {
		t.Errorf("a stranger's search: %v", err)
	}

	ref := projectentity.ProjectRef{UserID: bob, TeamID: 1, ProjectID: p.ID}
	up, err := f.c.UpdateProject(f.ctx, projectentity.UpdateProjectRequest{UserID: bob, TeamID: 1, ProjectID: p.ID, Version: 1, Fields: projectentity.ProjectFields{
		Status: ptr("ongoing"), LeadUserID: ptr(int64(0)), StartDate: ptr(""), SortOrder: ptr(0.5),
	}})
	if err != nil || up.Version != 2 || up.Status != projectentity.ProjectStatusOngoing || up.Lead != nil || up.StartDate != "" || up.SortOrder != 0.5 {
		t.Fatalf("UpdateProject = %+v, %v", up, err)
	}
	var ve *projectentity.TeamVersionError
	if _, err := f.c.UpdateProject(f.ctx, projectentity.UpdateProjectRequest{UserID: bob, TeamID: 1, ProjectID: p.ID, Version: 1, Fields: projectentity.ProjectFields{Name: ptr("x")}}); !errors.As(err, &ve) || ve.Version != 2 || ve.Of != "project" {
		t.Errorf("a stale update: %v", err)
	}

	m, err := f.c.CreateMilestone(f.ctx, ref, projectentity.MilestoneFields{Name: ptr("Beta"), Description: ptr("first"), TargetDate: ptr("2027-01-20")})
	if err != nil || m.Name != "Beta" || m.Description != "first" || m.TargetDate != "2027-01-20" || m.Version != 1 {
		t.Fatalf("CreateMilestone = %+v, %v", m, err)
	}
	mref := ref
	mref.ID, mref.Version = m.ID, 1
	if m, err = f.c.UpdateMilestone(f.ctx, mref, projectentity.MilestoneFields{Name: ptr("Beta 1"), Description: ptr(""), TargetDate: ptr(""), SortOrder: ptr(2.0)}); err != nil || m.Name != "Beta 1" || m.TargetDate != "" {
		t.Errorf("UpdateMilestone = %+v, %v", m, err)
	}
	if _, err := f.c.UpdateMilestone(f.ctx, mref, projectentity.MilestoneFields{Name: ptr("x")}); !errors.As(err, &ve) || ve.Of != "milestone" {
		t.Errorf("a stale milestone update: %v", err)
	}

	lref := projectentity.AddProjectLinkRequest{Ref: ref}
	pr := lref
	pr.URL = "https://github.com/agentrq/agentrq/pull/12/files"
	l, err := f.c.AddLink(f.ctx, pr)
	if err != nil || l.Kind != projectentity.LinkKindPullRequest || l.Provider != projectentity.LinkProviderGitHub || l.Title != "agentrq#12" || l.AddedBy.Name != "Bob" {
		t.Errorf("a pull request: %+v, %v", l, err)
	}
	pr.URL = "https://github.com/agentrq/agentrq/pull/12"
	if _, err := f.c.AddLink(f.ctx, pr); !teamErr(err, projectentity.TeamConflict, "already") {
		t.Errorf("the same pull request again: %v", err)
	}
	named := lref
	named.URL, named.Title = "https://example.com/spec", "  The \x00\x1b  spec  "
	if l, err := f.c.AddLink(f.ctx, named); err != nil || l.Kind != projectentity.LinkKindExternal || l.Provider != projectentity.LinkProviderOther || l.Title != "The spec" {
		t.Errorf("a named URL: %+v, %v", l, err)
	}
	f.events.take()
	// Alice links her doc by its link on this server: it is shared with the
	// team as it is.
	doc := projectentity.AddProjectLinkRequest{Ref: projectentity.ProjectRef{UserID: alice, TeamID: 1, ProjectID: p.ID}, URL: origin + "/pano/" + monoflake.ID(plan).String()}
	var logged bytes.Buffer
	oldLog := zlog.Logger
	zlog.Logger = zerolog.New(&logged)
	l, err = f.c.AddLink(f.ctx, doc)
	zlog.Logger = oldLog
	if err != nil || l.Kind != projectentity.LinkKindPano || l.DocID != plan || l.Title != "plan" || l.URL != "" {
		t.Fatalf("a doc by its link: %+v, %v", l, err)
	}
	// Sharing a doc is a person's choice, as AgentRQ's own share is: not audited.
	if s := logged.String(); strings.Contains(s, `"audit":1`) {
		t.Errorf("the share was audited: %s", s)
	}
	if got := f.events.take(); fmt.Sprint(got) != fmt.Sprintf("[project_link_add team_project:%d human]", p.ID) {
		t.Errorf("published %v", got)
	}
	doc.URL, doc.DocID = "", plan
	if _, err := f.c.AddLink(f.ctx, doc); !teamErr(err, projectentity.TeamConflict, "already") {
		t.Errorf("the doc by its id again: %v", err)
	}
	if _, err := f.c.AddLink(f.ctx, lref); !teamErr(err, projectentity.TeamInvalid, "") {
		t.Errorf("an empty link: %v", err)
	}
	many := lref
	many.URL, many.Title = "https://example.com/more", strings.Repeat("é", 300)
	if l, err := f.c.AddLink(f.ctx, many); err != nil || len([]rune(l.Title)) != 255 {
		t.Errorf("a long title: %d characters, %v", len([]rune(l.Title)), err)
	}
	many.URL = "https://example.com/most"
	if _, err := f.c.AddLink(f.ctx, many); !teamErr(err, projectentity.TeamThrottled, "limit of 4 links") {
		t.Errorf("a link past the cap: %v", err)
	}

	w, err := f.c.AddWorkspace(f.ctx, projectentity.ProjectRef{UserID: alice, TeamID: 1, ProjectID: p.ID, ID: backend})
	if err != nil || w.WorkspaceID != backend || w.SharedName != "Backend" || w.Owner.Name != "Alice" {
		t.Fatalf("AddWorkspace = %+v, %v", w, err)
	}
	if _, err := f.c.AddWorkspace(f.ctx, projectentity.ProjectRef{UserID: bob, TeamID: 1, ProjectID: p.ID, ID: backend}); !errors.Is(err, coredb.ErrNotFound) {
		t.Errorf("someone else's workspace: %v", err)
	}
	// Adding it again changes nothing, and tells no one.
	f.events.take()
	if again, err := f.c.AddWorkspace(f.ctx, projectentity.ProjectRef{UserID: alice, TeamID: 1, ProjectID: p.ID, ID: backend}); err != nil || again.WorkspaceID != backend {
		t.Errorf("AddWorkspace again = %+v, %v", again, err)
	}
	if got := f.events.take(); len(got) != 0 {
		t.Errorf("adding it again published %v", got)
	}

	got, err := f.c.GetProject(f.ctx, ref)
	if err != nil || len(got.Milestones) != 1 || len(got.Links) != 4 || len(got.Workspaces) != 1 || got.Links[2].DocID != plan {
		t.Fatalf("GetProject = %+v, %v", got, err)
	}
	if _, err := f.c.GetProject(f.ctx, projectentity.ProjectRef{UserID: carol, TeamID: 1, ProjectID: p.ID}); !errors.Is(err, coredb.ErrNotFound) {
		t.Errorf("a stranger's GetProject: %v", err)
	}

	f.events.take()
	if err := f.c.RemoveWorkspace(f.ctx, projectentity.ProjectRef{UserID: bob, TeamID: 1, ProjectID: p.ID, ID: backend}); !errors.Is(err, coredb.ErrNotFound) {
		t.Errorf("someone else taking it off: %v", err)
	}
	// While a task in it works on one of the project's issues, it stays.
	busy := projectmodel.Issue{ID: 9001, TeamID: 1, ProjectID: p.ID, Number: 1, Title: "busy", MilestoneID: mref.ID, Version: 1}
	f.db.Create(&busy)
	f.db.Create(&coremodel.Task{ID: 9002, UserID: alice, WorkspaceID: backend, Title: "t", Status: "ongoing"})
	f.db.Create(&projectmodel.IssueTask{TaskID: 9002, IssueID: busy.ID})
	if err := f.c.RemoveWorkspace(f.ctx, projectentity.ProjectRef{UserID: alice, TeamID: 1, ProjectID: p.ID, ID: backend}); !teamErr(err, projectentity.TeamConflict, "unlink it") {
		t.Errorf("taking off a workspace in use: %v", err)
	}
	f.db.Where("task_id = ?", 9002).Delete(&projectmodel.IssueTask{})
	if err := f.c.RemoveWorkspace(f.ctx, projectentity.ProjectRef{UserID: alice, TeamID: 1, ProjectID: p.ID, ID: backend}); err != nil {
		t.Error(err)
	}
	lr := ref
	lr.ID = got.Links[0].ID
	if err := f.c.RemoveLink(f.ctx, lr); err != nil {
		t.Error(err)
	}
	if err := f.c.RemoveLink(f.ctx, lr); !errors.Is(err, coredb.ErrNotFound) {
		t.Errorf("removing it again: %v", err)
	}
	mref.Version = 2
	if err := f.c.DeleteMilestone(f.ctx, mref); err != nil {
		t.Error(err)
	}
	if err := f.c.DeleteMilestone(f.ctx, mref); !errors.Is(err, coredb.ErrNotFound) {
		t.Errorf("deleting the milestone again: %v", err)
	}
	ref.Version = 2
	if err := f.c.DeleteProject(f.ctx, ref); err != nil {
		t.Error(err)
	}
	if err := f.c.DeleteProject(f.ctx, ref); !errors.Is(err, coredb.ErrNotFound) {
		t.Errorf("deleting it again: %v", err)
	}
	// The milestone's issue lost it, and its page is told.
	want := fmt.Sprintf("[project_workspace_remove team_project:%[1]d human project_link_remove team_project:%[1]d human "+
		"project_milestone_delete team_project:%[1]d human issue_sync team_issue:9001 human project_delete team_project:%[1]d human]", p.ID)
	if got := f.events.take(); fmt.Sprint(got) != want {
		t.Errorf("published %v\nwant %s", got, want)
	}
}

func TestProjectCapsAreTheAdmins(t *testing.T) {
	f := newFixture(t)
	p := f.create(t, "P", "ongoing").Project
	ref := projectentity.ProjectRef{UserID: alice, TeamID: 1, ProjectID: p.ID}
	for i := 0; i < 3; i++ {
		if _, err := f.c.CreateMilestone(f.ctx, ref, projectentity.MilestoneFields{Name: ptr("m")}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.c.CreateMilestone(f.ctx, ref, projectentity.MilestoneFields{Name: ptr("m")}); !teamErr(err, projectentity.TeamThrottled, "limit of 3 milestones") {
		t.Errorf("a fourth milestone: %v", err)
	}
	for i := 0; i < 4; i++ {
		f.create(t, fmt.Sprint("active ", i), "ongoing")
	}
	_, err := f.c.CreateProject(f.ctx, projectentity.CreateProjectRequest{UserID: alice, TeamID: 1, Fields: projectentity.ProjectFields{Name: ptr("x"), Status: ptr("ongoing")}})
	if !teamErr(err, projectentity.TeamThrottled, "limit of 5 active projects") {
		t.Errorf("a sixth active project: %v", err)
	}
}

// Every read or write that fails in the repository returns that failure.
func TestProjectRepositoryFailures(t *testing.T) {
	ctx := context.Background()
	row := projectrepo.ProjectRow{Project: projectmodel.Project{ID: 5, TeamID: 1, Name: "P", Version: 1}}
	ref := projectentity.ProjectRef{UserID: alice, TeamID: 1, ProjectID: 5, ID: 9, Version: 1}
	any := gomock.Any()
	for name, c := range map[string]struct {
		expect func(r *MockRepository)
		call   func(c Controller) error
	}{
		"search, the member": {func(r *MockRepository) {
			r.EXPECT().GetTeamMember(any, any, any).Return(teammodel.TeamMember{}, errDB)
		}, func(c Controller) error {
			_, err := c.SearchProjects(ctx, projectentity.SearchProjectsRequest{})
			return err
		}},
		"search, the rows": {func(r *MockRepository) {
			r.EXPECT().GetTeamMember(any, any, any).Return(teammodel.TeamMember{}, nil)
			r.EXPECT().SearchProjects(any, any).Return(nil, errDB)
		}, func(c Controller) error {
			_, err := c.SearchProjects(ctx, projectentity.SearchProjectsRequest{})
			return err
		}},
		"search, the counts": {func(r *MockRepository) {
			r.EXPECT().GetTeamMember(any, any, any).Return(teammodel.TeamMember{}, nil)
			r.EXPECT().SearchProjects(any, any).Return(nil, nil)
			r.EXPECT().CountTeamProjects(any, any).Return(int64(0), int64(0), errDB)
		}, func(c Controller) error {
			_, err := c.SearchProjects(ctx, projectentity.SearchProjectsRequest{})
			return err
		}},
		"get": {func(r *MockRepository) {
			r.EXPECT().GetProject(any, any, any, any).Return(projectrepo.ProjectRow{}, errDB)
		}, func(c Controller) error { _, err := c.GetProject(ctx, ref); return err }},
		"get, its milestones": {func(r *MockRepository) {
			r.EXPECT().GetProject(any, any, any, any).Return(row, nil)
			r.EXPECT().ProjectIssueCounts(any, any).Return(nil, nil)
			r.EXPECT().ProjectWorkers(any, any).Return(nil, nil)
			r.EXPECT().ListProjectMilestones(any, any).Return(nil, errDB)
		}, func(c Controller) error { _, err := c.GetProject(ctx, ref); return err }},
		"get, its links": {func(r *MockRepository) {
			r.EXPECT().GetProject(any, any, any, any).Return(row, nil)
			r.EXPECT().ProjectIssueCounts(any, any).Return(nil, nil)
			r.EXPECT().ProjectWorkers(any, any).Return(nil, nil)
			r.EXPECT().ListProjectMilestones(any, any).Return([]projectmodel.ProjectMilestone{{ID: 1}}, nil)
			r.EXPECT().MilestoneIssueCounts(any, any).Return(nil, nil)
			r.EXPECT().ListProjectLinks(any, any, any, any).Return(nil, errDB)
		}, func(c Controller) error { _, err := c.GetProject(ctx, ref); return err }},
		"get, its workspaces": {func(r *MockRepository) {
			r.EXPECT().GetProject(any, any, any, any).Return(row, nil)
			r.EXPECT().ProjectIssueCounts(any, any).Return(nil, nil)
			r.EXPECT().ProjectWorkers(any, any).Return(nil, nil)
			r.EXPECT().ListProjectMilestones(any, any).Return(nil, nil)
			r.EXPECT().MilestoneIssueCounts(any, any).Return(nil, nil)
			r.EXPECT().ListProjectLinks(any, any, any, any).Return([]projectrepo.ProjectLinkRow{{}}, nil)
			r.EXPECT().ListProjectWorkspaces(any, any).Return(nil, errDB)
		}, func(c Controller) error { _, err := c.GetProject(ctx, ref); return err }},
		"get, its milestones' issues counted": {func(r *MockRepository) {
			r.EXPECT().GetProject(any, any, any, any).Return(row, nil)
			r.EXPECT().ProjectIssueCounts(any, any).Return(nil, nil)
			r.EXPECT().ProjectWorkers(any, any).Return(nil, nil)
			r.EXPECT().ListProjectMilestones(any, any).Return([]projectmodel.ProjectMilestone{{ID: 1}}, nil)
			r.EXPECT().MilestoneIssueCounts(any, any).Return(nil, errDB)
		}, func(c Controller) error { _, err := c.GetProject(ctx, ref); return err }},
		"get, its issues counted": {func(r *MockRepository) {
			r.EXPECT().GetProject(any, any, any, any).Return(row, nil)
			r.EXPECT().ProjectIssueCounts(any, any).Return(nil, errDB)
		}, func(c Controller) error { _, err := c.GetProject(ctx, ref); return err }},
		"get, the people working on it": {func(r *MockRepository) {
			r.EXPECT().GetProject(any, any, any, any).Return(row, nil)
			r.EXPECT().ProjectIssueCounts(any, any).Return(nil, nil)
			r.EXPECT().ProjectWorkers(any, any).Return(nil, errDB)
		}, func(c Controller) error { _, err := c.GetProject(ctx, ref); return err }},
		"search, its issues counted": {func(r *MockRepository) {
			r.EXPECT().GetTeamMember(any, any, any).Return(teammodel.TeamMember{}, nil)
			r.EXPECT().SearchProjects(any, any).Return([]projectrepo.ProjectRow{row}, nil)
			r.EXPECT().CountTeamProjects(any, any).Return(int64(1), int64(1), nil)
			r.EXPECT().ProjectIssueCounts(any, any).Return(nil, errDB)
		}, func(c Controller) error {
			_, err := c.SearchProjects(ctx, projectentity.SearchProjectsRequest{})
			return err
		}},
		"update, its issues counted": {func(r *MockRepository) {
			r.EXPECT().Transaction(any, any).Return(nil)
			r.EXPECT().ProjectIssueCounts(any, any).Return(nil, errDB)
		}, func(c Controller) error {
			_, err := c.UpdateProject(ctx, projectentity.UpdateProjectRequest{Version: 1, Fields: projectentity.ProjectFields{Name: ptr("P")}})
			return err
		}},
		"create": {func(r *MockRepository) {
			r.EXPECT().Transaction(any, any).Return(errDB)
		}, func(c Controller) error {
			_, err := c.CreateProject(ctx, projectentity.CreateProjectRequest{Fields: projectentity.ProjectFields{Name: ptr("P")}})
			return err
		}},
		"create, reading it back": {func(r *MockRepository) {
			r.EXPECT().Transaction(any, any).Return(nil)
			r.EXPECT().ProjectIssueCounts(any, any).Return(nil, nil)
			r.EXPECT().ProjectWorkers(any, any).Return(nil, nil)
			r.EXPECT().ListProjectMilestones(any, any).Return(nil, errDB)
		}, func(c Controller) error {
			_, err := c.CreateProject(ctx, projectentity.CreateProjectRequest{Fields: projectentity.ProjectFields{Name: ptr("P")}})
			return err
		}},
		"update": {func(r *MockRepository) {
			r.EXPECT().Transaction(any, any).Return(errDB)
		}, func(c Controller) error {
			_, err := c.UpdateProject(ctx, projectentity.UpdateProjectRequest{Version: 1, Fields: projectentity.ProjectFields{Name: ptr("P")}})
			return err
		}},
		"delete": {func(r *MockRepository) {
			r.EXPECT().DeleteProject(any, any).Return(errDB)
		}, func(c Controller) error { return c.DeleteProject(ctx, ref) }},
		"add a milestone": {func(r *MockRepository) {
			r.EXPECT().Transaction(any, any).Return(errDB)
		}, func(c Controller) error {
			_, err := c.CreateMilestone(ctx, ref, projectentity.MilestoneFields{Name: ptr("m")})
			return err
		}},
		"change a milestone": {func(r *MockRepository) {
			r.EXPECT().UpdateProjectMilestone(any, any, any).Return(projectmodel.ProjectMilestone{}, errDB)
		}, func(c Controller) error {
			_, err := c.UpdateMilestone(ctx, ref, projectentity.MilestoneFields{Name: ptr("m")})
			return err
		}},
		"change a milestone, its issues counted": {func(r *MockRepository) {
			r.EXPECT().UpdateProjectMilestone(any, any, any).Return(projectmodel.ProjectMilestone{ID: 9, ProjectID: 5}, nil)
			r.EXPECT().MilestoneIssueCounts(any, any).Return(nil, errDB)
		}, func(c Controller) error {
			_, err := c.UpdateMilestone(ctx, ref, projectentity.MilestoneFields{Name: ptr("m")})
			return err
		}},
		"delete a milestone": {func(r *MockRepository) {
			r.EXPECT().DeleteProjectMilestone(any, any).Return(errDB)
		}, func(c Controller) error { return c.DeleteMilestone(ctx, ref) }},
		"add a link": {func(r *MockRepository) {
			r.EXPECT().Transaction(any, any).Return(errDB)
		}, func(c Controller) error {
			_, err := c.AddLink(ctx, projectentity.AddProjectLinkRequest{Ref: ref, URL: "https://x.io"})
			return err
		}},
		"remove a link": {func(r *MockRepository) {
			r.EXPECT().RemoveProjectLink(any, any).Return(errDB)
		}, func(c Controller) error { return c.RemoveLink(ctx, ref) }},
		"add a workspace": {func(r *MockRepository) {
			r.EXPECT().Transaction(any, any).Return(errDB)
		}, func(c Controller) error { _, err := c.AddWorkspace(ctx, ref); return err }},
		"remove a workspace": {func(r *MockRepository) {
			r.EXPECT().RemoveProjectWorkspace(any, any).Return(errDB)
		}, func(c Controller) error { return c.RemoveWorkspace(ctx, ref) }},
		"a workspace's projects": {func(r *MockRepository) {
			r.EXPECT().ListWorkspaceProjects(any, any, any).Return(nil, errDB)
		}, func(c Controller) error { _, err := c.WorkspaceProjects(ctx, alice, backend, false); return err }},
		"a workspace's projects, the team": {func(r *MockRepository) {
			r.EXPECT().ListWorkspaceProjects(any, any, any).Return([]projectrepo.WorkspaceProjectRow{{Project: row.Project}}, nil)
			r.EXPECT().CanReadTasksInTeam(any, any, any, any).Return(false, errDB)
		}, func(c Controller) error { _, err := c.WorkspaceProjects(ctx, alice, backend, false); return err }},
		"a workspace's projects, their milestones": {func(r *MockRepository) {
			r.EXPECT().ListWorkspaceProjects(any, any, any).Return([]projectrepo.WorkspaceProjectRow{{Project: row.Project}}, nil)
			r.EXPECT().CanReadTasksInTeam(any, any, any, any).Return(true, nil)
			r.EXPECT().ListProjectMilestones(any, any).Return(nil, errDB)
		}, func(c Controller) error { _, err := c.WorkspaceProjects(ctx, alice, backend, true); return err }},
		"create with a workspace": {func(r *MockRepository) {
			r.EXPECT().Transaction(any, any).Return(errDB)
		}, func(c Controller) error {
			_, err := c.CreateProject(ctx, projectentity.CreateProjectRequest{UserID: alice, TeamID: 1, WorkspaceID: backend, Fields: projectentity.ProjectFields{Name: ptr("P")}})
			return err
		}},
	} {
		t.Run(name, func(t *testing.T) {
			mc := gomock.NewController(t)
			r := NewMockRepository(mc)
			c.expect(r)
			// No limiter or clock: the controller does without.
			ctrl := New(Params{Repository: r, NextID: sequence(), Events: &events{}, Caller: caller, Caps: caps()})
			if err := c.call(ctrl); !errors.Is(err, errDB) {
				t.Errorf("returned %v, want the failure", err)
			}
		})
	}
}

func TestProjectLinkKindsAndProviders(t *testing.T) {
	f := newFixture(t)
	p := f.create(t, "P", "ongoing").Project
	ref := projectentity.ProjectRef{UserID: alice, TeamID: 1, ProjectID: p.ID}
	f.c.(*controller).caps.MaxLinksPerProject = 0
	for url, want := range map[string]string{
		"https://github.com/o/r/issues/3":           "issue github",
		"https://github.com/o/r/actions/runs/9":     "run github",
		"https://gitlab.com/g/p/-/merge_requests/4": "pullRequest gitlab",
		origin + "/workspaces/abc/tasks/def":        "task agentrq",
		origin + "/teams/abc/issues/ENG-12":         "issue agentrq",
		homeOrigin + "/workspaces/abc/tasks/ghi":    "task agentrq",
		"https://eu.agentrq.example/pano/xyz":       "external other",
		"https://example.com/a":                     "external other",
	} {
		l, err := f.c.AddLink(f.ctx, projectentity.AddProjectLinkRequest{Ref: ref, URL: url})
		if got := l.Kind.String() + " " + l.Provider.String(); err != nil || got != want {
			t.Errorf("%s: %q, %v; want %q", url, got, err, want)
		}
	}
}

// A task's link shows the task's title, read from the task, when no title
// is given; one whose id does not read stays as it is written.
func TestProjectTaskLinkShowsItsTitle(t *testing.T) {
	f := newFixture(t)
	p := f.create(t, "P", "ongoing").Project
	ref := projectentity.ProjectRef{UserID: alice, TeamID: 1, ProjectID: p.ID}
	if err := f.db.Create(&coremodel.Task{ID: 77, UserID: alice, WorkspaceID: backend, Title: "Fix login", Status: "ongoing", CreatedAt: t0, UpdatedAt: t0}).Error; err != nil {
		t.Fatal(err)
	}
	for url, want := range map[string]string{
		origin + "/workspaces/" + monoflake.ID(backend).String() + "/tasks/" + monoflake.ID(77).String(): "Fix login",
		origin + "/workspaces/w/tasks/a-b": "a-b",
	} {
		l, err := f.c.AddLink(f.ctx, projectentity.AddProjectLinkRequest{Ref: ref, URL: url})
		if err != nil || l.Title != want {
			t.Errorf("%s: %q, %v; want %q", url, l.Title, err, want)
		}
	}
}

// A linked task in a workspace the team may not read is named to its owner,
// not to a teammate, nor to an agent of the owner's, the supervisor included.
func TestProjectTaskLinkIsNamedToItsOwner(t *testing.T) {
	const unshared = 7700
	f := newFixture(t)
	p := f.create(t, "P", "ongoing").Project
	ref := projectentity.ProjectRef{UserID: alice, TeamID: 1, ProjectID: p.ID}
	if err := f.db.Create(&coremodel.Workspace{ID: unshared, UserID: alice, Name: "unshared"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Create(&coremodel.Task{ID: 78, UserID: alice, WorkspaceID: unshared, Title: "Fix login", Status: "ongoing", CreatedAt: t0, UpdatedAt: t0}).Error; err != nil {
		t.Fatal(err)
	}
	id := monoflake.ID(78).String()
	link, err := f.c.AddLink(f.ctx, projectentity.AddProjectLinkRequest{Ref: ref, URL: origin + "/workspaces/" + monoflake.ID(unshared).String() + "/tasks/" + id})
	if err != nil || link.Title != "Fix login" {
		t.Errorf("added: %q, %v", link.Title, err)
	}
	agent := withCaller(f.ctx, addon.Caller{Origin: "mcp", WorkspaceID: backend})
	supervisor := withCaller(f.ctx, addon.Caller{Origin: "mcp"})
	for name, tc := range map[string]struct {
		ctx  context.Context
		user int64
		want string
	}{"its owner": {f.ctx, alice, "Fix login"}, "a teammate": {f.ctx, bob, id}, "an agent": {agent, alice, id}, "her supervisor": {supervisor, alice, id}} {
		at := ref
		at.UserID = tc.user
		d, err := f.c.GetProject(tc.ctx, at)
		if err != nil || len(d.Links) != 1 || d.Links[0].Title != tc.want {
			t.Errorf("%s: %+v, %v; want %q", name, d.Links, err, tc.want)
		}
	}
}

// A project's row counts its issues by status, its progress as completed of
// all but the rejected ones, and shows three of the people working on it
// with how many there are.
func TestProjectIssuesAreCounted(t *testing.T) {
	r := NewMockRepository(gomock.NewController(t))
	r.EXPECT().ProjectIssueCounts(gomock.Any(), []int64{5, 6}).Return([]projectrepo.ProjectIssueCount{
		{ProjectID: 5, Status: projectmodel.IssueStatusCompleted, N: 2}, {ProjectID: 5, Status: projectmodel.IssueStatusOngoing, N: 3},
		{ProjectID: 5, Status: projectmodel.IssueStatusRejected, N: 1}, {ProjectID: 6, Status: projectmodel.IssueStatusBacklog, N: 4},
	}, nil)
	r.EXPECT().ProjectWorkers(gomock.Any(), []int64{5, 6}).Return([]projectrepo.ProjectWorkerRow{
		{ProjectID: 5, UserID: 1}, {ProjectID: 5, UserID: 2}, {ProjectID: 5, UserID: 3}, {ProjectID: 5, UserID: 4},
	}, nil)
	ps := []projectentity.Project{{ID: 5}, {ID: 6}}
	if err := (&controller{repo: r}).withIssues(context.Background(), ps); err != nil {
		t.Fatal(err)
	}
	five, six := ps[0], ps[1]
	if five.Counts[projectentity.IssueStatusCompleted] != 2 || five.Counts[projectentity.IssueStatusRejected] != 1 || five.Counts[projectentity.IssueStatusOngoing] != 3 {
		t.Errorf("counts %v", five.Counts)
	}
	if five.Progress != (projectentity.ProjectProgress{Completed: 2, Total: 5, Rejected: 1}) || six.Progress != (projectentity.ProjectProgress{Total: 4}) {
		t.Errorf("progress %+v and %+v, want 2 of 5 with 1 rejected, and 0 of 4", five.Progress, six.Progress)
	}
	if five.Working.Total != 4 || len(five.Working.People) != 3 || five.Working.People[2].UserID != 3 || six.Working.Total != 0 || six.Working.People == nil {
		t.Errorf("working %+v and %+v, want three of four, and nobody", five.Working, six.Working)
	}
}

// A milestone's progress counts its issues as a project's does: completed
// out of all but rejected. Sub-issues count where their own milestone puts
// them, a count on no milestone of the project is left out, and an issue
// moved or deleted moves the counts with it.
func TestMilestoneIssuesAreCounted(t *testing.T) {
	f := newFixture(t)
	d := f.create(t, "Launch", "ongoing")
	ref := projectentity.ProjectRef{UserID: alice, TeamID: 1, ProjectID: d.Project.ID}
	beta, err := f.c.CreateMilestone(f.ctx, ref, projectentity.MilestoneFields{Name: ptr("Beta")})
	if err != nil || beta.Done != 0 || beta.Total != 0 {
		t.Fatalf("a new milestone = %+v, %v", beta, err)
	}
	ga, err := f.c.CreateMilestone(f.ctx, ref, projectentity.MilestoneFields{Name: ptr("GA")})
	if err != nil {
		t.Fatal(err)
	}
	empty, err := f.c.CreateMilestone(f.ctx, ref, projectentity.MilestoneFields{Name: ptr("Later")})
	if err != nil {
		t.Fatal(err)
	}
	other := f.create(t, "Other", "ongoing")
	n := int64(0)
	issue := func(projectID, milestoneID, parentID int64, st projectmodel.IssueStatus) int64 {
		t.Helper()
		n++
		iss := projectmodel.Issue{ID: 900 + n, TeamID: 1, Number: n, ProjectID: projectID, MilestoneID: milestoneID, ParentID: parentID,
			Title: "i", TitleKey: "i", Status: st, Version: 1, CreatedAt: t0, UpdatedAt: t0}
		if err := f.db.Create(&iss).Error; err != nil {
			t.Fatal(err)
		}
		return iss.ID
	}
	done := issue(d.Project.ID, beta.ID, 0, projectmodel.IssueStatusCompleted)
	issue(d.Project.ID, beta.ID, done, projectmodel.IssueStatusCompleted) // a sub-issue
	issue(d.Project.ID, beta.ID, 0, projectmodel.IssueStatusOngoing)
	issue(d.Project.ID, beta.ID, 0, projectmodel.IssueStatusRejected)
	moving := issue(d.Project.ID, ga.ID, 0, projectmodel.IssueStatusNotStarted)
	issue(d.Project.ID, 0, 0, projectmodel.IssueStatusCompleted)           // on no milestone
	issue(other.Project.ID, beta.ID, 0, projectmodel.IssueStatusCompleted) // another project's, by a stray id

	progress := func(what string, want map[int64][2]int64) {
		t.Helper()
		got, err := f.c.GetProject(f.ctx, ref)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Milestones) != len(want) {
			t.Fatalf("%s: %d milestones, want %d", what, len(got.Milestones), len(want))
		}
		for _, m := range got.Milestones {
			if w := want[m.ID]; m.Done != w[0] || m.Total != w[1] {
				t.Errorf("%s: %s is %d / %d, want %d / %d", what, m.Name, m.Done, m.Total, w[0], w[1])
			}
		}
	}
	progress("at first", map[int64][2]int64{beta.ID: {2, 3}, ga.ID: {0, 1}, empty.ID: {0, 0}})

	if err := f.db.Model(&projectmodel.Issue{}).Where("id = ?", moving).Updates(map[string]any{"milestone_id": beta.ID, "status": projectmodel.IssueStatusCompleted}).Error; err != nil {
		t.Fatal(err)
	}
	progress("an issue moved to Beta and completed", map[int64][2]int64{beta.ID: {3, 4}, ga.ID: {0, 0}, empty.ID: {0, 0}})

	if err := f.db.Delete(&projectmodel.Issue{}, done).Error; err != nil {
		t.Fatal(err)
	}
	progress("a completed issue deleted", map[int64][2]int64{beta.ID: {2, 3}, ga.ID: {0, 0}, empty.ID: {0, 0}})

	mref := ref
	mref.ID, mref.Version = beta.ID, 1
	up, err := f.c.UpdateMilestone(f.ctx, mref, projectentity.MilestoneFields{Name: ptr("Beta 1")})
	if err != nil || up.Done != 2 || up.Total != 3 {
		t.Errorf("an updated milestone answers %+v, %v; want 2 / 3", up, err)
	}
}

// A project made from a workspace has it on; the workspace's projects are
// those its team may read, with their milestones when asked.
func TestProjectCreatedFromAWorkspace(t *testing.T) {
	f := newFixture(t)
	f.create(t, "Other", "ongoing")
	f.events.take()
	d, err := f.c.CreateProject(f.ctx, projectentity.CreateProjectRequest{UserID: alice, TeamID: 1, WorkspaceID: backend,
		Fields: projectentity.ProjectFields{Name: ptr("Launch"), Status: ptr("ongoing")}})
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Workspaces) != 1 || d.Workspaces[0].WorkspaceID != backend {
		t.Errorf("workspaces = %+v", d.Workspaces)
	}
	if got := f.events.take(); len(got) != 2 || !strings.HasPrefix(got[1], projectevent.ActionProjectWorkspaceAdd.String()) {
		t.Errorf("events = %v", got)
	}
	if _, err := f.c.CreateMilestone(f.ctx, projectentity.ProjectRef{UserID: alice, TeamID: 1, ProjectID: d.Project.ID},
		projectentity.MilestoneFields{Name: ptr("Beta")}); err != nil {
		t.Fatal(err)
	}
	for _, milestones := range []bool{false, true} {
		got, err := f.c.WorkspaceProjects(f.ctx, alice, backend, milestones)
		if err != nil || len(got) != 1 || got[0].Project.Name != "Launch" || got[0].TeamKey != "ENG" {
			t.Fatalf("projects = %+v, %v", got, err)
		}
		if n := len(got[0].Milestones); milestones && n != 1 || !milestones && n != 0 {
			t.Errorf("milestones %v: %+v", milestones, got[0].Milestones)
		}
	}
	// A fork's project is put on its parent, and the event names the
	// parent, as the stored row does.
	f.db.Create(&coremodel.Workspace{ID: 199, UserID: alice, Name: "backend fork", ForkOfID: backend})
	f.events.mu.Lock()
	f.events.seen = nil
	f.events.mu.Unlock()
	if _, err := f.c.CreateProject(f.ctx, projectentity.CreateProjectRequest{UserID: alice, TeamID: 1, WorkspaceID: 199,
		Fields: projectentity.ProjectFields{Name: ptr("From the fork")}}); err != nil {
		t.Fatal(err)
	}
	f.events.mu.Lock()
	seen := f.events.seen
	f.events.mu.Unlock()
	if len(seen) != 2 || seen[1].Action != projectevent.ActionProjectWorkspaceAdd || seen[1].WorkspaceID != backend {
		t.Errorf("a fork's create published %+v, want the parent added", seen)
	}
	f.events.take()
	// Held back from the team, it has none.
	f.db.Model(&teammodel.WorkspaceShare{}).Where("id = 1").UpdateColumn("hide_tasks", true)
	if got, err := f.c.WorkspaceProjects(f.ctx, alice, backend, true); err != nil || len(got) != 0 {
		t.Errorf("held back: %+v, %v", got, err)
	}
}

// A team's key is set once, by any member: the same key again changes
// nothing and tells no one, another is refused, and a stranger finds no
// team.
func TestTeamIssueKey(t *testing.T) {
	f := newFixture(t)
	if k, err := f.c.IssueKey(f.ctx, bob, 1); err != nil || k != "" {
		t.Fatalf("a team with no key: %q, %v", k, err)
	}
	for _, bad := range []string{"", "eng", "EN", "ENGG", "E1G"} {
		if _, err := f.c.SetIssueKey(f.ctx, bob, 1, bad); !teamErr(err, projectentity.TeamInvalid, "an issue key is exactly 3 capital letters, like ENG") {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if k, err := f.c.SetIssueKey(f.ctx, bob, 1, "ENG"); err != nil || k != "ENG" {
		t.Fatalf("SetIssueKey = %q, %v", k, err)
	}
	if got := f.events.take(); fmt.Sprint(got) != "[team_issue_key_set team:1 human]" {
		t.Errorf("published %v", got)
	}
	if k, err := f.c.SetIssueKey(f.ctx, alice, 1, "ENG"); err != nil || k != "ENG" {
		t.Errorf("the same key again = %q, %v", k, err)
	}
	if got := f.events.take(); len(got) != 0 {
		t.Errorf("the same key again published %v", got)
	}
	if _, err := f.c.SetIssueKey(f.ctx, alice, 1, "OPS"); !teamErr(err, projectentity.TeamConflict, "the team's issue key is set already and never changes") {
		t.Errorf("another key: %v", err)
	}
	if _, err := f.c.SetIssueKey(f.ctx, carol, 1, "OPS"); !errors.Is(err, coredb.ErrNotFound) {
		t.Errorf("a stranger's key: %v", err)
	}
	if _, err := f.c.IssueKey(f.ctx, carol, 1); !errors.Is(err, coredb.ErrNotFound) {
		t.Errorf("a stranger's read: %v", err)
	}
}

// capStore is the repository inside a transaction adding what has a cap:
// calls records what it is asked, in order, and fail names the step that
// fails.
type capStore struct {
	projectrepo.Repository
	has   int64
	there bool
	cur   projectmodel.ProjectStatus
	lead  error // what reading a second member answers
	fail  string
	calls []string
	asked []string // what the rules of a change were asked about
}

func (s *capStore) about(what ...any) { s.asked = append(s.asked, fmt.Sprint(what...)) }

func (s *capStore) step(name string) error {
	s.calls = append(s.calls, name)
	if s.fail == name {
		return errDB
	}
	return nil
}

func (s *capStore) GetTeamMember(_ context.Context, teamID, userID int64) (teammodel.TeamMember, error) {
	s.about("member ", teamID, " ", userID)
	err := s.step("member")
	if s.lead != nil && strings.Count(strings.Join(s.calls, " "), "member") > 1 {
		err = s.lead
	}
	return teammodel.TeamMember{}, err
}

func (s *capStore) LockProject(context.Context, int64, int64) error { return s.step("lock") }

func (s *capStore) CountProjectMilestones(context.Context, int64) (int64, error) {
	return s.has, s.step("count")
}

func (s *capStore) AddProjectMilestone(_ context.Context, m projectmodel.ProjectMilestone) (projectmodel.ProjectMilestone, error) {
	return m, s.step("add")
}

// A milestone is added in one transaction: a member, the project held, then
// counted against the cap, and only then stored.
func TestAMilestoneIsCountedUnderTheProjectsLock(t *testing.T) {
	for name, c := range map[string]struct {
		cap   int
		has   int64
		fail  string
		calls string
		full  bool
	}{
		"room":            {cap: 3, has: 2, calls: "member lock count add"},
		"full":            {cap: 3, has: 3, calls: "member lock count", full: true},
		"no cap":          {has: 9, calls: "member lock add"},
		"not a member":    {cap: 3, fail: "member", calls: "member"},
		"no project":      {cap: 3, fail: "lock", calls: "member lock"},
		"a failing count": {cap: 3, fail: "count", calls: "member lock count"},
		"a failing store": {cap: 3, fail: "add", calls: "member lock count add"},
	} {
		tx := &capStore{has: c.has, fail: c.fail}
		r := NewMockRepository(gomock.NewController(t))
		r.EXPECT().Transaction(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, steps func(projectrepo.Repository) error) error { return steps(tx) })
		ctrl := &controller{repo: r, caps: Caps{MaxMilestonesPerProject: c.cap}}
		_, err := ctrl.addMilestone(context.Background(), projectmodel.ProjectMilestone{TeamID: 1, ProjectID: 5}, 7)

		var full *projectrepo.ProjectCapReached
		switch {
		case c.full:
			if !errors.As(err, &full) || full.Cap != projectrepo.CapProjectMilestones || full.Limit != int64(c.cap) {
				t.Errorf("%s: %v", name, err)
			}
		case c.fail != "":
			if !errors.Is(err, errDB) {
				t.Errorf("%s: %v", name, err)
			}
		case err != nil:
			t.Errorf("%s: %v", name, err)
		}
		if got := strings.Join(tx.calls, " "); got != c.calls {
			t.Errorf("%s: asked %q, want %q", name, got, c.calls)
		}
	}
}

func (s *capStore) LinkPanoDoc(context.Context, int64, int64, int64, time.Time, teammodel.PanoDocShare, teammodel.TeamManagementActivity) (string, bool, error) {
	return "the doc", true, s.step("doc")
}

func (s *capStore) ProjectHasLink(context.Context, int64, int64) (bool, error) {
	return s.there, s.step("has")
}

func (s *capStore) CountProjectLinks(context.Context, int64) (int64, error) {
	return s.has, s.step("count")
}

func (s *capStore) AddProjectLink(_ context.Context, l projectmodel.ProjectLink, _ int64, _ time.Time) (projectrepo.ProjectLinkRow, error) {
	return projectrepo.ProjectLinkRow{ProjectLink: l}, s.step("add")
}

// A link is added in one transaction: a doc readied or the member checked,
// the project held, the link looked for, then counted against the cap.
func TestALinkIsCountedUnderTheProjectsLock(t *testing.T) {
	for name, c := range map[string]struct {
		doc, there bool
		cap        int
		has        int64
		fail       string
		calls      string
		err        error
		full       bool
	}{
		"room":            {cap: 3, has: 2, calls: "member lock has count add"},
		"a doc":           {doc: true, cap: 3, calls: "doc lock has count add"},
		"already there":   {there: true, cap: 1, has: 1, calls: "member lock has", err: projectrepo.ErrProjectLinkExists},
		"full":            {cap: 3, has: 3, calls: "member lock has count", full: true},
		"no cap":          {has: 9, calls: "member lock has add"},
		"not a member":    {cap: 3, fail: "member", calls: "member", err: errDB},
		"a failing doc":   {doc: true, cap: 3, fail: "doc", calls: "doc", err: errDB},
		"no project":      {cap: 3, fail: "lock", calls: "member lock", err: errDB},
		"a failing look":  {cap: 3, fail: "has", calls: "member lock has", err: errDB},
		"a failing count": {cap: 3, fail: "count", calls: "member lock has count", err: errDB},
		"a failing store": {cap: 3, fail: "add", calls: "member lock has count add", err: errDB},
	} {
		tx := &capStore{has: c.has, there: c.there, fail: c.fail}
		r := NewMockRepository(gomock.NewController(t))
		r.EXPECT().Transaction(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, steps func(projectrepo.Repository) error) error { return steps(tx) })
		ctrl := &controller{repo: r, caller: caller, caps: Caps{MaxLinksPerProject: c.cap}}
		l := projectmodel.ProjectLink{TeamID: 1, ProjectID: 5, Kind: projectmodel.LinkKindExternal}
		if c.doc {
			l.Kind = projectmodel.LinkKindPano
		}
		row, err := ctrl.addLink(context.Background(), l, teammodel.PanoDocShare{}, teammodel.TeamManagementActivity{}, t0)

		var full *projectrepo.ProjectCapReached
		switch {
		case c.full:
			if !errors.As(err, &full) || full.Cap != projectrepo.CapProjectLinks || full.Limit != int64(c.cap) {
				t.Errorf("%s: %v", name, err)
			}
		case !errors.Is(err, c.err):
			t.Errorf("%s: %v, want %v", name, err, c.err)
		case err == nil && c.doc && row.Title != "the doc":
			t.Errorf("%s: title %q, want the doc's", name, row.Title)
		}
		if got := strings.Join(tx.calls, " "); got != c.calls {
			t.Errorf("%s: asked %q, want %q", name, got, c.calls)
		}
	}
}

func (s *capStore) LockTeam(context.Context, int64) error { return s.step("team") }

func (s *capStore) GetTeamProject(context.Context, int64, int64) (projectmodel.Project, error) {
	return projectmodel.Project{Status: s.cur}, s.step("project")
}

func (s *capStore) CountProjects(_ context.Context, teamID int64, statuses []projectmodel.ProjectStatus) (int64, error) {
	s.about("count ", teamID, " ", statuses)
	return s.has, s.step("count")
}

func (s *capStore) WriteProject(context.Context, projectrepo.ProjectChange, map[string]any) error {
	return s.step("write")
}

func (s *capStore) TakeProjectPlace(_ context.Context, account, teamID int64) error {
	s.about("place ", account, " ", teamID)
	return s.step("place")
}

func (s *capStore) GetProjectRow(context.Context, int64) (projectrepo.ProjectRow, error) {
	return projectrepo.ProjectRow{}, s.step("read")
}

// A project's change is one transaction: the team held first, and only when it
// leaves the archive, may reopen or names a lead, the cap counted only for one that reopens, a place taken
// only for one leaving the archive.
func TestAProjectChangeIsDecidedUnderTheTeamsLock(t *testing.T) {
	ongoing, done, archived := projectmodel.ProjectStatusOngoing, projectmodel.ProjectStatusCompleted, projectmodel.ProjectStatusArchived
	for name, c := range map[string]struct {
		set   map[string]any
		cur   projectmodel.ProjectStatus
		cap   int
		has   int64
		fail  string
		calls string
		full  bool
	}{
		"a rename":         {set: map[string]any{"name": "x"}, cur: ongoing, cap: 3, calls: "member project write read"},
		"no lead":          {set: map[string]any{"lead_user_id": int64(0)}, cur: ongoing, calls: "member project write read"},
		"a lead":           {set: map[string]any{"lead_user_id": int64(8)}, cur: ongoing, calls: "team member project member write read"},
		"already active":   {set: map[string]any{"status": ongoing}, cur: ongoing, cap: 1, has: 1, calls: "team member project write read"},
		"reopened":         {set: map[string]any{"status": ongoing}, cur: done, cap: 3, has: 2, calls: "team member project count write read"},
		"reopened, full":   {set: map[string]any{"status": ongoing}, cur: done, cap: 3, has: 3, calls: "team member project count", full: true},
		"reopened, no cap": {set: map[string]any{"status": ongoing}, cur: done, has: 9, calls: "team member project write read"},
		"unarchived":       {set: map[string]any{"status": done}, cur: archived, calls: "team member project write place read"},
		"stays archived":   {set: map[string]any{"status": archived}, cur: archived, calls: "member project write read"},
		"no team":          {set: map[string]any{"status": ongoing}, cur: done, fail: "team", calls: "team"},
		"not a member":     {set: map[string]any{"name": "x"}, fail: "member", calls: "member"},
		"no project":       {set: map[string]any{"name": "x"}, fail: "project", calls: "member project"},
		"a failing count":  {set: map[string]any{"status": ongoing}, cur: done, cap: 3, fail: "count", calls: "team member project count"},
		"a failing write":  {set: map[string]any{"name": "x"}, fail: "write", calls: "member project write"},
		"no place":         {set: map[string]any{"status": done}, cur: archived, fail: "place", calls: "team member project write place"},
	} {
		tx := &capStore{has: c.has, cur: c.cur, fail: c.fail}
		r := NewMockRepository(gomock.NewController(t))
		r.EXPECT().Transaction(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, steps func(projectrepo.Repository) error) error { return steps(tx) })
		ctrl := &controller{repo: r, caps: Caps{MaxActiveProjectsPerTeam: c.cap}}
		_, err := ctrl.writeProject(context.Background(), projectrepo.ProjectChange{TeamID: 1, UserID: 7, ProjectID: 5}, c.set)

		var full *projectrepo.ProjectCapReached
		switch {
		case c.full:
			if !errors.As(err, &full) || full.Cap != projectrepo.CapActiveProjects || full.Limit != int64(c.cap) {
				t.Errorf("%s: %v", name, err)
			}
		case c.fail != "":
			if !errors.Is(err, errDB) {
				t.Errorf("%s: %v", name, err)
			}
		case err != nil:
			t.Errorf("%s: %v", name, err)
		}
		if got := strings.Join(tx.calls, " "); got != c.calls {
			t.Errorf("%s: asked %q, want %q", name, got, c.calls)
		}
	}
}

// A lead who is not in the team is refused as that, and nothing is written.
func TestALeadOutsideTheTeamIsRefused(t *testing.T) {
	for in, want := range map[error]error{coredb.ErrNotFound: projectrepo.ErrLeadNotMember, errDB: errDB} {
		tx := &capStore{lead: in}
		r := NewMockRepository(gomock.NewController(t))
		r.EXPECT().Transaction(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, steps func(projectrepo.Repository) error) error { return steps(tx) })
		ctrl := &controller{repo: r}
		_, err := ctrl.writeProject(context.Background(), projectrepo.ProjectChange{TeamID: 1, UserID: 7}, map[string]any{"lead_user_id": int64(8)})
		if !errors.Is(err, want) || strings.Join(tx.calls, " ") != "team member project member" {
			t.Errorf("%v: %v after %q", in, err, tx.calls)
		}
	}
}

// The cap counts the team's active projects only, the lead is looked for in
// the project's team, and the place is the user's, for that team.
func TestAProjectChangeAsksAboutItsOwnTeam(t *testing.T) {
	for name, c := range map[string]struct {
		set   map[string]any
		cur   projectmodel.ProjectStatus
		asked []string
	}{
		"reopened": {set: map[string]any{"status": projectmodel.ProjectStatusOngoing, "lead_user_id": int64(8)}, cur: projectmodel.ProjectStatusCompleted,
			asked: []string{"member 1 7", fmt.Sprint("count ", 1, " ", projectmodel.ActiveProjectStatuses), "member 1 8"}},
		"unarchived": {set: map[string]any{"status": projectmodel.ProjectStatusCompleted}, cur: projectmodel.ProjectStatusArchived,
			asked: []string{"member 1 7", "place 7 1"}},
	} {
		tx := &capStore{cur: c.cur}
		r := NewMockRepository(gomock.NewController(t))
		r.EXPECT().Transaction(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, steps func(projectrepo.Repository) error) error { return steps(tx) })
		ctrl := &controller{repo: r, caps: Caps{MaxActiveProjectsPerTeam: 3}}
		if _, err := ctrl.writeProject(context.Background(), projectrepo.ProjectChange{TeamID: 1, UserID: 7, ProjectID: 5}, c.set); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if !slices.Equal(tx.asked, c.asked) {
			t.Errorf("%s: asked about %q, want %q", name, tx.asked, c.asked)
		}
	}
}
