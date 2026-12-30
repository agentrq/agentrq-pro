// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package issue

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/golang/mock/gomock"
	"github.com/mustafaturan/monoflake"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/agentrq/agentrq-pro/internal/columns/columnstest"
	"github.com/agentrq/agentrq-pro/internal/people/peopletest"
	"github.com/agentrq/agentrq-pro/projects/internal/coredb"
	"github.com/agentrq/agentrq-pro/projects/internal/coremodel"
	"github.com/agentrq/agentrq-pro/projects/internal/issuelink"
	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq-pro/projects/internal/projectevent"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq-pro/projects/internal/projectrepo"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq-pro/teams/teamtest"
	"github.com/agentrq/agentrq/backend/addon"
)

// Alice and Bob are in team 1, whose key is ENG; Carol is in no team.
const (
	alice, bob, carol = int64(1), int64(2), int64(3)
	backend           = int64(100) // Alice's, shared with team 1, on project P
	docs              = int64(200) // Bob's, shared with team 1, on no project
	project           = int64(500)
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
// "action resource:id team:id workspace:id".
func (e *events) take() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := []string{}
	for _, ev := range e.seen {
		out = append(out, fmt.Sprintf("%s %s:%d team:%d ws:%d", ev.Action, resourceNames[ev.Resource], ev.ResourceID, ev.TeamID, ev.WorkspaceID))
	}
	e.seen = nil
	return strings.Join(out, ",")
}

// limiter lets n issues through, then none.
type limiter struct{ n int }

func (l *limiter) AllowIssue(int64) bool { l.n--; return l.n >= 0 }

// tasks creates a task as AgentRQ's Host.CreateTask does: the task's row
// written in a transaction that runs store, and kept on its error. It keeps
// what it was asked for.
type tasks struct {
	db     *gorm.DB
	nextID func() int64
	// status is the new task's, notstarted when empty.
	status string
	got    addon.NewTask
	stored bool
	err    error
}

func (s *tasks) create(ctx context.Context, t addon.NewTask, store func(tx *gorm.DB, t addon.Task) error) (addon.Task, error) {
	s.got = t
	if s.err != nil {
		return addon.Task{}, s.err
	}
	status := s.status
	if status == "" {
		status = "notstarted"
	}
	out := addon.Task{ID: s.nextID(), UserID: t.UserID, WorkspaceID: t.WorkspaceID, Title: t.Title, Status: status, CreatedAt: t0, UpdatedAt: t0}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&coremodel.Task{ID: out.ID, UserID: out.UserID, WorkspaceID: out.WorkspaceID, Title: out.Title, Body: t.Body,
			Status: out.Status, Assignee: t.Assignee, CreatedAt: t0, UpdatedAt: t0}).Error; err != nil {
			return err
		}
		s.stored = true
		return store(tx, out)
	})
	if err != nil {
		return addon.Task{}, fmt.Errorf("create task: %w", err)
	}
	return out, nil
}

// bodies keeps the tasks whose bodies it was given, and the workspaces
// that wrote them.
type bodies struct {
	tasks []issuelink.Task
	ws    []int64
}

func (b *bodies) FromBody(_ context.Context, t issuelink.Task, ws int64, _ string) {
	b.tasks, b.ws = append(b.tasks, t), append(b.ws, ws)
}

// template is a SQLite file with AgentRQ's tables, as addontest makes
// them, and the add-on's, made once: each test opens a copy.
var template = sync.OnceValues(func() ([]byte, error) {
	dir, err := os.MkdirTemp("", "issues")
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
	path := filepath.Join(t.TempDir(), "i.db")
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

// newRepo is the add-on's repository on db, as the add-on builds it.
func newRepo(db *gorm.DB) projectrepo.Repository {
	return projectrepo.New(func(context.Context) *gorm.DB { return db }, caller)
}

func caps() Caps {
	return Caps{MaxIssuesPerProject: 100, MaxWorkspacesPerProject: 5}
}

type fixture struct {
	ctx    context.Context
	db     *gorm.DB
	c      Controller
	events *events
	tasks  *tasks
	bodies *bodies
}

// accounts are the server's.
var accounts = peopletest.Users(addon.User{ID: alice, Email: "a@x.io", Name: "Alice", Picture: "a.png"},
	addon.User{ID: bob, Email: "b@x.io", Name: "Bob"}, addon.User{ID: carol, Email: "c@x.io", Name: "Carol"})

// newFixture is team 1 with the key ENG, Alice and Bob, their shared
// workspaces and the project P with Alice's on it.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	db := openDB(t)
	for _, row := range []any{
		&teammodel.Team{ID: 1, Name: "core", Version: 1, CreatedAt: t0},
		&projectmodel.TeamKey{TeamID: 1, IssueKey: "ENG"},
		&teammodel.TeamMember{ID: 1, TeamID: 1, UserID: alice},
		&teammodel.TeamMember{ID: 2, TeamID: 1, UserID: bob},
		&coremodel.Workspace{ID: backend, UserID: alice, Name: "backend"},
		&coremodel.Workspace{ID: docs, UserID: bob, Name: "docs"},
		&teammodel.TeamWorkspace{ID: 50, TeamID: 1, Name: "Backend", NameKey: "backend"},
		&teammodel.TeamWorkspace{ID: 52, TeamID: 1, Name: "Docs", NameKey: "docs"},
		&teammodel.WorkspaceShare{ID: 1, TeamID: 1, WorkspaceID: backend, UserID: alice, TeamWorkspaceID: 50},
		&teammodel.WorkspaceShare{ID: 2, TeamID: 1, WorkspaceID: docs, UserID: bob, TeamWorkspaceID: 52},
		&projectmodel.Project{ID: project, TeamID: 1, Name: "P", Status: projectmodel.ProjectStatusOngoing, Version: 1, CreatedByUserID: alice},
		&projectmodel.ProjectWorkspace{ID: 1, TeamID: 1, ProjectID: project, WorkspaceID: backend, UserID: alice},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	ids := sequence()
	ev := &events{}
	tk := &tasks{db: db, nextID: ids}
	bd := &bodies{}
	c := New(Params{Repository: newRepo(db), CreateTask: tk.create, Bodies: bd, NextID: ids, Events: ev, Caller: caller, Limiter: &limiter{n: 100}, Caps: caps(), Users: accounts,
		Origin: origin + "/", Origins: []string{homeOrigin}, Now: func() time.Time { return t0 }})
	return &fixture{ctx: context.Background(), db: db, c: c, events: ev, tasks: tk, bodies: bd}
}

func ptr[T any](v T) *T { return &v }

// teamErr reports whether err is a TeamError of kind whose message holds
// want.
func teamErr(err error, kind projectentity.TeamErrorKind, want string) bool {
	var te *projectentity.TeamError
	return errors.As(err, &te) && te.Kind == kind && strings.Contains(te.Message, want)
}

// create makes an issue in P as Alice.
func (f *fixture) create(t *testing.T, title string, set func(*projectentity.IssueFields)) projectentity.IssueDetail {
	t.Helper()
	fields := projectentity.IssueFields{Title: ptr(title), ProjectID: ptr(project)}
	if set != nil {
		set(&fields)
	}
	d, err := f.c.CreateIssue(f.ctx, projectentity.CreateIssueRequest{UserID: alice, TeamID: 1, Fields: fields})
	if err != nil {
		t.Fatalf("create %s: %v", title, err)
	}
	return d
}

func ref(id int64) projectentity.IssueRef {
	return projectentity.IssueRef{UserID: alice, TeamID: 1, IssueID: id}
}

func TestIssueRefusalsFromTheRepository(t *testing.T) {
	other := errors.New("other")
	for _, c := range []struct {
		in   error
		kind projectentity.TeamErrorKind
		want string
	}{
		{&projectrepo.ProjectCapReached{Cap: projectrepo.CapIssues, Limit: 3}, projectentity.TeamThrottled, "this project has reached its limit of 3 issues: delete one, or move one to another project, first"},
		{&projectrepo.ProjectCapReached{Cap: projectrepo.CapIssues, Limit: 1}, projectentity.TeamThrottled, "limit of 1 issue:"},
		{&projectrepo.ProjectCapReached{Cap: projectrepo.CapIssues, Limit: 1, Need: 1}, projectentity.TeamThrottled, "limit of 1 issue:"},
		{&projectrepo.ProjectCapReached{Cap: projectrepo.CapIssues, Limit: 50, Need: 2}, projectentity.TeamThrottled, "this project's limit of 50 issues leaves too little room for this issue and its 1 sub-issue: delete some, or move some to another project, first"},
		{&projectrepo.ProjectCapReached{Cap: projectrepo.CapIssues, Limit: 50, Need: 5}, projectentity.TeamThrottled, "this issue and its 4 sub-issues:"},
		{&projectrepo.ProjectCapReached{Cap: projectrepo.CapIssueLinks, Limit: 1}, projectentity.TeamThrottled, "this issue has reached its limit of 1 link, and the links removed from it count too"},
		{&projectrepo.ProjectCapReached{Cap: projectrepo.CapProjectWorkspaces, Limit: 2}, projectentity.TeamThrottled, "this project has reached its limit of 2 workspaces: take one off it first"},
		{projectrepo.ErrProjectArchived, projectentity.TeamConflict, "archived"},
		{projectrepo.ErrIssueParent, projectentity.TeamInvalid, "top-level issue"},
		{projectrepo.ErrMilestoneNotInProject, projectentity.TeamInvalid, "milestone"},
		{projectrepo.ErrIssueTaskOpen, projectentity.TeamConflict, "its status follows its tasks, and only a person sets it meanwhile"},
		{projectrepo.ErrIssueTasksElsewhere, projectentity.TeamConflict, "add the workspace"},
		{projectrepo.ErrWorkspaceTasksHidden, projectentity.TeamInvalid, "tasks visible"},
		{fmt.Errorf("wrapped: %w", projectentity.ErrIssueTaskStatus), projectentity.TeamInvalid, "notstarted"},
	} {
		if got := fromRepo(c.in); !teamErr(got, c.kind, c.want) {
			t.Errorf("fromRepo(%v) = %v, want a %v saying %q", c.in, got, c.kind, c.want)
		}
	}
	var ve *projectentity.TeamVersionError
	if got := fromRepo(&coredb.TeamVersionConflict{Current: 4, Of: "issue"}); !errors.As(got, &ve) || ve.Version != 4 || ve.Of != "issue" {
		t.Errorf("a version conflict became %v", got)
	}
	if got := fromRepo(projectrepo.ErrAssigneeNotMember); !errors.Is(got, projectentity.ErrNotFound) {
		t.Errorf("an assignee not in the team became %v, want not found", got)
	}
	if got := fromRepo(other); got != other {
		t.Errorf("another error became %v", got)
	}
}

func TestIssueFieldsAreChecked(t *testing.T) {
	f := newFixture(t)
	long := strings.Repeat("x", 256)
	for name, c := range map[string]struct {
		fields projectentity.IssueFields
		want   string
	}{
		"no title":         {projectentity.IssueFields{ProjectID: ptr(project)}, "needs a title"},
		"no project":       {projectentity.IssueFields{Title: ptr("t")}, "created in a project"},
		"an empty title":   {projectentity.IssueFields{Title: ptr("  "), ProjectID: ptr(project)}, "1 to 255"},
		"a long title":     {projectentity.IssueFields{Title: ptr(long), ProjectID: ptr(project)}, "1 to 255"},
		"two lines":        {projectentity.IssueFields{Title: ptr("a\nb"), ProjectID: ptr(project)}, "one line"},
		"a long text":      {projectentity.IssueFields{Title: ptr("t"), ProjectID: ptr(project), Description: ptr(strings.Repeat("x", 64<<10+1))}, "64 KiB"},
		"a status":         {projectentity.IssueFields{Title: ptr("t"), ProjectID: ptr(project), Status: ptr("done")}, "status is backlog"},
		"a priority":       {projectentity.IssueFields{Title: ptr("t"), ProjectID: ptr(project), Priority: ptr("asap")}, "priority is none"},
		"project 0":        {projectentity.IssueFields{Title: ptr("t"), ProjectID: ptr(int64(0))}, "always in a project"},
		"a due date":       {projectentity.IssueFields{Title: ptr("t"), ProjectID: ptr(project), DueDate: ptr("tomorrow")}, "calendar day"},
		"a milestone else": {projectentity.IssueFields{Title: ptr("t"), ProjectID: ptr(project), MilestoneID: ptr(int64(9))}, "milestone"},
	} {
		if _, err := f.c.CreateIssue(f.ctx, projectentity.CreateIssueRequest{UserID: alice, TeamID: 1, Fields: c.fields}); !teamErr(err, projectentity.TeamInvalid, c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
	if _, err := f.c.UpdateIssue(f.ctx, projectentity.UpdateIssueRequest{UserID: alice, TeamID: 1, IssueID: 1}); !teamErr(err, projectentity.TeamInvalid, "version") {
		t.Errorf("an update without a version: %v", err)
	}
	if _, err := f.c.UpdateIssue(f.ctx, projectentity.UpdateIssueRequest{UserID: alice, TeamID: 1, IssueID: 1, Version: 1}); !teamErr(err, projectentity.TeamInvalid, "sets nothing") {
		t.Errorf("an update that sets nothing: %v", err)
	}
	if _, err := f.c.UpdateIssue(f.ctx, projectentity.UpdateIssueRequest{UserID: alice, TeamID: 1, IssueID: 1, Version: 1,
		Fields: projectentity.IssueFields{Title: ptr("")}}); !teamErr(err, projectentity.TeamInvalid, "title") {
		t.Errorf("an update to an empty title: %v", err)
	}
	if err := f.c.DeleteIssue(f.ctx, ref(1)); !teamErr(err, projectentity.TeamInvalid, "version") {
		t.Errorf("a delete without a version: %v", err)
	}
	if _, err := f.c.WorkOnIssue(f.ctx, projectentity.WorkOnIssueRequest{Ref: ref(1)}); !teamErr(err, projectentity.TeamInvalid, "workspace") {
		t.Errorf("work on it in no workspace: %v", err)
	}
}

func TestIssueCreationIsThrottled(t *testing.T) {
	f := newFixture(t)
	f.c.(*controller).limiter = &limiter{n: 1}
	f.create(t, "first", nil)
	_, err := f.c.CreateIssue(f.ctx, projectentity.CreateIssueRequest{UserID: alice, TeamID: 1, Fields: projectentity.IssueFields{Title: ptr("second"), ProjectID: ptr(project)}})
	if !teamErr(err, projectentity.TeamThrottled, "too many issues") {
		t.Errorf("past the limit: %v", err)
	}
}

func TestIssueLifecycle(t *testing.T) {
	f := newFixture(t)
	parent := f.create(t, "Parent", func(fl *projectentity.IssueFields) {
		fl.Description, fl.Priority, fl.AssigneeUserID, fl.DueDate = ptr("Do the thing."), ptr("high"), ptr(bob), ptr("2027-01-15")
	})
	p := parent.Issue
	if p.Identifier != "ENG-1" || p.Number != 1 || p.Status != projectentity.IssueStatusBacklog || p.Priority != projectentity.IssuePriorityHigh ||
		p.Assignee == nil || p.Assignee.Name != "Bob" || p.CreatedBy.Name != "Alice" || p.ProjectName != "P" || p.DueDate != "2027-01-15" {
		t.Fatalf("created %+v", p)
	}
	if got := f.events.take(); got != fmt.Sprintf("issue_create team_issue:%d team:1 ws:0", p.ID) {
		t.Errorf("published %s", got)
	}
	sub := f.create(t, "Sub", func(fl *projectentity.IssueFields) { fl.ParentID = ptr(p.ID); fl.Status = ptr("ongoing") })
	if sub.Issue.StartedAt == nil || sub.Parent == nil || sub.Parent.Identifier != "ENG-1" || sub.Parent.Description != "" {
		t.Errorf("a sub-issue created ongoing: %+v, parent %+v", sub.Issue, sub.Parent)
	}
	done := f.create(t, "Done", func(fl *projectentity.IssueFields) { fl.Status = ptr("completed"); fl.MilestoneID = nil })
	if done.Issue.CompletedAt == nil {
		t.Errorf("an issue created completed has no completion: %+v", done.Issue)
	}
	f.events.take()

	// Read by id and by identifier, any case.
	got, err := f.c.GetIssue(f.ctx, ref(p.ID))
	if err != nil || len(got.SubIssues) != 1 || got.SubIssues[0].Title != "Sub" || got.Issue.SubIssues != 1 || got.Parent != nil {
		t.Fatalf("read: %+v, %v", got, err)
	}
	byKey, err := f.c.GetIssue(f.ctx, projectentity.IssueRef{UserID: bob, TeamID: 1, Key: "eng", Number: 1})
	if err != nil || byKey.Issue.ID != p.ID {
		t.Errorf("read as eng-1: %+v, %v", byKey.Issue, err)
	}
	if _, err := f.c.GetIssue(f.ctx, projectentity.IssueRef{UserID: bob, TeamID: 1, Key: "OPS", Number: 1}); !errors.Is(err, projectentity.ErrNotFound) {
		t.Errorf("read as OPS-1: %v, want not found", err)
	}
	if _, err := f.c.GetIssue(f.ctx, projectentity.IssueRef{UserID: bob, TeamID: 1, Key: "ENG", Number: 99}); !errors.Is(err, projectentity.ErrNotFound) {
		t.Errorf("read as ENG-99: %v, want not found", err)
	}
	if _, err := f.c.GetIssue(f.ctx, projectentity.IssueRef{UserID: carol, TeamID: 1, IssueID: p.ID}); !errors.Is(err, projectentity.ErrNotFound) {
		t.Errorf("read by a stranger: %v, want not found", err)
	}

	// Changed, with each change in its history.
	up, err := f.c.UpdateIssue(f.ctx, projectentity.UpdateIssueRequest{UserID: bob, TeamID: 1, IssueID: p.ID, Version: p.Version,
		Fields: projectentity.IssueFields{Title: ptr("Parent, renamed"), Status: ptr("blocked"), AssigneeUserID: ptr(int64(0)), DueDate: ptr("")}})
	if err != nil || up.Title != "Parent, renamed" || up.Status != projectentity.IssueStatusBlocked || up.Assignee != nil || up.DueDate != "" || up.SubIssues != 1 {
		t.Fatalf("updated: %+v, %v", up, err)
	}
	if _, err := f.c.UpdateIssue(f.ctx, projectentity.UpdateIssueRequest{UserID: bob, TeamID: 1, IssueID: p.ID, Version: p.Version,
		Fields: projectentity.IssueFields{Title: ptr("x")}}); !errors.As(err, new(*projectentity.TeamVersionError)) {
		t.Errorf("a stale update: %v", err)
	}
	if got := f.events.take(); got != fmt.Sprintf("issue_update team_issue:%d team:1 ws:0", p.ID) {
		t.Errorf("published %s", got)
	}
	h, err := f.c.ListHistory(f.ctx, projectentity.IssueRef{UserID: bob, TeamID: 1, Key: "ENG", Number: 1, Limit: 3})
	if err != nil || len(h.Activities) != 3 || h.NextCursor == 0 {
		t.Fatalf("history's first page: %+v, %v", h, err)
	}
	rest, err := f.c.ListHistory(f.ctx, projectentity.IssueRef{UserID: bob, TeamID: 1, IssueID: p.ID, Cursor: h.NextCursor})
	if err != nil || rest.NextCursor != 0 {
		t.Fatalf("history's rest: %+v, %v", rest, err)
	}
	var lines []string
	for _, a := range append(h.Activities, rest.Activities...) {
		lines = append(lines, fmt.Sprintf("%s %s>%s by %s", a.Action, a.From, a.To, a.Actor.Name))
	}
	want := "created > by Alice|assigneeChanged >Bob by Alice|edited > by Bob|statusChanged backlog>blocked by Bob|assigneeChanged Bob> by Bob"
	if strings.Join(lines, "|") != want {
		t.Errorf("history %s\nwant %s", strings.Join(lines, "|"), want)
	}
	if _, err := f.c.ListHistory(f.ctx, projectentity.IssueRef{UserID: carol, TeamID: 1, IssueID: p.ID}); !errors.Is(err, projectentity.ErrNotFound) {
		t.Errorf("a stranger's history: %v", err)
	}

	// Deleted: its sub-issue is top level.
	if err := f.c.DeleteIssue(f.ctx, projectentity.IssueRef{UserID: alice, TeamID: 1, IssueID: p.ID, Version: 1}); !errors.As(err, new(*projectentity.TeamVersionError)) {
		t.Errorf("a stale delete: %v", err)
	}
	if err := f.c.DeleteIssue(f.ctx, projectentity.IssueRef{UserID: alice, TeamID: 1, IssueID: p.ID, Version: up.Version}); err != nil {
		t.Fatal(err)
	}
	// Its sub-issue lost its parent: its page reads it again.
	if got := f.events.take(); got != fmt.Sprintf("issue_delete team_issue:%d team:1 ws:0,issue_sync team_issue:%d team:1 ws:0", p.ID, sub.Issue.ID) {
		t.Errorf("published %s", got)
	}
	s, err := f.c.GetIssue(f.ctx, ref(sub.Issue.ID))
	if err != nil || s.Issue.ParentID != 0 || s.Parent != nil {
		t.Errorf("the sub-issue after: %+v, %v", s.Issue, err)
	}
}

func TestIssueSearchPagesAndFilters(t *testing.T) {
	f := newFixture(t)
	a := f.create(t, "Fix the login", func(fl *projectentity.IssueFields) { fl.Priority = ptr("urgent") }).Issue
	b := f.create(t, "Write docs", func(fl *projectentity.IssueFields) { fl.ParentID = ptr(a.ID); fl.AssigneeUserID = ptr(bob) }).Issue
	c := f.create(t, "Tidy up", nil).Issue
	search := func(rq projectentity.SearchIssuesRequest) projectentity.IssuePage {
		t.Helper()
		rq.UserID, rq.TeamID = alice, 1
		page, err := f.c.SearchIssues(f.ctx, rq)
		if err != nil {
			t.Fatal(err)
		}
		return page
	}
	titles := func(p projectentity.IssuePage) string {
		var out []string
		for _, i := range p.Issues {
			out = append(out, i.Title)
			if i.Description != "" {
				t.Errorf("a row carries its description: %+v", i)
			}
		}
		return strings.Join(out, "|")
	}
	first := search(projectentity.SearchIssuesRequest{Limit: 2})
	if titles(first) != "Fix the login|Write docs" || first.NextCursor != b.ID || first.Issues[0].SubIssues != 1 {
		t.Errorf("the first page: %s, next %d, %+v", titles(first), first.NextCursor, first.Issues[0])
	}
	if next := search(projectentity.SearchIssuesRequest{Cursor: first.NextCursor, Limit: 99}); titles(next) != "Tidy up" || next.NextCursor != 0 {
		t.Errorf("the next page: %s, next %d", titles(next), next.NextCursor)
	}
	for name, c := range map[string]struct {
		rq   projectentity.SearchIssuesRequest
		want string
	}{
		"words, any case": {projectentity.SearchIssuesRequest{Q: "  LOGIN "}, "Fix the login"},
		"an identifier":   {projectentity.SearchIssuesRequest{Q: "eng-2"}, "Write docs"},
		"not an id":       {projectentity.SearchIssuesRequest{Q: "eng-0"}, ""},
		"unassigned":      {projectentity.SearchIssuesRequest{Assignee: projectentity.IssueAssignee{Unassigned: true}}, "Fix the login|Tidy up"},
		"assigned to Bob": {projectentity.SearchIssuesRequest{Assignee: projectentity.IssueAssignee{UserID: bob}}, "Write docs"},
		"a priority":      {projectentity.SearchIssuesRequest{Priorities: []projectentity.IssuePriority{projectentity.IssuePriorityUrgent}}, "Fix the login"},
		"a status":        {projectentity.SearchIssuesRequest{Statuses: []projectentity.IssueStatus{projectentity.IssueStatusOngoing}}, ""},
		"top level":       {projectentity.SearchIssuesRequest{TopLevel: true, ProjectID: project}, "Fix the login|Tidy up"},
		"under a":         {projectentity.SearchIssuesRequest{ParentID: a.ID}, "Write docs"},
	} {
		if got := titles(search(c.rq)); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	_ = c
	// Text shaped like an identifier of no issue still finds titles.
	f.create(t, "Bug-2 crash", nil)
	if got := titles(search(projectentity.SearchIssuesRequest{Q: "bug-2"})); got != "Bug-2 crash" {
		t.Errorf("bug-2: %q", got)
	}
	if _, err := f.c.SearchIssues(f.ctx, projectentity.SearchIssuesRequest{UserID: carol, TeamID: 1}); !errors.Is(err, projectentity.ErrNotFound) {
		t.Errorf("a stranger searching: %v", err)
	}
}

func TestIssueWorkOnIt(t *testing.T) {
	f := newFixture(t)
	iss := f.create(t, "Ship it", func(fl *projectentity.IssueFields) { fl.Description = ptr("  All of it.  ") }).Issue
	f.events.take()
	ctx := withCaller(f.ctx, addon.Caller{Origin: "mcp", WorkspaceID: docs})
	res, err := f.c.WorkOnIssue(ctx, projectentity.WorkOnIssueRequest{Ref: projectentity.IssueRef{UserID: bob, TeamID: 1, Key: "ENG", Number: 1}, WorkspaceID: docs,
		BySupervisor: true, Task: projectentity.TaskChoices{ChosenAgent: "claude", ChosenModel: "opus", ChosenEffort: "high", AllowAllCommands: true, ClearContext: true}})
	if err != nil {
		t.Fatal(err)
	}
	rq := f.tasks.got
	wantBody := "ENG-1: Ship it\n\n" + origin + "/teams/" + monoflake.ID(1).String() + "/issues/ENG-1\n\nAll of it.\n"
	want := addon.NewTask{UserID: bob, WorkspaceID: docs, Title: "Ship it", Body: wantBody, Assignee: "agent", BySupervisor: true,
		AllowAllCommands: true, ClearContext: true, ChosenAgent: "claude", ChosenModel: "opus", ChosenEffort: "high"}
	if !reflect.DeepEqual(rq, want) || !f.tasks.stored {
		t.Errorf("the task asked for: %+v\nwant %+v", rq, want)
	}
	// Its body's links are read onto the issue, as the agent's workspace wrote them.
	if len(f.bodies.tasks) != 1 || f.bodies.tasks[0] != (issuelink.Task{ID: res.Task.ID, UserID: bob, WorkspaceID: docs, IssueID: iss.ID}) || f.bodies.ws[0] != docs {
		t.Errorf("bodies read %+v by %v", f.bodies.tasks, f.bodies.ws)
	}
	if res.MappedWorkspace != docs || res.Workspace.ID != docs || res.Workspace.OwnerName != "Bob" || res.Workspace.SharedName != "docs" ||
		res.Task.Title != "Ship it" || res.Task.Status != "notstarted" || res.Task.Assignee != "agent" || res.Task.UserID != bob || res.Task.WorkspaceID != docs {
		t.Errorf("the response: %+v", res)
	}
	is := res.Issue.Issue
	if is.Status != projectentity.IssueStatusNotStarted || is.Assignee == nil || is.Assignee.UserID != bob || is.Worker == nil || is.Worker.Name != "Bob" ||
		is.Workspace == nil || is.Workspace.Name != "Docs" || is.TaskID != res.Task.ID || len(res.Issue.Tasks) != 1 || res.Issue.Tasks[0].Workspace.Name != "Docs" {
		t.Errorf("the issue after: %+v, tasks %+v", is, res.Issue.Tasks)
	}
	events := fmt.Sprintf("project_workspace_add team_project:%d team:1 ws:%d,issue_work_on team_issue:%d team:1 ws:%d", project, docs, iss.ID, docs)
	if got := f.events.take(); got != events {
		t.Errorf("published %s\nwant %s", got, events)
	}
	// Another works beside it, and both are counted, on the issue and in a search.
	second, err := f.c.WorkOnIssue(f.ctx, projectentity.WorkOnIssueRequest{Ref: ref(iss.ID), WorkspaceID: backend})
	if err != nil || len(second.Issue.Tasks) != 2 || second.Issue.Issue.Tasks != 2 || second.Issue.Issue.TasksCompleted != 0 {
		t.Errorf("a second task: %+v, %v", second.Issue, err)
	}
	if page, err := f.c.SearchIssues(f.ctx, projectentity.SearchIssuesRequest{UserID: alice, TeamID: 1}); err != nil || len(page.Issues) != 1 || page.Issues[0].Tasks != 2 {
		t.Errorf("searched with two tasks: %+v, %v", page, err)
	}
	if err := f.c.UnlinkTask(f.ctx, projectentity.IssueRef{UserID: alice, TeamID: 1, IssueID: iss.ID, ID: second.Task.ID}); err != nil {
		t.Fatal(err)
	}
	// An agent sets no status while a task is open, whichever way it calls; a person does.
	now, err := f.c.GetIssue(f.ctx, ref(iss.ID))
	if err != nil {
		t.Fatal(err)
	}
	byHand := projectentity.UpdateIssueRequest{UserID: alice, TeamID: 1, IssueID: iss.ID, Version: now.Issue.Version, Fields: projectentity.IssueFields{Status: ptr("blocked")}}
	for _, c := range []addon.Caller{{Origin: "mcp"}, {Origin: "api", AgentID: 7}} {
		if _, err := f.c.UpdateIssue(withCaller(f.ctx, c), byHand); !teamErr(err, projectentity.TeamConflict, "follows its tasks") {
			t.Errorf("a status set by %+v: %v", c, err)
		}
	}
	set, err := f.c.UpdateIssue(f.ctx, byHand)
	if err != nil || set.Status != projectentity.IssueStatusBlocked || !set.StatusByHand {
		t.Errorf("a status by hand: %+v, %v", set, err)
	}
	byHand.Version, byHand.Fields.Status = set.Version, ptr("notstarted")
	if set, err = f.c.UpdateIssue(f.ctx, byHand); err != nil || set.StatusByHand {
		t.Errorf("a status set back to its tasks': %+v, %v", set, err)
	}
	f.events.take()
	// Any member unlinks it; the issue keeps what it had.
	if err := f.c.UnlinkTask(f.ctx, projectentity.IssueRef{UserID: alice, TeamID: 1, IssueID: iss.ID, ID: 424242}); !errors.Is(err, projectentity.ErrNotFound) {
		t.Errorf("unlinking a task not on it: %v", err)
	}
	if err := f.c.UnlinkTask(f.ctx, projectentity.IssueRef{UserID: alice, TeamID: 1, IssueID: iss.ID, ID: res.Task.ID}); err != nil {
		t.Fatal(err)
	}
	if got := f.events.take(); got != fmt.Sprintf("issue_task_unlink team_issue:%d team:1 ws:0", iss.ID) {
		t.Errorf("published %s", got)
	}
	after, _ := f.c.GetIssue(f.ctx, ref(iss.ID))
	if after.Issue.TaskID != 0 || after.Issue.Worker == nil || after.Issue.Status != projectentity.IssueStatusNotStarted || len(after.Tasks) != 0 {
		t.Errorf("after the unlink: %+v", after)
	}
	// A task in a workspace already on the project maps nothing.
	res, err = f.c.WorkOnIssue(f.ctx, projectentity.WorkOnIssueRequest{Ref: ref(iss.ID), WorkspaceID: backend, Task: projectentity.TaskChoices{Assignee: "human"}})
	if err != nil || res.MappedWorkspace != 0 || f.tasks.got.Assignee != "human" {
		t.Errorf("in Alice's backend: %+v, %v", res, err)
	}
	if got := f.events.take(); got != fmt.Sprintf("issue_work_on team_issue:%d team:1 ws:%d", iss.ID, backend) {
		t.Errorf("published %s", got)
	}
	f.tasks.got, f.tasks.stored = addon.NewTask{}, false
	if _, err := f.c.WorkOnIssue(f.ctx, projectentity.WorkOnIssueRequest{Ref: projectentity.IssueRef{UserID: alice, TeamID: 1, IssueID: 424242}, WorkspaceID: backend}); !errors.Is(err, projectentity.ErrNotFound) || f.tasks.stored {
		t.Errorf("on no issue: %v, asked for a task %+v", err, f.tasks.got)
	}
	// A title and body of the person's own replace the issue's; a bad title is refused, a blank body keeps the issue's.
	if _, err := f.c.WorkOnIssue(f.ctx, projectentity.WorkOnIssueRequest{Ref: ref(iss.ID), WorkspaceID: backend, Title: "two\nlines"}); !teamErr(err, projectentity.TeamInvalid, "task's title") {
		t.Errorf("a bad title: %v", err)
	}
	if err := f.c.UnlinkTask(f.ctx, projectentity.IssueRef{UserID: alice, TeamID: 1, IssueID: iss.ID, ID: res.Task.ID}); err != nil {
		t.Fatal(err)
	}
	body := "Only the login page."
	if _, err := f.c.WorkOnIssue(f.ctx, projectentity.WorkOnIssueRequest{Ref: ref(iss.ID), WorkspaceID: backend, Title: "  ENG-1 Ship it  ", Body: &body}); err != nil {
		t.Fatal(err)
	}
	if got := f.tasks.got; got.Title != "ENG-1 Ship it" || got.Body != body {
		t.Errorf("the task asked for %q %q", got.Title, got.Body)
	}
	cur, _ := f.c.GetIssue(f.ctx, ref(iss.ID))
	if err := f.c.UnlinkTask(f.ctx, projectentity.IssueRef{UserID: alice, TeamID: 1, IssueID: iss.ID, ID: cur.Issue.TaskID}); err != nil {
		t.Fatal(err)
	}
	blank := "  "
	if _, err := f.c.WorkOnIssue(f.ctx, projectentity.WorkOnIssueRequest{Ref: ref(iss.ID), WorkspaceID: backend, Body: &blank}); err != nil || f.tasks.got.Body != wantBody {
		t.Errorf("a blank body: %q, %v", f.tasks.got.Body, err)
	}
	if _, err := f.c.WorkOnIssue(f.ctx, projectentity.WorkOnIssueRequest{Ref: projectentity.IssueRef{UserID: alice, TeamID: 1, IssueID: 424242}, WorkspaceID: backend}); !errors.Is(err, projectentity.ErrNotFound) {
		t.Errorf("on no issue: %v", err)
	}
	f.tasks.err = errDB
	if _, err := f.c.WorkOnIssue(f.ctx, projectentity.WorkOnIssueRequest{Ref: ref(iss.ID), WorkspaceID: backend}); !errors.Is(err, errDB) {
		t.Errorf("the task refused: %v", err)
	}
	// AgentRQ's refusal, a task's limit say, is passed on as it is, for
	// REST and the tools to word.
	limit := &addon.Refusal{Status: 429, Message: "rate limit exceeded"}
	f.tasks.err = limit
	if _, err := f.c.WorkOnIssue(f.ctx, projectentity.WorkOnIssueRequest{Ref: ref(iss.ID), WorkspaceID: backend}); err != limit {
		t.Errorf("AgentRQ refused the task: %v", err)
	}
}

func TestIssueRepositoryFailures(t *testing.T) {
	ctx := context.Background()
	row := projectrepo.IssueRow{Issue: projectmodel.Issue{ID: 5, TeamID: 1, ProjectID: project, ParentID: 4, Version: 1}, TeamKey: "ENG"}
	r := ref(5)
	any := gomock.Any()
	work := projectentity.WorkOnIssueRequest{Ref: r, WorkspaceID: backend}
	created := addon.Task{ID: 9}
	for name, c := range map[string]struct {
		expect func(m *MockRepository, tk *mockTasks)
		call   func(c Controller) error
	}{
		"search, the member": {func(m *MockRepository, _ *mockTasks) {
			m.EXPECT().GetTeamMember(any, any, any).Return(teammodel.TeamMember{}, errDB)
		}, func(c Controller) error {
			_, err := c.SearchIssues(ctx, projectentity.SearchIssuesRequest{})
			return err
		}},
		"search, the rows": {func(m *MockRepository, _ *mockTasks) {
			m.EXPECT().GetTeamMember(any, any, any).Return(teammodel.TeamMember{}, nil)
			m.EXPECT().SearchIssues(any, any).Return(nil, errDB)
		}, func(c Controller) error {
			_, err := c.SearchIssues(ctx, projectentity.SearchIssuesRequest{})
			return err
		}},
		"search, the sub-issues": {func(m *MockRepository, _ *mockTasks) {
			m.EXPECT().GetTeamMember(any, any, any).Return(teammodel.TeamMember{}, nil)
			m.EXPECT().SearchIssues(any, any).Return([]projectrepo.IssueRow{row}, nil)
			m.EXPECT().CountSubIssues(any, any).Return(nil, errDB)
		}, func(c Controller) error {
			_, err := c.SearchIssues(ctx, projectentity.SearchIssuesRequest{})
			return err
		}},
		"search, the tasks": {func(m *MockRepository, _ *mockTasks) {
			m.EXPECT().GetTeamMember(any, any, any).Return(teammodel.TeamMember{}, nil)
			m.EXPECT().SearchIssues(any, any).Return([]projectrepo.IssueRow{row}, nil)
			m.EXPECT().CountSubIssues(any, any).Return(nil, nil)
			m.EXPECT().CountIssueTasks(any, any).Return(nil, errDB)
		}, func(c Controller) error {
			_, err := c.SearchIssues(ctx, projectentity.SearchIssuesRequest{})
			return err
		}},
		"get, its count of tasks": {func(m *MockRepository, _ *mockTasks) {
			m.EXPECT().GetIssue(any, any, any, int64(5)).Return(row, nil)
			m.EXPECT().GetIssue(any, any, any, int64(4)).Return(projectrepo.IssueRow{}, coredb.ErrNotFound)
			m.EXPECT().SearchIssues(any, any).Return(nil, nil)
			m.EXPECT().CountSubIssues(any, any).Return(nil, nil)
			m.EXPECT().CountIssueTasks(any, any).Return(nil, errDB)
		}, func(c Controller) error { _, err := c.GetIssue(ctx, r); return err }},
		"get, its parent": {func(m *MockRepository, _ *mockTasks) {
			m.EXPECT().GetIssue(any, any, any, int64(5)).Return(row, nil)
			m.EXPECT().GetIssue(any, any, any, int64(4)).Return(projectrepo.IssueRow{}, errDB)
		}, func(c Controller) error { _, err := c.GetIssue(ctx, r); return err }},
		"get, its sub-issues": {func(m *MockRepository, _ *mockTasks) {
			m.EXPECT().GetIssue(any, any, any, int64(5)).Return(row, nil)
			m.EXPECT().GetIssue(any, any, any, int64(4)).Return(projectrepo.IssueRow{}, coredb.ErrNotFound)
			m.EXPECT().SearchIssues(any, any).Return(nil, errDB)
		}, func(c Controller) error { _, err := c.GetIssue(ctx, r); return err }},
		"get, its count": {func(m *MockRepository, _ *mockTasks) {
			m.EXPECT().GetIssue(any, any, any, int64(5)).Return(row, nil)
			m.EXPECT().GetIssue(any, any, any, int64(4)).Return(projectrepo.IssueRow{}, coredb.ErrNotFound)
			m.EXPECT().SearchIssues(any, any).Return([]projectrepo.IssueRow{{}}, nil)
			m.EXPECT().CountSubIssues(any, any).Return(nil, errDB)
		}, func(c Controller) error { _, err := c.GetIssue(ctx, r); return err }},
		"get, its sub-issues' blockers": {func(m *MockRepository, _ *mockTasks) {
			m.EXPECT().GetIssue(any, any, any, int64(5)).Return(row, nil)
			m.EXPECT().GetIssue(any, any, any, int64(4)).Return(projectrepo.IssueRow{}, coredb.ErrNotFound)
			m.EXPECT().SearchIssues(any, any).Return([]projectrepo.IssueRow{{}}, nil)
			m.EXPECT().CountSubIssues(any, any).Return(nil, nil)
			m.EXPECT().CountIssueTasks(any, any).Return(nil, nil)
			m.EXPECT().CountOpenBlockers(any, any).Return(nil, errDB)
		}, func(c Controller) error { _, err := c.GetIssue(ctx, r); return err }},
		"get, its blockers": {func(m *MockRepository, _ *mockTasks) {
			m.EXPECT().GetIssue(any, any, any, int64(5)).Return(row, nil)
			m.EXPECT().GetIssue(any, any, any, int64(4)).Return(projectrepo.IssueRow{}, coredb.ErrNotFound)
			m.EXPECT().SearchIssues(any, any).Return(nil, nil)
			m.EXPECT().CountSubIssues(any, any).Return(nil, nil)
			m.EXPECT().CountIssueTasks(any, any).Return(nil, nil)
			m.EXPECT().ListIssueBlockers(any, any).Return(nil, nil, errDB)
		}, func(c Controller) error { _, err := c.GetIssue(ctx, r); return err }},
		"get, its tasks": {func(m *MockRepository, _ *mockTasks) {
			m.EXPECT().GetIssue(any, any, any, int64(5)).Return(row, nil)
			m.EXPECT().GetIssue(any, any, any, int64(4)).Return(projectrepo.IssueRow{}, coredb.ErrNotFound)
			m.EXPECT().SearchIssues(any, any).Return(nil, nil)
			m.EXPECT().CountSubIssues(any, any).Return(nil, nil)
			m.EXPECT().CountIssueTasks(any, any).Return(nil, nil)
			m.EXPECT().ListIssueBlockers(any, any).Return(nil, nil, nil)
			m.EXPECT().ListIssueTasks(any, any).Return(nil, errDB)
		}, func(c Controller) error { _, err := c.GetIssue(ctx, r); return err }},
		"create": {func(m *MockRepository, _ *mockTasks) {
			m.EXPECT().CreateIssue(any, any, any).Return(projectrepo.IssueRow{}, errDB)
		}, func(c Controller) error {
			_, err := c.CreateIssue(ctx, projectentity.CreateIssueRequest{Fields: projectentity.IssueFields{Title: ptr("t"), ProjectID: ptr(project)}})
			return err
		}},
		"update": {func(m *MockRepository, _ *mockTasks) {
			m.EXPECT().UpdateIssue(any, any, any, any).Return(projectrepo.IssueRow{}, errDB)
		}, func(c Controller) error {
			_, err := c.UpdateIssue(ctx, projectentity.UpdateIssueRequest{Version: 1, Fields: projectentity.IssueFields{Title: ptr("t")}})
			return err
		}},
		"update, its sub-issues": {func(m *MockRepository, _ *mockTasks) {
			m.EXPECT().UpdateIssue(any, any, any, any).Return(row, nil)
			m.EXPECT().CountSubIssues(any, any).Return(nil, errDB)
		}, func(c Controller) error {
			_, err := c.UpdateIssue(ctx, projectentity.UpdateIssueRequest{Version: 1, Fields: projectentity.IssueFields{Title: ptr("t")}})
			return err
		}},
		"delete": {func(m *MockRepository, _ *mockTasks) {
			m.EXPECT().DeleteIssue(any, any).Return(errDB)
		}, func(c Controller) error { return c.DeleteIssue(ctx, projectentity.IssueRef{Version: 1}) }},
		"unlink": {func(m *MockRepository, _ *mockTasks) {
			m.EXPECT().UnlinkIssueTask(any, any, any).Return(errDB)
		}, func(c Controller) error { return c.UnlinkTask(ctx, r) }},
		"history, the issue": {func(m *MockRepository, _ *mockTasks) {
			m.EXPECT().GetIssue(any, any, any, any).Return(projectrepo.IssueRow{}, errDB)
		}, func(c Controller) error { _, err := c.ListHistory(ctx, r); return err }},
		"history, its rows": {func(m *MockRepository, _ *mockTasks) {
			m.EXPECT().GetIssue(any, any, any, any).Return(row, nil)
			m.EXPECT().ListIssueActivities(any, any, any, any, any).Return(nil, errDB)
		}, func(c Controller) error { _, err := c.ListHistory(ctx, r); return err }},
		"work on it, its workspace": {func(m *MockRepository, tk *mockTasks) {
			m.EXPECT().GetIssue(any, any, any, any).Return(row, nil)
			tk.res = created
			m.EXPECT().TeamWorkspaceInfo(any, any).Return(projectrepo.TeamWorkspaceRow{}, errDB)
		}, func(c Controller) error { _, err := c.WorkOnIssue(ctx, work); return err }},
		"work on it, reading it again": {func(m *MockRepository, tk *mockTasks) {
			m.EXPECT().GetIssue(any, any, any, any).Return(row, nil)
			tk.res = created
			m.EXPECT().TeamWorkspaceInfo(any, any).Return(projectrepo.TeamWorkspaceRow{}, nil)
			m.EXPECT().GetIssue(any, any, any, any).Return(projectrepo.IssueRow{}, errDB)
		}, func(c Controller) error { _, err := c.WorkOnIssue(ctx, work); return err }},
		"work on it, its detail": {func(m *MockRepository, tk *mockTasks) {
			m.EXPECT().GetIssue(any, any, any, any).Return(row, nil)
			tk.res = created
			m.EXPECT().TeamWorkspaceInfo(any, any).Return(projectrepo.TeamWorkspaceRow{}, nil)
			m.EXPECT().GetIssue(any, any, any, any).Return(row, nil)
			m.EXPECT().GetIssue(any, any, any, any).Return(projectrepo.IssueRow{}, errDB)
		}, func(c Controller) error { _, err := c.WorkOnIssue(ctx, work); return err }},
	} {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			m := NewMockRepository(ctrl)
			tk := &mockTasks{}
			c.expect(m, tk)
			cn := New(Params{Repository: m, CreateTask: tk.create, NextID: sequence(), Events: &events{}, Caller: caller, Caps: caps()})
			if err := c.call(cn); !errors.Is(err, errDB) {
				t.Errorf("got %v, want the database's error", err)
			}
		})
	}
}

// mockTasks answers CreateTask with res, storing nothing.
type mockTasks struct{ res addon.Task }

func (m *mockTasks) create(context.Context, addon.NewTask, func(*gorm.DB, addon.Task) error) (addon.Task, error) {
	return m.res, nil
}

func TestIssueHistoryNamesItsValues(t *testing.T) {
	key := "ENG"
	for _, c := range []struct {
		row  projectrepo.IssueActivityRow
		want string
	}{
		{projectrepo.IssueActivityRow{IssueActivity: projectmodel.IssueActivity{Action: projectmodel.IssueActionStatusChanged, FromValue: 1, ToValue: 3}}, "statusChanged backlog>ongoing"},
		{projectrepo.IssueActivityRow{IssueActivity: projectmodel.IssueActivity{Action: projectmodel.IssueActionPriorityChanged, FromValue: 0, ToValue: 1}}, "priorityChanged none>urgent"},
		{projectrepo.IssueActivityRow{IssueActivity: projectmodel.IssueActivity{Action: projectmodel.IssueActionParentChanged, FromValue: 7, ToValue: 0}, FromNumber: 3}, "parentChanged ENG-3>"},
		{projectrepo.IssueActivityRow{IssueActivity: projectmodel.IssueActivity{Action: projectmodel.IssueActionParentChanged, FromValue: 0, ToValue: 7}, ToNumber: 4}, "parentChanged >ENG-4"},
		{projectrepo.IssueActivityRow{IssueActivity: projectmodel.IssueActivity{Action: projectmodel.IssueActionTaskLinked, ToValue: 9}, TaskTitle: "t", TeamWorkspaceName: "Docs"}, "taskLinked > task 9 t in Docs"},
		{projectrepo.IssueActivityRow{IssueActivity: projectmodel.IssueActivity{Action: projectmodel.IssueActionTaskUnlinked, FromValue: 9}, TaskTitle: "t"}, "taskUnlinked > task 9 t in "},
		{projectrepo.IssueActivityRow{IssueActivity: projectmodel.IssueActivity{Action: projectmodel.IssueActionBlockedByRemoved, FromValue: 7}}, "blockedByRemoved >"},
		{projectrepo.IssueActivityRow{IssueActivity: projectmodel.IssueActivity{Action: projectmodel.IssueActionBlocksRemoved, FromValue: 7}, FromNumber: 5}, "blocksRemoved ENG-5>"},
		{projectrepo.IssueActivityRow{IssueActivity: projectmodel.IssueActivity{Action: projectmodel.IssueActionProjectChanged, FromValue: 1, ToValue: 2}, FromName: "P", ToName: "Q"}, "projectChanged P>Q"},
	} {
		a := activityEntity(key, c.row)
		got := fmt.Sprintf("%s %s>%s", a.Action, a.From, a.To)
		if a.TaskID != 0 {
			got += fmt.Sprintf(" task %d %s in %s", a.TaskID, a.TaskTitle, a.Workspace)
		}
		if got != c.want {
			t.Errorf("%q, want %q", got, c.want)
		}
	}
}

func TestIssueIdentifiersParse(t *testing.T) {
	for in, want := range map[string]string{
		"ENG-42": "ENG 42", " eng-7 ": "ENG 7", "EN-1": "", "ENG-": "", "ENG-x": "", "login": "", "ENG-0": "",
		"ENG-99999999999999999999": "",
	} {
		key, n, ok := parseIdentifier(in)
		got := ""
		if ok {
			got = fmt.Sprintf("%s %d", key, n)
		}
		if got != want {
			t.Errorf("parseIdentifier(%q) = %q, want %q", in, got, want)
		}
	}
}

// A task working on an issue starts as notstarted: the store refuses any
// other, before it writes a row, and a refused or failed store reads no body.
func TestStoreWorkRefusesAnotherStatus(t *testing.T) {
	f := newFixture(t)
	iss := f.create(t, "Ship it", nil).Issue
	f.tasks.status = "cron"
	if _, err := f.c.WorkOnIssue(f.ctx, projectentity.WorkOnIssueRequest{Ref: ref(iss.ID), WorkspaceID: backend}); !teamErr(err, projectentity.TeamInvalid, "notstarted") {
		t.Errorf("a cron task working on an issue: %v", err)
	}
	var n int64
	f.db.Model(&projectmodel.IssueTask{}).Count(&n)
	if n != 0 || len(f.bodies.tasks) != 0 {
		t.Errorf("stored %d issue tasks, read bodies %v", n, f.bodies.tasks)
	}
	// One its agent makes for somebody who left waits for an admin, on its issue.
	f.tasks.status = "paused"
	if out, err := f.c.WorkOnIssue(f.ctx, projectentity.WorkOnIssueRequest{Ref: ref(iss.ID), WorkspaceID: backend}); err != nil || out.Task.Status != "paused" {
		t.Errorf("a paused task working on an issue: %+v, %v", out.Issue, err)
	}
	c := f.c.(*controller)
	err := f.db.Transaction(func(tx *gorm.DB) error {
		return c.storeWork(&projectentity.IssueWork{TeamID: 1, IssueID: 424242})(tx, addon.Task{ID: 9, Status: "notstarted"})
	})
	if err == nil {
		t.Error("a task on no issue was stored")
	}
}

// What writes an issue otherwise is held to a person's rules.
func TestCheck(t *testing.T) {
	good, bad := "Build it", ""
	if err := Check(projectentity.IssueFields{Title: &good}); err != nil {
		t.Error(err)
	}
	if err := Check(projectentity.IssueFields{Title: &bad}); err == nil {
		t.Error("an issue with no title")
	}
}
