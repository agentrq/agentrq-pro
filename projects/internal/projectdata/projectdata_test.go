// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectdata

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq/backend/addon"

	"github.com/agentrq/agentrq-pro/internal/accountdata/accountdatatest"
	"github.com/agentrq/agentrq-pro/projects/internal/linkclass"
	"github.com/agentrq/agentrq-pro/projects/internal/projectconfig"
	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmapper"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
)

const (
	me = int64(7)
	// The team 1 of the file is 50 here; its workspaces 10 and 11 are 100 and
	// 101, and 12, a fork of 10, is 102.
	core = int64(50)
	here = "https://new.example"
	// Who the file names: the account, Bob, somebody whose name is blank, and
	// Bob Builder.
	aMe, aBob, aBlank, aBuilder = int64(500), int64(501), int64(502), int64(503)
)

var (
	errDown = errors.New("down")
	now     = time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	before  = now.Add(-48 * time.Hour)
	since   = now.Add(-time.Hour)
)

// store keeps what an import writes; the step named fails fails.
type store struct {
	held   bool
	state  projectmodel.ImportState
	out    projectmodel.TeamRows
	issues []projectmodel.Issue
	here   map[int64]projectmodel.Project
	people []projectmodel.ImportedPerson
	tasks  map[int64]projectmodel.TaskOnIssue
	short  int
	fails  string
	asked  []int64
	places int
	wrote  *projectmodel.TeamRows
}

func (s *store) step(name string) error {
	if s.fails == name {
		return errDown
	}
	return nil
}

func (s *store) TeamRows(context.Context, int64) (projectmodel.TeamRows, error) {
	return s.out, s.step("read")
}
func (s *store) IssueRows(_ context.Context, _, after int64, limit int) (projectmodel.TeamRows, error) {
	var page projectmodel.TeamRows
	for _, i := range s.issues {
		if i.Number > after && len(page.Issues) < limit {
			page.Issues = append(page.Issues, i)
		}
	}
	return page, s.step("issues")
}
func (s *store) AccountProjects(context.Context, int64) ([]projectmodel.Project, error) {
	return s.out.Projects, s.step("read")
}
func (s *store) ImportedProjects(_ context.Context, _ int64, ids []int64) (map[int64]projectmodel.Project, error) {
	s.asked = append(s.asked, ids...)
	return s.here, s.step("here")
}
func (s *store) ImportedPeople(_ context.Context, ids []int64) ([]projectmodel.ImportedPerson, error) {
	s.asked = append(s.asked, ids...)
	return s.people, s.step("people")
}
func (s *store) LockImportTeam(context.Context, int64) error { return s.step("lock") }
func (s *store) ImportState(context.Context, int64, int64) (projectmodel.ImportState, error) {
	return s.state, s.step("state")
}
func (s *store) OwnTasks(_ context.Context, _ int64, ids []int64, hold bool) (map[int64]projectmodel.TaskOnIssue, error) {
	s.held = hold
	s.asked = append(s.asked, ids...)
	return s.tasks, s.step("tasks")
}
func (s *store) ProjectsWithoutPlace(_ context.Context, _, _ int64, more int) (int, string, error) {
	s.places = more
	return min(s.short, more), "Your limit is reached.", s.step("place")
}
func (s *store) AddImport(_ context.Context, _, _ int64, _ time.Time, rows projectmodel.TeamRows) error {
	s.wrote = &rows
	return s.step("write")
}

// having is a store of an account with workspaces and tasks.
func having() *store {
	return &store{
		tasks: map[int64]projectmodel.TaskOnIssue{
			70: {ID: 70, UserID: me, WorkspaceID: 100, Status: "completed", UpdatedAt: before}, 71: {ID: 71, UserID: me, WorkspaceID: 102, Status: "blocked", UpdatedAt: before},
			72: {ID: 72, UserID: me, WorkspaceID: 101, Status: "blocked", UpdatedAt: before}, 73: {ID: 73, UserID: me, WorkspaceID: 100, Status: "completed", UpdatedAt: since},
			74: {ID: 74, UserID: me, WorkspaceID: 100, Status: "rejected", UpdatedAt: since},
		},
		state: projectmodel.ImportState{
			Rows: map[int64]int64{}, Names: map[int64]string{100: "site", 101: "lab"}, Parents: map[int64]int64{100: 100, 101: 101, 102: 100}, Worked: map[int64]bool{},
		},
	}
}

func controller(s *store, caps projectconfig.ProjectCapSettings) *Controller {
	id := int64(1000)
	return New(Params{Reader: s, Users: WithImported(nil, s, ""), NextID: func() int64 { id++; return id }, Origin: here + "/", Caps: caps, Now: func() time.Time { return now }})
}

func made(by int64) projectentity.DataMade {
	return projectentity.DataMade{By: by, At: before}
}

func aProject(id int64, name string, issues ...projectentity.DataIssue) projectentity.DataProject {
	return projectentity.DataProject{ID: id, Name: name, Color: "blue", Status: "ongoing", Priority: "none", Made: made(aMe), UpdatedAt: before, Issues: issues}
}

func anIssue(id, number int64) projectentity.DataIssue {
	return projectentity.DataIssue{ID: id, Number: number, Title: fmt.Sprintf("issue %d", id), Status: "backlog", Priority: "none", Made: made(aMe), UpdatedAt: before}
}

// file is one of projects, for the account that shares its workspaces and a doc
// with core.
func file(projects ...projectentity.DataProject) projectentity.TeamDataImport {
	id := int64(3000)
	for _, p := range projects {
		for i := range p.Workspaces {
			if id++; p.Workspaces[i].ID == 0 {
				p.Workspaces[i].ID = id
			}
		}
	}
	return projectentity.TeamDataImport{
		AccountID: me, Workspaces: map[int64]int64{10: 100, 11: 101, 12: 102},
		TeamID: core, FileTeamID: 1, Me: aMe,
		Data:             projectentity.TeamData{People: map[int64]string{aMe: "Alice", aBob: "Bob", aBlank: " ", aBuilder: "Bob\nBuilder"}, Key: "CTX", LastNumber: 9, Projects: projects},
		SharedWorkspaces: map[int64]bool{100: true, 101: true}, SharedDocs: map[int64]bool{30: true},
	}
}

func run(t *testing.T, s *store, caps projectconfig.ProjectCapSettings, in projectentity.TeamDataImport) (addon.DataFileResult, projectmodel.TeamRows) {
	t.Helper()
	got, did, err := controller(s, caps).Import(t.Context(), s, in, true)
	if err != nil {
		t.Fatal(err)
	}
	if did.Projects != len(s.wrote.Projects) || did.Issues != len(s.wrote.Issues) {
		t.Errorf("says it wrote %+v", did)
	}
	return got, *s.wrote
}

func counts(r addon.DataFileResult) string {
	var out []string
	for _, c := range r.Counts {
		out = append(out, fmt.Sprintf("%s: %d", c.Label, c.N))
	}
	return strings.Join(out, ", ")
}

// shown is what the person sees under label.
func shown(r addon.DataFileResult, label string) []string {
	for _, l := range r.Shown {
		if l.Label == label {
			return l.Items
		}
	}
	return nil
}

func says(t *testing.T, r addon.DataFileResult, want ...string) {
	t.Helper()
	if len(r.Skipped) != len(want) {
		t.Errorf("says %q, want %d of it", r.Skipped, len(want))
		return
	}
	for i, w := range want {
		if !strings.Contains(r.Skipped[i], w) {
			t.Errorf("says %q, want %q", r.Skipped[i], w)
		}
	}
}

func TestWithImported(t *testing.T) {
	s := &store{people: []projectmodel.ImportedPerson{{ID: 9, Name: "Bob"}}}
	users := func(_ context.Context, ids []int64) (map[int64]addon.User, error) {
		if ids[0] == 404 {
			return nil, errDown
		}
		return map[int64]addon.User{1: {ID: 1, Name: "Alice"}}, nil
	}
	got, err := WithImported(users, s, "")(t.Context(), []int64{1, 9})
	if err != nil || got[1].Name != "Alice" || got[9].Name != "Bob" || got[9].Email != "" || !slices.Equal(s.asked, []int64{9}) {
		t.Errorf("named %v asking for %v, %v", got, s.asked, err)
	}
	s.asked = nil
	if got, err := WithImported(users, s, "")(t.Context(), []int64{1}); err != nil || len(got) != 1 || len(s.asked) != 0 {
		t.Errorf("accounts alone: %v asking for %v, %v", got, s.asked, err)
	}
	if _, err := WithImported(users, s, "")(t.Context(), []int64{404}); !errors.Is(err, errDown) {
		t.Errorf("accounts that cannot be read: %v", err)
	}
	s.fails = "people"
	if _, err := WithImported(nil, s, "")(t.Context(), []int64{9}); !errors.Is(err, errDown) {
		t.Errorf("people that cannot be read: %v", err)
	}
}

// Exported again, what somebody did who came with a file and joined since is
// under the id the team's members have, once with the rest of theirs.
func TestExportNamesWhoJoinedAsTheirAccount(t *testing.T) {
	s := &store{people: []projectmodel.ImportedPerson{{ID: 9, Name: "Bob"}, {ID: 10, UserID: me}, {ID: 11, UserID: 404}}, out: projectmodel.TeamRows{
		Projects: []projectmodel.Project{{ID: 2, TeamID: core, Name: "p", LeadUserID: me, CreatedByUserID: 10}},
	}}
	for n, by := range []int64{9, 10, 11, me} {
		s.issues = append(s.issues, projectmodel.Issue{ID: int64(1000 + n), ProjectID: 2, Number: int64(n + 1), CreatorUserID: by})
	}
	users := func(_ context.Context, ids []int64) (map[int64]addon.User, error) {
		found := map[int64]addon.User{}
		if slices.Contains(ids, me) {
			found[me] = addon.User{ID: me, Name: "Alice"}
		}
		return found, nil
	}
	f := &accountdatatest.File{}
	wrote, err := New(Params{Reader: s, Users: WithImported(users, s, ""), Origin: here}).Export(t.Context(), core, f)
	if err != nil || !maps.Equal(wrote.People, map[int64]string{me: "Alice", 9: "Bob"}) {
		t.Fatalf("wrote %+v, %v", wrote, err)
	}
	d, err := projectmapper.ReadTeamData([]byte(f.Data()))
	if err != nil {
		t.Fatal(err)
	}
	var by []int64
	for _, i := range d.Projects[0].Issues {
		by = append(by, i.Made.By)
	}
	if p := d.Projects[0]; p.Lead != me || p.Made.By != me || !slices.Equal(by, []int64{9, me, 0, me}) {
		t.Errorf("led by %d, made by %d, and the issues by %v", p.Lead, p.Made.By, by)
	}
}

// Who joined with the address of somebody a file names is shown as the account
// they are, marked as what came with a file, and by no name once it is gone.
func TestWithImportedNamesWhoJoined(t *testing.T) {
	s := &store{people: []projectmodel.ImportedPerson{{ID: 9, Name: "Bob"}, {ID: 10, UserID: 1}, {ID: 11, UserID: 2}}}
	var down error
	users := func(_ context.Context, ids []int64) (map[int64]addon.User, error) {
		if slices.Contains(ids, 1) {
			return map[int64]addon.User{1: {ID: 1, Name: "Alice"}}, down
		}
		return map[int64]addon.User{}, nil
	}
	got, err := WithImported(users, s, " (imported)")(t.Context(), []int64{9, 10, 11})
	if _, gone := got[11]; err != nil || got[9].Name != "Bob (imported)" || got[10] != (addon.User{ID: 1, Name: "Alice (imported)"}) || gone {
		t.Errorf("named %v, %v", got, err)
	}
	down = errDown
	if _, err := WithImported(users, s, "")(t.Context(), []int64{10}); !errors.Is(err, errDown) {
		t.Errorf("accounts that cannot be read: %v", err)
	}
}

// What a member of the file led, was to do and did is noted for whoever joins
// with their address. One who has joined has it at once, and leads or has an
// issue only while in the team.
func TestImportForWhoJoins(t *testing.T) {
	i, j := anIssue(20, 1), anIssue(21, 2)
	i.Made.By, i.Assignee = aBob, aBob
	i.History = []projectentity.DataActivity{{Action: projectentity.IssueActionCreated, Made: made(aBob)}, {Action: projectentity.IssueActionCreated, Made: made(aMe)}}
	j.Made.By, j.Assignee = aBob, aMe
	p := aProject(2, "Launch", i, j)
	p.Lead = aBob
	s, in := having(), file(p)
	got, did, err := controller(s, projectconfig.ProjectCapSettings{}).Import(t.Context(), s, in, true)
	if err != nil || !maps.Equal(did.Work, map[int64]projectentity.ImportedWork{aBob: {Issues: 2, Entries: 1, Chosen: 2}}) {
		t.Errorf("it counts %+v, %v", did.Work, err)
	}
	pr := s.wrote.Projects[0]
	if want := []projectmodel.ImportedChoice{{RowID: pr.ID, TeamID: core, FileID: aBob}, {RowID: s.wrote.Issues[0].ID, TeamID: core, FileID: aBob}}; !slices.Equal(s.wrote.Choices, want) || pr.LeadUserID != 0 || s.wrote.Issues[0].AssigneeUserID != 0 {
		t.Errorf("waiting for Bob are %+v, want %+v", s.wrote.Choices, want)
	}
	if len(s.wrote.People) != 1 || s.wrote.People[0].UserID != 0 || !slices.Contains(shown(got, "Names that come in, of whoever made something"), "Bob") {
		t.Errorf("Bob is %+v", s.wrote.People)
	}

	const label = "Joined before with their address, so what is new of theirs is theirs here"
	for in1, leads := range map[bool]int64{true: 8, false: 0} {
		s = having()
		in.Linked, s.state.Members = map[int64]int64{aBob: 8, aBuilder: 9}, map[int64]bool{8: in1}
		got, did, err := controller(s, projectconfig.ProjectCapSettings{}).Import(t.Context(), s, in, true)
		if err != nil || len(did.Work) != 0 || !slices.Equal(shown(got, label), []string{`"Bob": 2 issues, 1 line of history, 2 projects to lead or issues to do`}) || shown(got, "Names that come in, of whoever made something") != nil {
			t.Errorf("for one who joined it says %+v and %+v, %v", got.Shown, did.Work, err)
		}
		if w := s.wrote; w.People[0].UserID != 8 || w.Projects[0].LeadUserID != leads || w.Issues[0].AssigneeUserID != leads || (len(w.Choices) == 0) != in1 {
			t.Errorf("in the team %v, they are %+v, lead %d, are to do %d, and wait for %+v", in1, w.People, w.Projects[0].LeadUserID, w.Issues[0].AssigneeUserID, w.Choices)
		}
	}
}

// An export names everybody by their id, but who is gone, marks this server's
// own pages, holds a page of issues at a time, asks for nobody twice, and fails
// with the database or the file.
func TestExport(t *testing.T) {
	s := &store{people: []projectmodel.ImportedPerson{{ID: me, Name: "Alice"}, {ID: 8, Name: "Bob"}}, out: projectmodel.TeamRows{
		Keys:     []projectmodel.TeamKey{{TeamID: core, IssueKey: "CTX", LastNumber: 1}},
		Projects: []projectmodel.Project{{ID: 2, TeamID: core, Name: "p", LeadUserID: 8, CreatedByUserID: me, CreatedByWorkspaceID: 100}},
		Links: []projectmodel.ProjectLink{
			{ID: 3, ProjectID: 2, Kind: projectmodel.LinkKindIssue, URL: here + "/teams/x/issues/CTX-1", UserID: 8, ByWorkspaceID: 200},
			{ID: 4, ProjectID: 2, Kind: projectmodel.LinkKindExternal, URL: "https://example.com/teams/x/issues/CTX-1", UserID: 9},
		},
	}}
	for n := range int64(issuePage + 5) {
		s.issues = append(s.issues, projectmodel.Issue{ID: 1000 + n, ProjectID: 2, Number: n + 1, CreatorUserID: me})
	}
	// One on a project made since the projects were read.
	s.issues = append(s.issues, projectmodel.Issue{ID: 5000, ProjectID: 404, Number: issuePage + 6, CreatorUserID: 9})
	f := &accountdatatest.File{}
	wrote, err := controller(s, projectconfig.ProjectCapSettings{}).Export(t.Context(), core, f)
	if err != nil {
		t.Fatal(err)
	}
	if wrote.Projects != 1 || wrote.Issues != issuePage+5 || !maps.Equal(wrote.People, map[int64]string{me: "Alice", 8: "Bob"}) || f.Most > issuePage {
		t.Errorf("wrote %+v, %d at a time", wrote, f.Most)
	}
	slices.Sort(s.asked)
	if !slices.Equal(s.asked, []int64{me, 8, 9}) {
		t.Errorf("asked who %v are", s.asked)
	}
	d, err := projectmapper.ReadTeamData([]byte(f.Data()))
	if err != nil {
		t.Fatal(err)
	}
	p := d.Projects[0]
	if d.Key != "CTX" || p.Lead != 8 || p.Made.By != me || p.Made.WorkspaceID != 100 || len(p.Issues) != issuePage+5 ||
		!p.Links[0].Own || p.Links[0].Made.By != 8 || p.Links[0].Made.WorkspaceID != 200 || p.Links[1].Own || p.Links[1].Made.By != 0 {
		t.Errorf("exported %+v", d)
	}
	for _, step := range []string{"read", "issues", "people"} {
		s.fails = step
		if _, err := controller(s, projectconfig.ProjectCapSettings{}).Export(t.Context(), core, &accountdatatest.File{}); !errors.Is(err, errDown) {
			t.Errorf("%s failing: %v", step, err)
		}
	}
	s.fails = ""
	for _, name := range []string{"projects", "issues"} {
		if _, err := controller(s, projectconfig.ProjectCapSettings{}).Export(t.Context(), core, &accountdatatest.File{Failing: name, Fails: errDown}); !errors.Is(err, errDown) {
			t.Errorf("writing the %s failing: %v", name, err)
		}
	}
	// Somebody new on an issue who cannot be named.
	s.issues[0].AssigneeUserID, s.people = 77, append(s.people, projectmodel.ImportedPerson{ID: 77, Name: "Dave"})
	c := controller(s, projectconfig.ProjectCapSettings{})
	c.p.Users = func(ctx context.Context, ids []int64) (map[int64]addon.User, error) {
		if slices.Contains(ids, 77) {
			return nil, errDown
		}
		return WithImported(nil, s, "")(ctx, ids)
	}
	if _, err := c.Export(t.Context(), core, &accountdatatest.File{}); !errors.Is(err, errDown) {
		t.Errorf("a name that cannot be read: %v", err)
	}
	if originOf("https://a.example:8443/x") != "https://a.example:8443" || originOf("://") != "" {
		t.Error("the origin of a URL")
	}
}

// What comes in is the account's and as the file says it; what others did has
// their names, and nothing names them where only a member can be.
func TestImport(t *testing.T) {
	at := func(tm time.Time) *time.Time { return &tm }
	first, second, third := anIssue(20, 1), anIssue(21, 2), anIssue(22, 5)
	first.Made, first.Assignee, first.Worker, first.HeldOver, first.StartedAt = made(aBob), aBob, aBob, "ongoing", at(before)
	second.Title, second.Assignee, second.MilestoneID, second.DueDate = " Build ", aMe, 15, "2027-01-02"
	second.Made.WorkspaceID, second.DoneTasks = 10, 2
	second.BlockedBy = []projectentity.DataBlocker{{IssueID: 20, Made: made(aBuilder)}, {IssueID: 20}, {IssueID: 21}, {IssueID: 404}}
	second.Tasks = []projectentity.DataTask{
		{ID: 70, Owner: aMe, WorkspaceID: 10, Done: true, CreatedAt: before}, {ID: 71, Owner: aMe, WorkspaceID: 12, CreatedAt: before}, // of the fork, for its parent
		{ID: 72, Owner: aMe, WorkspaceID: 11, CreatedAt: before},                                                                       // its workspace does not work on the project
		{ID: 90, Owner: aMe, WorkspaceID: 10, Done: true, CreatedAt: before}, {ID: 91, Owner: aMe, WorkspaceID: 10, CreatedAt: before}, // not here
		{ID: 92, Owner: aBob, WorkspaceID: 20, CreatedAt: before},
	}
	second.Links = []projectentity.DataLink{
		{ID: 80, URL: "https://example.com/a", Made: made(aBob), RemovedAt: at(before)}, {ID: 81, URL: "https://example.com/a", Made: made(aBob)},
		{ID: 82, URL: "https://old.example/teams/" + monoflake.ID(1).String() + "/issues/CTX-1", Own: true, Auto: true, FromTaskID: 70, Title: "the first", Made: made(aBob)},
		{ID: 83, DocID: 30, Made: made(aMe)}, {ID: 84, DocID: 31}, {ID: 85, DocID: 32},
	}
	act := func(a projectentity.IssueAction, from, to int64) projectentity.DataActivity {
		return projectentity.DataActivity{Action: a, Made: made(aBob), From: from, To: to}
	}
	second.History = []projectentity.DataActivity{
		act(projectentity.IssueActionCreated, 0, 0), act(projectentity.IssueActionStatusChanged, int64(projectentity.IssueStatusBacklog), int64(projectentity.IssueStatusCompleted)),
		act(projectentity.IssueActionPriorityChanged, int64(projectentity.IssuePriorityNone), int64(projectentity.IssuePriorityHigh)),
		act(projectentity.IssueActionAssigneeChanged, aBob, aMe), act(projectentity.IssueActionTaskLinked, 0, 70), act(projectentity.IssueActionTaskUnlinked, 90, 0),
		act(projectentity.IssueActionLinkAdded, 0, 80), act(projectentity.IssueActionMilestoneChanged, 0, 15), act(projectentity.IssueActionParentChanged, 404, 20), act(projectentity.IssueActionUnknown, 1, 2),
	}
	third.ParentID, third.MilestoneID = 21, 404
	deep := anIssue(23, 6)
	deep.ParentID = 22 // a sub-issue has none of its own
	p := aProject(2, " Launch ", third, second, first, deep)
	p.Lead, p.Made, p.TargetDate = aBob, made(aBob), "2027-02-01"
	p.Milestones = []projectentity.DataMilestone{{ID: 15, Name: "Beta", TargetDate: "2027-01-15", CreatedAt: before, UpdatedAt: now.AddDate(1, 0, 0)}}
	p.Workspaces = []projectentity.DataWorkspace{{WorkspaceID: 10, Owner: aMe, At: before}, {WorkspaceID: 12, Owner: aMe, At: before}, {WorkspaceID: 404, Owner: aMe, At: before}, {WorkspaceID: 20, Owner: aBob, At: before}}
	p.Links = []projectentity.DataLink{{ID: 86, URL: "https://github.com/acme/app/pull/3", Made: made(aBlank)}, {ID: 87, URL: "https://github.com/acme/app/pull/3/files"}}
	in := file(p)

	s := having()
	got, rows := run(t, s, projectconfig.ProjectCapSettings{}, in)
	if c := counts(got); c != "Projects: 1, Milestones: 1, Issues: 4, Links on projects: 1, Workspaces of yours on projects: 1, Tasks of yours on issues: 2" {
		t.Errorf("counted %s", c)
	}
	if !slices.Equal(shown(got, "Projects that come in"), []string{`"Launch"`}) || !slices.Equal(shown(got, "Your workspaces that work on a project again"), []string{`"site" on "Launch"`}) || shown(got, "Another") != nil {
		t.Errorf("shows %+v", got.Shown)
	}
	says(t, got, "1 project was led by somebody else", "1 issue was assigned to somebody else", "on 1 project workspaces of others", "1 workspace of yours on a project, not here yet", "2 open tasks of yours on an issue, not here yet", "2 links to a Pano doc")
	pr := rows.Projects[0]
	if pr.Name != "Launch" || pr.NameKey != "launch" || pr.TeamID != core || pr.LeadUserID != 0 || pr.Status != projectmodel.ProjectStatusOngoing || pr.Color != projectmodel.ProjectColorBlue || pr.TargetDate == nil || !pr.CreatedAt.Equal(before) || pr.Version != 1 {
		t.Errorf("the project is %+v", pr)
	}
	who := map[int64]string{}
	for _, o := range rows.People {
		if o.TeamID != core || o.ID == me {
			t.Errorf("somebody of the file is %+v", o)
		}
		who[o.ID] = o.Name
	}
	if who[pr.CreatedByUserID] != "Bob" || len(who) != 2 {
		t.Errorf("the people are %v", who)
	}
	if rows.Links[0].UserID != 0 || rows.Links[0].Title != "app#3" {
		t.Errorf("a link by nobody is %+v", rows.Links[0])
	}
	if m := rows.Milestones[0]; m.ProjectID != pr.ID || m.Name != "Beta" || !m.UpdatedAt.Equal(now) {
		t.Errorf("the milestone is %+v", m)
	}
	if w := rows.Workspaces[0]; w.WorkspaceID != 100 || w.UserID != me {
		t.Errorf("the workspace is %+v", w)
	}
	byNumber := map[int64]projectmodel.Issue{}
	for _, i := range rows.Issues {
		byNumber[i.Number] = i
	}
	one, two, five := byNumber[1], byNumber[2], byNumber[5]
	if who[one.CreatorUserID] != "Bob" || who[one.WorkerUserID] != "Bob" || one.AssigneeUserID != 0 || one.HeldOverStatus != projectmodel.IssueStatusUnknown || one.StartedAt == nil {
		t.Errorf("Bob's issue is %+v", one)
	}
	if two.CreatorUserID != me || two.CreatedByWorkspaceID != 100 || two.AssigneeUserID != me || two.Title != "Build" || two.TitleKey != "build" || two.MilestoneID != rows.Milestones[0].ID || two.DueDate == nil || two.ExpiredTasks != 3 || two.TaskID != 71 || two.WorkerUserID != me || two.Status != projectmodel.IssueStatusBlocked {
		t.Errorf("the account's issue is %+v", two)
	}
	if five.ParentID != two.ID || five.MilestoneID != 0 || byNumber[6].ParentID != 0 {
		t.Errorf("the sub-issues are %+v and %+v", five, byNumber[6])
	}
	if len(rows.IssueTasks) != 2 || rows.IssueTasks[0].TaskID != 70 || rows.IssueTasks[1].TaskID != 71 || rows.IssueTasks[0].IssueID != two.ID {
		t.Errorf("the tasks are %+v", rows.IssueTasks)
	}
	if len(rows.Blockers) != 1 || rows.Blockers[0].BlockerID != one.ID || who[rows.Blockers[0].CreatedByUserID] != "Bob Builder" {
		t.Errorf("the blockers are %+v", rows.Blockers)
	}
	if l := rows.IssueLinks; len(l) != 3 || l[0].RemovedAt == nil || l[0].Source != projectmodel.IssueLinkSourceManual ||
		l[1].URL != here+"/teams/"+monoflake.ID(core).String()+"/issues/CTX-1" || l[1].Kind != projectmodel.LinkKindIssue || l[1].Source != projectmodel.IssueLinkSourceAuto || l[1].FromTaskID != 70 || l[1].Title != "the first" ||
		l[2].Kind != projectmodel.LinkKindPano || l[2].TargetID != 30 || l[2].URL != "" || l[2].AddedByUserID != me {
		t.Errorf("the links are %+v", l)
	}
	var history []string
	for _, a := range rows.Activities {
		if a.IssueID != two.ID || who[a.ActorUserID] != "Bob" {
			t.Errorf("a line of history is %+v", a)
		}
		history = append(history, fmt.Sprintf("%s %d>%d", a.Action, a.FromValue, a.ToValue))
	}
	bob := one.CreatorUserID
	if want := []string{"created 0>0", fmt.Sprintf("statusChanged %d>%d", projectmodel.IssueStatusBacklog, projectmodel.IssueStatusCompleted), fmt.Sprintf("priorityChanged %d>%d", projectmodel.IssuePriorityNone, projectmodel.IssuePriorityHigh),
		fmt.Sprintf("assigneeChanged %d>%d", bob, me), "taskLinked 0>70", "taskUnlinked 0>0", fmt.Sprintf("linkAdded 0>%d", rows.IssueLinks[0].ID), fmt.Sprintf("milestoneChanged 0>%d", rows.Milestones[0].ID), fmt.Sprintf("parentChanged 0>%d", one.ID)}; !slices.Equal(history, want) {
		t.Errorf("the history is\n%q, want\n%q", history, want)
	}
	if k := rows.Keys; len(k) != 1 || k[0] != (projectmodel.TeamKey{TeamID: core, IssueKey: "CTX", LastNumber: 9}) {
		t.Errorf("the key is %+v", k)
	}
	if len(rows.Imported) != 13 || s.places != 1 || !slices.Equal(s.asked, []int64{70, 71, 72, 90, 91, 92}) {
		t.Errorf("noted %+v, asked for %d places and the tasks %v", rows.Imported, s.places, s.asked)
	}
}

// A check says exactly what an import does.
func TestCheckWritesNothing(t *testing.T) {
	i := anIssue(20, 1)
	i.Tasks = []projectentity.DataTask{{ID: 70, Owner: aMe, WorkspaceID: 10}, {ID: 71, Owner: aMe, WorkspaceID: 11}}
	i.Links = []projectentity.DataLink{{ID: 84, DocID: 31}}
	p := aProject(2, "Launch", i)
	p.Workspaces = []projectentity.DataWorkspace{{WorkspaceID: 10, Owner: aMe, At: before}}
	s, in := having(), file(p)
	wrote, _ := run(t, having(), projectconfig.ProjectCapSettings{}, in)
	got, did, err := controller(s, projectconfig.ProjectCapSettings{}).Import(t.Context(), s, in, false)
	if err != nil || s.wrote != nil || did.Projects != 1 || len(got.Texts) == 0 || wrote.Texts != nil || !reflect.DeepEqual(untold(got), wrote) {
		t.Fatalf("checked %+v with %v, wrote %+v, and %+v when it did", got, err, s.wrote, wrote)
	}
	if c := counts(got); c != "Projects: 1, Issues: 1, Workspaces of yours on projects: 1, Tasks of yours on issues: 2" {
		t.Errorf("counted %s", c)
	}
	says(t, got, "1 link to a Pano doc")
}

// untold is r without the texts, which only a check shows.
func untold(r addon.DataFileResult) addon.DataFileResult {
	r.Texts = nil
	return r
}

// Every word an agent may read later is in the check, whole.
func TestTheCheckShowsWhatAgentsRead(t *testing.T) {
	issues := make([]projectentity.DataIssue, issuesShown+1)
	for n := range issues {
		issues[n] = anIssue(int64(1000+n), int64(n+1))
	}
	issues[0].Description, issues[0].Made = "Do this.", made(aBob)
	issues[0].Links = []projectentity.DataLink{{ID: 80, URL: "https://example.com/a", Title: "Read me"}, {ID: 81, DocID: 30, Title: "Plan"}}
	p := aProject(2, "Launch", issues...)
	p.Summary, p.Description = "Ship it", "All of it"
	p.Milestones = []projectentity.DataMilestone{{ID: 15, Name: "Beta", Description: "Soon."}}
	p.Links = []projectentity.DataLink{{ID: 82, URL: "https://example.com/b", Title: "Notes"}}
	s := having()
	got, _, err := controller(s, projectconfig.ProjectCapSettings{}).Import(t.Context(), s, file(p, aProject(3, "Bare")), false)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Texts) != 3 || got.Texts[0] != (addon.DataText{Label: "Project", Title: "Launch", Text: "Ship it\n\nAll of it\n\nMilestone Beta\n\nSoon.\n\nLink Notes https://example.com/b"}) ||
		got.Texts[1].Title != "Launch: CTX-1 to CTX-25" || !strings.HasPrefix(got.Texts[1].Text, "CTX-1 issue 1000\n\nDo this.\n\nLink Read me https://example.com/a\n\nLink Plan\n\n---\n\nCTX-2 issue 1001\n\n---\n\n") ||
		got.Texts[2] != (addon.DataText{Label: "Issues of a project", Title: "Launch: CTX-26", Text: "CTX-26 issue 1025"}) {
		t.Errorf("shows %+v", got.Texts)
	}
	if names := shown(got, "Names that come in, of whoever made something"); !slices.Equal(names, []string{"Bob"}) {
		t.Errorf("names %q", names)
	}
}

// A team here keeps its key, and an issue whose number is taken has the next.
func TestImportIntoATeamWithIssues(t *testing.T) {
	s := having()
	s.state.Key = projectmodel.TeamKey{TeamID: core, IssueKey: "ENG", LastNumber: 1}
	s.state.Projects = []projectmodel.Project{{ID: 60, TeamID: core, Status: projectmodel.ProjectStatusOngoing}}
	s.state.Issues = []projectmodel.Issue{{ID: 61, TeamID: core, Number: 1, ProjectID: 60}, {ID: 62, TeamID: core, Number: 5, ProjectID: 404}}
	s.state.Links = []projectmodel.ProjectLink{{ProjectID: 60, KeyHash: 1}, {ProjectID: 404}}
	s.state.Workspaces = []projectmodel.ProjectWorkspace{{ProjectID: 60, WorkspaceID: 100}, {ProjectID: 404}}
	in := file(aProject(2, "Launch", anIssue(20, 1), anIssue(21, 2)))
	in.Data.LastNumber = 2
	got, rows := run(t, s, projectconfig.ProjectCapSettings{}, in)
	says(t, got, "the issues of the team CTX are ENG here", "some issue numbers are taken here: CTX-1 is now ENG-6")
	if len(rows.Issues) != 2 || rows.Issues[0].Number != 6 || rows.Issues[1].Number != 2 || rows.Keys[0] != (projectmodel.TeamKey{TeamID: core, IssueKey: "ENG", LastNumber: 6}) {
		t.Errorf("the issues are %+v of %+v", rows.Issues, rows.Keys)
	}
}

// A later file adds what is new to what an earlier one brought, and brings
// back nothing that went here.
func TestImportOfALaterFile(t *testing.T) {
	s := having()
	s.state.Key = projectmodel.TeamKey{TeamID: core, IssueKey: "CTX", LastNumber: 9}
	for from, to := range map[int64]int64{2: 60, 3: 404, 15: 63, 20: 61, 21: 404, 80: 65, 3001: 100} {
		s.state.Rows[from] = to
	}
	s.state.Projects = []projectmodel.Project{{ID: 60, TeamID: core, Name: "Launched", Status: projectmodel.ProjectStatusOngoing}}
	s.state.Issues = []projectmodel.Issue{{ID: 61, TeamID: core, Number: 1, ProjectID: 60}}
	s.state.Milestones = []projectmodel.ProjectMilestone{{ID: 63, ProjectID: 60}, {ID: 64, ProjectID: 404}}
	s.state.Workspaces = []projectmodel.ProjectWorkspace{{ProjectID: 60, WorkspaceID: 100}}
	s.state.People = []projectmodel.ImportedPerson{{ID: 800, TeamID: core, FileID: aBob, Name: "Bob"}}
	fresh := anIssue(22, 3)
	fresh.Made, fresh.ParentID, fresh.MilestoneID = made(aBob), 20, 15
	fresh.BlockedBy = []projectentity.DataBlocker{{IssueID: 20}, {IssueID: 21}}
	p := aProject(2, "Launch", anIssue(20, 1), anIssue(21, 2), fresh)
	p.Milestones = []projectentity.DataMilestone{{ID: 15, Name: "Beta"}, {ID: 16, Name: "Done"}}
	p.Workspaces = []projectentity.DataWorkspace{{WorkspaceID: 10, Owner: aMe, At: before}, {WorkspaceID: 11, Owner: aMe, At: since}}
	old, late := made(aBob), made(aBob)
	late.At = since
	p.Links = []projectentity.DataLink{{ID: 80, URL: "https://example.com/old", Made: old}, {ID: 81, URL: "https://example.com/new", Made: late}}
	in := file(p, aProject(3, "Gone"), aProject(5, "Room now"))
	got, rows := run(t, s, projectconfig.ProjectCapSettings{}, in)
	if c := counts(got); c != "Projects: 1, Milestones: 1, Issues: 1, Links on projects: 1, Workspaces of yours on projects: 1" || got.Unchanged != 4 || s.places != 1 {
		t.Errorf("counted %s, %d unchanged", c, got.Unchanged)
	}
	says(t, got, `project "Gone" is left out: an earlier file brought it in, and it was deleted here`)
	i := rows.Issues[0]
	if i.ProjectID != 60 || i.ParentID != 61 || i.MilestoneID != 63 || i.CreatorUserID != 800 || len(rows.People) != 0 || len(rows.Keys) != 0 || len(rows.Blockers) != 1 || rows.Blockers[0].BlockerID != 61 || rows.Workspaces[0].WorkspaceID != 101 {
		t.Errorf("a new issue is %+v of %+v", i, rows)
	}
}

// What is over a cap of the server, or the organization's limit, stays out,
// and the oldest projects come first.
func TestImportKeepsToTheCaps(t *testing.T) {
	aged := func(id int64, name, status string, at time.Time) projectentity.DataProject {
		p := aProject(id, name)
		p.Status, p.Made.At = status, at
		return p
	}
	got, rows := run(t, having(), projectconfig.ProjectCapSettings{MaxProjectsPerTeam: 3, MaxActiveProjectsPerTeam: 1},
		file(aged(5, "e", "archived", since), aged(2, "b", "ongoing", before), aged(1, "a", "ongoing", before), aged(3, "c", "archived", before), aged(4, "d", "archived", before)))
	says(t, got, `project "b" is left out: a team may have at most 1 active projects`, `project "e" is left out: a team may have at most 3 projects`)
	if len(rows.Projects) != 3 {
		t.Errorf("came: %+v", rows.Projects)
	}
	s := having()
	s.short = 1
	got, rows = run(t, s, projectconfig.ProjectCapSettings{}, file(aged(2, "b", "ongoing", since), aged(1, "a", "ongoing", before), aged(3, "c", "archived", since)))
	says(t, got, `project "b" is left out: Your limit is reached.`)
	if len(rows.Projects) != 2 || s.places != 2 {
		t.Errorf("came: %+v, for %d places", rows.Projects, s.places)
	}

	i, j := anIssue(20, 1), anIssue(21, 2)
	i.Links = []projectentity.DataLink{{ID: 80, URL: "https://example.com/a"}, {ID: 81, URL: "https://example.com/b"}}
	j.BlockedBy = []projectentity.DataBlocker{{IssueID: 20}, {IssueID: 22}}
	p := aProject(2, "Launch", i, j, anIssue(22, 3), anIssue(23, 4))
	p.Milestones = []projectentity.DataMilestone{{ID: 15, Name: "Beta"}, {ID: 16, Name: "Done"}}
	p.Workspaces = []projectentity.DataWorkspace{{WorkspaceID: 10, Owner: aMe}, {WorkspaceID: 11, Owner: aMe}}
	p.Links = []projectentity.DataLink{{ID: 82, URL: "https://example.com/a"}, {ID: 83, URL: "https://example.com/b"}}
	got, rows = run(t, having(), projectconfig.ProjectCapSettings{MaxIssuesPerProject: 3, MaxMilestonesPerProject: 1, MaxWorkspacesPerProject: 1, MaxLinksPerProject: 1, MaxLinksPerIssue: 1, MaxBlockersPerIssue: 1}, file(p))
	says(t, got, "6 issues, milestones, links and workspaces are over what this server allows")
	if len(rows.Issues) != 3 || len(rows.Milestones) != 1 || len(rows.Workspaces) != 1 || len(rows.Links) != 1 || len(rows.IssueLinks) != 1 || len(rows.Blockers) != 1 {
		t.Errorf("came: %+v", rows)
	}
}

// Where a page of the old server is here.
func TestLinksToTheOldServer(t *testing.T) {
	b62 := func(id int64) string { return monoflake.ID(id).String() }
	const old = "https://old.example"
	for u, want := range map[string]string{
		old + "/workspaces/" + b62(10) + "/tasks/" + b62(70):          here + "/workspaces/" + b62(100) + "/tasks/" + b62(70),
		old + "/workspaces/" + b62(10) + "/tasks/" + b62(90):          "",
		old + "/workspaces/" + b62(404) + "/tasks/" + b62(70):         "",
		old + "/teams/" + b62(1) + "/issues/CTX-1":                    here + "/teams/" + b62(core) + "/issues/CTX-1",
		old + "/teams/" + b62(1) + "/issues/CTX-7":                    "",
		old + "/teams/" + b62(1) + "/issues/CTX-99999999999999999999": "",
		old + "/teams/" + b62(9) + "/issues/CTX-1":                    "",
		old + "/settings": "",
		// Marked by hand: a page of another site has no id of ours.
		"https://github.com/acme/app/issues/3":        "",
		"https://git.example/acme/app/-/issues/3":     "",
		here + "/teams/" + b62(9) + "/issues/ABC-1":   "",
		here + "/workspaces/" + b62(9) + "/tasks/bad": "",
	} {
		i := anIssue(20, 1)
		i.Links = []projectentity.DataLink{{ID: 80, URL: u, Own: true}}
		_, rows := run(t, having(), projectconfig.ProjectCapSettings{}, file(aProject(2, "Launch", i)))
		if want == "" {
			want = u
		}
		l := rows.IssueLinks[0]
		if l.URL != want {
			t.Errorf("%s leads to %s, want %s", u, l.URL, want)
		}
		if is := l.TargetID; (is == 70) != (want != u && strings.Contains(u, "/tasks/")) {
			t.Errorf("%s is of the task %d", want, is)
		}
	}
	// One with no title of its own has the page's name here, not there.
	s := having()
	s.state.Key = projectmodel.TeamKey{TeamID: core, IssueKey: "ENG", LastNumber: 4}
	named := anIssue(20, 1)
	page := old + "/teams/" + b62(1) + "/issues/CTX-1"
	named.Links = []projectentity.DataLink{{ID: 80, URL: page, Own: true, Title: "CTX-1"}, {ID: 81, URL: page + "?", Own: true, Title: "the first"}}
	if _, rows := run(t, s, projectconfig.ProjectCapSettings{}, file(aProject(2, "Launch", named))); rows.IssueLinks[0].Title != "ENG-1" {
		t.Errorf("the link is %+v", rows.IssueLinks[0])
	}
	// A doc's page by its URL is no doc of the account's.
	i := anIssue(20, 1)
	i.Links = []projectentity.DataLink{{ID: 80, URL: here + "/pano/" + b62(30)}}
	got, rows := run(t, having(), projectconfig.ProjectCapSettings{}, file(aProject(2, "Launch", i)))
	says(t, got, "1 link to a Pano doc")
	if len(rows.IssueLinks) != 0 {
		t.Errorf("came: %+v", rows.IssueLinks)
	}
	// A server that has no address keeps the old one.
	s = having()
	c := New(Params{Reader: s, NextID: func() int64 { return 1 }, Now: func() time.Time { return now }})
	i.Links = []projectentity.DataLink{{ID: 80, URL: old + "/teams/" + b62(1) + "/issues/CTX-1", Own: true}}
	if _, _, err := c.Import(t.Context(), s, file(aProject(2, "Launch", i)), true); err != nil || s.wrote.IssueLinks[0].URL != i.Links[0].URL {
		t.Errorf("without an address: %+v, %v", s.wrote, err)
	}
}

// A file no export wrote is refused, with every reason.
func TestImportRefusesAFileOfNoExport(t *testing.T) {
	long := strings.Repeat("x", 300)
	anIssueWith := func(set func(i *projectentity.DataIssue)) projectentity.DataProject {
		i := anIssue(20, 1)
		set(&i)
		return aProject(2, "Launch", i)
	}
	with := func(set func(p *projectentity.DataProject)) projectentity.DataProject {
		p := aProject(2, "Launch")
		set(&p)
		return p
	}
	for want, p := range map[string]projectentity.DataProject{
		`project "Launch" has no id AgentRQ made`: with(func(p *projectentity.DataProject) { p.ID = -1 }),
		`": a project name is 1 to 128`:           with(func(p *projectentity.DataProject) { p.Name = long }),
		"color":                                   with(func(p *projectentity.DataProject) { p.Color = "mauve" }),
		`milestone ""`:                            with(func(p *projectentity.DataProject) { p.Milestones = []projectentity.DataMilestone{{ID: 15}} }),
		"appears twice":                           aProject(2, "Launch", anIssue(2, 1)),
		"a link is a Pano doc or": with(func(p *projectentity.DataProject) {
			p.Links = []projectentity.DataLink{{ID: 1, URL: "javascript:x"}}
		}),
		"no number of its own":                   aProject(2, "Launch", anIssue(20, 1), anIssue(21, 1)),
		`issue "":`:                              anIssueWith(func(i *projectentity.DataIssue) { i.Title = "" }),
		"holds a NUL character":                  anIssueWith(func(i *projectentity.DataIssue) { i.Description = "a\x00b" }),
		"its tasks have no status AgentRQ knows": anIssueWith(func(i *projectentity.DataIssue) { i.HeldOver = "napping" }),
		"how many tasks were completed":          anIssueWith(func(i *projectentity.DataIssue) { i.DoneTasks = -1 }),
		`a link on issue "issue 20" has no id`:   anIssueWith(func(i *projectentity.DataIssue) { i.Links = []projectentity.DataLink{{DocID: 3}} }),
		`a workspace on project "Launch" has no id`: with(func(p *projectentity.DataProject) {
			p.Workspaces = []projectentity.DataWorkspace{{ID: -1}}
		}),
		`a task on issue "issue 20" appears twice`: anIssueWith(func(i *projectentity.DataIssue) {
			i.Tasks = []projectentity.DataTask{{ID: 70}, {ID: 70}}
		}),
		"wait on each other in a circle": func() projectentity.DataProject {
			a, b := anIssue(20, 1), anIssue(21, 2)
			a.BlockedBy, b.BlockedBy = []projectentity.DataBlocker{{IssueID: 21}}, []projectentity.DataBlocker{{IssueID: 20}}
			return aProject(2, "Launch", a, b)
		}(),
	} {
		s := having()
		_, _, err := controller(s, projectconfig.ProjectCapSettings{}).Import(t.Context(), s, file(p), true)
		var refused *addon.Refusal
		if !errors.As(err, &refused) || !strings.Contains(strings.Join(refused.Reasons, "\n"), want) || s.wrote != nil {
			t.Errorf("want %q, got %v", want, err)
		}
	}
	for want, set := range map[string]func(t *projectentity.TeamData){
		"an issue key is 3 capital letters": func(t *projectentity.TeamData) { t.Key = "" },
		"has no number for its next issue":  func(t *projectentity.TeamData) { t.LastNumber = maxNumber + 1 },
	} {
		s, in := having(), file(aProject(2, "Launch"))
		set(&in.Data)
		_, _, err := controller(s, projectconfig.ProjectCapSettings{}).Import(t.Context(), s, in, false)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %v", want, err)
		}
	}
	// Issues that wait in a line, on two at once, are no circle.
	a, b, c := anIssue(20, 1), anIssue(21, 2), anIssue(22, 3)
	b.BlockedBy, c.BlockedBy = []projectentity.DataBlocker{{IssueID: 20}}, []projectentity.DataBlocker{{IssueID: 20}, {IssueID: 21}}
	if _, rows := run(t, having(), projectconfig.ProjectCapSettings{}, file(aProject(2, "Launch", a, b, c))); len(rows.Blockers) != 3 {
		t.Errorf("the blockers are %+v", rows.Blockers)
	}
}

func TestImportFailsWithTheDatabase(t *testing.T) {
	for _, step := range []string{"lock", "state", "tasks", "place", "write"} {
		s := having()
		s.fails = step
		if _, _, err := controller(s, projectconfig.ProjectCapSettings{}).Import(t.Context(), s, file(aProject(2, "Launch")), true); !errors.Is(err, errDown) {
			t.Errorf("%s failing: %v", step, err)
		}
	}
}

// An issue goes on as its tasks here say: what was open came in blocked, and
// the tasks of others are not here.
func TestAnImportedIssueFollowsItsTasks(t *testing.T) {
	const (
		none, ongoing, blocked, completed = projectmodel.IssueStatusUnknown, projectmodel.IssueStatusOngoing, projectmodel.IssueStatusBlocked, projectmodel.IssueStatusCompleted
	)
	for name, c := range map[string]struct {
		status, over string
		tasks        []int64
		current      int64
		is, held     projectmodel.IssueStatus
	}{
		"an open task is blocked here":              {"ongoing", "", []int64{71}, 71, blocked, none},
		"the last completed is current":             {"completed", "", []int64{73, 70}, 73, completed, none},
		"a rejected one is not, while one is open":  {"ongoing", "", []int64{71, 74}, 71, blocked, none},
		"set by hand, it stands over what is here":  {"completed", "ongoing", []int64{71}, 71, completed, blocked},
		"set by hand to what its tasks say now":     {"blocked", "ongoing", []int64{71}, 71, blocked, none},
		"someone else's task was still open":        {"ongoing", "", []int64{70}, 70, ongoing, completed},
		"no task came along, and its status stands": {"completed", "ongoing", nil, 0, completed, none},
	} {
		i := anIssue(20, 1)
		i.Status, i.HeldOver, i.Worker, i.CompletedAt = c.status, c.over, aBob, &before
		for _, id := range c.tasks {
			i.Tasks = append(i.Tasks, projectentity.DataTask{ID: id, Owner: aMe, WorkspaceID: 10})
		}
		p := aProject(2, "Launch", i)
		p.Workspaces = []projectentity.DataWorkspace{{WorkspaceID: 10, Owner: aMe}}
		_, rows := run(t, having(), projectconfig.ProjectCapSettings{}, file(p))
		got := rows.Issues[0]
		if got.TaskID != c.current || got.Status != c.is || got.HeldOverStatus != c.held || (got.WorkerUserID == me) != (c.current != 0) || (got.CompletedAt == nil) != (c.status == "ongoing" && c.is == blocked) {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

// The history of an issue names a milestone of a project that comes after its
// own, and a milestone deleted here is on nothing.
func TestImportedMilestones(t *testing.T) {
	i := anIssue(20, 1)
	i.History = []projectentity.DataActivity{{Action: projectentity.IssueActionMilestoneChanged, From: 15, Made: made(0)}}
	later := aProject(3, "Later")
	later.Made.At, later.Milestones = since, []projectentity.DataMilestone{{ID: 15, Name: "Beta"}}
	_, rows := run(t, having(), projectconfig.ProjectCapSettings{}, file(aProject(2, "Launch", i), later))
	if len(rows.Milestones) != 1 || rows.Activities[0].FromValue != rows.Milestones[0].ID {
		t.Errorf("the history is %+v of %+v", rows.Activities, rows.Milestones)
	}

	s := having()
	s.state.Projects = []projectmodel.Project{{ID: 60, TeamID: core}}
	for from, to := range map[int64]int64{2: 60, 15: 63} {
		s.state.Rows[from] = to
	}
	i.MilestoneID = 15
	p := aProject(2, "Launch", i)
	p.Milestones = later.Milestones
	if _, rows := run(t, s, projectconfig.ProjectCapSettings{}, file(p)); len(rows.Milestones) != 0 || rows.Issues[0].MilestoneID != 0 || rows.Activities[0].FromValue != 0 {
		t.Errorf("a milestone deleted here: %+v", rows)
	}
}

// Once an account is here, the same file puts its tasks on the issues they
// worked on, and its workspaces on their projects: nobody else's, none twice,
// and none that was taken off again.
func TestTheSameFileConnectsWhatWasMissing(t *testing.T) {
	i, j := anIssue(20, 1), anIssue(21, 2)
	i.Tasks = []projectentity.DataTask{{ID: 70, Owner: aMe, WorkspaceID: 10, Done: true, CreatedAt: before}, {ID: 71, Owner: aMe, WorkspaceID: 10}, {ID: 90, Owner: aMe, WorkspaceID: 10}, {ID: 92, Owner: aBob, WorkspaceID: 20}}
	j.Tasks = []projectentity.DataTask{{ID: 73, Owner: aMe, WorkspaceID: 10, Done: true}, {ID: 74, Owner: aMe, WorkspaceID: 10}}
	p := aProject(2, "Launch", i, j)
	p.Workspaces = []projectentity.DataWorkspace{{WorkspaceID: 10, Owner: aMe, At: before}}
	in := file(p)

	alone := in
	alone.Workspaces, alone.SharedWorkspaces = nil, nil
	first := having()
	first.tasks = nil
	got, rows := run(t, first, projectconfig.ProjectCapSettings{}, alone)
	says(t, got, "1 workspace of yours on a project, not here yet", "3 open tasks of yours")
	if len(rows.IssueTasks) != 0 || rows.Issues[0].ExpiredTasks != 1 {
		t.Errorf("before the account is here: %+v", rows)
	}

	s := having()
	s.state.Key = projectmodel.TeamKey{TeamID: core, IssueKey: "CTX", LastNumber: 9}
	s.state.Projects = []projectmodel.Project{{ID: 60, TeamID: core, Name: "Launch", Status: projectmodel.ProjectStatusOngoing}}
	s.state.Issues = []projectmodel.Issue{{ID: 61, TeamID: core, Number: 1, ProjectID: 60}, {ID: 62, TeamID: core, Number: 2, ProjectID: 60}}
	// The task 73 works elsewhere here, and 74 was taken off its issue.
	s.state.Rows, s.state.Worked[73] = map[int64]int64{2: 60, 20: 61, 21: 62, 74: 62}, true
	got, rows = run(t, s, projectconfig.ProjectCapSettings{}, in)
	says(t, got, "1 open task of yours")
	if c := counts(got); c != "Workspaces of yours on projects: 1, Tasks of yours on issues: 2" {
		t.Errorf("counted %s", c)
	}
	if len(rows.Issues) != 0 || len(rows.IssueTasks) != 2 || rows.IssueTasks[0] != (projectmodel.IssueTask{TaskID: 70, IssueID: 61, CreatedAt: before}) || rows.IssueTasks[1].TaskID != 71 || !maps.Equal(rows.Connected, map[int64]int64{61: 1}) {
		t.Errorf("connected %+v on %v", rows.IssueTasks, rows.Connected)
	}
}

// A link of an issue to a Pano doc comes in with a later import, once the doc is
// here and shared with the team: once, and not where it was taken off or the
// issue links to it already. No other link of an issue that is here does.
func TestTheSameFileBringsLinksToDocs(t *testing.T) {
	i, j := anIssue(20, 1), anIssue(21, 2)
	i.Links = []projectentity.DataLink{{ID: 80, DocID: 30, Title: "Plan", Made: made(aMe)}, {ID: 81, DocID: 30, Made: made(aMe)}, {ID: 82, DocID: 31, Made: made(aMe)}, {ID: 83, URL: "https://a.example", Made: made(aMe)}}
	j.Links = []projectentity.DataLink{{ID: 84, DocID: 30, Made: made(aMe)}, {ID: 85, DocID: 30, Made: made(aMe)}}
	s := having()
	s.state.Key = projectmodel.TeamKey{TeamID: core, IssueKey: "CTX", LastNumber: 9}
	s.state.Projects = []projectmodel.Project{{ID: 60, TeamID: core, Name: "Launch", Status: projectmodel.ProjectStatusOngoing}}
	s.state.Issues = []projectmodel.Issue{{ID: 61, TeamID: core, Number: 1, ProjectID: 60}, {ID: 62, TeamID: core, Number: 2, ProjectID: 60}}
	s.state.Rows = map[int64]int64{2: 60, 20: 61, 21: 62, 84: 63}
	s.state.IssueLinks = []projectmodel.IssueLink{{IssueID: 62, KeyHash: linkclass.KeyHash(monoflake.ID(30).String())}}
	got, rows := run(t, s, projectconfig.ProjectCapSettings{}, file(aProject(2, "Launch", i, j)))
	if len(rows.IssueLinks) != 1 || rows.IssueLinks[0].IssueID != 61 || rows.IssueLinks[0].TargetID != 30 || rows.IssueLinks[0].Title != "Plan" || rows.IssueLinks[0].AddedByUserID != me {
		t.Errorf("links %+v", rows.IssueLinks)
	}
	if want := []projectmodel.ImportedRow{{TeamID: core, FileID: 80, RowID: rows.IssueLinks[0].ID}}; !slices.Equal(rows.Imported, want) {
		t.Errorf("what the file became is %+v, want %+v", rows.Imported, want)
	}
	if c := counts(got); c != "Links to your Pano docs on issues that are here: 1" {
		t.Errorf("counted %s", c)
	}
	got, _, err := controller(s, projectconfig.ProjectCapSettings{}).Import(t.Context(), s, file(aProject(2, "Launch", i, j)), false)
	if err != nil || len(got.Texts) != 1 || got.Texts[0] != (addon.DataText{Label: "Links on issues that are here already", Title: "1 issue", Text: "CTX-1\n\nLink Plan"}) {
		t.Errorf("the texts are %+v", got.Texts)
	}
}

// A task that was on an issue here, and is on a new one in a later file, comes
// in on that one.
func TestATaskThatMovedToANewIssue(t *testing.T) {
	i := anIssue(21, 2)
	i.Tasks = []projectentity.DataTask{{ID: 70, Owner: aMe, WorkspaceID: 10, Done: true}}
	p := aProject(2, "Launch", i)
	p.Workspaces = []projectentity.DataWorkspace{{ID: 25, WorkspaceID: 10, Owner: aMe}}
	s := having()
	s.state.Projects = []projectmodel.Project{{ID: 60, TeamID: core, Name: "Launch", Status: projectmodel.ProjectStatusOngoing}}
	s.state.Rows = map[int64]int64{2: 60, 70: 61}
	_, rows := run(t, s, projectconfig.ProjectCapSettings{}, file(p))
	if len(rows.IssueTasks) != 1 || rows.IssueTasks[0].TaskID != 70 || slices.ContainsFunc(rows.Imported, func(r projectmodel.ImportedRow) bool { return r.FileID == 70 }) {
		t.Errorf("tasks %+v, and the file became %+v", rows.IssueTasks, rows.Imported)
	}
	if !s.held {
		t.Error("its tasks were not held")
	}
	if _, _, err := controller(s, projectconfig.ProjectCapSettings{}).Import(t.Context(), s, file(p), false); err != nil || s.held {
		t.Errorf("a check holds them: %v, %v", s.held, err)
	}
}
