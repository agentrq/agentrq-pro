// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectentity

import "testing"

// A refusal is its message; a stale change names what changed, a team when
// it names nothing.
func TestTeamErrors(t *testing.T) {
	if got := (&TeamError{Kind: TeamConflict, Message: "taken"}).Error(); got != "taken" {
		t.Errorf("TeamError = %q", got)
	}
	for of, want := range map[string]string{
		"":      "someone changed this team: reload it and try again",
		"issue": "someone changed this issue: reload it and try again",
	} {
		if got := (&TeamVersionError{Version: 3, Of: of}).Error(); got != want {
			t.Errorf("TeamVersionError of %q = %q, want %q", of, got, want)
		}
	}
}

// A blocker holds the issues waiting on it until it is done; a loop is
// refused with its message.
func TestIssueBlockerOpenAndCycle(t *testing.T) {
	for s := IssueStatusUnknown; s <= IssueStatusRejected; s++ {
		open := s == IssueStatusBacklog || s == IssueStatusNotStarted || s == IssueStatusOngoing || s == IssueStatusBlocked
		if (IssueBlocker{Status: s}).Open() != open {
			t.Errorf("%s: open = %v", s, !open)
		}
	}
	if got := (&IssueCycleError{Message: "a loop", Path: []string{"ENG-1"}}).Error(); got != "a loop" {
		t.Errorf("IssueCycleError = %q", got)
	}
}

// A member's person writes where the member is.
func TestTeamOwnerPerson(t *testing.T) {
	o := TeamOwner{UserID: 7}
	p := o.Person()
	*p.Name, *p.Picture = "Ann", "a.png"
	if p.ID != 7 || o != (TeamOwner{UserID: 7, Name: "Ann", Picture: "a.png"}) {
		t.Errorf("%+v names %+v", p, o)
	}
}
