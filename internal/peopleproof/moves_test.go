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
	"slices"
	"strings"
	"testing"
	"time"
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
	if got := issues(); !strings.Contains(got, `"CTX-1"`) || !strings.Contains(got, `"bob"`) || !strings.Contains(got, "Build it") || strings.Contains(got, "bob@") {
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
