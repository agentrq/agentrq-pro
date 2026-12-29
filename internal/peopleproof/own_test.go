// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

//go:build agentrq_qa

package peopleproof

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// walker is somebody whose address holds no tag, as both their organizations'
// things are told apart by theirs.
const walker = "walker@example.com"

// another has p make another organization, and answers their browser turned to
// their account there.
func (s *site) another(p *person, name string) *person {
	t := s.t
	t.Helper()
	got := s.send(p, request{method: http.MethodPost, path: "/api/v1/organization", body: `{"name":"` + name + `"}`, header: map[string]string{"X-Requested-With": "fetch"}})
	require.Equal(t, http.StatusOK, got.status, got.body)
	var made struct {
		AccountID string `json:"accountId"`
	}
	require.NoError(t, json.Unmarshal([]byte(got.body), &made))
	id := num(made.AccountID)
	require.NotEqual(t, p.id, id)
	there := s.workingOn(p, id)
	there.id = id
	s.founded[id] = true
	return there
}

// Two organizations of one person are to each other what two outsiders' are:
// from each, each thing of the other is asked for in every place a request
// names one, and is answered as about one that does not exist.
func TestOnesOtherOrganizationIsAnsweredAsAboutNothing(t *testing.T) {
	for _, asks := range []string{"the second", "the first"} {
		t.Run(asks+" asks", func(t *testing.T) {
			s := serve(t)
			first := s.signIn(walker)
			second := s.another(first, "Engine Works")
			if asks == "the second" {
				s.walkOutside(first, second, founderTag, memberTag, false, func() {})
				return
			}
			s.walkOutside(second, first, lentTag, founderTag, false, func() {})
		})
	}
}

// Somebody invited into one of them sees nothing of the other, not even its
// name, in the organization or on their own account.
func TestWhoeverIsInvitedIntoOneSeesNothingOfTheOther(t *testing.T) {
	s := serve(t)
	first := s.signIn(walker)
	second := s.another(first, "Engine Works")
	theirs := s.make(first, founderTag)
	name := founderTag + " holdings"
	renamed := s.send(first, request{method: http.MethodPut, path: "/api/v1/organization", body: `{"name":"` + name + `"}`})
	require.Less(t, renamed.status, 300, renamed.body)

	guest := s.signIn(outsiderTag + "@example.org")
	s.enter(second, guest)
	there := s.inOrganizationOf(guest, second)
	// Who the people are is not the other organization's: the founder is in
	// both.
	kept := things{}
	for kind, id := range theirs {
		if kind != "account" && kind != "teammate" && kind != "member" {
			kept[kind] = id
		}
	}
	hidden := append(secrets(kept, founderTag), strings.ToLower(name))
	s.askedAboutNothing(there, kept, hidden, true)
	s.askedAboutNothing(guest, kept, hidden, true)
	for _, p := range []*person{there, guest} {
		for _, path := range []string{"/organization", "/organizations", "/organization-invitations"} {
			got := s.send(p, request{method: http.MethodGet, path: "/api/v1" + path})
			require.Equal(t, http.StatusOK, got.status, got.body)
			if h := held(whole(got), nil, hidden); h != nil {
				t.Errorf("%s holds %v: %s", path, h, got.body)
			}
		}
	}
}

// The export is of the organization worked in, and holds nothing of the other.
func TestAnExportHoldsNothingOfTheOtherOrganization(t *testing.T) {
	s := serve(t)
	first := s.signIn(walker)
	second := s.another(first, "Engine Works")
	for _, one := range []struct {
		in, other           *person
		tag, othersTag, has string
	}{
		{first, second, founderTag, memberTag, ""},
		{second, first, memberTag, founderTag, `"organizationName":"`},
	} {
		theirs := s.make(one.in, one.tag)
		defer func() {
			got := s.send(one.other, request{method: http.MethodGet, path: "/api/v1/account/export"})
			require.Equal(t, http.StatusOK, got.status, got.body)
			// The person's id is the same in both.
			kept := things{}
			for kind, id := range theirs {
				if kind != "account" && kind != "teammate" && kind != "member" {
					kept[kind] = id
				}
			}
			if h := held(whole(got), nil, secrets(kept, one.tag)); h != nil {
				t.Errorf("the other's export holds %v", h)
			}
		}()
		got := s.send(one.in, request{method: http.MethodGet, path: "/api/v1/account/export"})
		require.Equal(t, http.StatusOK, got.status, got.body)
		body := plain(got).body
		require.Contains(t, body, one.tag)
		require.Contains(t, body, one.has)
		if one.has == "" {
			require.NotContains(t, body, "organizationName")
		}
		require.NotContains(t, body, one.othersTag)
	}
}
