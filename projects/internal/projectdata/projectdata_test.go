// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectdata

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq/backend/addon"

	"github.com/agentrq/agentrq-pro/projects/internal/projectconfig"
	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
)

const (
	me = int64(7)
	// The team 1 of the file is 50 here; its workspaces 10 and 11 are 100 and
	// 101, and 12, a fork of 10, is 102.
	core = int64(50)
	here = "https://new.example"
)

var (
	errDown = errors.New("down")
	now     = time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	before  = now.Add(-48 * time.Hour)
	cutoff  = now.Add(-24 * time.Hour)
	since   = now.Add(-time.Hour)
)

// store keeps what an import writes; the step named fails fails.
type store struct {
	state  projectmodel.AccountState
	out    projectmodel.AccountRows
	names  map[int64]string
	tasks  map[int64]int64
	short  int
	fails  string
	asked  []int64
	places int
	wrote  *projectmodel.AccountRows
}

func (s *store) step(name string) error {
	if s.fails == name {
		return errDown
	}
	return nil
}

func (s *store) AccountRows(context.Context, int64) (projectmodel.AccountRows, error) {
	return s.out, s.step("read")
}
func (s *store) ImportedPeople(_ context.Context, ids []int64) (map[int64]string, error) {
	s.asked = append(s.asked, ids...)
	return s.names, s.step("people")
}
func (s *store) LockImportTeams(context.Context, []int64) error { return s.step("lock") }
func (s *store) AccountState(context.Context, int64, []int64, time.Time) (projectmodel.AccountState, error) {
	return s.state, s.step("state")
}
func (s *store) TaskWorkspaces(_ context.Context, _ int64, ids []int64) (map[int64]int64, error) {
	s.asked = append(s.asked, ids...)
	return s.tasks, s.step("tasks")
}
func (s *store) ProjectsWithoutPlace(_ context.Context, _ int64, _ []int64, more int) (int, string, error) {
	s.places = more
	return min(s.short, more), "Your limit is reached.", s.step("place")
}
func (s *store) AddAccountRows(_ context.Context, _ int64, _ []int64, rows projectmodel.AccountRows) error {
	s.wrote = &rows
	return s.step("write")
}

// having is a store of an account whose workspaces are shared with core.
func having() *store {
	place := func(id int64) projectmodel.TeamPlace { return projectmodel.TeamPlace{TeamID: core, ID: id} }
	return &store{
		tasks: map[int64]int64{70: 100, 71: 102, 72: 101},
		state: projectmodel.AccountState{
			Keys: map[int64]projectmodel.TeamKey{}, Rows: map[projectmodel.TeamPlace]int64{}, Milestones: map[int64]int{},
			Parents: map[int64]int64{100: 100, 101: 101, 102: 100}, Docs: map[int64]bool{30: true, 31: true}, Worked: map[int64]bool{},
			SharedWorkspaces: map[projectmodel.TeamPlace]bool{place(100): true, place(101): true}, SharedDocs: map[projectmodel.TeamPlace]bool{place(30): true},
		},
	}
}

func controller(s *store, caps projectconfig.ProjectCapSettings) *Controller {
	id := int64(1000)
	return New(Params{Reader: s, Users: WithImported(nil, s), NextID: func() int64 { id++; return id }, Origin: here + "/", Caps: caps, Now: func() time.Time { return now }})
}

func made(by projectentity.PersonRef) projectentity.AccountMade {
	return projectentity.AccountMade{By: by, At: before}
}

func aProject(id int64, name string, issues ...projectentity.AccountIssue) projectentity.AccountProject {
	return projectentity.AccountProject{ID: id, Name: name, Color: "blue", Status: "ongoing", Priority: "none", Made: made(projectentity.RefAccount), UpdatedAt: before, Issues: issues}
}

func anIssue(id, number int64) projectentity.AccountIssue {
	return projectentity.AccountIssue{ID: id, Number: number, Title: fmt.Sprintf("issue %d", id), Status: "backlog", Priority: "none", Made: made(projectentity.RefAccount), UpdatedAt: before}
}

func file(projects ...projectentity.AccountProject) projectentity.AccountDataImport {
	return projectentity.AccountDataImport{
		AccountID: me, Workspaces: map[int64]int64{10: 100, 11: 101, 12: 102},
		Data:    projectentity.AccountData{People: []string{"Bob", " ", "Bob\nBuilder"}, Teams: []projectentity.AccountTeam{{ID: 1, Key: "CTX", LastNumber: 9, Projects: projects}}},
		Team:    func(id int64) (int64, bool) { return core, id == 1 },
		HasTask: func(id int64) bool { return id >= 70 && id < 80 },
	}
}

func run(t *testing.T, s *store, caps projectconfig.ProjectCapSettings, in projectentity.AccountDataImport) (addon.AccountDataResult, projectmodel.AccountRows) {
	t.Helper()
	got, err := controller(s, caps).Import(t.Context(), s, in)
	if err != nil {
		t.Fatal(err)
	}
	return got, *s.wrote
}

func counts(r addon.AccountDataResult) string {
	var out []string
	for _, c := range r.Counts {
		out = append(out, fmt.Sprintf("%s: %d", c.Label, c.N))
	}
	return strings.Join(out, ", ")
}

func says(t *testing.T, r addon.AccountDataResult, want ...string) {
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
	s := &store{names: map[int64]string{9: "Bob"}}
	users := func(_ context.Context, ids []int64) (map[int64]addon.User, error) {
		if ids[0] == 404 {
			return nil, errDown
		}
		return map[int64]addon.User{1: {ID: 1, Name: "Alice"}}, nil
	}
	got, err := WithImported(users, s)(t.Context(), []int64{1, 9})
	if err != nil || got[1].Name != "Alice" || got[9].Name != "Bob" || got[9].Email != "" || !slices.Equal(s.asked, []int64{9}) {
		t.Errorf("named %v asking for %v, %v", got, s.asked, err)
	}
	s.asked = nil
	if got, err := WithImported(users, s)(t.Context(), []int64{1}); err != nil || len(got) != 1 || len(s.asked) != 0 {
		t.Errorf("accounts alone: %v asking for %v, %v", got, s.asked, err)
	}
	if _, err := WithImported(users, s)(t.Context(), []int64{404}); !errors.Is(err, errDown) {
		t.Errorf("accounts that cannot be read: %v", err)
	}
	s.fails = "people"
	if _, err := WithImported(nil, s)(t.Context(), []int64{9}); !errors.Is(err, errDown) {
		t.Errorf("people that cannot be read: %v", err)
	}
}

// An export names others and says no id of theirs, marks this server's own
// pages, and fails with the database.
func TestExport(t *testing.T) {
	s := &store{names: map[int64]string{8: "Bob"}, out: projectmodel.AccountRows{
		Keys: []projectmodel.TeamKey{{TeamID: core, IssueKey: "CTX", LastNumber: 1}}, Own: []int64{100},
		Projects: []projectmodel.Project{{ID: 2, TeamID: core, Name: "p", LeadUserID: 8, CreatedByUserID: me, CreatedByWorkspaceID: 100}},
		Links: []projectmodel.ProjectLink{
			{ID: 3, ProjectID: 2, Kind: projectmodel.LinkKindIssue, URL: here + "/teams/x/issues/CTX-1", UserID: 8, ByWorkspaceID: 200},
			{ID: 4, ProjectID: 2, Kind: projectmodel.LinkKindExternal, URL: "https://example.com/teams/x/issues/CTX-1", UserID: 9},
		},
	}}
	d, err := controller(s, projectconfig.ProjectCapSettings{}).Export(t.Context(), me)
	if err != nil {
		t.Fatal(err)
	}
	p := d.Teams[0].Projects[0]
	if !slices.Equal(d.People, []string{"Bob"}) || p.Lead != 1 || p.Made.By != projectentity.RefAccount || p.Made.WorkspaceID != 100 ||
		!p.Links[0].Own || p.Links[0].Made.By != 1 || p.Links[0].Made.WorkspaceID != 0 || p.Links[1].Own || p.Links[1].Made.By != projectentity.RefNobody {
		t.Errorf("exported %+v", d)
	}
	for _, step := range []string{"read", "people"} {
		s.fails = step
		if _, err := controller(s, projectconfig.ProjectCapSettings{}).Export(t.Context(), me); !errors.Is(err, errDown) {
			t.Errorf("%s failing: %v", step, err)
		}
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
	first.Made, first.Assignee, first.Worker, first.HeldOver, first.StartedAt = made(1), 1, 1, "ongoing", at(before)
	second.Title, second.Assignee, second.MilestoneID, second.DueDate = " Build ", projectentity.RefAccount, 15, "2027-01-02"
	second.Made.WorkspaceID, second.DoneTasks = 10, 2
	second.BlockedBy = []projectentity.AccountBlocker{{IssueID: 20, Made: made(3)}, {IssueID: 20}, {IssueID: 21}, {IssueID: 404}}
	second.Tasks = []projectentity.AccountIssueTask{
		{ID: 70, WorkspaceID: 10, Done: true, CreatedAt: before}, {ID: 71, WorkspaceID: 12, CreatedAt: before}, // of the fork, for its parent
		{ID: 72, WorkspaceID: 11, CreatedAt: before},                                                           // its workspace does not work on the project
		{ID: 90, WorkspaceID: 10, Done: true, CreatedAt: before}, {ID: 91, WorkspaceID: 10, CreatedAt: before}, // not here
	}
	second.Links = []projectentity.AccountLink{
		{ID: 80, URL: "https://example.com/a", Made: made(1), RemovedAt: at(before)}, {ID: 81, URL: "https://example.com/a", Made: made(1)},
		{ID: 82, URL: "https://old.example/teams/" + monoflake.ID(1).String() + "/issues/CTX-1", Own: true, Auto: true, FromTaskID: 70, Title: "the first", Made: made(1)},
		{ID: 83, DocID: 30, Made: made(projectentity.RefAccount)}, {ID: 84, DocID: 31}, {ID: 85, DocID: 32},
	}
	act := func(a projectentity.IssueAction, from, to int64) projectentity.AccountActivity {
		return projectentity.AccountActivity{Action: a, Made: made(1), From: from, To: to}
	}
	second.History = []projectentity.AccountActivity{
		act(projectentity.IssueActionCreated, 0, 0), act(projectentity.IssueActionStatusChanged, int64(projectentity.IssueStatusBacklog), int64(projectentity.IssueStatusCompleted)),
		act(projectentity.IssueActionPriorityChanged, int64(projectentity.IssuePriorityNone), int64(projectentity.IssuePriorityHigh)),
		act(projectentity.IssueActionAssigneeChanged, 1, -1), act(projectentity.IssueActionTaskLinked, 0, 70), act(projectentity.IssueActionTaskUnlinked, 90, 0),
		act(projectentity.IssueActionLinkAdded, 0, 80), act(projectentity.IssueActionMilestoneChanged, 0, 15), act(projectentity.IssueActionParentChanged, 404, 20), act(projectentity.IssueActionUnknown, 1, 2),
	}
	third.ParentID, third.MilestoneID = 21, 404
	deep := anIssue(23, 6)
	deep.ParentID = 22 // a sub-issue has none of its own
	p := aProject(2, " Launch ", third, second, first, deep)
	p.Lead, p.Made, p.OtherWorkspaces, p.TargetDate = 1, made(1), 2, "2027-02-01"
	p.Milestones = []projectentity.AccountMilestone{{ID: 15, Name: "Beta", TargetDate: "2027-01-15", CreatedAt: before, UpdatedAt: now.AddDate(1, 0, 0)}}
	p.Workspaces = []projectentity.AccountWorkspace{{ID: 10, At: before}, {ID: 12, At: before}, {ID: 404, At: before}}
	p.Links = []projectentity.AccountLink{{ID: 86, URL: "https://github.com/acme/app/pull/3", Made: made(2)}, {ID: 87, URL: "https://github.com/acme/app/pull/3/files"}}
	in := file(p)
	in.Data.Triggers = []projectentity.AccountTrigger{{ID: 1}}

	s := having()
	got, rows := run(t, s, projectconfig.ProjectCapSettings{}, in)
	if c := counts(got); c != "Projects: 1, Milestones: 1, Issues: 4, Links on projects: 1, Workspaces on projects: 1" {
		t.Errorf("counted %s", c)
	}
	says(t, got, "1 project was led by somebody else", "1 issue was assigned to somebody else", "on 1 project workspaces of others", "2 open tasks of yours no longer work", "2 links to a Pano doc", "1 trigger that create")
	pr := rows.Projects[0]
	if pr.Name != "Launch" || pr.NameKey != "launch" || pr.TeamID != core || pr.LeadUserID != 0 || pr.Status != projectmodel.ProjectStatusOngoing || pr.Color != projectmodel.ProjectColorBlue || pr.TargetDate == nil || !pr.CreatedAt.Equal(before) || pr.Version != 1 {
		t.Errorf("the project is %+v", pr)
	}
	if got.IDs[2] != pr.ID || len(got.IDs) != 1 {
		t.Errorf("the ids are %v", got.IDs)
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
	if who[one.CreatorUserID] != "Bob" || who[one.WorkerUserID] != "Bob" || one.AssigneeUserID != 0 || one.HeldOverStatus != projectmodel.IssueStatusOngoing || one.StartedAt == nil {
		t.Errorf("Bob's issue is %+v", one)
	}
	if two.CreatorUserID != me || two.CreatedByWorkspaceID != 100 || two.AssigneeUserID != me || two.Title != "Build" || two.TitleKey != "build" || two.MilestoneID != rows.Milestones[0].ID || two.DueDate == nil || two.ExpiredTasks != 3 || two.TaskID != 71 {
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
	if len(rows.Imported) != 6 || s.places != 1 || !slices.Equal(s.asked, []int64{70, 71, 72, 90, 91}) {
		t.Errorf("noted %+v, asked for %d places and the tasks %v", rows.Imported, s.places, s.asked)
	}
}

// Check says what Import does, but for what is not there yet to look at.
func TestCheckWritesNothing(t *testing.T) {
	i := anIssue(20, 1)
	i.Tasks = []projectentity.AccountIssueTask{{ID: 70, WorkspaceID: 10}, {ID: 71, WorkspaceID: 11}}
	i.Links = []projectentity.AccountLink{{ID: 84, DocID: 31}}
	p := aProject(2, "Launch", i)
	p.Workspaces = []projectentity.AccountWorkspace{{ID: 10, At: before}}
	s := having()
	s.state.SharedWorkspaces, s.state.SharedDocs = nil, nil
	got, err := controller(s, projectconfig.ProjectCapSettings{}).Check(t.Context(), s, file(p))
	if err != nil || s.wrote != nil || len(s.asked) != 0 {
		t.Fatalf("checked with %v, wrote %+v, asked %v", err, s.wrote, s.asked)
	}
	if c := counts(got); c != "Projects: 1, Issues: 1, Workspaces on projects: 1" {
		t.Errorf("counted %s", c)
	}
	says(t, got, "1 open task of yours")
	// Of teams that stay out, Teams says so.
	in := file(p)
	in.Team = func(int64) (int64, bool) { return 0, false }
	if got, err := controller(s, projectconfig.ProjectCapSettings{}).Import(t.Context(), s, in); err != nil || len(got.Counts)+len(got.Skipped) != 0 || s.wrote != nil {
		t.Errorf("no team: %+v, %v", got, err)
	}
}

// A team here keeps its key, and an issue whose number is taken has the next.
func TestImportIntoATeamWithIssues(t *testing.T) {
	s := having()
	s.state.Keys[core] = projectmodel.TeamKey{TeamID: core, IssueKey: "ENG", LastNumber: 1}
	s.state.Projects = []projectmodel.Project{{ID: 60, TeamID: core, Status: projectmodel.ProjectStatusOngoing}}
	s.state.Issues = []projectmodel.Issue{{ID: 61, TeamID: core, Number: 1, ProjectID: 60}, {ID: 62, TeamID: 99, Number: 2, ProjectID: 404}}
	s.state.Links = []projectmodel.ProjectLink{{ProjectID: 60, KeyHash: 1}, {ProjectID: 404}}
	s.state.Workspaces = []projectmodel.ProjectWorkspace{{ProjectID: 60, WorkspaceID: 100}, {ProjectID: 404}}
	in := file(aProject(2, "Launch", anIssue(20, 1), anIssue(21, 2)))
	in.Data.Teams[0].LastNumber = 2
	got, rows := run(t, s, projectconfig.ProjectCapSettings{}, in)
	says(t, got, "the issues of the team CTX are ENG here", "some issue numbers are taken here: CTX-1 is now ENG-3")
	if len(rows.Issues) != 2 || rows.Issues[0].Number != 3 || rows.Issues[1].Number != 2 || rows.Keys[0] != (projectmodel.TeamKey{TeamID: core, IssueKey: "ENG", LastNumber: 3}) {
		t.Errorf("the issues are %+v of %+v", rows.Issues, rows.Keys)
	}
}

// A later file adds what is new to what an earlier one brought, and brings
// back nothing that went here.
func TestImportOfALaterFile(t *testing.T) {
	s := having()
	s.state.Keys[core] = projectmodel.TeamKey{TeamID: core, IssueKey: "CTX", LastNumber: 9}
	for from, to := range map[int64]int64{2: 60, 3: 404, 15: 63, 20: 61, 21: 404} {
		s.state.Rows[projectmodel.TeamPlace{TeamID: core, ID: from}] = to
	}
	s.state.Projects = []projectmodel.Project{{ID: 60, TeamID: core, Status: projectmodel.ProjectStatusOngoing}}
	s.state.Issues = []projectmodel.Issue{{ID: 61, TeamID: core, Number: 1, ProjectID: 60}}
	s.state.Workspaces = []projectmodel.ProjectWorkspace{{ProjectID: 60, WorkspaceID: 100}}
	s.state.People = []projectmodel.ImportedPerson{{ID: 800, TeamID: core, Name: "Bob"}}
	fresh := anIssue(22, 3)
	fresh.Made, fresh.ParentID, fresh.MilestoneID = made(1), 20, 15
	fresh.BlockedBy = []projectentity.AccountBlocker{{IssueID: 20}, {IssueID: 21}}
	p := aProject(2, "Launch", anIssue(20, 1), anIssue(21, 2), fresh)
	p.OtherWorkspaces, p.Milestones = 1, []projectentity.AccountMilestone{{ID: 15, Name: "Beta"}, {ID: 16, Name: "Done"}}
	p.Workspaces = []projectentity.AccountWorkspace{{ID: 10, At: before}, {ID: 11, At: since}}
	old, late := made(1), made(1)
	late.At = since
	p.Links = []projectentity.AccountLink{{ID: 80, URL: "https://example.com/old", Made: old}, {ID: 81, URL: "https://example.com/new", Made: late}}
	in := file(p, aProject(3, "Gone"))
	in.Cutoff = cutoff
	got, rows := run(t, s, projectconfig.ProjectCapSettings{}, in)
	if c := counts(got); c != "Milestones: 1, Issues: 1, Links on projects: 1, Workspaces on projects: 1" || got.Unchanged != 4 || got.IDs[2] != 60 || s.places != 0 {
		t.Errorf("counted %s, %d unchanged, ids %v", c, got.Unchanged, got.IDs)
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
	aged := func(id int64, name, status string, at time.Time) projectentity.AccountProject {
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
	i.Links = []projectentity.AccountLink{{ID: 80, URL: "https://example.com/a"}, {ID: 81, URL: "https://example.com/b"}}
	j.BlockedBy = []projectentity.AccountBlocker{{IssueID: 20}, {IssueID: 22}}
	p := aProject(2, "Launch", i, j, anIssue(22, 3), anIssue(23, 4))
	p.Milestones = []projectentity.AccountMilestone{{ID: 15, Name: "Beta"}, {ID: 16, Name: "Done"}}
	p.Workspaces = []projectentity.AccountWorkspace{{ID: 10}, {ID: 11}}
	p.Links = []projectentity.AccountLink{{ID: 82, URL: "https://example.com/a"}, {ID: 83, URL: "https://example.com/b"}}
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
		old + "/settings": "",
		// Marked by hand: a page of another site has no id of ours.
		"https://github.com/acme/app/issues/3":        "",
		"https://git.example/acme/app/-/issues/3":     "",
		here + "/teams/" + b62(9) + "/issues/ABC-1":   "",
		here + "/workspaces/" + b62(9) + "/tasks/bad": "",
	} {
		i := anIssue(20, 1)
		i.Links = []projectentity.AccountLink{{ID: 80, URL: u, Own: true}}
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
	// A doc's page by its URL is no doc of the account's.
	i := anIssue(20, 1)
	i.Links = []projectentity.AccountLink{{ID: 80, URL: here + "/pano/" + b62(30)}}
	got, rows := run(t, having(), projectconfig.ProjectCapSettings{}, file(aProject(2, "Launch", i)))
	says(t, got, "1 link to a Pano doc")
	if len(rows.IssueLinks) != 0 {
		t.Errorf("came: %+v", rows.IssueLinks)
	}
	// A server that has no address keeps the old one.
	s := having()
	c := New(Params{Reader: s, NextID: func() int64 { return 1 }, Now: func() time.Time { return now }})
	i.Links = []projectentity.AccountLink{{ID: 80, URL: old + "/teams/" + b62(1) + "/issues/CTX-1", Own: true}}
	if _, err := c.Import(t.Context(), s, file(aProject(2, "Launch", i))); err != nil || s.wrote.IssueLinks[0].URL != i.Links[0].URL {
		t.Errorf("without an address: %+v, %v", s.wrote, err)
	}
}

// A file no export wrote is refused, with every reason.
func TestImportRefusesAFileOfNoExport(t *testing.T) {
	long := strings.Repeat("x", 300)
	anIssueWith := func(set func(i *projectentity.AccountIssue)) projectentity.AccountProject {
		i := anIssue(20, 1)
		set(&i)
		return aProject(2, "Launch", i)
	}
	with := func(set func(p *projectentity.AccountProject)) projectentity.AccountProject {
		p := aProject(2, "Launch")
		set(&p)
		return p
	}
	for want, p := range map[string]projectentity.AccountProject{
		`project "Launch" has no id AgentRQ made`: with(func(p *projectentity.AccountProject) { p.ID = -1 }),
		`": a project name is 1 to 128`:           with(func(p *projectentity.AccountProject) { p.Name = long }),
		"color":                                   with(func(p *projectentity.AccountProject) { p.Color = "mauve" }),
		`milestone ""`:                            with(func(p *projectentity.AccountProject) { p.Milestones = []projectentity.AccountMilestone{{ID: 15}} }),
		"appears twice":                           aProject(2, "Launch", anIssue(2, 1)),
		"a link is a Pano doc or": with(func(p *projectentity.AccountProject) {
			p.Links = []projectentity.AccountLink{{ID: 1, URL: "javascript:x"}}
		}),
		"no number of its own":                   aProject(2, "Launch", anIssue(20, 1), anIssue(21, 1)),
		`issue "":`:                              anIssueWith(func(i *projectentity.AccountIssue) { i.Title = "" }),
		"holds a NUL character":                  anIssueWith(func(i *projectentity.AccountIssue) { i.Description = "a\x00b" }),
		"its tasks have no status AgentRQ knows": anIssueWith(func(i *projectentity.AccountIssue) { i.HeldOver = "napping" }),
		"how many tasks were completed":          anIssueWith(func(i *projectentity.AccountIssue) { i.DoneTasks = -1 }),
		`a link on issue "issue 20" has no id`:   anIssueWith(func(i *projectentity.AccountIssue) { i.Links = []projectentity.AccountLink{{DocID: 3}} }),
		`a task on issue "issue 20" appears twice`: anIssueWith(func(i *projectentity.AccountIssue) {
			i.Tasks = []projectentity.AccountIssueTask{{ID: 70}, {ID: 70}}
		}),
		"wait on each other in a circle": func() projectentity.AccountProject {
			a, b := anIssue(20, 1), anIssue(21, 2)
			a.BlockedBy, b.BlockedBy = []projectentity.AccountBlocker{{IssueID: 21}}, []projectentity.AccountBlocker{{IssueID: 20}}
			return aProject(2, "Launch", a, b)
		}(),
	} {
		s := having()
		_, err := controller(s, projectconfig.ProjectCapSettings{}).Import(t.Context(), s, file(p))
		var refused *addon.Refusal
		if !errors.As(err, &refused) || !strings.Contains(strings.Join(refused.Reasons, "\n"), want) || s.wrote != nil {
			t.Errorf("want %q, got %v", want, err)
		}
	}
	for want, set := range map[string]func(t *projectentity.AccountTeam){
		"an issue key is 3 capital letters": func(t *projectentity.AccountTeam) { t.Key = "" },
		"has no number for its next issue":  func(t *projectentity.AccountTeam) { t.LastNumber = maxNumber + 1 },
		"has no id AgentRQ made":            func(t *projectentity.AccountTeam) { t.ID = 0 },
	} {
		s, in := having(), file(aProject(2, "Launch"))
		set(&in.Data.Teams[0])
		_, err := controller(s, projectconfig.ProjectCapSettings{}).Check(t.Context(), s, in)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %v", want, err)
		}
	}
	// Issues that wait in a line, on two at once, are no circle.
	a, b, c := anIssue(20, 1), anIssue(21, 2), anIssue(22, 3)
	b.BlockedBy, c.BlockedBy = []projectentity.AccountBlocker{{IssueID: 20}}, []projectentity.AccountBlocker{{IssueID: 20}, {IssueID: 21}}
	if _, rows := run(t, having(), projectconfig.ProjectCapSettings{}, file(aProject(2, "Launch", a, b, c))); len(rows.Blockers) != 3 {
		t.Errorf("the blockers are %+v", rows.Blockers)
	}
}

func TestImportFailsWithTheDatabase(t *testing.T) {
	for _, step := range []string{"lock", "state", "tasks", "place", "write"} {
		s := having()
		s.fails = step
		if _, err := controller(s, projectconfig.ProjectCapSettings{}).Import(t.Context(), s, file(aProject(2, "Launch"))); !errors.Is(err, errDown) {
			t.Errorf("%s failing: %v", step, err)
		}
	}
}
