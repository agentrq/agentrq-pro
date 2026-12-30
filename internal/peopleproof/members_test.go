// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

//go:build agentrq_qa

package peopleproof

import (
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/authz"
)

// memberTag is in a member's address, and lentTag in the names of what is made
// on their account in the organization: the founder knows the address.
const (
	memberTag = "zqmember"
	lentTag   = "zqlent"
)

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

// Two people of one organization are to each other what two outsiders are:
// each asks for each thing of the other's, in every place a request names one,
// and is answered as about one that does not exist. Neither way does an admin
// see anything.
func TestAColleagueIsAnsweredAsAboutNothing(t *testing.T) {
	for _, asks := range []string{"the member", "the founder"} {
		t.Run(asks+" asks", func(t *testing.T) {
			s := serve(t)
			founder := s.signIn(founderTag + "@example.com")
			member, _ := s.member(founder)
			if asks == "the member" {
				s.walkOutside(founder, member, founderTag, memberTag, true, func() {})
				return
			}
			s.walkOutside(member, founder, lentTag, founderTag, true, func() {})
		})
	}
}

// What an organization keeps to its admins is refused to a member, and nothing
// changes; an admin is let through. They see who is in it. It holds with the
// authorization add-on, which asks first, and without it.
func TestAMemberIsRefusedWhatIsTheAdmins(t *testing.T) {
	t.Run("with authz", func(t *testing.T) {
		refusedToAMember(t, serve(t), func(string) string { return "you are not allowed to do this" })
	})
	t.Run("without authz", func(t *testing.T) {
		refusedToAMember(t, serve(t, map[string]string{"authz": "enabled: false"}), func(why string) string { return refusals[why] })
	})
}

func refusedToAMember(t *testing.T, s *site, says func(why string) string) {
	founder := s.signIn(founderTag + "@example.com")
	member, own := s.member(founder)
	theirs := s.make(founder, founderTag)
	s.settled(theirs, founderTag)
	before := s.lasting(theirs)
	admins := []request{}
	for _, key := range s.listed() {
		r, ok := routes[key]
		if !ok || r.of != ofOrganization || r.member == "" {
			continue
		}
		kinds := r.kinds()
		all := make([]things, len(kinds))
		for i := range all {
			all[i] = theirs
		}
		rq, err := r.request(key, drawn(kinds, all), theirs)
		must(t, err)
		// A change of plan looks at how old its price is before it looks at who
		// asks.
		if key == "POST /api/v1/billing/change" {
			rq.body = `{"quote":{"at":"` + time.Now().UTC().Format(time.RFC3339) + `"}}`
		}
		admins = append(admins, rq)
		got := s.send(member, rq)
		if want := says(r.member); got.status != http.StatusForbidden || want == "" || !strings.Contains(strings.ToLower(got.body), want) {
			t.Errorf("%s: 403 expected (%s), answered %d %s", key, r.member, got.status, clip(got.body))
		}
	}
	s.unchanged("what is refused", before, theirs)
	got := s.send(member, request{method: http.MethodGet, path: "/api/v1/organization"})
	if got.status != http.StatusOK || !strings.Contains(got.body, founder.email) || !strings.Contains(got.body, own.email) {
		t.Errorf("the people, to a member: %d %s", got.status, clip(got.body))
	}
	for _, rq := range admins {
		if got := s.send(founder, rq); got.status == http.StatusForbidden {
			t.Errorf("%s %s: an admin is refused, %s", rq.method, rq.path, clip(got.body))
		}
	}
}

// Leaving is every member's, with authz as without.
func TestAMemberLeaves(t *testing.T) {
	s := serve(t)
	founder := s.signIn(founderTag + "@example.com")
	member, _ := s.member(founder)
	if got := s.send(member, request{method: http.MethodDelete, path: "/api/v1/organization/membership"}); got.status != http.StatusNoContent {
		t.Fatalf("a member leaving: %d %s", got.status, clip(got.body))
	}
	if got := s.send(member, request{method: http.MethodGet, path: "/api/v1/workspaces"}); got.status != http.StatusForbidden {
		t.Errorf("after leaving: %d %s", got.status, clip(got.body))
	}
}

// The routes a member is refused are those authz keeps to admins, every one of
// Billing among them.
func TestTheAdminsRoutesAreInTheTable(t *testing.T) {
	s := serve(t)
	seen := 0
	for _, route := range s.routes {
		key := route.Method + " " + route.Path
		r, ok := routes[key]
		if !ok {
			continue
		}
		if admins := authz.AdminOnly(route.Name); admins != (r.of == ofOrganization && r.member != "") {
			t.Errorf("%s (%q): in authz's table %v, and a member is refused: %q", key, route.Name, admins, r.member)
		} else if admins {
			seen++
		}
		if strings.HasPrefix(route.Name, "billing") && !authz.AdminOnly(route.Name) {
			t.Errorf("%s (%q): a route of Billing that is not in authz's table", key, route.Name)
		}
	}
	if seen == 0 {
		t.Error("the server has no route of the admins'")
	}
}

// refusals are what the server says to a member it refuses, by why the case
// says they are refused.
var refusals = map[string]string{
	"an admin's":         "admin",
	"only the founder's": "founder",
}

// lasting are the rows of of's things, but for what the server writes on its
// own: its counts, and authz's note of which organization a thing is in.
func (s *site) lasting(of things) map[string]int {
	s.t.Helper()
	rows := s.rows(of, founderTag)
	for row := range rows {
		switch name := table(row); {
		case name == "telemetries" || summed(row) || name == "addon_authz_relations":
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

// remove has the founder take who out of the organization.
func (s *site) remove(founder, who *person) {
	s.t.Helper()
	if got := s.send(founder, request{method: http.MethodDelete, path: "/api/v1/organization/members/" + b62(who.id)}); got.status >= 300 {
		s.t.Fatalf("%s is not removed: %d %s", who.email, got.status, got.body)
	}
}

// Once removed, the session that was on their account in the organization is
// refused everything there, and its streams end. What is in the account is
// kept, and is theirs again when they are invited and join once more.
func TestARemovedMemberIsRefused(t *testing.T) {
	s := serve(t)
	founder := s.signIn(founderTag + "@example.com")
	member, own := s.member(founder)
	theirs := s.make(member, lentTag)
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
	s.remove(founder, own)
	before := s.settled(theirs, lentTag)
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
	after := s.settled(theirs, lentTag)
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

	s.enter(founder, own)
	again := s.inOrganizationOf(own, founder)
	if again.id != member.id {
		t.Errorf("joined again, their account there is %s, not %s", b62(again.id), b62(member.id))
	}
	// The closed accounts are read again within seconds.
	var got answer
	for range 20 {
		got = s.send(again, request{method: http.MethodGet, path: "/api/v1/workspaces/" + theirs["workspace"] + "/tasks/" + theirs["task"]})
		if got.status == http.StatusOK {
			break
		}
		time.Sleep(time.Second)
	}
	if got.status != http.StatusOK || !strings.Contains(got.body, lentTag) {
		t.Errorf("joined again, their task answers %d %s", got.status, clip(got.body))
	}
}

// A member who shared their workspace there with another address of theirs,
// through a team, reads nothing of it there once they are removed: the account
// they leave behind is in that team no more.
func TestARemovedMemberIsSeenInNoTeam(t *testing.T) {
	s := serve(t)
	founder := s.signIn(founderTag + "@example.com")
	member, own := s.member(founder)
	aside := s.signIn("zqaside@example.net")
	m := &maker{s: s, p: member, tag: lentTag, of: things{}}
	ws := m.pick(m.call("POST", "/workspaces", `{"workspace":{"name":"`+lentTag+`-ws","description":"d"}}`), "workspace.id")
	m.call("POST", "/workspaces/"+ws+"/tasks", `{"task":{"createdBy":"human","title":"`+lentTag+` task","body":"b","assignee":"human"}}`)
	team := m.pick(m.call("POST", "/teams", `{"name":"aside"}`), "id")
	tm := "/teams/" + team
	version := func() string { return m.pick(m.call("GET", tm, ""), "version") }
	invited := m.call("POST", tm+"/invitations", `{"email":"`+aside.email+`","version":`+version()+`}`)
	(&maker{s: s, p: aside}).call("POST", "/invitations/"+m.pick(invited, "invitation.id")+"/accept", "")
	m.call("PUT", "/workspaces/"+ws+"/shares/"+team, `{"version":`+version()+`,"tasks":true,"memory":true}`)
	tasks := request{method: http.MethodGet, path: "/api/v1" + tm + "/tasks"}
	if got := s.send(aside, tasks); got.status != http.StatusOK || !strings.Contains(got.body, lentTag+" task") {
		t.Fatalf("shared with another address of theirs, the team's tasks answer %d %s", got.status, clip(got.body))
	}

	s.remove(founder, own)
	if got := s.send(aside, tasks); got.status != http.StatusOK || strings.Contains(got.body, lentTag) {
		t.Errorf("after the removal, the team's tasks answer %d %s", got.status, clip(got.body))
	}
}

// In their own browser again, a removed member is an outsider like any other.
func TestARemovedMemberIsAnOutsider(t *testing.T) {
	s := serve(t)
	founder, removed := s.signIn(founderTag+"@example.com"), s.signIn(memberTag+"@example.net")
	s.walkOutside(founder, removed, founderTag, memberTag, false, func() {
		s.enter(founder, removed)
		working := s.inOrganizationOf(removed, founder)
		if got := s.send(working, request{method: http.MethodGet, path: "/api/v1/workspaces"}); got.status != http.StatusOK {
			t.Errorf("before the removal: %d %s", got.status, got.body)
		}
		s.remove(founder, removed)
	})
}

// A token for a workspace of a removed member's account is refused from then
// on, and its open stream is ended. The founder's go on.
func TestARemovedMembersTokenIsRefused(t *testing.T) {
	s := serve(t)
	founder := s.signIn(founderTag + "@example.com")
	member, own := s.member(founder)
	theirs, his := s.make(member, lentTag), s.make(founder, founderTag)
	token := func(p *person, of things) string {
		got := s.send(p, request{method: http.MethodGet, path: "/api/v1/workspaces/" + of["workspace"] + "/token"})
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
	kept, lent := token(founder, his), token(member, theirs)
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
	s.remove(founder, own)
	select {
	case <-stream:
	case <-time.After(30 * time.Second):
		t.Error("the removed member's stream has not ended")
	}
	if got := s.send(nil, agent(lent)); got.status != http.StatusUnauthorized && got.status != http.StatusForbidden {
		t.Errorf("the removed member's token: %d %s", got.status, clip(got.body))
	}
	if got := s.send(nil, agent(kept)); got.status != http.StatusOK {
		t.Errorf("the founder's token: %d %s", got.status, clip(got.body))
	}
}
