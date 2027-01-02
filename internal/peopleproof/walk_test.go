// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

//go:build agentrq_qa

package peopleproof

import (
	"cmp"
	"compress/gzip"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const (
	founderTag  = "zqfounder"
	outsiderTag = "zqoutsider"
)

// listed are the server's routes as the table names them, without what every
// route has twice.
func (s *site) listed() []string {
	var out []string
	for _, r := range s.routes {
		if r.Method != http.MethodHead && r.Method != http.MethodOptions {
			out = append(out, r.Method+" "+r.Path)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// slot is one place of a request that names an object.
var (
	slot      = regexp.MustCompile(`\{(\w+)\}`)
	versioned = regexp.MustCompile(`\$\w+`)
)

// variants are the route's cases: itself, and those under also.
func (r route) variants() []route { return append([]route{r}, r.also...) }

// kinds are the kinds of the objects the route's request names: those of its
// path, then those of its query and its body.
func (r route) kinds() []string {
	var out []string
	for _, kind := range strings.Fields(r.ids) {
		if !strings.HasPrefix(kind, "=") {
			out = append(out, kind)
		}
	}
	for _, m := range slot.FindAllStringSubmatch(r.query+" "+r.body, -1) {
		out = append(out, m[1])
	}
	return out
}

// request is the route's, its i-th place filled with ids[i].
// versions are those a request names, $team and the like, of of.
func (r route) request(key string, ids []string, of things) (request, error) {
	method, pattern, _ := strings.Cut(key, " ")
	next := 0
	take := func() string {
		next++
		return ids[next-1]
	}
	parts, names := strings.Split(pattern, "/"), strings.Fields(r.ids)
	for i, part := range parts {
		if !strings.HasPrefix(part, ":") && part != "*" {
			continue
		}
		if len(names) == 0 {
			return request{}, fmt.Errorf("%s: its path has more parameters than the case names", key)
		}
		if name, literal := strings.CutPrefix(names[0], "="); literal {
			parts[i] = name
		} else {
			parts[i] = take()
		}
		names = names[1:]
	}
	if len(names) != 0 {
		return request{}, fmt.Errorf("%s: the case names more parameters than its path has", key)
	}
	fill := func(text string) string {
		text = slot.ReplaceAllStringFunc(text, func(string) string { return take() })
		return versioned.ReplaceAllStringFunc(text, func(v string) string { return cmp.Or(of[v], "1") })
	}
	out := request{method: method, path: strings.Join(parts, "/"), header: map[string]string{}}
	if r.query != "" {
		out.path += "?" + fill(r.query)
	}
	out.body = fill(r.body)
	if strings.HasSuffix(pattern, "/hooks") || strings.HasSuffix(pattern, "/hooks/:id") {
		out.contentType = "application/wasm"
	}
	return out, nil
}

// drawn are the ids of a request's places: of[i] is whose the i-th is.
func drawn(kinds []string, of []things) []string {
	out := make([]string, len(kinds))
	for i, kind := range kinds {
		out[i] = of[i][kind]
	}
	return out
}

var (
	times   = regexp.MustCompile(`\d{4}-\d\d-\d\dT[0-9:.]+(Z|[+-]\d\d:\d\d)`)
	newID   = regexp.MustCompile(`"id":"[0-9A-Za-z]{11}"`)
	states  = regexp.MustCompile(`state=[^"\\& ]+`)
	seconds = regexp.MustCompile(`\b1[6-9]\d{8}(\.\d+)?\b`)
)

// timeless is an answer without the moment it was made, written or counted.
func timeless(text string) string {
	return seconds.ReplaceAllString(times.ReplaceAllString(text, "‹time›"), "‹seconds›")
}

// shape is an answer as it is compared: its status, the headers that say
// something, and its body byte for byte, but for the ids that were sent.
func shape(a answer, sent []string) string {
	var head []string
	for name, values := range a.header {
		switch name {
		case "Date", "Content-Length", "X-Request-Id", "X-Trace-Id":
		default:
			if !strings.HasPrefix(name, "X-Ratelimit") {
				head = append(head, name+": "+strings.Join(values, ", "))
			}
		}
	}
	slices.Sort(head)
	text := fmt.Sprintf("%d\n%s\n%s", a.status, strings.Join(head, "\n"), a.body)
	// What a request has just made differs by its own id and time alone.
	if a.status/100 == 2 {
		text = newID.ReplaceAllString(timeless(text), `"id":"‹new›"`)
	}
	// The longest first: an id may hold a shorter one.
	order := make([]int, len(sent))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return len(sent[b]) - len(sent[a]) })
	for _, i := range order {
		if len(sent[i]) > 3 {
			text = strings.ReplaceAll(text, sent[i], fmt.Sprintf("‹%d›", i))
		}
	}
	return text
}

// whole is an answer as it came, to be searched: shape takes ids out.
// plain is a with its body unpacked, where it is a gzipped file, as the export
// is.
func plain(a answer) answer {
	if zr, err := gzip.NewReader(strings.NewReader(a.body)); err == nil {
		if body, err := io.ReadAll(zr); err == nil {
			a.body = string(body)
		}
	}
	return a
}

// ofTheirOrganization is where an answer names the organization asked in, which
// whoever is in it knows.
var ofTheirOrganization = regexp.MustCompile(`"organizationName":"[^"]*",`)

func whole(a answer) string {
	a = plain(a)
	var out strings.Builder
	for name, values := range a.header {
		out.WriteString(name + ": " + strings.Join(values, ", ") + "\n")
	}
	return out.String() + a.body
}

func clip(s string) string {
	s = strings.ReplaceAll(s, "\n", " | ")
	if len(s) > 600 {
		s = s[:600] + "…"
	}
	return s
}

// parted is two answers that differ, each cut to where they do.
func parted(a, b string) (string, string) {
	at := 0
	for at < len(a) && at < len(b) && a[at] == b[at] {
		at++
	}
	if at < 500 {
		return clip(a), clip(b)
	}
	return "…" + clip(a[at-200:]), "…" + clip(b[at-200:])
}

// secrets are what an answer to somebody outside must not hold: the tag of the
// founder's things, and each of their ids.
func secrets(of things, tag string) []string {
	out := []string{tag}
	for _, id := range of {
		if len(id) >= 8 {
			out = append(out, strings.ToLower(id))
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// held is which of secrets text holds, apart from what was sent.
func held(text string, sent, secrets []string) []string {
	for _, v := range sent {
		if len(v) > 3 {
			text = strings.ReplaceAll(text, v, "")
		}
	}
	text = strings.ToLower(text)
	var out []string
	for _, v := range secrets {
		if strings.Contains(text, v) {
			out = append(out, v)
		}
	}
	return out
}

// rows are every row of the database that says anything of the founder's
// things, each as text.
func (s *site) rows(of things, tag string) map[string]int {
	s.t.Helper()
	tables, err := s.DB().Migrator().GetTables()
	must(s.t, err)
	marks := []string{tag}
	for _, id := range of {
		if len(id) >= 8 && !strings.ContainsAny(id, "-_") {
			marks = append(marks, strings.ToLower(id), fmt.Sprint(num(id)))
		}
	}
	out := map[string]int{}
	for _, table := range tables {
		var all []map[string]any
		must(s.t, s.DB().Table(table).Find(&all).Error)
		for _, row := range all {
			for k, v := range row {
				if b, ok := v.([]byte); ok {
					row[k] = string(b)
				}
			}
			text := fmt.Sprint(table, " ", row)
			low := strings.ToLower(text)
			if slices.ContainsFunc(marks, func(m string) bool { return strings.Contains(low, m) }) {
				out[text]++
			}
		}
	}
	return out
}

// settled is rows, once what the server does on its own has ended: it counts
// and delivers after it has answered.
func (s *site) settled(of things, tag string) map[string]int {
	s.t.Helper()
	before := s.rows(of, tag)
	for range 40 {
		time.Sleep(500 * time.Millisecond)
		now := s.rows(of, tag)
		if maps.Equal(before, now) {
			break
		}
		before = now
	}
	return before
}

// messageCounted is the telemetry action of a message made.
const messageCounted = 7

// counted waits until n messages of p's are counted.
func (s *site) counted(p *person, n int64) {
	s.t.Helper()
	require.Eventually(s.t, func() bool {
		var got int64
		err := s.DB().Table("telemetries").Where("user_id = ? AND action = ?", p.id, messageCounted).Count(&got).Error
		return err == nil && got >= n
	}, 30*time.Second, 200*time.Millisecond, "the messages were not counted")
}

// theirOwn is a row that says something of the founder's things and is not
// theirs to lose: a document of the outsider's own, in whose text they typed
// an id; and the note of which organization a founder's object is in, made the
// first time anybody asks about it.
func theirOwn(row string, outsider, founder, organization, start int64) bool {
	// A count of somebody else's doing, written after it was answered.
	return strings.HasPrefix(row, "telemetries ") && !strings.Contains(row, fmt.Sprintf("user_id:%d ", outsider)) &&
		(!strings.Contains(row, fmt.Sprintf("user_id:%d ", founder)) || countedBy(row, start)) ||
		strings.HasPrefix(row, "pano_docs ") && strings.Contains(row, fmt.Sprintf("user_id:%d", outsider)) ||
		strings.HasPrefix(row, "addon_authz_relations ") && strings.Contains(row, fmt.Sprintf("organization_id:%d]", organization))
}

// countedBy is whether a count is of something done by then.
func countedBy(row string, then int64) bool {
	at := occurred.FindStringSubmatch(row)
	if at == nil {
		return false
	}
	n, err := strconv.ParseInt(at[1], 10, 64)
	return err == nil && n <= then
}

var occurred = regexp.MustCompile(`occurred_at:(\d+)`)

// lists are the answers to p's requests that name nothing, by route; those of
// their organization too, unless it is the one of whom they are compared with.
func (s *site) lists(p *person, colleagues bool) map[string]string {
	s.t.Helper()
	out := map[string]string{}
	for _, key := range s.listed() {
		r, ok := routes[key]
		if !ok || !strings.HasPrefix(key, "GET ") || len(r.kinds()) != 0 || r.of != ofAccount && (r.of != ofOrganization || colleagues) {
			continue
		}
		rq, err := r.request(key, nil, nil)
		must(s.t, err)
		out[key] = timeless(states.ReplaceAllString(shape(s.send(p, rq), nil), "state=‹state›"))
	}
	return out
}

// last puts what ends a person or their session after everything else.
func last(key string) int {
	switch key {
	case "POST /api/v1/auth/logout":
		return 1
	case "DELETE /api/v1/account":
		return 2
	}
	return 0
}

func inOrder(keys []string) []string {
	out := slices.Clone(keys)
	slices.SortStableFunc(out, func(a, b string) int { return last(a) - last(b) })
	return out
}

// ownRoute is the one this test added to the server, to list its routes.
const ownRoute = "GET /api/v1/public/addons/lister/routes"

// part is the routes this run walks: a walk too long for one job is split, as
// PEOPLEPROOF_PART says, "2/4" for the second of four.
func part(t *testing.T, keys []string) []string {
	t.Helper()
	which := os.Getenv("PEOPLEPROOF_PART")
	if which == "" {
		return keys
	}
	var i, n int
	if _, err := fmt.Sscanf(which, "%d/%d", &i, &n); err != nil || i < 1 || i > n {
		t.Fatalf("PEOPLEPROOF_PART is %q, not as 2/4", which)
	}
	var out []string
	for at, key := range keys {
		if at%n == i-1 {
			out = append(out, key)
		}
	}
	return out
}

// A new route without a case fails.
func TestEveryRouteHasACase(t *testing.T) {
	s := serve(t)
	listed := s.listed()
	for _, key := range listed {
		r, ok := routes[key]
		if !ok {
			t.Errorf("%s has no case: say in routes_test.go what it is about", key)
			continue
		}
		if _, err := r.request(key, make([]string, len(r.kinds())), nil); err != nil {
			t.Error(err)
		}
	}
	for key := range routes {
		if !slices.Contains(listed, key) {
			t.Errorf("%s has a case and is no route", key)
		}
	}
}

// The operator's routes are closed to everyone of an organization.
func TestNobodyOfAnOrganizationIsTheOperator(t *testing.T) {
	s := serve(t)
	founder := s.signIn(founderTag + "@example.com")
	member, _ := s.member(founder)
	people := map[string]*person{"the founder": founder, "a member": member, "the outsider": s.signIn(outsiderTag + "@example.org")}
	for _, key := range s.listed() {
		r, ok := routes[key]
		if !ok || r.of != ofOperator {
			continue
		}
		rq, err := r.request(key, nil, nil)
		must(t, err)
		for who, p := range people {
			if got := s.send(p, rq); got.status != http.StatusUnauthorized && got.status != http.StatusForbidden {
				t.Errorf("%s: %s is answered %d %s", key, who, got.status, clip(got.body))
			}
		}
	}
}

// The outsider asks for each thing of the founder's, in every place a request
// names one, and is answered byte for byte as about one that does not exist.
func TestAnOutsiderIsAnsweredAsAboutNothing(t *testing.T) {
	s := serve(t)
	founder, outsider := s.signIn(founderTag+"@example.com"), s.signIn(outsiderTag+"@example.org")
	s.walkOutside(founder, outsider, founderTag, outsiderTag, false, func() {})
}

// thePersons are the routes of the organizations that answer about the person
// on whichever account they work: the list of theirs, and their own one.
var thePersons = map[string]bool{"GET /api/v1/organizations": true, "POST /api/v1/organization": true}

// These take a workspace, or everything, from one organization of a person's to
// another: the only routes where naming the other, alone, is to work.
const (
	moveRoute        = "POST /api/v1/organization/workspaces/:id/move"
	moveAccountRoute = "POST /api/v1/organization/move"
	movePreviewRoute = "GET /api/v1/organization/move/:accountId"
)

var moveRoutes = []string{moveRoute, moveAccountRoute, movePreviewRoute}

// walkOutside has outsider, whose things are tagged tag, ask for each thing of
// founder's, whose are tagged founders. colleagues is that the two are of one
// organization, about which its own routes then are. meanwhile is what happens
// between the founder having their things and the asking. Where the two are one
// person in two organizations of theirs, what is about the person is both's:
// it is not asked, and their id is no secret.
func (s *site) walkOutside(founder, outsider *person, founders, tag string, colleagues bool, meanwhile func()) {
	t := s.t
	t.Helper()
	own := s.make(outsider, tag)
	// What the outsider is told of their own, before anybody else has
	// anything: a count that another's things are in would change. Counting is
	// done after the answer, in batches: one more reply is made, and both are
	// waited for, so that what was done before the last is counted by then.
	last := s.send(outsider, request{method: "POST", path: "/api/v1/workspaces/" + own["workspace"] + "/tasks/" + own["task"] + "/reply", body: `{"reply":{"text":"` + tag + ` last"}}`})
	require.Less(t, last.status, 300, last.body)
	s.counted(outsider, 2)
	s.settled(own, tag)
	alone := s.lists(outsider, colleagues)
	theirs := s.make(founder, founders)
	meanwhile()
	if t.Failed() {
		t.Log("not every thing could be made: the walk goes on over those that were")
	}
	onePerson := s.founded[founder.id] || s.founded[outsider.id]
	// The id of one's own account is the person's, which stands in whatever
	// they do, on either account: it marks nothing as theirs.
	marked := theirs
	if onePerson && !s.founded[founder.id] {
		marked = maps.Clone(theirs)
		delete(marked, "account")
	}
	none := missing(theirs)
	hidden := secrets(marked, founders)
	var organization []int64
	must(t, s.DB().Table("addon_authn_members").Where("id = ?", founder.id).Pluck("organization_id", &organization).Error)
	before := s.settled(marked, founders)
	// What is counted from here on was not done before it.
	start := time.Now().Unix()
	time.Sleep(1100 * time.Millisecond)

	for key, was := range s.lists(outsider, colleagues) {
		if now := alone[key]; now != was && !(onePerson && thePersons[key]) {
			one, other := parted(now, was)
			t.Errorf("%s: two answers that are to be alike:\n  one:   %s\n  other: %s", key, one, other)
		}
	}

	listed := inOrder(s.listed())
	asked := 0
	for _, key := range listed {
		r, ok := routes[key]
		if !ok || r.of == ofOperator || key == ownRoute || colleagues && r.of == ofOrganization || onePerson && (r.of == ofPerson || thePersons[key]) {
			continue
		}
		for _, r := range r.variants() {
			kinds := r.kinds()
			if len(kinds) == 0 {
				rq, err := r.request(key, nil, own)
				must(t, err)
				got := s.send(outsider, rq)
				asked++
				text := whole(got)
				if colleagues {
					text = ofTheirOrganization.ReplaceAllString(text, "")
				}
				if h := held(text, nil, hidden); h != nil {
					t.Errorf("%s: the answer holds %v: %s", key, h, clip(got.body))
				}
				if got.status >= http.StatusInternalServerError {
					t.Logf("%s: %d %s", key, got.status, clip(got.body))
				}
				continue
			}
			// The same with a body no route takes.
			if method, _, _ := strings.Cut(key, " "); method != http.MethodGet && strings.Fields(r.ids) != nil {
				path := route{ids: r.ids, query: r.query}
				if n := len(path.kinds()); n > 0 {
					for _, broken := range []string{"", "{}", "{"} {
						real, fake := make([]things, n), make([]things, n)
						for i := range n {
							real[i], fake[i] = theirs, none
						}
						there, gone := drawn(path.kinds(), real), drawn(path.kinds(), fake)
						rq, err := path.request(key, there, theirs)
						must(t, err)
						nothing, err := path.request(key, gone, theirs)
						must(t, err)
						rq.body, nothing.body = broken, broken
						got, want := s.send(outsider, rq), s.send(outsider, nothing)
						asked++
						if a, b := shape(got, there), shape(want, gone); a != b {
							t.Errorf("%s with body %q:\n  one:   %s\n  other: %s", key, broken, clip(a), clip(b))
						}
						if h := held(whole(got), there, hidden); h != nil {
							t.Errorf("%s with body %q: the answer holds %v: %s", key, broken, h, clip(got.body))
						}
					}
				}
			}
			for mask := 1; mask < 1<<len(kinds); mask++ {
				real, fake := make([]things, len(kinds)), make([]things, len(kinds))
				for i := range kinds {
					real[i], fake[i] = own, own
					if mask&(1<<i) != 0 {
						real[i], fake[i] = theirs, none
					}
				}
				if onePerson && slices.Contains(moveRoutes, key) && mask == 1<<slices.Index(kinds, "account") {
					continue
				}
				there, gone := drawn(kinds, real), drawn(kinds, fake)
				rq, err := r.request(key, there, real[0])
				must(t, err)
				nothing, err := r.request(key, gone, real[0])
				must(t, err)
				got := s.send(outsider, rq)
				want := s.send(outsider, nothing)
				asked++
				if a, b := shape(got, there), shape(want, gone); a != b {
					t.Errorf("%s, places %b of %v:\n  one:   %s\n  other: %s", key, mask, kinds, clip(a), clip(b))
				}
				if h := held(whole(got), there, hidden); h != nil {
					t.Errorf("%s, places %b of %v: the answer holds %v: %s", key, mask, kinds, h, clip(got.body))
				}
			}
		}
	}
	after := s.settled(marked, founders)
	for row, n := range after {
		if before[row] != n && !theirOwn(row, outsider.id, founder.id, organization[0], start) {
			t.Errorf("a row is now there, of %s", table(row))
		}
	}
	for row, n := range before {
		if after[row] == 0 && n > 0 {
			t.Errorf("a row is now gone, of %s", table(row))
		}
	}
	t.Logf("%d requests over %d routes; %d rows", asked, len(listed), len(before))
}

// The founder's same requests find their things, which shows that each place
// of each case is one the server looks at.
func TestTheFounderFindsWhatTheCasesName(t *testing.T) {
	s := serve(t)
	s.walkOwn(s.signIn(founderTag+"@example.com"), founderTag)
}

// And a member's find theirs: their account in the organization is to them
// what anybody's only account is.
func TestAMemberFindsWhatTheCasesName(t *testing.T) {
	s := serve(t)
	member, _ := s.member(s.signIn(founderTag + "@example.com"))
	s.walkOwn(member, lentTag)
}

// walkOwn has p, whose things are tagged tag, ask for each of them.
func (s *site) walkOwn(p *person, tag string) {
	t := s.t
	t.Helper()
	// An account somebody has in another's organization is not its admin, nor
	// answered about it as its founder.
	member := p.page != ""
	shared := s.make(p, tag)
	hidden := secrets(shared, tag)
	for _, key := range part(t, inOrder(s.listed())) {
		r, ok := routes[key]
		if !ok || r.of == ofOperator || key == ownRoute || member && r.of == ofOrganization {
			continue
		}
		for _, r := range r.variants() {
			kinds, read := r.kinds(), strings.HasPrefix(key, "GET ")
			if len(kinds) == 0 {
				if r.of != ofAccount || !read || r.same != "" {
					continue
				}
				rq, err := r.request(key, nil, shared)
				must(t, err)
				if got := s.send(p, rq); held(whole(got), nil, hidden) == nil {
					t.Errorf("%s: the answer holds nothing of theirs either: %d %s", key, got.status, clip(got.body))
				}
				continue
			}
			if r.same != "" && r.blind == "" {
				continue
			}
			of := shared
			if !read {
				of = s.make(p, tag)
			}
			none := missing(of)
			mine := make([]things, len(kinds))
			for i := range mine {
				mine[i] = of
			}
			var fakes []answer
			var sent [][]string
			// Each missing one first: what is refused changes nothing.
			for i := range kinds {
				but := slices.Clone(mine)
				but[i] = none
				ids := drawn(kinds, but)
				rq, err := r.request(key, ids, of)
				must(t, err)
				fakes, sent = append(fakes, s.send(p, rq)), append(sent, ids)
			}
			ids := drawn(kinds, mine)
			rq, err := r.request(key, ids, of)
			must(t, err)
			got := s.send(p, rq)
			// Behind a server error, a row made here is not as the server makes it.
			// But one the server chose: a machine of an account somebody has left
			// waits for its holder.
			if got.status >= 500 && !strings.Contains(got.body, "confirm that machine") {
				t.Errorf("%s: the person is answered %d %s", key, got.status, clip(got.body))
			}
			for i, kind := range kinds {
				if slices.Contains(strings.Fields(r.blind), kind) {
					continue
				}
				// The moment of each answer would tell any two apart.
				if timeless(shape(got, ids)) == timeless(shape(fakes[i], sent[i])) {
					t.Errorf("%s: the case shows nothing about its %s (place %d): %s", key, kind, i, clip(shape(got, ids)))
				}
			}
		}
	}
}
