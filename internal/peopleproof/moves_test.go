// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

//go:build agentrq_qa

package peopleproof

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq/backend/addon/servertest"
)

// download is a file p exports, unpacked.
func (s *site) download(p *person, path string) string {
	s.t.Helper()
	got := s.send(p, request{method: http.MethodGet, path: "/api/v1" + path})
	zr, err := gzip.NewReader(strings.NewReader(got.body))
	if err != nil {
		s.t.Fatalf("%s: %d %s", path, got.status, clip(got.body))
	}
	file, err := io.ReadAll(zr)
	must(s.t, err)
	return string(file)
}

// arrival is what the server says of an import.
type arrival struct {
	Import struct {
		Status, Approval string
		Counts           struct {
			Skipped []string
			Shown   []struct {
				Label string
				Items []string
			}
			AddOns []struct {
				Label string
				Count int
			}
		}
	}
	Error struct{ Reasons []string }
}

// shows is whether the check shows item under label.
func (a arrival) shows(label, item string) bool {
	for _, l := range a.Import.Counts.Shown {
		if l.Label == label && slices.ContainsFunc(l.Items, func(i string) bool { return strings.Contains(i, item) }) {
			return true
		}
	}
	return false
}

func (a arrival) count(label string) int {
	for _, c := range a.Import.Counts.AddOns {
		if c.Label == label {
			return c.Count
		}
	}
	return 0
}

// check has p choose file, which the server only checks, and is the raw answer
// too.
func (s *site) check(p *person, path, file, query string) (int, arrival, string) {
	s.t.Helper()
	var body bytes.Buffer
	zw := gzip.NewWriter(&body)
	_, _ = zw.Write([]byte(file))
	must(s.t, zw.Close())
	got := s.send(p, request{method: http.MethodPost, path: "/api/v1" + path + query, body: body.String(), contentType: "application/gzip"})
	var a arrival
	_ = json.Unmarshal([]byte(got.body), &a)
	return got.status, a, got.body
}

// bring has p approve what the check of file shows, and waits until it is in.
func (s *site) bring(p *person, path, file string) arrival {
	s.t.Helper()
	_, shown, _ := s.check(p, path, file, "")
	status, a, raw := s.check(p, path, file, "?confirm=true&approval="+url.QueryEscape(shown.Import.Approval))
	for end := time.Now().Add(time.Minute); status < 300 && a.Import.Status != "done" && a.Import.Status != "failed" && time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		raw = s.send(p, request{method: http.MethodGet, path: "/api/v1" + path}).body
		a = arrival{}
		_ = json.Unmarshal([]byte(raw), &a)
	}
	if a.Import.Status != "done" {
		s.t.Fatalf("%s is not imported: %d %s", path, status, clip(raw))
	}
	return a
}

// A team moves with its projects to another server, where Ada and Cem are of
// one organization. What Bob did stays his by name; Ada's workspace and task go
// on once her account is there; and Cem, who is not in the team, is told whom
// to ask, but only as a colleague of hers.
func TestATeamMovesWithItsProjects(t *testing.T) {
	old := serve(t)
	ada, bob := old.signIn("ada@acme.example"), old.signIn("bob@acme.example")
	m, b := &maker{s: old, p: ada, tag: "ada", of: things{}}, &maker{s: old, p: bob, tag: "bob", of: things{}}
	team := m.pick(m.call("POST", "/teams", `{"name":"Crew"}`), "id")
	invited := m.call("POST", "/teams/"+team+"/invitations", `{"email":"bob@acme.example","version":1}`)
	b.call("POST", "/invitations/"+m.pick(invited, "invitation.id")+"/accept", "")
	version := func() string { return m.pick(m.call("GET", "/teams/"+team, ""), "version") }
	site := m.pick(m.call("POST", "/workspaces", `{"workspace":{"name":"site","description":"Our site."}}`), "workspace.id")
	m.call("PUT", "/workspaces/"+site+"/shares/"+team, `{"version":`+version()+`,"tasks":true,"memory":true}`)
	m.call("PUT", "/teams/"+team+"/issue-key", `{"issueKey":"CTX"}`)
	project := m.pick(m.call("POST", "/teams/"+team+"/projects", `{"name":"Launch","description":"All of it","status":"ongoing","color":"blue","priority":"high"}`), "project.id")
	m.call("POST", "/teams/"+team+"/projects/"+project+"/workspaces", `{"workspaceId":"`+site+`"}`)
	b.call("POST", "/teams/"+team+"/issues", `{"projectId":"`+project+`","title":"Draw it","description":"Words of Bob's"}`)
	issue := m.pick(m.call("POST", "/teams/"+team+"/issues", `{"projectId":"`+project+`","title":"Build it"}`), "issue.id")
	m.call("POST", "/teams/"+team+"/issues/"+issue+"/work", `{"workspaceId":"`+site+`","assignee":"human"}`)
	file, account := old.download(ada, "/data/team/export?of="+team), old.download(ada, "/account/export")

	s := serve(t)
	ada = s.signIn("ada@acme.example")
	cem, own := s.member(ada)
	const imports = "/data/team/import"
	status, shown, raw := s.check(ada, imports, file, "")
	if status != http.StatusOK || !shown.shows("Projects that come in", "Launch") || !shown.shows("Names that come in, of whoever made something", "bob") || !strings.Contains(raw, "Words of Bob's") || !strings.Contains(raw, "All of it") {
		t.Fatalf("Ada's check: %d %s", status, clip(raw))
	}
	if a := s.bring(ada, imports, file); a.count("Projects") != 1 || a.count("Issues") != 2 || a.count("Workspaces of yours on projects") != 0 {
		t.Errorf("Ada's import: %+v", a)
	}
	n := &maker{s: s, p: ada, tag: "ada, moved", of: things{}}
	here := n.pick(n.call("GET", "/teams", ""), "teams.0.id")
	issues := func() string {
		return s.send(ada, request{method: http.MethodGet, path: "/api/v1/teams/" + here + "/issues"}).body
	}
	if got := issues(); !strings.Contains(got, `"CTX-1"`) || !strings.Contains(got, `"bob (imported)"`) || !strings.Contains(got, "Build it") || strings.Contains(got, "bob@") {
		t.Errorf("the issues are %s", clip(got))
	}
	if members := s.send(ada, request{method: http.MethodGet, path: "/api/v1/teams/" + here + "/members"}).body; strings.Contains(members, "bob") {
		t.Errorf("Bob came with the file: %s", clip(members))
	}

	s.bring(ada, "/account/import", account)
	if a := s.bring(ada, imports, file); a.count("Teams") != 0 || a.count("Projects") != 0 || a.count("Issues") != 0 || a.count("Workspaces of yours shared with the team") != 1 || a.count("Workspaces of yours on projects") != 1 || a.count("Tasks of yours on issues") != 1 {
		t.Errorf("the same file, once her account is there: %+v", a)
	}
	if a := s.bring(ada, imports, file); len(a.Import.Counts.AddOns) != 0 {
		t.Errorf("the same file once more brings %+v", a.Import.Counts.AddOns)
	}

	status, refused, raw := s.check(cem, imports, file, "")
	if status != http.StatusUnprocessableEntity || !strings.Contains(strings.Join(refused.Error.Reasons, "\n"), "ask to be invited to it: ada") {
		t.Errorf("Cem, in Ada's organization: %d %s", status, clip(raw))
	}
	status, shown, raw = s.check(own, imports, file, "")
	if status != http.StatusOK || !shown.shows("Team", "a new team with you alone in it") || strings.Contains(raw, "ask to be invited") {
		t.Errorf("Cem, on his own: %d %s", status, clip(raw))
	}
}

// While the admin of the old server has switched project exports off, no file has
// anything of a project, nor the trigger into one, and each says so. The team
// comes in without them, and a file that has them brings them later.
func TestATeamMovesWithoutItsProjects(t *testing.T) {
	const imports = "/data/team/import"
	old := serve(t)
	ada := old.signIn("ada@acme.example")
	m := &maker{s: old, p: ada, tag: "ada", of: things{}}
	team := m.pick(m.call("POST", "/teams", `{"name":"Crew"}`), "id")
	m.call("PUT", "/teams/"+team+"/issue-key", `{"issueKey":"CTX"}`)
	project := m.pick(m.call("POST", "/teams/"+team+"/projects", `{"name":"Launch","description":"All of it"}`), "project.id")
	m.call("POST", "/teams/"+team+"/issues", `{"projectId":"`+project+`","title":"Build it"}`)
	event := m.pick(m.call("POST", "/events", `{"name":"deployed"}`), "event.id")
	m.call("POST", "/events/"+event+"/triggers", `{"targetKind":"project","targetId":"`+project+`","title":"Check it","body":"after a deploy"}`)
	full := old.download(ada, "/data/team/export?of="+team)
	if !strings.Contains(full, "Launch") || !strings.Contains(full, "Build it") {
		t.Fatalf("with them on, the team's file is %s", clip(full))
	}
	// The servers of one process share the switch, as the last one started has it.
	// This one has no add-ons, so theirs stay on the old server's database, and
	// are registered again once the subtest ends.
	t.Run("switched off", func(t *testing.T) {
		servertest.Start(t, servertest.Options{Config: map[string]string{"account": "projectExportsOff: true"}})
	})
	exported := func(path string) (file, notes string) {
		got := plain(old.send(ada, request{method: http.MethodGet, path: "/api/v1" + path}))
		if got.status != http.StatusOK {
			t.Fatalf("%s: %d %s", path, got.status, clip(got.body))
		}
		return got.body, got.header.Get("X-Agentrq-Export-Notes")
	}
	file, said := exported("/data/team/export?of=" + team)
	account, alsoSaid := exported("/account/export")
	for name, text := range map[string]string{"the team's file": file, "the account's file": account} {
		if found := held(text, nil, []string{"launch", "all of it", "build it", "check it", strings.ToLower(project)}); len(found) != 0 {
			t.Errorf("%s has %v: %s", name, found, clip(text))
		}
	}
	if !strings.Contains(said, "switched off exports of projects") || !strings.Contains(alsoSaid, "switched off exports of projects") || !strings.Contains(alsoSaid, "without its projects") || strings.Contains(alsoSaid, "and its projects") {
		t.Errorf("the exports say %s, and %s", clip(said), clip(alsoSaid))
	}

	s := serve(t)
	ada = s.signIn("ada@acme.example")
	if a := s.bring(ada, imports, file); a.count("Teams") != 1 || a.count("Projects") != 0 || a.count("Issues") != 0 {
		t.Errorf("without its projects: %+v", a)
	}
	if a := s.bring(ada, imports, full); a.count("Teams") != 0 || a.count("Projects") != 1 || a.count("Issues") != 1 {
		t.Errorf("with them, later: %+v", a)
	}
}

// The people of a team that moved are invited like anybody else. A colleague of
// whoever imports is named as one; of an outsider the check says what the file
// says, and the same whether or not they have an account. What they led, were to
// do and wrote is theirs once they join, by nothing else, and the pages say that
// it came with a file.
func TestThePeopleOfATeamComeAfterIt(t *testing.T) {
	old := serve(t)
	ada, bob, cem := old.signIn("ada@acme.example"), old.signIn("bob@else.example"), old.signIn(memberTag+"@example.net")
	m := &maker{s: old, p: ada, tag: "ada", of: things{}}
	team := m.pick(m.call("POST", "/teams", `{"name":"Crew"}`), "id")
	version := func(m *maker, team string) string { return m.pick(m.call("GET", "/teams/"+team, ""), "version") }
	join := func(m *maker, team string, who *person) {
		t.Helper()
		invited := m.call("POST", "/teams/"+team+"/invitations", `{"email":"`+who.email+`","version":`+version(m, team)+`}`)
		(&maker{s: m.s, p: who, tag: who.email, of: things{}}).call("POST", "/invitations/"+m.pick(invited, "invitation.id")+"/accept", "")
	}
	join(m, team, bob)
	join(m, team, cem)
	m.call("PUT", "/teams/"+team+"/issue-key", `{"issueKey":"CTX"}`)
	project := m.pick(m.call("POST", "/teams/"+team+"/projects", `{"name":"Launch","status":"ongoing","color":"blue","priority":"high","leadUserId":"`+b62(cem.id)+`"}`), "project.id")
	(&maker{s: old, p: bob, tag: "bob", of: things{}}).call("POST", "/teams/"+team+"/issues", `{"projectId":"`+project+`","title":"Draw it","assigneeUserId":"`+b62(bob.id)+`"}`)
	file := old.download(ada, "/data/team/export?of="+team)

	s := serve(t)
	ada = s.signIn("ada@acme.example")
	cem, _ = s.member(ada)
	const imports, inOrganization, outside = "/data/team/import", "In your organization", "Not in your organization"
	under := func(a arrival, label string) (out []string) {
		for _, l := range a.Import.Counts.Shown {
			if strings.HasPrefix(l.Label, label) {
				out = append(out, l.Items...)
			}
		}
		return out
	}
	_, before, _ := s.check(ada, imports, file, "")
	if got := under(before, inOrganization); len(got) != 1 || !strings.Contains(got[0], memberTag) || !strings.Contains(got[0], "1 project to lead") {
		t.Errorf("her colleagues are %q", got)
	}
	if got := under(before, outside); len(got) != 1 || !strings.Contains(got[0], "<bob@else.example>: 1 issue, ") {
		t.Errorf("the others are %q", got)
	}
	bob = s.signIn("bob@else.example")
	if _, after, _ := s.check(ada, imports, file, ""); !reflect.DeepEqual(before.Import.Counts, after.Import.Counts) {
		t.Errorf("once Bob has an account here, the check says\n%+v, and before\n%+v", after.Import.Counts, before.Import.Counts)
	}

	s.bring(ada, imports, file)
	n := &maker{s: s, p: ada, tag: "ada, moved", of: things{}}
	here := n.pick(n.call("GET", "/teams", ""), "teams.0.id")
	read := func(path string) request {
		return request{method: http.MethodGet, path: "/api/v1/teams/" + here + path}
	}
	for _, p := range []*person{bob, cem} {
		if got := s.send(p, read("/issues")); got.status != http.StatusNotFound {
			t.Errorf("%s reads the team by its file: %d", p.email, got.status)
		}
		if got := s.send(p, request{method: http.MethodGet, path: "/api/v1/invitations"}); strings.Contains(got.body, "Crew") {
			t.Errorf("%s is invited by the file: %s", p.email, clip(got.body))
		}
	}
	if listed := s.send(ada, read("/invitations")).body; !strings.Contains(listed, bob.email) || !strings.Contains(listed, memberTag) || strings.Contains(listed, "ada@") {
		t.Errorf("to be invited are %s", listed)
	}
	issue := n.pick(n.call("GET", "/teams/"+here+"/issues", ""), "issues.0.id")
	if got := s.send(ada, read("/issues/"+issue)).body; !strings.Contains(got, `"assignee":null`) || !strings.Contains(got, `"bob (imported)"`) || strings.Contains(got, b62(bob.id)) {
		t.Errorf("before Bob joins, his issue is %s", got)
	}

	join(n, here, bob)
	join(n, here, cem)
	got := n.call("GET", "/teams/"+here+"/issues/"+issue, "")
	if n.pick(got, "issue.assignee.userId") != b62(bob.id) || n.pick(got, "issue.assignee.name") != "bob" || n.pick(got, "issue.createdBy.name") != "bob (imported)" {
		t.Errorf("once Bob joined, his issue is %v", got)
	}
	if projects := s.send(ada, read("/projects")).body; !strings.Contains(projects, `"userId":"`+b62(cem.id)+`"`) {
		t.Errorf("once Cem joined, the projects are %s", clip(projects))
	}
	if listed := s.send(ada, read("/invitations")).body; !strings.Contains(listed, `"imported":[]`) {
		t.Errorf("still to be invited are %s", listed)
	}
	var kept int64
	must(t, s.DB().Table("addon_teams_imported_members").Where("email <> '' OR name <> ''").Count(&kept).Error)
	if kept != 0 {
		t.Errorf("%d addresses or names are kept of those who joined", kept)
	}
	// What is new of them in a later file is theirs at once.
	if _, again, _ := s.check(ada, imports, file, ""); under(again, inOrganization) != nil || under(again, outside) != nil {
		t.Errorf("the same file again asks for %+v", again.Import.Counts.Shown)
	}
	// Moved on to a third server, each is one person, with what they did on both.
	// Exported first: the add-ons serve the server that started last.
	file = s.download(ada, "/data/team/export?of="+here)
	third := serve(t)
	_, on, _ := third.check(third.signIn("ada@acme.example"), imports, file, "")
	if got := strings.Join(under(on, outside), "\n"); !strings.Contains(got, "<bob@else.example>: 1 issue, ") || !strings.Contains(got, "@example.net>: ") || strings.Contains(got, "nothing") {
		t.Errorf("on a third server the people are\n%s", got)
	}
}
