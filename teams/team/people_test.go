// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package team

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq-pro/teams/teamentity"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq/backend/addon"
)

// countedAccounts counts the reads of accounts by id and by email.
type countedAccounts struct {
	*accounts
	byID, byEmail int
}

func (a *countedAccounts) Users(ctx context.Context, ids []int64) (map[int64]addon.User, error) {
	a.byID++
	return a.accounts.Users(ctx, ids)
}

func (a *countedAccounts) UserByEmail(ctx context.Context, email string) (addon.User, error) {
	a.byEmail++
	return a.accounts.UserByEmail(ctx, email)
}

func (f *fixture) counted() *countedAccounts {
	a := &countedAccounts{accounts: f.accounts}
	c := f.c.(*controller)
	c.accounts, c.users = a, a.Users
	return a
}

// A team's pages name everyone on them in one read of the accounts. A member
// whose account is gone has no name; one whose account was deleted keeps the
// address the server leaves it until what Teams keeps on them is cleared.
func TestATeamsPagesReadTheAccountsOnce(t *testing.T) {
	each(t, func(f *fixture) {
		const gone, left = int64(900), int64(901)
		for i, id := range []int64{gone, left, dave, eve} {
			if err := f.db.Create(&teammodel.TeamMember{ID: 9000 + id, TeamID: f.team, UserID: id, CreatedAt: t0.AddDate(1, 0, i)}).Error; err != nil {
				f.t.Fatal(err)
			}
		}
		if err := f.db.Exec("INSERT INTO account_deletions (user_id, deleted_at) VALUES (?, ?)", left, t0).Error; err != nil {
			f.t.Fatal(err)
		}
		a := f.counted()
		ms := must(f.c.ListMembers(f.ctx, alice, f.team)).Members
		var got []string
		for _, m := range ms {
			got = append(got, fmt.Sprintf("%d %s %s", m.UserID, m.Name, m.Email))
		}
		want := fmt.Sprintf("[%d Alice alice@example.com %d Bob bob@example.com %d Carol Carol@Example.com 900   901  %s@deleted %d Dave dave@example.com %d Eve eve@example.com]",
			alice, bob, carol, monoflake.ID(left).String(), dave, eve)
		if fmt.Sprint(got) != want || ms[0].Picture != "https://img/alice" || a.byID != 1 {
			t.Errorf("members after %d reads\n%v\nwant\n%s", a.byID, got, want)
		}
		f.c.(*controller).repo = failing{f.repo, "DeletedAccounts"}
		if _, err := f.c.ListMembers(f.ctx, alice, f.team); !errors.Is(err, errDB) {
			t.Errorf("without the deleted accounts: %v, want %v", err, errDB)
		}
		f.c.(*controller).repo = f.repo

		a.byID = 0
		for i, inviter := range []int64{alice, bob, carol, dave} {
			inv := teammodel.TeamInvitation{ID: int64(9100 + i), TeamID: f.team, Email: fmt.Sprint(i, "@x.io"), InvitedBy: inviter, TokenHash: fmt.Sprint(i), ExpiresAt: f.now.Add(InvitationTTL), CreatedAt: f.now}
			if err := f.db.Create(&inv).Error; err != nil {
				f.t.Fatal(err)
			}
		}
		names := map[string]bool{}
		for _, i := range must(f.c.ListTeamInvitations(f.ctx, alice, f.team)).Invitations {
			names[i.InvitedByName] = true
		}
		if len(names) != 4 || names[""] || a.byID != 1 {
			t.Errorf("the invitations are from %v after %d reads", names, a.byID)
		}

		a.byID = 0
		target := bob
		if err := f.db.Create(&teammodel.TeamManagementActivity{ID: 9200, TeamID: f.team, ActorUserID: alice, Action: teammodel.TeamActivityMemberRemoved, TargetUserID: &target, Details: "{}", CreatedAt: t0.AddDate(1, 0, 0)}).Error; err != nil {
			f.t.Fatal(err)
		}
		acts := must(f.c.ListActivities(f.ctx, teamentity.ListTeamActivitiesRequest{UserID: alice, TeamID: f.team, Limit: 50})).Activities
		if len(acts) < 2 || acts[0].Actor.Name != "Alice" || acts[0].Target.Name != "Bob" || a.byID != 1 {
			t.Errorf("the log is %+v after %d reads", acts, a.byID)
		}
	})
}

// A page whose people cannot be read fails.
func TestATeamsPagesWithoutTheAccounts(t *testing.T) {
	each(t, func(f *fixture) {
		f.db.Create(&workspaceRow{ID: 100, UserID: alice, Name: "backend"})
		must(f.c.ShareWorkspace(f.ctx, f.ch(alice), 100, allParts))
		f.accounts.fail = "Users"
		for name, err := range map[string]error{
			"the members":    errOf(f.c.ListMembers(f.ctx, alice, f.team)),
			"the log":        errOf(f.c.ListActivities(f.ctx, teamentity.ListTeamActivitiesRequest{UserID: alice, TeamID: f.team, Limit: 5})),
			"the workspaces": errOf(f.c.ListTeamWorkspaces(f.ctx, alice, f.team)),
		} {
			if !errors.Is(err, errDB) {
				t.Errorf("%s: %v, want %v", name, err, errDB)
			}
		}
	})
}

// An open invitation to someone who has an account by now holds no seat of
// its own, and addresses are looked up only while they could fill the
// license.
func TestInvitedAccountsHoldNoSeatTwice(t *testing.T) {
	each(t, func(f *fixture) {
		// Five accounts of seven: Dave's and Eve's invitations hold no seat.
		for _, email := range []string{"dave@example.com", "eve@example.com", "new1@example.com"} {
			must(f.c.CreateInvitation(f.ctx, f.ch(alice), email))
		}
		a := f.counted()
		must(f.c.CreateInvitation(f.ctx, f.ch(alice), "new2@example.com"))
		if a.byEmail != 3 { // new2's, Dave's and Eve's: new1's alone leaves room
			t.Errorf("%d addresses were looked up, want 3", a.byEmail)
		}
		// Full by now: as many are looked up for one who has an account, or
		// the time it takes would tell.
		for _, email := range []string{"new3@example.com", "bob@example.com"} {
			a.byEmail = 0
			_ = errOf(f.c.CreateInvitation(f.ctx, f.ch(alice), email)) // Bob is in the team
			if a.byEmail != 5 {
				t.Errorf("inviting %s looked up %d addresses, want 5", email, a.byEmail)
			}
		}
		if held := f.held(); strings.Contains(held, "new3") {
			t.Errorf("held for %q", held)
		}
	}, withMaxUsers(7))
}

// failSecond is the accounts whose reads by email fail after the first.
type failSecond struct {
	*accounts
	n int
}

func (a *failSecond) UserByEmail(ctx context.Context, email string) (addon.User, error) {
	if a.n++; a.n > 1 {
		return addon.User{}, errDB
	}
	return a.accounts.UserByEmail(ctx, email)
}

// An invited address that cannot be looked up fails the invitation it would
// have to make room for.
func TestAnInvitedAddressThatCannotBeRead(t *testing.T) {
	each(t, func(f *fixture) {
		must(f.c.CreateInvitation(f.ctx, f.ch(alice), "new1@example.com"))
		f.c.(*controller).accounts = &failSecond{accounts: f.accounts}
		if _, err := f.c.CreateInvitation(f.ctx, f.ch(alice), "new2@example.com"); !errors.Is(err, errDB) {
			t.Errorf("%v, want %v", err, errDB)
		}
	}, withMaxUsers(6))
}

// Two accounts may have one address in different cases. The one in the team
// refuses an invitation to it, though the host answers the other.
func TestAMembersAddressInAnotherCase(t *testing.T) {
	each(t, func(f *fixture) {
		if err := f.db.Create(&userRow{ID: -1, Name: "Bob too", Email: "Bob@Example.com"}).Error; err != nil {
			f.t.Fatal(err)
		}
		if u, err := f.accounts.UserByEmail(f.ctx, "bob@example.com"); err != nil || u.ID != -1 {
			f.t.Fatalf("the host answers %+v, %v: want the other account", u, err)
		}
		_, err := f.c.CreateInvitation(f.ctx, f.ch(alice), "bob@example.com")
		var te *teamentity.TeamError
		if !errors.As(err, &te) || te.Kind != teamentity.TeamConflict || te.Message != "bob@example.com is already in this team" {
			t.Errorf("inviting a member returned %v", err)
		}
		f.c.(*controller).repo = failing{f.repo, "ListTeamMembers"}
		if _, err := f.c.CreateInvitation(f.ctx, f.ch(alice), "eve@example.com"); !errors.Is(err, errDB) {
			t.Errorf("without the members: %v, want %v", err, errDB)
		}
		// Nor is an invitation sent when the members' addresses are unknown.
		f.c.(*controller).repo = f.repo
		f.accounts.fail = "Users"
		if _, err := f.c.CreateInvitation(f.ctx, f.ch(alice), "bob@example.com"); !errors.Is(err, errDB) {
			t.Errorf("without the members' accounts: %v, want %v", err, errDB)
		}
	})
}
