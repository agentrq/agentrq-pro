// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package team

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/teams/teamentity"
)

func (f failing) InvitedEmails(ctx context.Context, now time.Time) ([]string, error) {
	if f.method == "InvitedEmails" {
		return nil, errDB
	}
	return f.Repository.InvitedEmails(ctx, now)
}

func (f failing) CountInvitationEmail(ctx context.Context, email string, now time.Time) (int64, error) {
	if f.method == "CountInvitationEmail" {
		return 0, errDB
	}
	return f.Repository.CountInvitationEmail(ctx, email, now)
}

// invites has alice invite the address, and is the answer without what is its
// own: the invitation's id, address and link, and the team's version.
func (f *fixture) invites(email string) (teamentity.CreateTeamInvitationResponse, int64) {
	f.t.Helper()
	rs, err := f.c.CreateInvitation(f.ctx, f.ch(alice), email)
	if err != nil {
		f.t.Fatalf("inviting %s: %v", email, err)
	}
	id := rs.Invitation.ID
	if rs.Link == "" {
		f.t.Errorf("inviting %s gives no link", email)
	}
	rs.Invitation.ID, rs.Invitation.Email, rs.Link, rs.Version = 0, "", "", 0
	return rs, id
}

// held are the addresses that hold an account of the license.
func (f *fixture) held() string { return strings.Join(must(f.repo.InvitedEmails(f.ctx, f.now)), " ") }

// With the license full an inviter does not learn who has an account: both are
// invited, by the same answer and email, and neither holds an account.
// The fixture has five accounts: alice, bob, carol, dave and eve.
func TestAFullLicenseTellsNobodyWhoHasAnAccount(t *testing.T) {
	m := &mailbox{}
	each(t, func(f *fixture) {
		m.sent = nil
		with, _ := f.invites("Dave@example.com")
		without, _ := f.invites("new@example.com")
		if with != without || !without.EmailSent || len(m.sent) != 2 {
			t.Errorf("the answers are %+v and %+v, with %d emails", with, without, len(m.sent))
		}
		if held := f.held(); held != "" { // Dave's would be looked up by the next one
			t.Errorf("held for %q", held)
		}
		f.c.(*controller).repo = failing{f.repo, "InvitedEmails"}
		for _, email := range []string{"eve@example.com", "new2@example.com"} {
			if _, err := f.c.CreateInvitation(f.ctx, f.ch(alice), email); err == nil {
				t.Errorf("a failing count let %s through", email)
			}
		}
	}, withMaxUsers(5), withMailer(m))
}

// An invitation holds an account while there is one left, and goes on holding
// it. Inviting again once there is room holds one.
func TestInvitationsHoldTheAccountsLeft(t *testing.T) {
	each(t, func(f *fixture) {
		_, first := f.invites("new1@example.com") // the sixth account
		_, second := f.invites("new2@example.com")
		if held := f.held(); held != "new1@example.com" {
			t.Fatalf("held for %q, want the first alone", held)
		}
		// It holds its account already, and meets the invitation, not the license.
		expectKind(t, "inviting new1 again", errOf(f.c.CreateInvitation(f.ctx, f.ch(alice), "New1@example.com")), teamentity.TeamConflict)
		for _, id := range []int64{first, second} {
			must(f.c.RevokeInvitation(f.ctx, f.ch(alice), id))
		}
		f.invites("new2@example.com")
		if held := f.held(); held != "new2@example.com" {
			t.Errorf("held for %q once there is room", held)
		}
		// One that ran out holds it no longer.
		f.now = f.now.Add(InvitationTTL + time.Hour)
		f.invites("new3@example.com")
		if held := f.held(); held != "new3@example.com" {
			t.Errorf("held for %q after the others ran out", held)
		}
	}, withMaxUsers(6))
}

// One address is emailed three times a day, whichever teams and accounts invite
// it. Whoever invites it once more has the link, as always.
func TestAnAddressGetsThreeEmailsADay(t *testing.T) {
	m := &mailbox{}
	each(t, func(f *fixture) {
		m.sent = nil
		invite := func(team teamentity.Team, by int64, sent bool) {
			t.Helper()
			rs, err := f.c.CreateInvitation(f.ctx, teamentity.TeamChange{TeamID: team.ID, UserID: by, Version: team.Version}, "New@example.com")
			if err != nil || rs.EmailSent != sent || rs.Link == "" {
				t.Errorf("%d emails so far: %+v, %v, want sent %v", len(m.sent), rs, err, sent)
			}
			// What a deleted team sent counts all the same.
			if err := f.c.DeleteTeam(f.ctx, teamentity.TeamChange{TeamID: team.ID, UserID: by, Version: rs.Version}); err != nil {
				t.Error(err)
			}
		}
		for i, by := range []int64{alice, dave, alice, eve} {
			invite(must(f.c.CreateTeam(f.ctx, by, "more")), by, i < 3)
		}
		if rs, _ := f.invites("other@example.com"); !rs.EmailSent || len(m.sent) != 4 {
			t.Errorf("another address: %+v, %d emails", rs, len(m.sent))
		}
		f.now = f.now.Add(24 * time.Hour)
		invite(must(f.c.CreateTeam(f.ctx, dave, "next day")), dave, true)

		f.c.(*controller).repo = failing{f.repo, "CountInvitationEmail"}
		if rs, _ := f.invites("uncounted@example.com"); rs.EmailSent || len(m.sent) != 5 {
			t.Errorf("not counted: %+v, %d emails", rs, len(m.sent))
		}
	}, withMailer(m))
}
