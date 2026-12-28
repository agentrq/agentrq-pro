//go:build agentrq_qa

// SPDX-License-Identifier: LicenseRef-PolyForm-Noncommercial-1.0.0

package peopleproof

import (
	"encoding/json"
	"maps"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// goneTag is in the names of what somebody has before they delete their
// organization; it is not in their address, which stays theirs.
const goneTag = "zqgone"

// Somebody who deleted their own organization works in another as a member,
// and sees nothing of what they deleted. Removed from that one too, they are in
// none: they are answered about another's things as about nothing.
func TestWhoeverDeletedTheirOrganization(t *testing.T) {
	s := serve(t)
	founder := s.signIn(founderTag + "@example.com")
	theirs := s.make(founder, founderTag)
	left := s.signIn("zqleft@example.org")
	old := s.make(left, goneTag)
	// Who the people are is not deleted with their things.
	thrown := maps.Clone(old)
	for _, who := range []string{"account", "teammate", "member"} {
		delete(thrown, who)
	}
	hidden, deleted := secrets(theirs, founderTag), secrets(thrown, goneTag)

	// In another organization before theirs can go: nobody deletes their only
	// one.
	s.enter(founder, left)
	// Nor one with others in it: whoever their things brought in goes.
	name := s.leftAlone(left)
	gone := s.send(left, request{method: http.MethodDelete, path: "/api/v1/organization", body: `{"name":` + name + `}`})
	require.Equal(t, http.StatusNoContent, gone.status, gone.body)
	// The account is emptied after the answer.
	require.Eventually(t, func() bool {
		var n int64
		err := s.DB().Table("workspaces").Where("user_id = ?", left.id).Count(&n).Error
		return err == nil && n == 0
	}, 90*time.Second, 200*time.Millisecond, "the account was not emptied")

	// A member of the other, on its account.
	member := s.workingOn(left, founder.id)
	for _, key := range s.listed() {
		whole1, ok := routes[key]
		if !ok || whole1.of != ofAccount || key == ownRoute || !strings.HasPrefix(key, "GET ") {
			continue
		}
		for _, r := range whole1.variants() {
			if r.member != "" || r.apart != "" || r.whole != "" {
				continue
			}
			kinds := r.kinds()
			all := make([]things, len(kinds))
			for i := range all {
				all[i] = theirs
			}
			rq, err := r.request(key, drawn(kinds, all), theirs)
			require.NoError(t, err)
			got, want := s.send(member, rq), s.send(founder, rq)
			if a, b := told(got, founder, member), told(want, founder, member); a != b {
				one, other := parted(a, b)
				t.Errorf("%s:\n  one:   %s\n  other: %s", key, one, other)
			}
			assert.Empty(t, held(whole(got), nil, deleted), "%s holds what was deleted", key)
		}
	}
	// And nowhere, on either account, is anything of what they deleted.
	s.askedAboutNothing(left, old, deleted, true)
	s.askedAboutNothing(member, old, deleted, true)

	// In none.
	removed := s.send(founder, request{method: http.MethodDelete, path: "/api/v1/organization/members/" + b62(left.id)})
	require.Less(t, removed.status, 300, removed.body)
	s.askedAboutNothing(left, theirs, hidden, false)
	s.askedAboutNothing(left, old, deleted, false)
	s.changesNothing(left, theirs, founderTag)
}

// askedAboutNothing has p ask for each thing of another account's, or of one
// that is no more: the answer is the one about nothing, and holds none of
// hidden. A person who is in an organization is answered their own lists; one
// in none is not.
func (s *site) askedAboutNothing(p *person, of things, hidden []string, in bool) {
	t := s.t
	t.Helper()
	none := missing(of)
	for _, key := range s.listed() {
		every, ok := routes[key]
		if !ok || every.of != ofAccount || key == ownRoute || !strings.HasPrefix(key, "GET ") {
			continue
		}
		for _, r := range every.variants() {
			kinds := r.kinds()
			real, fake := make([]things, len(kinds)), make([]things, len(kinds))
			for i := range kinds {
				real[i], fake[i] = of, none
			}
			there, nowhere := drawn(kinds, real), drawn(kinds, fake)
			rq, err := r.request(key, there, of)
			require.NoError(t, err)
			got := s.send(p, rq)
			if h := held(whole(got), there, hidden); h != nil {
				t.Errorf("%s: the answer holds %v: %s", key, h, clip(got.body))
			}
			if len(kinds) == 0 {
				if !in && got.status < 300 {
					t.Errorf("%s: answered in no organization: %s", key, clip(shape(got, nil)))
				}
				continue
			}
			nothing, err := r.request(key, nowhere, of)
			require.NoError(t, err)
			want := s.send(p, nothing)
			if a, b := shape(got, there), shape(want, nowhere); a != b {
				one, other := parted(a, b)
				t.Errorf("%s:\n  one:   %s\n  other: %s", key, one, other)
			}
		}
	}
}

// leftAlone removes everybody else from p's organization, and answers its
// name, as JSON.
func (s *site) leftAlone(p *person) string {
	t := s.t
	t.Helper()
	named := s.send(p, request{method: http.MethodGet, path: "/api/v1/organization"})
	var at struct {
		Organization struct {
			Name    string `json:"name"`
			Members []struct {
				UserID string `json:"userId"`
			} `json:"members"`
		} `json:"organization"`
	}
	require.NoError(t, json.Unmarshal([]byte(named.body), &at))
	for _, m := range at.Organization.Members {
		if m.UserID != b62(p.id) {
			out := s.send(p, request{method: http.MethodDelete, path: "/api/v1/organization/members/" + m.UserID})
			require.Less(t, out.status, 300, out.body)
		}
	}
	name, err := json.Marshal(at.Organization.Name)
	require.NoError(t, err)
	return string(name)
}

// changesNothing has p, who is in no organization, send what changes something
// of another account's: each is refused, and every row stays as it was.
func (s *site) changesNothing(p *person, of things, tag string) {
	t := s.t
	t.Helper()
	before := s.settled(of, tag)
	for _, key := range inOrder(s.listed()) {
		every, ok := routes[key]
		if !ok || every.of != ofAccount || strings.HasPrefix(key, "GET ") {
			continue
		}
		for _, r := range every.variants() {
			kinds := r.kinds()
			if len(kinds) == 0 {
				continue
			}
			all := make([]things, len(kinds))
			for i := range all {
				all[i] = of
			}
			rq, err := r.request(key, drawn(kinds, all), of)
			require.NoError(t, err)
			got := s.send(p, rq)
			assert.GreaterOrEqual(t, got.status, 300, "%s: answered in no organization: %s", key, clip(got.body))
		}
	}
	after := s.settled(of, tag)
	for row, n := range after {
		assert.True(t, before[row] >= n || strings.HasPrefix(row, "telemetries "), "a row is new among them, of %s", table(row))
	}
	for row := range before {
		assert.True(t, after[row] != 0 || strings.HasPrefix(row, "telemetries "), "a row of theirs is gone or changed, of %s", table(row))
	}
}
