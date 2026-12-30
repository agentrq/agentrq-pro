// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package teams is the Teams add-on: teams of accounts, their invitations
// and activity, the workspaces and Pano docs their members share with them,
// team workspaces with their skills and Git Sync, and team mode, which reads
// a teammate's shared tasks and memory. It is built from the add-on API
// alone; a server built with it imports it for its init.
package teamrepo

import (
	"errors"
	"slices"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/teams/teammodel"
)

func imported(id, fileID int64, name, email string) teammodel.ImportedMember {
	return teammodel.ImportedMember{ID: id, TeamID: 1, FileID: fileID, Name: name, Email: email, ImportedBy: tsAlice, JobID: 5, Issues: 1, CreatedAt: teamT0}
}

// Those a file names are kept for 30 days with their address, one row each,
// however many files name them.
func TestImportedMembersAreKeptForAWhile(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		ctx := t.Context()
		other, late := imported(3, 70, "Zoe", "dan@else.io"), imported(4, 72, "Late", "late@else.io")
		other.TeamID, late.CreatedAt = 2, teamT0.Add(time.Hour)
		again := imported(9, 70, "Dan D.", "dan@else.io")
		again.Issues = 4
		for _, rows := range [][]teammodel.ImportedMember{nil, {imported(1, 70, "Dan", "dan@else.io"), imported(2, 71, "Ann", "ann@else.io"), other, late}, {again}} {
			if err := r.SaveImportedMembers(ctx, rows); err != nil {
				t.Fatal(err)
			}
		}
		names := func(now time.Time) (out []string) {
			t.Helper()
			rows, err := r.ListImportedMembers(ctx, 1, now)
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range rows {
				out = append(out, m.Name)
			}
			return out
		}
		if got := names(teamT0); !slices.Equal(got, []string{"Ann", "Dan D.", "Late"}) {
			t.Errorf("the team has %v", got)
		}
		if m, err := r.ImportedMember(ctx, 1, "Dan@Else.io", teamT0); err != nil || m.ID != 1 || m.Issues != 4 {
			t.Errorf("found %+v, %v", m, err)
		}
		if m, err := r.ImportedMember(ctx, 1, "nobody@else.io", teamT0); err != nil || m.ID != 0 {
			t.Errorf("found %+v for nobody, %v", m, err)
		}
		end := teamT0.Add(teammodel.ImportedMemberFor)
		if m, err := r.ImportedMember(ctx, 1, "dan@else.io", end); err != nil || m.ID != 0 || !slices.Equal(names(end), []string{"Late"}) {
			t.Errorf("after 30 days it has %v and finds %+v, %v", names(end), m, err)
		}
		// Who was invited in time may accept after it, and is in the list for as
		// long: seven days at most, however often they are invited again.
		inv := invitation(1, "dan@else.io", end.Add(-time.Hour))
		other1 := invitation(2, "ann@else.io", end.Add(-time.Hour))
		other1.TeamID = 2
		for _, i := range []teammodel.TeamInvitation{inv, other1} {
			if err := db.Create(&i).Error; err != nil {
				t.Fatal(err)
			}
		}
		if m, err := r.ImportedMember(ctx, 1, "dan@else.io", end); err != nil || m.ID != 1 || !slices.Equal(names(end), []string{"Dan D.", "Late"}) {
			t.Errorf("invited in time, it has %v and finds %+v, %v", names(end), m, err)
		}
		if got := names(inv.ExpiresAt); got != nil {
			t.Errorf("once the invitation expired it has %v", got)
		}
		if err := db.Model(&inv).Update("expires_at", end.Add(90*24*time.Hour)).Error; err != nil {
			t.Fatal(err)
		}
		if got := names(teamT0.Add(teammodel.InvitedMemberFor)); got != nil {
			t.Errorf("after 37 days it has %v", got)
		}
		// One who joined is remembered, without a name or an address.
		if err := db.Model(&teammodel.ImportedMember{}).Where("id = 2").Updates(map[string]any{"user_id": tsBob, "email": "", "name": ""}).Error; err != nil {
			t.Fatal(err)
		}
		if err := r.ForgetImportedMembers(ctx, end); err != nil {
			t.Fatal(err)
		}
		addresses := func() (out []string) {
			t.Helper()
			if err := db.Model(&teammodel.ImportedMember{}).Order("id").Pluck("email", &out).Error; err != nil {
				t.Fatal(err)
			}
			return out
		}
		if got := addresses(); !slices.Equal(got, []string{"dan@else.io", "", "", "late@else.io"}) {
			t.Errorf("the addresses left are %q", got)
		}
		if err := r.ForgetImportedMembers(ctx, end.Add(teammodel.InvitationTTL)); err != nil {
			t.Fatal(err)
		}
		// How much was theirs stays, for whoever imports the file again.
		var dan teammodel.ImportedMember
		if err := db.First(&dan, 1).Error; err != nil || !slices.Equal(addresses(), []string{"", "", "", ""}) || dan.Name != "" || dan.Issues != 4 {
			t.Errorf("then the addresses are %q, and Dan is %+v, %v", addresses(), dan, err)
		}
	})
}

// Who joined, left and joins again is still who the files say, and has what one
// that came meanwhile has for them, whatever address they are invited with.
func TestWhoJoinsAgainIsLinkedAgain(t *testing.T) {
	for name, db := range teamDBs(t) {
		t.Run(name, func(t *testing.T) {
			rec := &hookRecorder{}
			r := storeOver(db, rec.deps())
			joined, theirs := imported(1, 70, "", ""), imported(2, 71, "", "")
			joined.UserID, theirs.UserID = 11, 12
			other := joined
			other.ID, other.TeamID = 3, 2
			if err := errors.Join(r.CreateTeam(t.Context(), teammodel.Team{ID: 1, Name: "core", CreatedAt: teamT0}, teammodel.TeamMember{ID: 1, TeamID: 1, UserID: 10, CreatedAt: teamT0}, 0, act()),
				r.SaveImportedMembers(t.Context(), []teammodel.ImportedMember{joined, theirs, other}), db.Model(&teammodel.ImportedMember{}).Where("id IN (1, 3)").Update("user_id", 11).Error); err != nil {
				t.Fatal(err)
			}
			if _, err := r.CreateTeamInvitation(t.Context(), invitation(1, "new@else.io", teamT0), 0, 1, teamT0.Add(-24*time.Hour), 10, 0, act()); err != nil {
				t.Fatal(err)
			}
			rec.took()
			if err := r.AcceptTeamInvitation(t.Context(), 1, teammodel.TeamMember{ID: 30, TeamID: 1, UserID: 11, CreatedAt: teamT0}, teamT0, 0, act()); err != nil {
				t.Fatal(err)
			}
			if got := rec.took(); got != "MemberLinked 1 70 11; after MemberLinked" {
				t.Errorf("joining again ran %q", got)
			}
		})
	}
}

// Whoever joins with the address of somebody a file names has their work, once:
// the hooks run in the same change, and the address goes. A hook that refuses
// keeps them out.
func TestWhoJoinsIsLinked(t *testing.T) {
	for name, db := range teamDBs(t) {
		t.Run(name, func(t *testing.T) {
			rec := &hookRecorder{}
			r := storeOver(db, rec.deps())
			ctx := t.Context()
			if err := r.CreateTeam(ctx, teammodel.Team{ID: 1, Name: "core", CreatedAt: teamT0}, teammodel.TeamMember{ID: 1, TeamID: 1, UserID: 10, CreatedAt: teamT0}, 0, act()); err != nil {
				t.Fatal(err)
			}
			if _, err := r.CreateTeamInvitation(ctx, invitation(1, "dan@else.io", teamT0), 0, 1, teamT0.Add(-24*time.Hour), 10, 0, act()); err != nil {
				t.Fatal(err)
			}
			old := imported(4, 73, "Dan, long ago", "dan@else.io")
			old.CreatedAt = teamT0.Add(-teammodel.InvitedMemberFor)
			if err := r.SaveImportedMembers(ctx, []teammodel.ImportedMember{imported(1, 70, "Dan", "dan@else.io"), imported(2, 71, "Ann", "ann@else.io"), old}); err != nil {
				t.Fatal(err)
			}
			join := func() error {
				return r.AcceptTeamInvitation(ctx, 1, teammodel.TeamMember{ID: 30, TeamID: 1, UserID: 11, CreatedAt: teamT0}, teamT0, 0, act())
			}
			rec.took()
			rec.fail = "MemberLinked"
			if err := join(); !errors.Is(err, errHookRefused) || countTeamRows(db, &teammodel.TeamMember{}, "user_id = 11") != 0 {
				t.Errorf("a refused link: %v", err)
			}
			if got := rec.took(); got != "MemberLinked 1 70 11" {
				t.Errorf("a refused link ran %q", got)
			}
			rec.fail = ""
			if err := join(); err != nil {
				t.Fatal(err)
			}
			// Nobody is told before it is stored: after comes last.
			if got := rec.took(); got != "MemberLinked 1 70 11; after MemberLinked" {
				t.Errorf("joining ran %q", got)
			}
			var rows []teammodel.ImportedMember
			if err := db.Order("id").Find(&rows).Error; err != nil || len(rows) != 3 || rows[0].UserID != 11 || rows[0].Email != "" || rows[0].Name != "" || rows[1].UserID != 0 || rows[2].UserID != 0 {
				t.Errorf("kept %+v, %v", rows, err)
			}
		})
	}
}

func TestLinkingFailsWithTheDatabase(t *testing.T) {
	for _, kind := range []string{"query", "update"} {
		forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
			if err := r.SaveImportedMembers(t.Context(), []teammodel.ImportedMember{imported(1, 70, "Dan", "dan@else.io")}); err != nil {
				t.Fatal(err)
			}
			failTeamStatement(t, db, kind, "addon_teams_imported_members", 0)
			if err := db.Transaction(func(tx *gorm.DB) error {
				rows, err := importedAs(tx, 1, 11, "dan@else.io", teamT0)
				if err != nil {
					return err
				}
				return r.linkImported(tx, teammodel.TeamMember{TeamID: 1, UserID: 11}, rows, teamT0)
			}); !errors.Is(err, errTeamDB) {
				t.Errorf("a failing %s: %v", kind, err)
			}
		})
	}
}

// Nobody joins while it cannot be read who a file says they are.
func TestJoiningFailsWithTheImportedMembers(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		if _, err := r.CreateTeamInvitation(t.Context(), invitation(1, "dan@else.io", teamT0), 0, 1, teamT0.Add(-24*time.Hour), 10, 0, act()); err != nil {
			t.Fatal(err)
		}
		failTeamStatement(t, db, "query", "addon_teams_imported_members", 0)
		err := r.AcceptTeamInvitation(t.Context(), 1, teammodel.TeamMember{ID: 30, TeamID: 1, UserID: 11, CreatedAt: teamT0}, teamT0, 0, act())
		if !errors.Is(err, errTeamDB) || countTeamRows(db, &teammodel.TeamMember{}, "user_id = 11") != 0 {
			t.Errorf("joining: %v", err)
		}
	})
}

// Nothing of a deleted account is left with those a file names: not its
// address, nor that it was matched or joined.
func TestADeletedAccountIsNoImportedMember(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		seedAccounts(t, db)
		joined, matched := imported(2, 71, "", ""), imported(3, 72, "Bob", "bob@x.io")
		joined.UserID, matched.MatchedUserID = tsAlice, tsAlice
		if err := r.SaveImportedMembers(t.Context(), []teammodel.ImportedMember{imported(1, 70, "Alice", "alice@x.io"), joined, matched}); err != nil {
			t.Fatal(err)
		}
		if err := db.Transaction(func(tx *gorm.DB) error {
			if err := Hooks().AccountDeleting(tx, tsAlice, "Alice@X.io", teamT0); err != nil {
				return err
			}
			return deleteAccountRows(tx, tsAlice)
		}); err != nil {
			t.Fatal(err)
		}
		var rows []teammodel.ImportedMember
		if err := db.Order("id").Find(&rows).Error; err != nil || len(rows) != 3 || rows[2].Email != "bob@x.io" {
			t.Fatalf("left are %+v, %v", rows, err)
		}
		for _, m := range rows {
			if m.UserID != 0 || m.MatchedUserID != 0 || m.ID != 3 && (m.Email != "" || m.Name != "") || m.Issues != 1 {
				t.Errorf("left is %+v", m)
			}
		}
	})
}

// An address with a capital letter beyond ASCII is found as it is kept now, and
// as it was before.
func TestADeletedAccountsAddressIsFoundInBothForms(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		for i, email := range []string{"Émile@x.io", "émile@x.io", "emile@x.io"} {
			inv := invitation(int64(i+1), email, teamT0)
			if err := errors.Join(db.Create(&inv).Error, r.SaveImportedMembers(t.Context(), []teammodel.ImportedMember{imported(int64(i+1), int64(70+i), "Émile", email)}),
				db.Create(&teammodel.InvitationEmails{EmailHash: hashEmail(email), Since: teamT0}).Error); err != nil {
				t.Fatal(err)
			}
		}
		if err := db.Transaction(func(tx *gorm.DB) error { return eraseAddress(tx, "Émile@X.io", teamT0) }); err != nil {
			t.Fatal(err)
		}
		var invited, kept []string
		var counts int64
		if err := errors.Join(db.Model(&teammodel.TeamInvitation{}).Pluck("email", &invited).Error, db.Model(&teammodel.ImportedMember{}).Where("email <> ''").Pluck("email", &kept).Error,
			db.Model(&teammodel.InvitationEmails{}).Count(&counts).Error); err != nil || !slices.Equal(invited, []string{"emile@x.io"}) || !slices.Equal(kept, invited) || counts != 1 {
			t.Errorf("left are the invitations to %q, the members %q and %d counts, %v", invited, kept, counts, err)
		}
	})
}
