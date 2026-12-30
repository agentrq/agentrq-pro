// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

//go:build agentrq_qa

package peopleproof

import (
	"bufio"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// heard is what a page of p's is told, line by line, until the test ends.
func (s *site) heard(p *person) func() string {
	s.t.Helper()
	rq, err := http.NewRequest(http.MethodGet, s.url+"/api/v1/events/stream", nil)
	must(s.t, err)
	rq.Host = "localhost:3000"
	rq.Header.Set("Cookie", p.cookie)
	res, err := direct.Do(rq)
	must(s.t, err)
	s.t.Cleanup(func() { _ = res.Body.Close() })
	var mu sync.Mutex
	var told strings.Builder
	go func() {
		lines := bufio.NewScanner(res.Body)
		lines.Buffer(nil, 1<<20)
		for lines.Scan() {
			mu.Lock()
			told.WriteString(lines.Text() + "\n")
			mu.Unlock()
		}
	}()
	return func() string {
		mu.Lock()
		defer mu.Unlock()
		return told.String()
	}
}

// A task shared with a team waits on one in a workspace that the team does not
// see, and another there waits on it. By whichever way a teammate gets the
// shared task, they are told how many it waits on, and nothing of either.
func TestATeammateIsToldOnlyHowManyTasksOneWaitsOn(t *testing.T) {
	const hush = "zqhush"
	s := serve(t)
	ada, bob := s.signIn("ada@acme.example"), s.signIn("bob@acme.example")
	m, b := &maker{s: s, p: ada, tag: "ada", of: things{}}, &maker{s: s, p: bob, tag: "bob", of: things{}}
	team := m.pick(m.call("POST", "/teams", `{"name":"Crew"}`), "id")
	version := func() string { return m.pick(m.call("GET", "/teams/"+team, ""), "version") }
	invited := m.call("POST", "/teams/"+team+"/invitations", `{"email":"`+bob.email+`","version":`+version()+`}`)
	b.call("POST", "/invitations/"+m.pick(invited, "invitation.id")+"/accept", "")
	workspace := func(m *maker, name string) string {
		return m.pick(m.call("POST", "/workspaces", `{"workspace":{"name":"`+name+`","description":"d"}}`), "workspace.id")
	}
	site, private, bobs := workspace(m, "site"), workspace(m, hush), workspace(b, "site")
	share := func(m *maker, id string) {
		m.call("PUT", "/workspaces/"+id+"/shares/"+team, `{"version":`+version()+`,"tasks":true,"memory":true}`)
	}
	share(m, site)
	share(b, bobs)
	m.call("PUT", "/teams/"+team+"/issue-key", `{"issueKey":"CTX"}`)
	project := m.pick(m.call("POST", "/teams/"+team+"/projects", `{"name":"Launch"}`), "project.id")
	for w, m := range map[string]*maker{site: m, bobs: b} {
		m.call("POST", "/teams/"+team+"/projects/"+project+"/workspaces", `{"workspaceId":"`+w+`"}`)
	}
	issue := m.pick(m.call("POST", "/teams/"+team+"/issues", `{"projectId":"`+project+`","title":"Build it"}`), "issue.id")
	m.call("POST", "/teams/"+team+"/issues/"+issue+"/work", `{"workspaceId":"`+site+`","assignee":"human"}`)
	shared := m.pick(m.call("GET", "/teams/"+team+"/issues/"+issue, ""), "issue.taskId")

	told := s.heard(bob)
	task := func(title string) string {
		return m.pick(m.call("POST", "/workspaces/"+private+"/tasks", `{"task":{"createdBy":"human","title":"`+title+`","body":"`+hush+`","assignee":"human"}}`), "task.id")
	}
	blocker, second, waiter := task(hush+" blocker"), task(hush+" second"), task(hush+" waiter")
	m.call("PATCH", "/workspaces/"+site+"/tasks/"+shared+"/blockers", `{"addTaskIds":["`+blocker+`","`+second+`"]}`)
	m.call("PATCH", "/workspaces/"+private+"/tasks/"+waiter+"/blockers", `{"addTaskIds":["`+shared+`"]}`)
	if own := s.send(ada, request{method: http.MethodGet, path: "/api/v1/workspaces/" + site + "/tasks/" + shared}).body; !strings.Contains(own, hush+" blocker") || !strings.Contains(own, hush+" waiter") {
		t.Fatalf("Ada herself does not see what it waits on, so nothing here shows that Bob is not told: %s", clip(own))
	}

	secret := []string{hush, strings.ToLower(blocker), strings.ToLower(second), strings.ToLower(waiter), strings.ToLower(private)}
	says := func(way, text string, sent ...string) {
		t.Helper()
		if found := held(text, sent, secret); len(found) != 0 {
			t.Errorf("%s tells Bob %v: %s", way, found, clip(text))
		}
	}

	// Every read there is, of a page's.
	of := things{"team": team, "task": shared, "issueTask": shared, "teamWorkspaceName": "site", "teammate": b62(ada.id), "account": b62(ada.id), "workspace": site,
		"teammateWorkspace": site, "project": project, "issue": issue}
	read := map[string]string{}
	for _, key := range s.listed() {
		if !strings.HasPrefix(key, "GET /api/v1/") || streams(strings.TrimPrefix(key, "GET ")) {
			continue
		}
		for _, r := range routes[key].variants() {
			kinds := r.kinds()
			if slices.ContainsFunc(kinds, func(kind string) bool { return of[kind] == "" }) {
				continue
			}
			ids := make([]string, len(kinds))
			for i, kind := range kinds {
				ids[i] = of[kind]
			}
			rq, err := r.request(key, ids, of)
			must(t, err)
			got := whole(s.send(bob, rq))
			says(key, got)
			read[key] += got
		}
	}
	for _, key := range []string{"GET /api/v1/teams/:teamId/tasks", "GET /api/v1/teams/:teamId/tasks/:taskId"} {
		if !strings.Contains(read[key], `"waitingOn":2`) {
			t.Errorf("%s does not say how many it waits on: %s", key, clip(read[key]))
		}
	}
	if key := "GET /api/v1/teams/:teamId/issues/:issueId"; !strings.Contains(read[key], shared) {
		t.Errorf("the issue has no task, so it shows nothing: %s", clip(read[key]))
	}
	says("the team's export", s.download(bob, "/data/team/export?of="+team))
	says("his account's export", s.download(bob, "/account/export"))

	// Every action his agents have that names nothing but these.
	app := s.connect(bob)
	asked := 0
	for _, key := range s.offered(app) {
		c := door[key]
		if !reading(key) || slices.ContainsFunc(c.kinds(), func(kind string) bool { return of[kind] == "" }) {
			continue
		}
		payload, _ := c.filled(t, func(string) things { return of })
		got, _ := s.call(app, key, payload)
		says("his supervisor's "+key, got.body)
		asked++
	}
	if asked < 6 {
		t.Errorf("his supervisor asked %d times only", asked)
	}
	agent := s.Agent(bob.id, num(bobs))
	for key, payload := range map[string]map[string]any{"project get": {"projectId": project}, "issue search": {}, "issue get": {"issueId": issue}} {
		tool, action, _ := strings.Cut(key, " ")
		got, refused := agent.Tool(tool, action, payload)
		if refused {
			t.Errorf("his agent's %s is refused: %s", key, got)
		}
		says("his agent's "+key, got)
	}

	// What he does with the task himself, and what he tries with the hidden ones.
	clone := s.send(bob, request{method: http.MethodPost, path: "/api/v1/teams/" + team + "/tasks/" + shared + "/clone", body: `{"workspaceId":"` + bobs + `"}`})
	if clone.status/100 != 2 {
		t.Errorf("he cannot clone it: %d %s", clone.status, clip(clone.body))
	}
	says("a clone", whole(clone))
	copied := b.pick(b.call("GET", "/workspaces/"+bobs+"/tasks?limit=50", ""), "tasks.0.id")
	says("the clone read again", whole(s.send(bob, request{method: http.MethodGet, path: "/api/v1/workspaces/" + bobs + "/tasks/" + copied})))
	wait := func(path, on string) answer {
		return s.send(bob, request{method: http.MethodPatch, path: "/api/v1/workspaces/" + path + "/blockers", body: `{"addTaskIds":["` + on + `"]}`})
	}
	for way, got := range map[string]answer{"his task waiting on hers": wait(bobs+"/tasks/"+copied, blocker), "hers waiting on his": wait(site+"/tasks/"+shared, copied)} {
		if got.status != http.StatusNotFound {
			t.Errorf("%s: %d %s", way, got.status, clip(got.body))
		}
		says(way, whole(got), blocker)
	}

	// Live: each change of the shared task, with one less to wait on.
	changed := func(order, want string) {
		t.Helper()
		m.call("PATCH", "/workspaces/"+site+"/tasks/"+shared+"/order", `{"order":{"value":`+order+`}}`)
		for end := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
			if slices.ContainsFunc(strings.Split(told(), "\n"), func(line string) bool {
				return strings.Contains(line, `"team.task.updated"`) && strings.Contains(line, shared) && strings.Contains(line, want)
			}) {
				return
			}
			if time.Now().After(end) {
				t.Errorf("Bob's page is not told %s: %s", want, clip(told()))
				return
			}
		}
	}
	changed("11", `"waitingOn":2`)
	m.call("PATCH", "/workspaces/"+private+"/tasks/"+blocker+"/status", `{"status":{"value":"completed"}}`)
	changed("12", `"waitingOn":1`)
	m.call("DELETE", "/workspaces/"+private+"/tasks/"+second, "")
	changed("13", `"waitingOn":0`)
	says("his page's stream", told())
	if after := whole(s.send(bob, request{method: http.MethodGet, path: "/api/v1/teams/" + team + "/tasks/" + shared})); !strings.Contains(after, `"waitingOn":0`) {
		t.Errorf("in the end it is %s", clip(after))
	} else {
		says("the task in the end", after)
	}
}
