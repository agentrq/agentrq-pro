// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projects

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/internal/accountdata"
	"github.com/agentrq/agentrq-pro/internal/accountdata/accountdatatest"
	"github.com/agentrq/agentrq-pro/internal/accountid"
	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq-pro/teams"
	"github.com/agentrq/agentrq-pro/teams/teamdata"
	"github.com/agentrq/agentrq-pro/teams/teammapper"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq-pro/teams/teamrepo"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/addon/addontest"
	"github.com/agentrq/agentrq/backend/addon/servertest"
)

const (
	alice = int64(482467435371298817)
	bob   = int64(482467435371298818)
	erin  = int64(482467435371298820)
)

// served is a whole server with Projects.
type served struct {
	*servertest.Server
	t *testing.T
	// data is Projects' part of an account's export and import.
	data *addon.AccountData
}

// serve starts one with the projects block config, on Postgres where the
// tests have one. Teams has no license, which only its own tests can stand in
// for: its tables, its hooks and its own section are there, and no routes.
func serve(t *testing.T, config string) *served {
	t.Helper()
	fakeCover(t)
	s := &served{t: t}
	licensed := AddOn
	licensed.Build = func(h addon.Host) (addon.Parts, error) {
		h.LicenseEdition, h.LicenseKey, h.LicenseNames = "commercial", "good", []string{"agentrq.example"}
		p, err := AddOn.Build(h)
		s.data = p.AccountData
		return p, err
	}
	team := teams.AddOn
	team.Build = func(h addon.Host) (addon.Parts, error) {
		store := teamrepo.New(teamrepo.OnContext(h.DB), teamrepo.Deps{LockUser: h.LockUser})
		data := teamdata.New(teamdata.Params{Reader: store, NextID: h.NextID, Now: time.Now})
		bring := func(write bool) func(*gorm.DB, addon.AccountDataImport) (addon.AccountDataResult, error) {
			return func(tx *gorm.DB, in addon.AccountDataImport) (addon.AccountDataResult, error) {
				rq, err := teammapper.FromSectionToAccountDataImportEntity(in)
				if err != nil {
					return addon.AccountDataResult{}, err
				}
				ctx, r := store.In(tx)
				if write {
					return data.Import(ctx, r, rq)
				}
				return data.Check(ctx, r, rq)
			}
		}
		return addon.Parts{AccountData: &addon.AccountData{Version: teammapper.AccountDataVersion, Check: bring(false), Write: bring(true),
			Export: func(ctx context.Context, account int64) (json.RawMessage, error) {
				d, err := data.Export(ctx, account)
				return teammapper.FromAccountDataEntityToSection(d), err
			}}}, accountid.CatchUp(context.Background(), h, team.Hooks.AccountIDReset)
	}
	s.Server = servertest.Start(t, servertest.Options{
		AddOns:   []addon.AddOn{team, licensed, addontest.SignInAddOn(), addontest.AccountsAddOn()},
		Config:   map[string]string{"projects": config},
		Postgres: os.Getenv("AGENTRQ_TEST_POSTGRES_DSN") != "",
	})
	return s
}

// ok is the decoded answer of a request that has to succeed.
func (s *served) ok(user int64, method, path, body string) map[string]any {
	s.t.Helper()
	code, answer := s.Call(user, method, path, body)
	if code >= http.StatusMultipleChoices {
		s.t.Fatalf("%s %s %s answered %d %s", method, path, body, code, answer)
	}
	var out map[string]any
	_ = json.Unmarshal([]byte(answer), &out)
	return out
}

func (s *served) rows(rows ...any) {
	s.t.Helper()
	for _, r := range rows {
		if err := s.DB().Create(r).Error; err != nil {
			s.t.Fatalf("%T: %v", r, err)
		}
	}
}

// count is how many rows each of the add-on's tables has.
func (s *served) count() map[string]int64 {
	s.t.Helper()
	out := map[string]int64{}
	for _, m := range projectmodel.Models() {
		var n int64
		if err := s.DB().Model(m).Count(&n).Error; err != nil {
			s.t.Fatal(err)
		}
		if n > 0 {
			out[m.(interface{ TableName() string }).TableName()] = n
		}
	}
	return out
}

// at is what v has at path, nil for nothing.
func at(v any, path ...any) any {
	for _, step := range path {
		switch x := v.(type) {
		case map[string]any:
			v = x[fmt.Sprint(step)]
		case []any:
			i, _ := step.(int)
			if i >= len(x) {
				return nil
			}
			v = x[i]
		default:
			return nil
		}
	}
	return v
}

func text(v any, path ...any) string { s, _ := at(v, path...).(string); return s }

func each(v any, key string, path ...any) []string {
	list, _ := at(v, path...).([]any)
	out := []string{}
	for _, item := range list {
		out = append(out, text(item, key))
	}
	return out
}

// moved are the ids on the server an account moves from.
type moved struct {
	team, site, lab, bobs, project, issue, doc, task string
}

// moving is a server where Alice and Bob work together on a project, made by
// the server's own routes.
func moving(t *testing.T) (*served, moved) {
	t.Helper()
	s := serve(t, "{enabled: true, maxCreatesPerMinute: 0}")
	s.AddUser(alice, "Alice Archer")
	s.AddUser(bob, "Bob Builder")
	next := s.Host("projects").NextID
	var m moved
	made := func(user int64, name string) string {
		return text(s.ok(user, "POST", "/workspaces", `{"workspace":{"name":"`+name+`"}}`), "workspace", "id")
	}
	m.site, m.lab, m.bobs = made(alice, "site"), made(alice, "lab"), made(bob, "bobs-shop")
	team, place, now := next(), next(), time.Now()
	m.team = b62(team)
	doc := s.ok(alice, "POST", "/pano", `{"title":"Plan","markdown":"words"}`)
	m.doc = text(doc, "doc", "id")
	share := func(user int64, workspace string) *teammodel.WorkspaceShare {
		return &teammodel.WorkspaceShare{ID: next(), TeamID: team, WorkspaceID: accountdata.ParseID(workspace), UserID: user, TeamWorkspaceID: place, CreatedAt: now, UpdatedAt: now}
	}
	s.rows(&teammodel.Team{ID: team, Name: "core", Version: 1, CreatedAt: now, UpdatedAt: now},
		&teammodel.TeamMember{ID: next(), TeamID: team, UserID: alice, CreatedAt: now}, &teammodel.TeamMember{ID: next(), TeamID: team, UserID: bob, CreatedAt: now},
		&teammodel.TeamWorkspace{ID: place, TeamID: team, Name: "work", NameKey: "work", Version: 1, CreatedAt: now, UpdatedAt: now},
		share(alice, m.site), share(alice, m.lab), share(bob, m.bobs),
		&teammodel.PanoDocShare{ID: next(), TeamID: team, DocID: accountdata.ParseID(m.doc), UserID: alice, CreatedAt: now},
		// A team Alice is not in.
		&teammodel.Team{ID: 77, Name: "daves-own", Version: 1}, &projectmodel.TeamKey{TeamID: 77, IssueKey: "DAV", LastNumber: 1},
		&projectmodel.Project{ID: 78, TeamID: 77, Name: "daves-project", NameKey: "daves-project", Status: projectmodel.ProjectStatusOngoing, Version: 1})

	tm := "/teams/" + m.team
	s.ok(alice, "PUT", tm+"/issue-key", `{"issueKey":"CTX"}`)
	m.project = text(s.ok(alice, "POST", tm+"/projects", `{"name":"Launch","summary":"Ship it","description":"All of it","color":"blue","status":"ongoing","priority":"high","targetDate":"2027-02-01"}`), "project", "id")
	pj := tm + "/projects/" + m.project
	s.ok(alice, "PATCH", pj, `{"version":1,"leadUserId":"`+b62(bob)+`"}`)
	beta := text(s.ok(alice, "POST", pj+"/milestones", `{"name":"Beta","targetDate":"2027-01-15"}`), "id")
	s.ok(alice, "POST", pj+"/workspaces", `{"workspaceId":"`+m.site+`"}`)
	s.ok(bob, "POST", pj+"/workspaces", `{"workspaceId":"`+m.bobs+`"}`)
	s.ok(bob, "POST", pj+"/links", `{"url":"https://github.com/acme/app/pull/12","title":"the change"}`)
	s.ok(alice, "POST", pj+"/links", `{"docId":"`+m.doc+`"}`)

	issue := func(user int64, body string) string {
		return text(s.ok(user, "POST", tm+"/issues", `{"projectId":"`+m.project+`",`+body+`}`), "issue", "id")
	}
	first := issue(bob, `"title":"Draw it","description":"Bob's words"`)
	m.issue = issue(alice, `"title":"Build it","milestoneId":"`+beta+`","dueDate":"2027-01-10","assigneeUserId":"`+b62(alice)+`"`)
	issue(alice, `"title":"Test it","parentId":"`+m.issue+`"`)
	is := tm + "/issues/" + m.issue
	s.ok(alice, "POST", is+"/blockers", `{"blockerId":"`+first+`"}`)
	s.ok(alice, "POST", is+"/work", `{"workspaceId":"`+m.site+`","assignee":"human"}`)
	m.task = text(s.ok(alice, "GET", is, ""), "tasks", 0, "taskId")
	s.ok(bob, "POST", tm+"/issues/"+first+"/work", `{"workspaceId":"`+m.bobs+`","assignee":"human"}`)
	for _, u := range []string{"https://example.com/notes", servertest.Origin + tm + "/issues/CTX-1", servertest.Origin + "/workspaces/" + m.site + "/tasks/" + m.task} {
		s.ok(bob, "POST", is+"/links", `{"url":"`+u+`"}`)
	}
	s.ok(alice, "PATCH", tm+"/issues/"+first, `{"version":`+fmt.Sprint(at(s.ok(alice, "GET", tm+"/issues/"+first, ""), "issue", "version"))+`,"assigneeUserId":"`+b62(bob)+`"}`)
	return s, m
}

// An account's projects go to another, empty server: its issues with their
// keys, states, links and history, what others did under their names, and
// nobody of the file with any access there.
func TestServer_ProjectsMoveWithTheirAccount(t *testing.T) {
	old, was := moving(t)
	status, file := accountdatatest.Export(old.Server, alice)
	section := accountdatatest.Section(file, "projects")
	if status != http.StatusOK || section == "" {
		t.Fatalf("exported %d %s", status, file)
	}
	for _, others := range []string{b62(bob), was.bobs, "bobs-shop", "daves"} {
		if strings.Contains(section, others) {
			t.Errorf("Alice's section holds %q: %s", others, section)
		}
	}
	if !strings.Contains(section, "Bob Builder") || !strings.Contains(section, "Bob's words") {
		t.Errorf("Bob's work is not in it by his name: %s", section)
	}
	if _, bobs := accountdatatest.Export(old.Server, bob); strings.Contains(accountdatatest.Section(bobs, "projects"), b62(alice)) || strings.Contains(accountdatatest.Section(bobs, "projects"), was.site+`","at"`) {
		t.Error("Bob's section holds Alice's id or a workspace of hers")
	}

	s := serve(t, "{enabled: true, maxCreatesPerMinute: 0}")
	s.AddUser(erin, "Alice, moved")
	// Another account there has the id of Bob in the file.
	s.AddUser(bob, "Somebody else")
	status, checked := accountdatatest.Upload(s.Server, erin, file, false)
	want := map[string]int{"Projects": 1, "Milestones": 1, "Issues": 3, "Links on projects": 2, "Workspaces on projects": 1}
	for label, n := range want {
		if checked.Counts()[label] != n {
			t.Errorf("the check says %d %s, want %d", checked.Counts()[label], label, n)
		}
	}
	said := strings.Join(checked.Import.Counts.Skipped, "\n")
	if status != http.StatusOK || !strings.Contains(said, "1 project was led by somebody else") || !strings.Contains(said, "1 issue was assigned to somebody else") || !strings.Contains(said, "workspaces of others worked too") {
		t.Fatalf("checked: %d %+v", status, checked)
	}
	if n := s.count(); len(n) != 0 {
		t.Errorf("the check left %v", n)
	}

	done := accountdatatest.Import(s.Server, erin, file)
	if done.Import.Status != "done" || strings.Join(done.Import.Counts.Skipped, "\n") != said {
		t.Fatalf("imported: %+v, the check said\n%s", done, said)
	}
	var team teammodel.Team
	if err := s.DB().Take(&team).Error; err != nil {
		t.Fatal(err)
	}
	tm := "/teams/" + b62(team.ID)
	id := text(s.ok(erin, "GET", tm+"/projects", ""), "projects", 0, "id")
	project := s.ok(erin, "GET", tm+"/projects/"+id, "")
	if p := at(project, "project"); text(p, "name") != "Launch" || text(p, "summary") != "Ship it" || text(p, "color") != "blue" || text(p, "status") != "ongoing" || text(p, "priority") != "high" ||
		text(p, "targetDate") != "2027-02-01" || at(p, "lead") != nil || text(p, "createdBy", "name") != "Alice, moved" {
		t.Errorf("the project is %v", p)
	}
	issues := s.ok(erin, "GET", tm+"/issues?projectId="+id, "")
	keys := each(issues, "identifier", "issues")
	slices.Sort(keys)
	if !slices.Equal(keys, []string{"CTX-1", "CTX-2", "CTX-3"}) {
		t.Fatalf("the issues are %v", issues)
	}
	byKey := map[string]map[string]any{}
	list, _ := at(issues, "issues").([]any)
	for _, i := range list {
		byKey[text(i, "identifier")] = s.ok(erin, "GET", tm+"/issues/"+text(i, "id"), "")
	}
	if i := byKey["CTX-1"]; text(i, "issue", "createdBy", "name") != "Bob Builder" || text(i, "issue", "description") != "Bob's words" || at(i, "issue", "assignee") != nil || text(i, "issue", "createdBy", "userId") == b62(bob) {
		t.Errorf("Bob's issue is %v", i["issue"])
	}
	i := byKey["CTX-2"]
	if text(i, "issue", "milestoneName") != "Beta" || text(i, "issue", "dueDate") != "2027-01-10" || text(i, "issue", "assignee", "name") != "Alice, moved" ||
		text(i, "blockedBy", 0, "identifier") != "CTX-1" || text(i, "subIssues", 0, "identifier") != "CTX-3" || len(each(i, "taskId", "tasks")) != 1 {
		t.Errorf("Alice's issue is %v", i)
	}
	// A link to a page that came along leads to it here.
	links := each(i, "url", "links")
	for _, want := range []string{"https://example.com/notes", servertest.Origin + tm + "/issues/CTX-1"} {
		if !slices.Contains(links, want) {
			t.Errorf("the links are %v, want %s", links, want)
		}
	}
	if task := text(i, "tasks", 0, "taskId"); !slices.ContainsFunc(links, func(u string) bool { return strings.HasSuffix(u, "/tasks/"+task) && !strings.Contains(u, was.site) }) {
		t.Errorf("no link of %v leads to the task %s here", links, task)
	}
	acts := s.ok(erin, "GET", tm+"/issues/"+text(byKey["CTX-1"], "issue", "id")+"/history", "")
	if !strings.Contains(fmt.Sprint(acts), "Bob Builder") || strings.Contains(fmt.Sprint(acts), b62(bob)) {
		t.Errorf("the history is %v", acts)
	}
	if code, _ := s.Call(bob, "GET", tm+"/projects", ""); code != http.StatusNotFound {
		t.Errorf("an account with an id of the file's is answered %d", code)
	}
	if next := s.ok(erin, "POST", tm+"/issues", `{"projectId":"`+id+`","title":"Next"}`); text(next, "issue", "identifier") != "CTX-4" {
		t.Errorf("the next issue is %v", next)
	}

	// The same file again makes nothing.
	had := s.count()
	if status, again := accountdatatest.Upload(s.Server, erin, file, true); status != http.StatusUnprocessableEntity || fmt.Sprint(s.count()) != fmt.Sprint(had) {
		t.Errorf("again: %d %+v, %v rows, had %v", status, again, s.count(), had)
	}
	// A later one brings what is new, under the next number where its own is
	// taken here.
	old.ok(alice, "POST", "/teams/"+was.team+"/issues", `{"projectId":"`+was.project+`","title":"Later"}`)
	_, later := accountdatatest.Export(old.Server, alice)
	done = accountdatatest.Import(s.Server, erin, later)
	if done.Import.Status != "done" || done.Counts()["Issues"] != 1 || done.Counts()["Projects"] != 0 || !strings.Contains(strings.Join(done.Import.Counts.Skipped, "\n"), "CTX-4 is now CTX-5") {
		t.Fatalf("a later file: %+v", done)
	}
	if n := s.count(); n["addon_projects_issues"] != had["addon_projects_issues"]+1 || n["addon_projects_projects"] != 1 || n["addon_projects_project_links"] != 2 || n["addon_projects_project_workspaces"] != 1 {
		t.Errorf("a later file left %v, had %v", n, had)
	}
}

// Projects past the organization's limit stay out, and the check says so.
// oneProject is a limit of one project for an account.
func oneProject(t *testing.T) {
	t.Helper()
	t.Cleanup(func() { limit.Keep(nil) })
	limit.Keep(func(tx *gorm.DB, account int64, _ []int64, k limit.Kind) (int64, int64, error) {
		if k.Key != "projects" {
			return 0, 0, nil
		}
		n, err := k.Count(tx, account)
		return 1, max(n-1, 0), err
	})
}

// A trigger that makes issues in a project makes them in the project here, and
// whoever approves the import is shown it first; one whose project stays out
// does too.
func TestServer_TriggersMoveWithTheirProjects(t *testing.T) {
	old, was := moving(t)
	event := text(old.ok(alice, "POST", "/events", `{"name":"deployed"}`), "event", "id")
	gone := text(old.ok(alice, "POST", "/teams/"+was.team+"/projects", `{"name":"Later"}`), "project", "id")
	for project, title := range map[string]string{was.project: "Check it", gone: "Plan it"} {
		old.ok(alice, "POST", "/events/"+event+"/triggers", `{"targetKind":"project","targetId":"`+project+`","title":"`+title+`","body":"after a deploy"}`)
	}
	_, file := accountdatatest.Export(old.Server, alice)
	if strings.Contains(accountdatatest.Section(file, "projects"), "Check it") {
		t.Error("the section repeats a trigger")
	}

	s := serve(t, "{enabled: true}")
	oneProject(t)
	s.AddUser(erin, "Alice, moved")
	status, checked := accountdatatest.Upload(s.Server, erin, file, false)
	shown := checked.Import.Counts.ActiveTriggers
	if status != http.StatusOK || len(shown) != 1 || !strings.Contains(shown[0], "Check it") || !strings.Contains(shown[0], "Launch") || !strings.Contains(strings.Join(checked.Import.Counts.Skipped, "\n"), `trigger "Plan it" is left out`) {
		t.Fatalf("checked: %d %+v", status, checked)
	}
	if done := accountdatatest.Import(s.Server, erin, file); done.Import.Status != "done" || !slices.Equal(done.Import.Counts.ActiveTriggers, shown) {
		t.Fatalf("imported: %+v, the check showed %v", done, shown)
	}
	var project projectmodel.Project
	if err := s.DB().Take(&project).Error; err != nil {
		t.Fatal(err)
	}
	event = text(s.ok(erin, "GET", "/events", ""), "events", 0, "id")
	triggers := s.ok(erin, "GET", "/events/"+event+"/triggers", "")
	if got := each(triggers, "targetId", "eventTriggers"); !slices.Equal(got, []string{b62(project.ID)}) || project.Name != "Launch" || text(triggers, "eventTriggers", 0, "body") != "after a deploy" {
		t.Errorf("the triggers are %v, of the project %+v", triggers, project)
	}
}

func TestServer_AnImportKeepsToTheLimitOnProjects(t *testing.T) {
	old, was := moving(t)
	old.ok(alice, "POST", "/teams/"+was.team+"/projects", `{"name":"Second"}`)
	_, file := accountdatatest.Export(old.Server, alice)
	s := serve(t, "{enabled: true, maxCreatesPerMinute: 0}")
	s.AddUser(erin, "Alice, moved")
	oneProject(t)
	done := accountdatatest.Import(s.Server, erin, file)
	if done.Import.Status != "done" || done.Counts()["Projects"] != 1 || done.Counts()["Issues"] != 3 || !strings.Contains(strings.Join(done.Import.Counts.Skipped, "\n"), `project "Second" is left out: You have reached your limit`) {
		t.Errorf("imported: %+v", done)
	}
}

// Whatever fails in an import leaves nothing of it, and a file changed by hand
// is refused with the reason.
func TestServer_AnImportOfProjectsIsAllOrNothing(t *testing.T) {
	old, was := moving(t)
	_, file := accountdatatest.Export(old.Server, alice)
	s := serve(t, "{enabled: true, maxCreatesPerMinute: 0}")
	s.AddUser(erin, "Alice, moved")
	for data, reason := range map[string]string{
		`[]`: "the projects section cannot be read",
		`{"teams":[{"id":"` + was.team + `","issueKey":"ctx","lastNumber":1}]}`: "an issue key is 3 capital letters",
	} {
		status, a := accountdatatest.Upload(s.Server, erin, accountdatatest.WithSection(file, "projects", data), true)
		if status != http.StatusUnprocessableEntity || !strings.Contains(strings.Join(a.Error.Reasons, "\n"), reason) {
			t.Errorf("%s: %d %+v", data, status, a)
		}
	}

	// The team, a member and a workspace of the account, as Teams' part leaves them.
	team, site := s.Host("projects").NextID(), int64(900)
	s.AddWorkspace(site, erin, "site")
	s.rows(&teammodel.Team{ID: team, Name: "core", Version: 1}, &teammodel.TeamMember{ID: 1, TeamID: team, UserID: erin},
		&teammodel.WorkspaceShare{ID: 2, TeamID: team, WorkspaceID: site, UserID: erin, TeamWorkspaceID: 3})
	in := addon.AccountDataImport{AccountID: erin, PersonID: erin, Version: 1, Data: json.RawMessage(accountdatatest.Section(file, "projects")),
		Workspaces: map[int64]int64{accountdata.ParseID(was.site): site}, HasTask: func(int64) bool { return false },
		NewID: func(string, int64) (int64, bool) { return team, true }}
	down := errors.New("down")
	write := func() error {
		return s.DB().Transaction(func(tx *gorm.DB) error { _, err := s.data.Write(tx, in); return err })
	}
	failed := 0
	for _, m := range projectmodel.Models() {
		table := m.(interface{ TableName() string }).TableName()
		hit := false
		s.FailDB(func(op string, tx *gorm.DB) error {
			if op == "create" && tx.Statement.Table == table {
				hit = true
				return down
			}
			return nil
		})
		if table == "addon_projects_issue_tasks" {
			s.FailDB(nil)
			continue // none of its tasks are here
		}
		err := write()
		s.FailDB(nil)
		if !hit || !errors.Is(err, down) {
			t.Errorf("%s failing: %v", table, err)
		}
		if n := s.count(); len(n) != 0 {
			t.Errorf("%s failing left %v", table, n)
		}
		failed++
	}
	if err := write(); err != nil || failed != 11 || s.count()["addon_projects_issues"] != 3 {
		t.Errorf("with nothing failing: %v, %v", err, s.count())
	}
	s.FailDB(func(string, *gorm.DB) error { return down })
	_, err := s.data.Export(context.Background(), erin)
	s.FailDB(nil)
	if !errors.Is(err, down) {
		t.Errorf("an export with no database: %v", err)
	}
}
