// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projects

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"reflect"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/internal/accountdata"
	"github.com/agentrq/agentrq-pro/internal/accountdata/accountdatatest"
	"github.com/agentrq/agentrq-pro/internal/accountid"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq-pro/teams"
	"github.com/agentrq/agentrq-pro/teams/teamentity"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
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
// for: its tables and its hooks are there, and no routes.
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
		return addon.Parts{}, accountid.CatchUp(context.Background(), h, team.Hooks.AccountIDReset)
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

// Projects' part of a team's file has its issues with their keys, states, links
// and history, and what each member did on them, by their ids; and nothing of
// another team's.
func TestServer_ATeamsFileHasItsProjects(t *testing.T) {
	f := &accountdatatest.File{}
	brings.Store(nil)
	if part, err := teamData(t.Context(), 1, f); err != nil || part.Projects != 0 || part.Missing != projectsOff || len(f.Names()) != 0 {
		t.Errorf("while Projects is off it writes %v and says %q, %v", f.Names(), part.Missing, err)
	}
	s, was := moving(t)
	if part, err := teamData(addon.WithExportWithout(t.Context(), []string{"projects"}), accountdata.ParseID(was.team), f); err != nil || !reflect.DeepEqual(part, teamentity.TeamDataPart{Missing: projectsKept}) || len(f.Names()) != 0 {
		t.Errorf("while the admin keeps projects here it writes %v and says %+v, %v", f.Names(), part, err)
	}
	part, err := teamData(t.Context(), accountdata.ParseID(was.team), f)
	if err != nil || part.Projects != 1 || part.Issues != 3 || part.Missing != "" || !maps.Equal(part.People, map[int64]string{alice: "Alice Archer", bob: "Bob Builder"}) {
		t.Fatalf("wrote %+v, %v", part, err)
	}
	for _, want := range []string{`"issueKey":"CTX"`, `"name":"Launch"`, `"name":"Beta"`, "Bob's words", `"dueDate":"2027-01-10"`, "https://github.com/acme/app/pull/12", was.site, was.bobs, was.doc, was.task, b62(alice), b62(bob)} {
		if !strings.Contains(f.Data(), want) {
			t.Errorf("the file does not have %q: %s", want, f.Data())
		}
	}
	for _, others := range []string{"daves", "DAV", "bobs-shop", "example.com\",\"name", "Bob Builder"} {
		if strings.Contains(f.Data(), others) {
			t.Errorf("the file has %q: %s", others, f.Data())
		}
	}
	down := errors.New("down")
	s.FailDB(func(string, *gorm.DB) error { return down })
	defer s.FailDB(nil)
	if _, err := teamData(context.Background(), accountdata.ParseID(was.team), &accountdatatest.File{}); !errors.Is(err, down) {
		t.Errorf("with no database: %v", err)
	}
}

// Projects' part of a team's file comes into the team Teams names, for whoever
// it says; a check of it writes nothing; and while Projects is off, whoever
// imports is told that nothing of it comes in.
func TestServer_ATeamsProjectsComeIn(t *testing.T) {
	_, was := moving(t)
	f := &accountdatatest.File{}
	if _, err := teamData(t.Context(), accountdata.ParseID(was.team), f); err != nil {
		t.Fatal(err)
	}
	s := serve(t, "{enabled: true}")
	s.AddUser(erin, "Alice, moved")
	const team = int64(900)
	s.rows(&teammodel.Team{ID: team, Name: "core", Version: 1}, &teammodel.TeamMember{ID: 1, TeamID: team, UserID: erin})
	in := teamentity.TeamDataPartImport{AccountID: erin, TeamID: team, FileTeamID: accountdata.ParseID(was.team), Me: alice, People: map[int64]string{alice: "Alice Archer", bob: "Bob Builder"}, File: []byte(f.Data())}
	bring := func(in teamentity.TeamDataPartImport, write bool) (got teamentity.TeamDataPartImported, err error) {
		return got, s.DB().Transaction(func(tx *gorm.DB) (err error) {
			got, err = importTeamData(tx, in, write)
			return err
		})
	}
	before := s.count()
	if got, err := bring(in, false); err != nil || got.Projects != 1 || got.Issues != 3 || len(got.Result.Texts) != 2 || !maps.Equal(s.count(), before) {
		t.Errorf("checked %+v, %v, and wrote %v", got, err, s.count())
	}
	if got, err := bring(in, true); err != nil || got.Projects != 1 || got.Issues != 3 {
		t.Fatalf("imported %+v, %v", got, err)
	}
	issues := s.ok(erin, "GET", "/teams/"+b62(team)+"/issues", "")
	if titles := each(issues, "title", "issues"); len(titles) != 3 || !slices.Contains(titles, "Draw it") {
		t.Errorf("the issues are %v", issues)
	}
	in.File = []byte(`[]`)
	if _, err := bring(in, true); !errors.As(err, new(*addon.Refusal)) {
		t.Errorf("another shape: %v", err)
	}
	brings.Store(nil)
	if got, err := bring(in, true); err != nil || got.Projects != 0 || len(got.Result.Notes) != 1 || got.Result.Notes[0].Text != projectsNotImported {
		t.Errorf("while Projects is off: %+v, %v", got, err)
	}
}

// The account's file names the projects of its triggers alone. A trigger goes
// into what its project became here, shown before the approval; one whose
// project is not here stays out, by name.
func TestServer_TriggersFindTheirProjects(t *testing.T) {
	old, was := moving(t)
	event := text(old.ok(alice, "POST", "/events", `{"name":"deployed"}`), "event", "id")
	gone := text(old.ok(alice, "POST", "/teams/"+was.team+"/projects", `{"name":"Later"}`), "project", "id")
	for project, title := range map[string]string{was.project: "Check it", gone: "Plan it"} {
		old.ok(alice, "POST", "/events/"+event+"/triggers", `{"targetKind":"project","targetId":"`+project+`","title":"`+title+`","body":"after a deploy"}`)
	}
	_, file := accountdatatest.Export(old.Server, alice)
	section := accountdatatest.Section(file, "projects")
	if !strings.Contains(section, `"name":"Launch"`) || strings.Contains(section, "Bob") || strings.Contains(section, "issue") || strings.Contains(section, "daves") {
		t.Errorf("the section is %s", section)
	}

	s := serve(t, "{enabled: true}")
	s.AddUser(erin, "Alice, moved")
	s.AddUser(bob, "Somebody else")
	// Erin's team has what was the project; Bob's, which Erin is not in, the other.
	const team, project, bobs = int64(900), int64(901), int64(910)
	s.rows(&teammodel.Team{ID: team, Name: "core", Version: 1}, &teammodel.TeamMember{ID: 1, TeamID: team, UserID: erin},
		&projectmodel.Project{ID: project, TeamID: team, Name: "Launch, here", NameKey: "launch, here", Status: projectmodel.ProjectStatusOngoing, Version: 1},
		&projectmodel.ImportedRow{TeamID: team, FileID: accountdata.ParseID(was.project), RowID: project},
		&teammodel.Team{ID: bobs, Name: "bobs", Version: 1}, &teammodel.TeamMember{ID: 2, TeamID: bobs, UserID: bob},
		&projectmodel.Project{ID: bobs + 1, TeamID: bobs, Name: "bobs-secret", NameKey: "bobs-secret", Status: projectmodel.ProjectStatusOngoing, Version: 1},
		&projectmodel.ImportedRow{TeamID: bobs, FileID: accountdata.ParseID(gone), RowID: bobs + 1})
	status, checked := accountdatatest.Upload(s.Server, erin, file, false)
	shown, said := checked.Import.Counts.ActiveTriggers, strings.Join(checked.Import.Counts.Skipped, "\n")
	if status != http.StatusOK || len(shown) != 1 || !strings.Contains(shown[0], "Check it") || !strings.Contains(shown[0], "Launch, here") || !strings.Contains(said, `the project "Later" of trigger "Plan it" is not here`) || strings.Contains(said, "bobs-secret") {
		t.Fatalf("checked: %d %+v", status, checked)
	}
	if status, a := accountdatatest.Upload(s.Server, erin, accountdatatest.WithSection(file, "projects", `[]`), true); status != http.StatusUnprocessableEntity || !strings.Contains(strings.Join(a.Error.Reasons, "\n"), "the projects section cannot be read") {
		t.Errorf("another shape: %d %+v", status, a)
	}
	if done := accountdatatest.Import(s.Server, erin, file); done.Import.Status != "done" || !slices.Equal(done.Import.Counts.ActiveTriggers, shown) {
		t.Fatalf("imported: %+v, the check showed %v", done, shown)
	}
	event = text(s.ok(erin, "GET", "/events", ""), "events", 0, "id")
	if triggers := s.ok(erin, "GET", "/events/"+event+"/triggers", ""); !slices.Equal(each(triggers, "targetId", "eventTriggers"), []string{b62(project)}) {
		t.Errorf("the triggers are %v", triggers)
	}
	down := errors.New("down")
	s.FailDB(func(string, *gorm.DB) error { return down })
	defer s.FailDB(nil)
	if _, err := s.data.Export(context.Background(), erin); !errors.Is(err, down) {
		t.Errorf("an export with no database: %v", err)
	}
}
