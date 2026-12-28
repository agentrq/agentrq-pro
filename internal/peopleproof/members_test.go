// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

//go:build agentrq_qa

package peopleproof

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

const memberTag = "zqmember"

var (
	anyID  = regexp.MustCompile(`\b0[0-9A-Za-z]{10}\b`)
	anyTag = regexp.MustCompile(founderTag + `\d*`)
	// A project's key, alone or before its issue's number, is each set's own.
	issueKey = regexp.MustCompile(`\b[A-Z]{3}-\d+\b|"key":"[A-Z]{3}"`)
	// Each of the two makes a flow and a preset under a name of its own.
	flow = regexp.MustCompile(`own_flow_\d+|mine-\d+`)
	// A terminal ticket is new each time it is asked for.
	ticket = regexp.MustCompile(`"ticket":"[^"]*"`)
	// And so is what names a commit of theirs.
	digest = regexp.MustCompile(`\b[0-9a-f]{40,64}\b`)
)

// told is an answer to a member or to the founder, without what says which of
// the two asked, and without the ids and names of the set it was asked about.
func told(a answer, who ...*person) string {
	a.body = inOrderOfSaying(a.body)
	text := timeless(states.ReplaceAllString(shape(a, nil), "state=‹state›"))
	// Who asked first by what is theirs alone: the founder's name is the tag.
	for _, p := range who {
		text = strings.ReplaceAll(strings.ReplaceAll(text, p.email, "‹who›"), b62(p.id), "‹who›")
	}
	text = anyTag.ReplaceAllString(anyID.ReplaceAllString(text, "‹id›"), "‹tag›")
	for _, p := range who {
		name, _, _ := strings.Cut(p.email, "@")
		text = strings.ReplaceAll(strings.ReplaceAll(text, name, "‹who›"), "‹tag›", "‹who›")
	}
	return flow.ReplaceAllString(ticket.ReplaceAllString(digest.ReplaceAllString(issueKey.ReplaceAllString(text, "‹key›"), "‹digest›"), "‹ticket›"), "own_flow")
}

// inOrderOfSaying is body with a task's messages in the order they were made,
// as a page shows them: the server names no order for them, so the database's
// may differ between two tasks made alike.
func inOrderOfSaying(body string) string {
	var answered struct {
		Task struct {
			Messages json.RawMessage `json:"messages"`
		} `json:"task"`
	}
	var messages []json.RawMessage
	if json.Unmarshal([]byte(body), &answered) != nil || json.Unmarshal(answered.Task.Messages, &messages) != nil {
		return body
	}
	made := func(m json.RawMessage) time.Time {
		var at struct {
			CreatedAt time.Time `json:"createdAt"`
		}
		_ = json.Unmarshal(m, &at)
		return at.CreatedAt
	}
	slices.SortStableFunc(messages, func(a, b json.RawMessage) int { return made(a).Compare(made(b)) })
	sorted := make([]string, len(messages))
	for i, m := range messages {
		sorted[i] = string(m)
	}
	return strings.Replace(body, string(answered.Task.Messages), "["+strings.Join(sorted, ",")+"]", 1)
}

// member is somebody who joined founder's organization, in a browser turned to
// its account, and the same person in one that is not.
func (s *site) member(founder *person) (working, own *person) {
	s.t.Helper()
	own = s.signIn(memberTag + "@example.net")
	s.enter(founder, own)
	return s.workingOn(own, founder.id), own
}

// A member, on the organization's account, is answered what its founder is.
func TestAMemberIsAnsweredAsTheFounder(t *testing.T) {
	s := serve(t)
	founder := s.signIn(founderTag + "@example.com")
	member, _ := s.member(founder)
	shared := s.make(founder, founderTag)
	asked := 0
	for _, key := range part(t, inOrder(s.listed())) {
		r, ok := routes[key]
		if !ok || r.of != ofAccount || key == ownRoute {
			continue
		}
		for _, r := range r.variants() {
			// What changes something is asked of two sets made alike, one each.
			theirs, mine := shared, shared
			if !strings.HasPrefix(key, "GET ") {
				theirs, mine = s.make(founder, founderTag), s.make(founder, founderTag)
			}
			ask := func(p *person, of things) answer {
				kinds := r.kinds()
				all := make([]things, len(kinds))
				for i := range all {
					all[i] = of
				}
				rq, err := r.request(key, drawn(kinds, all), of)
				must(t, err)
				return s.send(p, rq)
			}
			refused := r.member != "" && r.apart == "" && r.whole == ""
			var before map[string]int
			if refused {
				time.Sleep(200 * time.Millisecond)
				before = s.lasting(mine)
			}
			var owned map[string]bool
			if !strings.HasPrefix(key, "GET ") {
				owned = s.ownedBy(member.id)
			}
			got := ask(member, mine)
			if owned != nil {
				for row := range s.ownedBy(member.id) {
					if !owned[row] {
						t.Errorf("%s: a row of the member's own account is there, of %s", key, row)
					}
				}
			}
			if refused {
				s.unchanged(key, before, mine)
			}
			want := ask(founder, theirs)
			asked++
			if refused {
				switch {
				case want.status == http.StatusUnauthorized || want.status == http.StatusForbidden:
					t.Errorf("%s: the founder is refused too: %s", key, clip(told(want)))
				case want.status >= 400 && r.founderFails == "":
					t.Errorf("%s: the founder does not succeed, and the case does not say why: %s", key, clip(told(want)))
				case want.status < 400 && r.founderFails != "":
					t.Errorf("%s: the founder succeeds, though the case says: %s", key, r.founderFails)
				}
				if say := refusals[r.member]; say == "" || !strings.Contains(strings.ToLower(got.body), say) {
					t.Errorf("%s: the refusal is to say %q (%s): %s", key, say, r.member, clip(told(got)))
				}
				if got.status != http.StatusForbidden {
					t.Errorf("%s: 403 expected (%s), answered %s", key, r.member, clip(told(got)))
				}
				continue
			}
			a, b := told(got, founder, member), told(want, founder, member)
			if r.whole != "" {
				// The founder's is there whole, and the member's is the same
				// answer with the short value in its place, and nowhere whole.
				if !strings.Contains(b, r.whole) {
					t.Errorf("%s: %s is not in the answer: %s", key, r.whole, clip(b))
				}
				b = strings.ReplaceAll(b, r.whole, r.short)
			}
			if r.apart != "" {
				// The two differ by this alone, and do differ.
				apart := regexp.MustCompile(r.apart)
				if a == b {
					t.Errorf("%s: the two answers are to differ (%s), and do not", key, r.member)
				}
				a, b = apart.ReplaceAllString(a, ""), apart.ReplaceAllString(b, "")
			}
			if a != b {
				one, other := parted(a, b)
				t.Errorf("%s:\n  one:   %s\n  other: %s", key, one, other)
			}
		}
	}
	t.Logf("%d requests of the member and of the founder", asked)
}

// lasting are the rows of of's things, but for what the server writes on its
// own: its counts, and authz's note of which organization a thing is in.
func (s *site) lasting(of things) map[string]int {
	s.t.Helper()
	rows := s.rows(of, founderTag)
	for row := range rows {
		switch name := table(row); {
		case name == "telemetries" || name == "addon_authz_relations":
			delete(rows, row)
		case name == "sessions" && strings.Contains(row, "status:exited"):
			// The server removes an ended session when it next looks.
			delete(rows, row)
		case strings.HasSuffix(name, "git_syncs"):
			// The server syncs on its own, and writes how it went: what
			// stays is where to.
			delete(rows, row)
			rows[name+" "+strings.Join(synced.FindAllString(row, -1), " ")]++
		}
	}
	return rows
}

// unchanged fails when a row of of's things is another than it was before the
// request of key.
func (s *site) unchanged(key string, before map[string]int, of things) {
	s.t.Helper()
	after := s.lasting(of)
	for row, n := range after {
		if before[row] != n {
			s.t.Errorf("%s: refused, and a row is now there, of %s", key, table(row))
		}
	}
	for row := range before {
		if after[row] == 0 {
			s.t.Errorf("%s: refused, and a row is now gone, of %s", key, table(row))
		}
	}
}

// ownedBy are the rows of id's own account, each as its table and its id, but
// for what the server writes on its own.
func (s *site) ownedBy(id int64) map[string]bool {
	s.t.Helper()
	tables, err := s.DB().Migrator().GetTables()
	must(s.t, err)
	out := map[string]bool{}
	for _, table := range tables {
		if table == "telemetries" || !s.DB().Migrator().HasColumn(table, "user_id") {
			continue
		}
		var rows []map[string]any
		must(s.t, s.DB().Table(table).Where("user_id = ?", id).Find(&rows).Error)
		for _, row := range rows {
			at := row["id"]
			if at == nil {
				at = fmt.Sprint(row)
			}
			out[fmt.Sprint(table, " ", at)] = true
		}
	}
	return out
}

// refusals are what the server says to a member it refuses, by why the case
// says they are refused.
var refusals = map[string]string{
	"a connection would outlive the membership":      "own account",
	"a credential would outlive the membership":      "own account",
	"a webhook would outlive the membership":         "own account",
	"an admin's":                                     "admin",
	"an invitation is accepted in one's own account": "own account",
	"git sync is set up in one's own account":        "own account",
	"only the account holder connects":               "own account",
	"only the account holder's":                      "person whose account",
	"only the founder's":                             "founder",
	"people are invited from one's own account":      "own account",
}

// synced is what a row of Git sync says of where it syncs to.
var synced = regexp.MustCompile(`\b(id|repo|branch|provider|workspace_id|team_workspace_id|user_id):[^ \]]*`)

// table is whose a row is: a failure names no more of it.
func table(row string) string {
	name, _, _ := strings.Cut(row, " ")
	return name
}

// open is a stream of p's, and is closed when the server ends it.
func (s *site) open(p *person, path string, header ...map[string]string) <-chan struct{} {
	s.t.Helper()
	rq, err := http.NewRequest(http.MethodGet, s.url+path, nil)
	must(s.t, err)
	rq.Host = "localhost:3000"
	if p != nil {
		rq.Header.Set("Cookie", p.cookie)
	}
	for _, h := range header {
		for k, v := range h {
			rq.Header.Set(k, v)
		}
	}
	res, err := direct.Do(rq)
	must(s.t, err)
	ended := make(chan struct{})
	s.t.Cleanup(func() { _ = res.Body.Close() })
	if res.StatusCode != http.StatusOK {
		s.t.Errorf("%s: %d", path, res.StatusCode)
	}
	go func() {
		defer close(ended)
		buf := make([]byte, 4096)
		for {
			if _, err := res.Body.Read(buf); err != nil {
				return
			}
		}
	}()
	return ended
}

// Once removed, the session that was on the organization's account is refused
// everything there, and its streams end.
func TestARemovedMemberIsRefused(t *testing.T) {
	s := serve(t)
	founder := s.signIn(founderTag + "@example.com")
	member, _ := s.member(founder)
	theirs := s.make(founder, founderTag)
	streams := map[string]<-chan struct{}{}
	for _, path := range []string{"/api/v1/events/stream", "/api/v1/workspaces/" + theirs["workspace"] + "/events"} {
		streams[path] = s.open(member, path+"?pageAccount="+member.page)
	}
	time.Sleep(time.Second)
	for path, ended := range streams {
		select {
		case <-ended:
			t.Fatalf("%s: the stream ended before the removal", path)
		default:
		}
	}
	if got := s.send(founder, request{method: http.MethodDelete, path: "/api/v1/organization/members/" + b62(member.id)}); got.status >= 300 {
		t.Fatalf("the member is not removed: %d %s", got.status, got.body)
	}
	before := s.settled(theirs, founderTag)
	for _, key := range inOrder(s.listed()) {
		r, ok := routes[key]
		if !ok || r.of != ofAccount || key == ownRoute {
			continue
		}
		for _, r := range r.variants() {
			kinds := r.kinds()
			all := make([]things, len(kinds))
			for i := range all {
				all[i] = theirs
			}
			rq, err := r.request(key, drawn(kinds, all), theirs)
			must(t, err)
			if got := s.send(member, rq); got.status != http.StatusForbidden || got.header.Get("X-AgentRQ-Refusal") == "" {
				t.Errorf("%s: a refusal expected, answered %d %s", key, got.status, clip(got.body))
			}
		}
	}
	after := s.settled(theirs, founderTag)
	for row, n := range after {
		if before[row] != n {
			t.Errorf("a row is now there, of %s", table(row))
		}
	}
	for row := range before {
		if after[row] == 0 {
			t.Errorf("a row is now gone, of %s", table(row))
		}
	}
	for path, ended := range streams {
		select {
		case <-ended:
		case <-time.After(45 * time.Second):
			t.Errorf("%s: the stream has not ended", path)
		}
	}
}

// In their own browser again, a removed member is an outsider like any other.
func TestARemovedMemberIsAnOutsider(t *testing.T) {
	s := serve(t)
	founder, removed := s.signIn(founderTag+"@example.com"), s.signIn(memberTag+"@example.net")
	s.walkOutside(founder, removed, memberTag, func() {
		s.enter(founder, removed)
		working := s.workingOn(removed, founder.id)
		if got := s.send(working, request{method: http.MethodGet, path: "/api/v1/workspaces"}); got.status != http.StatusOK {
			t.Errorf("before the removal: %d %s", got.status, got.body)
		}
		if got := s.send(founder, request{method: http.MethodDelete, path: "/api/v1/organization/members/" + b62(removed.id)}); got.status >= 300 {
			t.Fatalf("the member is not removed: %d %s", got.status, got.body)
		}
	})
}

// A member's token for a workspace of the organization ends with the
// membership: it is refused from then on, and its open stream is ended.
func TestARemovedMembersTokenIsRefused(t *testing.T) {
	s := serve(t)
	founder := s.signIn(founderTag + "@example.com")
	member, _ := s.member(founder)
	theirs := s.make(founder, founderTag)
	token := func(p *person) string {
		got := s.send(p, request{method: http.MethodGet, path: "/api/v1/workspaces/" + theirs["workspace"] + "/token"})
		var out struct{ Token string }
		if err := json.Unmarshal([]byte(got.body), &out); err != nil || out.Token == "" {
			t.Fatalf("%s gets no token: %d %s", p.email, got.status, got.body)
		}
		return out.Token
	}
	agent := func(token string) request {
		return request{method: http.MethodPost, path: "/mcp/workspace",
			body:   `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"walk","version":"1"}}}`,
			header: map[string]string{"Authorization": "Bearer " + token, "Accept": "application/json, text/event-stream"}}
	}
	own, lent := token(founder), token(member)
	first := s.send(nil, agent(lent))
	if first.status != http.StatusOK {
		t.Fatalf("the member's token before the removal: %d %s", first.status, first.body)
	}
	stream := s.open(nil, "/mcp/workspace", map[string]string{"Authorization": "Bearer " + lent, "Accept": "text/event-stream",
		"Mcp-Session-Id": first.header.Get("Mcp-Session-Id")})
	select {
	case <-stream:
		t.Fatal("the stream ended before the removal")
	case <-time.After(time.Second):
	}
	if got := s.send(founder, request{method: http.MethodDelete, path: "/api/v1/organization/members/" + b62(member.id)}); got.status >= 300 {
		t.Fatalf("the member is not removed: %d %s", got.status, got.body)
	}
	select {
	case <-stream:
	case <-time.After(30 * time.Second):
		t.Error("the removed member's stream has not ended")
	}
	if got := s.send(nil, agent(lent)); got.status != http.StatusUnauthorized {
		t.Errorf("the removed member's token: %d %s", got.status, clip(got.body))
	}
	if got := s.send(nil, agent(own)); got.status != http.StatusOK {
		t.Errorf("the founder's token: %d %s", got.status, clip(got.body))
	}
}
