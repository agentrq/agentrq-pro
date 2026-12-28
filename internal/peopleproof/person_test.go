//go:build agentrq_qa

// SPDX-License-Identifier: LicenseRef-PolyForm-Noncommercial-1.0.0

package peopleproof

import (
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"
)

// sends is what an invitation changes of the organization that sends it.
var sends = regexp.MustCompile(`(sends:\d+|(updated_at|sends_since):\d{4}-\d\d-\d\d [\d:.]+ [+-]\d{4} [^ \]]+) ?`)

// jwt is a token in an answer, new each time.
var jwt = regexp.MustCompile(`eyJ[\w-]+\.[\w-]+\.[\w-]+`)

// untimed is an answer's text without what the clock alone puts in it: two
// cookies set a second apart end a second apart.
func untimed(text string) string {
	return cookieEnd.ReplaceAllString(text, "expires=‹time›")
}

var cookieEnd = regexp.MustCompile(`(?i)expires=\w{3}, \d\d \w{3} \d{4} [\d:]{8} GMT`)

func TestACookiesTimeIsNotCompared(t *testing.T) {
	one := "Set-Cookie: at=; expires=Mon, 28 Dec 2026 20:01:00 GMT; path=/"
	other := "Set-Cookie: at=; expires=Mon, 28 Dec 2026 20:01:01 GMT; path=/"
	if a, b := untimed(one), untimed(other); a != b {
		t.Errorf("a second apart:\n  one:   %s\n  other: %s", a, b)
	}
	// Where the cookie is for is compared.
	if untimed(one) == untimed("Set-Cookie: at=; expires=Mon, 28 Dec 2026 20:01:00 GMT; path=/api") {
		t.Error("two paths are taken for one")
	}
	// And so is all of an address that says when it expires.
	if untimed(`{"url":"https://x/f?expires=1&sig=a","owner":"one"}`) == untimed(`{"url":"https://x/f?expires=1&sig=a","owner":"another"}`) {
		t.Error("what follows an address's expiry is not compared")
	}
}

// onThePage says, of a person's own route, why it does not answer a member on
// the organization's page as on their own: refused there, or answered with
// apart besides.
var onThePage = map[string]struct {
	why, apart string
	refused    bool
}{
	"GET /api/v1/auth/user":                         {why: "it names the account worked on", apart: `"accountId":"[^"]*",`},
	"POST /api/v1/auth/refresh":                     {why: "it names the account worked on", apart: `"accountId":"[^"]*",`},
	"GET /api/v1/push/subscription":                 {why: "a workspace is of the account worked on", refused: true},
	"DELETE /api/v1/push/subscription":              {why: "a workspace is of the account worked on", refused: true},
	"POST /api/v1/push/subscribe":                   {why: "a member gets no push", refused: true},
	"POST /api/v1/browser/ticket":                   {why: "the extension works on one's own account", refused: true},
	"POST /api/v1/invitations/:invitationId/accept": {why: "an invitation is accepted on one's own account", refused: true},
}

// newMember is another member of founder's organization, working on their own
// account.
func (s *site) newMember(founder *person, n int) *person {
	s.t.Helper()
	// Only so many invitations are sent in a day.
	must(s.t, s.DB().Exec("UPDATE addon_authn_organizations SET sends = 0").Error)
	own := s.signIn(fmt.Sprintf("%s%d@example.net", memberTag, n))
	s.enter(founder, own)
	return own
}

// ownThings are what a person's own routes name, of p's.
func (s *site) ownThings(p *person, kinds []string, n int) things {
	s.t.Helper()
	m := &maker{s: s, p: p, of: things{}}
	of := things{"account": b62(p.id)}
	for _, kind := range kinds {
		if of[kind] != "" {
			continue
		}
		switch kind {
		case "workspace":
			of[kind] = m.pick(m.call("POST", "/workspaces", `{"workspace":{"name":"a member's own","description":"d"}}`), "workspace.id")
		case "myInvitation", "myTeamInvitation":
			host := s.signIn(fmt.Sprintf("zqhost%d%s@example.net", n, kind))
			if kind == "myInvitation" {
				of[kind] = (&maker{s: s}).invite(host, p.email)
			} else {
				of[kind] = s.teamInvitation(host, p.email, "a host team")
			}
		default:
			s.t.Fatalf("no %s of a person's own", kind)
		}
	}
	return of
}

// A person's own routes are about the person, on whoever's account they work:
// a member on the organization's page is answered as on their own, and the
// founder's account stays as it is.
func TestAMembersOwnRoutesAreTheirs(t *testing.T) {
	s := serve(t)
	founder := s.signIn(founderTag + "@example.com")
	theirs := s.make(founder, founderTag)
	// Something of the founder's own to be told apart from anybody's.
	s.answeredOK(founder, request{method: http.MethodPut, path: "/api/v1/account/settings", body: `{"display":{"timeFormat":"24h"}}`})

	said := func(p *person, a answer) string {
		// The export is a file, gzipped.
		if zr, err := gzip.NewReader(strings.NewReader(a.body)); err == nil {
			body, err := io.ReadAll(zr)
			must(t, err)
			a.body = string(body)
		}
		return untimed(jwt.ReplaceAllString(told(a, p), "‹token›"))
	}
	mine := func() map[string]string {
		out := map[string]string{}
		for _, key := range s.listed() {
			if r, ok := routes[key]; ok && r.of == ofPerson && strings.HasPrefix(key, "GET ") && len(r.kinds()) == 0 {
				rq, err := r.request(key, nil, theirs)
				must(t, err)
				out[key] = said(founder, s.send(founder, rq))
			}
		}
		return out
	}
	var members []*person
	// of the founder's, and none of a member's.
	unmoved := func() map[string]int {
		rows := s.lasting(theirs)
		for row := range rows {
			// A member who deletes their account leaves the organization, and
			// whoever leaves ends the agent tokens of the account.
			if strings.HasPrefix(row, "agent_token_numbers ") {
				delete(rows, row)
				continue
			}
			// And leaves, once that account is cleared, a row that names nobody:
			// that somebody left.
			if strings.HasPrefix(row, "account_leavers ") && strings.Contains(row, "member_user_id:0 ") {
				delete(rows, row)
				continue
			}
			// Each member here is invited, which the row counts.
			if strings.HasPrefix(row, "addon_authn_organizations ") {
				delete(rows, row)
				rows[sends.ReplaceAllString(row, "")]++
				continue
			}
			for _, m := range members {
				if strings.Contains(row, fmt.Sprint(m.id)) || strings.Contains(row, m.email) {
					delete(rows, row)
				}
			}
		}
		return rows
	}
	s.settled(theirs, founderTag)
	answersBefore, rowsBefore := mine(), unmoved()

	n := 0
	for _, key := range part(t, inOrder(s.listed())) {
		r, ok := routes[key]
		if !ok || r.of != ofPerson {
			continue
		}
		for _, r := range r.variants() {
			// What changes something is asked of two members alike, one on each
			// page; what reads, of one, on both.
			read := strings.HasPrefix(key, "GET ")
			n++
			first := s.newMember(founder, n)
			second := first
			if !read {
				n++
				second = s.newMember(founder, n)
			}
			members = append(members, first, second)
			ask := func(own, from *person, of things) answer {
				kinds := r.kinds()
				all := make([]things, len(kinds))
				for i := range all {
					all[i] = of
				}
				rq, err := r.request(key, drawn(kinds, all), of)
				must(t, err)
				return s.send(from, rq)
			}
			ofSecond := s.ownThings(second, r.kinds(), n)
			want := ask(second, second, ofSecond)
			ofFirst := ofSecond
			if !read {
				ofFirst = s.ownThings(first, r.kinds(), n-1)
			}
			got := ask(first, s.workingOn(first, founder.id), ofFirst)
			a, b := said(first, got), said(second, want)
			rule := onThePage[key]
			if rule.refused {
				if got.status != http.StatusForbidden {
					t.Errorf("%s: 403 expected (%s), answered %s", key, rule.why, clip(a))
				}
				continue
			}
			if rule.apart != "" {
				apart := regexp.MustCompile(rule.apart)
				if a == b {
					t.Errorf("%s: the two answers are to differ (%s), and do not", key, rule.why)
				}
				a, b = apart.ReplaceAllString(a, ""), apart.ReplaceAllString(b, "")
			}
			if a != b {
				t.Errorf("%s:\n  one:   %s\n  other: %s", key, clip(a), clip(b))
			}
		}
	}

	rowsAfter := unmoved()
	for key, now := range mine() {
		if was := answersBefore[key]; now != was {
			t.Errorf("%s: the founder's answer is another after what members did:\n  one:   %s\n  other: %s", key, clip(was), clip(now))
		}
	}
	for row, count := range rowsAfter {
		if rowsBefore[row] != count {
			t.Errorf("a row of the founder's is now there, of %s", table(row))
		}
	}
	for row := range rowsBefore {
		if rowsAfter[row] == 0 {
			t.Errorf("a row of the founder's is now gone, of %s", table(row))
		}
	}
	t.Logf("%d members, %d rows of the founder's", len(members), len(rowsBefore))
}

// answeredOK fails when r of p's does not succeed.
func (s *site) answeredOK(p *person, r request) {
	s.t.Helper()
	if got := s.send(p, r); got.status/100 != 2 {
		s.t.Fatalf("%s %s: %d %s", r.method, r.path, got.status, clip(got.body))
	}
}
