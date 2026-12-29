// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamrepo

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/teams/teammodel"
)

// tsErin is alone in the team 3 "solo", as Carol is in 2 "ops".
const tsErin = int64(13)

// seedAccounts is seedTeamSkills with what each person shared, chose,
// connected and sent, and the team log of it.
func seedAccounts(t *testing.T, db *gorm.DB) {
	t.Helper()
	seedTeamSkills(t, db)
	alice, bob, carol, aliceMail, erinMail := tsAlice, tsBob, tsCarol, "alice@x.io", "erin@x.io"
	ws := int64(100)
	sent := func(id, team, by int64, email string, acceptedBy int64) *teammodel.TeamInvitation {
		i := invitation(id, email, teamT0)
		i.TeamID, i.InvitedBy, i.AcceptedBy = team, by, acceptedBy
		if acceptedBy != 0 {
			i.AcceptedAt = &teamT0
		}
		return &i
	}
	logged := func(id, team, actor int64, action string, target *int64, email *string, details string) *teammodel.TeamManagementActivity {
		return &teammodel.TeamManagementActivity{ID: id, TeamID: team, ActorUserID: actor, Action: action, TargetUserID: target, TargetEmail: email, Details: details, CreatedAt: teamT0.Add(time.Duration(id) * time.Second)}
	}
	shared := logged(22, 1, alice, teammodel.TeamActivityWorkspaceShared, nil, nil, `{"workspaceName":"secret plans"}`)
	shared.TargetWorkspaceID = &ws
	for _, row := range []any{
		&teammodel.PanoDocShare{ID: 1, TeamID: 1, DocID: 7, UserID: alice}, &teammodel.PanoDocShare{ID: 2, TeamID: 1, DocID: 8, UserID: bob},
		&teammodel.TeamSkillChoice{ID: 1, SkillID: tsDeploy, WorkspaceID: 100, UserID: alice, Off: true}, &teammodel.TeamSkillChoice{ID: 2, SkillID: tsDeploy, WorkspaceID: 200, UserID: bob},
		&teammodel.TeamWorkspaceGitSync{ID: 1, TeamID: 1, TeamWorkspaceID: tsBackend, UserID: alice, Repo: "alice/skills"},
		&teammodel.TeamWorkspaceGitSync{ID: 2, TeamID: 1, TeamWorkspaceID: tsDocs, UserID: bob, Repo: "bob/skills"},
		&teammodel.MemoryExclusion{WorkspaceID: 100, UserID: alice, ExcludedUserID: bob}, &teammodel.MemoryExclusion{WorkspaceID: 200, UserID: bob, ExcludedUserID: alice},
		&teammodel.MemoryExclusion{WorkspaceID: 200, UserID: bob, ExcludedUserID: carol},
		sent(1, 1, alice, "dave@x.io", 0), sent(2, 1, bob, "frank@x.io", 0), sent(3, 1, bob, aliceMail, alice), sent(4, 2, carol, aliceMail, 0), sent(5, 1, bob, erinMail, 0),
		logged(20, 1, bob, teammodel.TeamActivityMemberInvited, nil, &aliceMail, "{}"),
		logged(21, 1, alice, teammodel.TeamActivityInvitationAccepted, nil, &aliceMail, "{}"),
		shared,
		logged(23, 1, alice, teammodel.TeamActivityTeamWorkspaceGitSync, nil, nil, `{"repo":"alice/skills"}`),
		logged(24, 1, bob, teammodel.TeamActivityWorkspaceShared, nil, nil, `{"workspaceName":"docs"}`),
		logged(25, 1, alice, teammodel.TeamActivitySkillCreated, nil, nil, `{"skill":"deploy"}`),
		// A team Carol deleted long ago, and one Bob did.
		logged(26, 90, carol, teammodel.TeamActivityTeamCreated, nil, nil, "{}"), logged(27, 90, carol, teammodel.TeamActivityTeamDeleted, nil, nil, `{"name":"Carol's"}`),
		logged(28, 91, bob, teammodel.TeamActivityTeamDeleted, nil, nil, `{"name":"Bob's"}`),
		logged(29, 2, carol, teammodel.TeamActivityTeamCreated, nil, nil, "{}"),
		&teammodel.Team{ID: 3, Name: "solo", Version: 1}, &teammodel.TeamMember{ID: 4, TeamID: 3, UserID: tsErin},
		// A membership whose team is gone.
		&teammodel.TeamMember{ID: 5, TeamID: 99, UserID: carol},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
}

// markDeleted is userID's account deleted an hour after teamT0, as the
// server records it.
func markDeleted(db *gorm.DB, userID int64) error {
	return db.Exec("INSERT INTO account_deletions (user_id, deleted_at) VALUES (?, ?) ON CONFLICT DO NOTHING", userID, teamT0.Add(time.Hour)).Error
}

// deleteAccount is the server's transaction deleting what Teams keeps on
// userID, a day after their account was deleted.
func deleteAccount(db *gorm.DB, deps Deps, userID int64) (AccountTeams, error) {
	var out AccountTeams
	if err := markDeleted(db, userID); err != nil {
		return out, err
	}
	err := db.Transaction(func(tx *gorm.DB) error {
		var err error
		out, err = New(nil, deps).DeleteAccount(tx, userID, teamT0.Add(25*time.Hour))
		return err
	})
	return out, err
}

// kept counts the rows the seed has left, by table.
func kept(db *gorm.DB) string {
	n := func(m any) int64 { return countTeamRows(db, m, "1 = 1") }
	return fmt.Sprintf("teams %d members %d shares %d docs %d choices %d syncs %d exclusions %d invitations %d skills %d",
		n(&teammodel.Team{}), n(&teammodel.TeamMember{}), n(&teammodel.WorkspaceShare{}), n(&teammodel.PanoDocShare{}), n(&teammodel.TeamSkillChoice{}),
		n(&teammodel.TeamWorkspaceGitSync{}), n(&teammodel.MemoryExclusion{}), n(&teammodel.TeamInvitation{}), n(&Skill{}))
}

// An account deleted leaves a team others are in, which keeps its skills
// and its log, without the person's own things or address in it.
func TestDeleteAccountLeavesATeamWithOthers(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		seedAccounts(t, db)
		rec := &hookRecorder{}
		got, err := deleteAccount(db, rec.deps(), tsAlice)
		if err != nil || !slices.Equal(got.Left, []int64{1}) || len(got.Ended) != 0 {
			t.Fatalf("left %+v, %v", got, err)
		}
		if calls := rec.took(); !strings.Contains(calls, "MemberLeaving 1 10 10") || strings.Contains(calls, "TeamDeleting") {
			t.Errorf("ran the hooks %q", calls)
		}
		if got, want := kept(db), "teams 3 members 4 shares 3 docs 1 choices 1 syncs 1 exclusions 1 invitations 2 skills 4"; got != want {
			t.Errorf("kept %s\nwant %s", got, want)
		}
		if v := teamVersion(db, 1); v != 2 {
			t.Errorf("the team is at version %d", v)
		}
		want := []string{
			"team.created 10 {}", "member.invited 11 {}", "invitation.accepted 10 {}",
			`workspace.shared 11 {"workspaceName":"docs"}`, `teamSkill.created 10 {"skill":"deploy"}`, "member.left 10 {}",
		}
		if got := activities(db, 1); !slices.Equal(got, want) {
			t.Errorf("the team log reads\n%q\nwant\n%q", got, want)
		}
		if files, err := r.DeletedFiles(context.Background()); len(files) != 0 || err != nil {
			t.Errorf("files to delete: %v, %v", files, err)
		}

		// Again finds nothing: neither a version nor a line more.
		before := kept(db)
		if got, err := deleteAccount(db, rec.deps(), tsAlice); err != nil || len(got.Left)+len(got.Ended) != 0 || rec.took() != "" {
			t.Errorf("again: %+v, %v", got, err)
		}
		if kept(db) != before || teamVersion(db, 1) != 2 || len(activities(db, 1)) != len(want) {
			t.Error("deleting the account again changed something")
		}
	})
}

// A team whose last member deletes their account goes with all it holds and
// its log, as do the logs of the teams they deleted before; its files are
// kept track of until they are deleted. Nobody else's team changes.
func TestDeleteAccountEndsTheTeamOfItsLastMember(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		ctx := context.Background()
		seedAccounts(t, db)
		rec := &hookRecorder{}
		got, err := deleteAccount(db, rec.deps(), tsCarol)
		if err != nil || !slices.Equal(got.Ended, []int64{2}) || len(got.Left) != 0 {
			t.Fatalf("left %+v, %v", got, err)
		}
		if calls := rec.took(); !strings.HasPrefix(calls, "MemberLeaving 2 12 12") || !strings.Contains(calls, "TeamDeleting 2") {
			t.Errorf("ran the hooks %q", calls)
		}
		if got, want := kept(db), "teams 2 members 3 shares 4 docs 2 choices 2 syncs 2 exclusions 2 invitations 4 skills 3"; got != want {
			t.Errorf("kept %s\nwant %s", got, want)
		}
		if n := len(activities(db, 2)) + len(activities(db, 90)); n != 0 {
			t.Errorf("%d lines of the logs of Carol's teams are left", n)
		}
		if len(activities(db, 91)) != 1 || len(activities(db, 1)) != 7 || teamVersion(db, 1) != 1 {
			t.Errorf("others' logs read %q and %q", activities(db, 91), activities(db, 1))
		}
		files, err := r.DeletedFiles(ctx)
		if err != nil || !slices.Equal(files, []string{"t-600-skill"}) {
			t.Fatalf("files to delete: %v, %v", files, err)
		}
		// One the server has still to move into the store waits for that.
		for _, sql := range []string{"CREATE TABLE team_skill_file_moves (storage_id varchar(64) PRIMARY KEY)", "INSERT INTO team_skill_file_moves VALUES ('t-600-skill')"} {
			if err := db.Exec(sql).Error; err != nil {
				t.Fatal(err)
			}
		}
		if waiting, err := r.DeletedFiles(ctx); err != nil || len(waiting) != 0 {
			t.Errorf("files to delete before they are moved: %v, %v", waiting, err)
		}
		if err := db.Exec("DELETE FROM team_skill_file_moves").Error; err != nil {
			t.Fatal(err)
		}
		if moved, err := r.DeletedFiles(ctx); err != nil || !slices.Equal(moved, files) {
			t.Errorf("files to delete once moved: %v, %v", moved, err)
		}
		if err := r.FileDeleted(ctx, files[0]); err != nil {
			t.Fatal(err)
		}
		if files, _ := r.DeletedFiles(ctx); len(files) != 0 {
			t.Errorf("still to delete: %v", files)
		}
		// A team with no files leaves none to delete.
		if got, err := deleteAccount(db, rec.deps(), tsErin); err != nil || !slices.Equal(got.Ended, []int64{3}) {
			t.Errorf("Erin left %+v, %v", got, err)
		}
	})
}

// The last two members deleting their accounts end their team: the first
// leaves it to the second.
func TestDeleteAccountOfEveryMemberEndsTheTeam(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		seedAccounts(t, db)
		first, err := deleteAccount(db, noTeamHooks, tsBob)
		if err != nil || !slices.Equal(first.Left, []int64{1}) {
			t.Fatalf("Bob left %+v, %v", first, err)
		}
		second, err := deleteAccount(db, noTeamHooks, tsAlice)
		if err != nil || !slices.Equal(second.Ended, []int64{1}) || teamVersion(db, 1) != 0 || len(activities(db, 1)) != 0 {
			t.Errorf("Alice left %+v, %v; the log reads %q", second, err, activities(db, 1))
		}
	})
}

// A person deleting their account has their address erased at once: the
// invitations to it, in any case it was typed, and its mentions in the team
// logs. Others' stay.
func TestAccountDeletingErasesTheAddress(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		seedAccounts(t, db)
		for _, email := range []string{"alice@x.io", "bob@x.io"} {
			if _, err := r.CountInvitationEmail(context.Background(), email, teamT0); err != nil {
				t.Fatal(err)
			}
		}
		if err := db.Transaction(func(tx *gorm.DB) error { return Hooks().AccountDeleting(tx, tsAlice, "Alice@X.io", teamT0) }); err != nil {
			t.Fatal(err)
		}
		var counted []string
		if err := db.Model(&teammodel.InvitationEmails{}).Pluck("email_hash", &counted).Error; err != nil || !slices.Equal(counted, []string{hashEmail("bob@x.io")}) {
			t.Errorf("the emails are counted for %v, %v, want Bob's alone", counted, err)
		}
		if n := countTeamRows(db, &teammodel.TeamInvitation{}, "email = ?", "alice@x.io") + countTeamRows(db, &teammodel.TeamManagementActivity{}, "target_email = ?", "alice@x.io"); n != 0 {
			t.Errorf("%d rows still hold the address", n)
		}
		if n := countTeamRows(db, &teammodel.TeamInvitation{}, "1 = 1"); n != 3 {
			t.Errorf("%d invitations are left, want the 3 to others", n)
		}
	})
}

// An account deleted before Teams heard of it has the address it answered
// invitations at erased all the same, one it only declined too. An
// invitation sent since is to whoever has the address now.
func TestDeleteAccountErasesTheAddressItAnsweredAt(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		seedAccounts(t, db)
		mail := "gone@x.io"
		declined := invitation(8, mail, teamT0)
		declined.InvitedBy, declined.RevokedAt = tsBob, &teamT0
		since := invitation(9, mail, teamT0.Add(2*time.Hour))
		since.InvitedBy = tsBob
		for _, row := range []any{
			&declined, &since,
			&teammodel.TeamManagementActivity{ID: 30, TeamID: 1, ActorUserID: tsBob, Action: teammodel.TeamActivityMemberInvited, TargetEmail: &mail, Details: "{}", CreatedAt: teamT0},
			&teammodel.TeamManagementActivity{ID: 31, TeamID: 1, ActorUserID: 77, Action: teammodel.TeamActivityInvitationDeclined, TargetEmail: &mail, Details: "{}", CreatedAt: teamT0},
		} {
			if err := db.Create(row).Error; err != nil {
				t.Fatal(err)
			}
		}
		if _, err := deleteAccount(db, noTeamHooks, 77); err != nil {
			t.Fatal(err)
		}
		if n := countTeamRows(db, &teammodel.TeamManagementActivity{}, "target_email = ?", mail); n != 0 {
			t.Errorf("%d activities still name the address", n)
		}
		var left []int64
		db.Model(&teammodel.TeamInvitation{}).Where("email = ?", mail).Pluck("id", &left)
		if !slices.Equal(left, []int64{9}) {
			t.Errorf("the invitations left are %v, want the one sent since", left)
		}
	})
}

// Before a deleted account's workspace goes, its tasks are locked, then its
// teams in order, so nothing is waited for the other way round. A workspace
// deleted by an account that stays locks none.
func TestDeletingAWorkspaceOfADeletedAccountLocksItsTeamsFirst(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		seedAccounts(t, db)
		for _, row := range []any{
			&teammodel.TeamMember{ID: 6, TeamID: 1, UserID: tsCarol},
			&taskRow{ID: 700, UserID: tsCarol, WorkspaceID: 300, Title: "t", Status: "ongoing"},
		} {
			if err := db.Create(row).Error; err != nil {
				t.Fatal(err)
			}
		}
		var locked []string
		note := func(tx *gorm.DB) {
			sql := tx.Statement.SQL.String()
			if tx.Statement.Table == "tasks" {
				locked = append(locked, "tasks")
			} else if strings.HasPrefix(sql, "UPDATE addon_teams_teams") {
				locked = append(locked, fmt.Sprint("team ", tx.Statement.Vars[0]))
			}
		}
		if err := errors.Join(db.Callback().Query().After("gorm:query").Register("test:note", note), db.Callback().Raw().After("gorm:raw").Register("test:note", note)); err != nil {
			t.Fatal(err)
		}
		deleting := func() error {
			return db.Transaction(func(tx *gorm.DB) error { return Hooks().WorkspaceDeleting(tx, 300, tsCarol, teamT0) })
		}
		if err := deleting(); err != nil || len(locked) != 0 {
			t.Errorf("with the account there: locked %v, %v", locked, err)
		}
		if err := markDeleted(db, tsCarol); err != nil {
			t.Fatal(err)
		}
		locked = nil
		// 99 is gone, which is no failure.
		if err := deleting(); err != nil || !slices.Equal(locked, []string{"tasks", "team 1", "team 2", "team 99"}) {
			t.Errorf("with the account deleted: locked %v, %v", locked, err)
		}
		if teamVersion(db, 1) != 1 || teamVersion(db, 2) != 1 {
			t.Error("locking a team moved its version")
		}
	})
}

// freeze is the sign-in add-on's transaction closing userID, and keeping it.
func freeze(db *gorm.DB, deps Deps, userID int64) error {
	return db.Transaction(func(tx *gorm.DB) error { return New(nil, deps).Freeze(tx, userID, teamT0.Add(time.Hour)) })
}

// open are the invitations nobody has answered or taken back.
func open(db *gorm.DB) int64 {
	return countTeamRows(db, &teammodel.TeamInvitation{}, "accepted_at IS NULL AND revoked_at IS NULL")
}

// An account closed and kept leaves a team others are in, with what it shared
// there and what it invited, so that nobody reads what is its own.
func TestFreezeLeavesATeamWithOthers(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		seedAccounts(t, db)
		// A membership of a team that is gone, which another still has too.
		for _, row := range []any{&teammodel.TeamMember{ID: 41, TeamID: 98, UserID: tsAlice}, &teammodel.TeamMember{ID: 42, TeamID: 98, UserID: tsBob}} {
			if err := db.Create(row).Error; err != nil {
				t.Fatal(err)
			}
		}
		before := open(db)
		rec := &hookRecorder{}
		if err := freeze(db, rec.deps(), tsAlice); err != nil {
			t.Fatal(err)
		}
		for _, m := range []any{&teammodel.TeamMember{}, &teammodel.WorkspaceShare{}, &teammodel.PanoDocShare{}} {
			if n := countTeamRows(db, m, "user_id = ? AND team_id <> 98", tsAlice); n != 0 {
				t.Errorf("%T: %d rows of the account", m, n)
			}
		}
		if countTeamRows(db, &teammodel.PanoDocShare{}, "user_id = ?", tsBob) != 1 {
			t.Error("another's share is gone")
		}
		// Only the one it sent: what others sent stays.
		if got := open(db); got != before-1 {
			t.Errorf("%d invitations are open, of %d", got, before)
		}
		if log := activities(db, 1); !slices.Contains(log, fmt.Sprintf("member.left %d {}", tsAlice)) {
			t.Errorf("the log is %v", log)
		}
		// Again, it finds nothing.
		if err := freeze(db, rec.deps(), tsAlice); err != nil {
			t.Fatal(err)
		}
	})
}

// Of the last two members closed at once, on two servers, one stays: a team
// with nobody in it could be opened and deleted by no one.
func TestFreezeOfTheLastTwoAtOnce(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		if db.Name() != "postgres" {
			t.Skip("SQLite has one writer at a time")
		}
		seedAccounts(t, db)
		for i, id := range []int64{tsAlice, tsBob} {
			if err := errors.Join(db.Where("user_id = ?", id).Delete(&teammodel.TeamMember{}).Error, db.Create(&teammodel.TeamMember{ID: int64(50 + i), TeamID: 1, UserID: id}).Error); err != nil {
				t.Fatal(err)
			}
		}
		if err := db.Where("team_id = 1 AND user_id NOT IN ?", []int64{tsAlice, tsBob}).Delete(&teammodel.TeamMember{}).Error; err != nil {
			t.Fatal(err)
		}
		first := db.Begin()
		defer first.Rollback()
		if err := New(nil, noTeamHooks).Freeze(first, tsAlice, teamT0); err != nil {
			t.Fatal(err)
		}
		second := make(chan error, 1)
		go func() { second <- freeze(db, noTeamHooks, tsBob) }()
		select {
		case err := <-second:
			t.Fatalf("it did not wait: %v", err)
		case <-time.After(500 * time.Millisecond):
		}
		if err := errors.Join(first.Commit().Error, <-second); err != nil {
			t.Fatal(err)
		}
		if n := countTeamRows(db, &teammodel.TeamMember{}, "team_id = 1"); n != 1 {
			t.Errorf("%d are in the team", n)
		}
	})
}

// A team it is alone in stays, for when it is opened again, with nobody
// invited into it.
func TestFreezeKeepsATeamItIsAloneIn(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		seedAccounts(t, db)
		// Invited by somebody who has left since.
		left := invitation(40, "gil@x.io", teamT0)
		left.TeamID, left.InvitedBy = 3, tsBob
		for _, row := range []any{&left, &teammodel.WorkspaceShare{ID: 40, TeamID: 3, WorkspaceID: 700, UserID: tsErin}} {
			if err := db.Create(row).Error; err != nil {
				t.Fatal(err)
			}
		}
		before := open(db)
		if err := freeze(db, noTeamHooks, tsErin); err != nil {
			t.Fatal(err)
		}
		for _, m := range []any{&teammodel.TeamMember{}, &teammodel.WorkspaceShare{}} {
			if n := countTeamRows(db, m, "user_id = ?", tsErin); n != 1 {
				t.Errorf("%T: %d rows of the account", m, n)
			}
		}
		if got := open(db); got != before-1 {
			t.Errorf("%d invitations are open, of %d", got, before)
		}
	})
}

// Every statement that fails fails the deletion, or the emptying, and leaves all as it was,
// so the server tries it again.
func TestDeleteAccountFailsWithItsStatements(t *testing.T) {
	for what, run := range map[string]func(db *gorm.DB) error{
		"leaving a team":                          func(db *gorm.DB) error { _, err := deleteAccount(db, noTeamHooks, tsAlice); return err },
		"ending a team":                           func(db *gorm.DB) error { _, err := deleteAccount(db, noTeamHooks, tsCarol); return err },
		"emptying one in a team with others":      func(db *gorm.DB) error { _, err := emptyAccount(db, noTeamHooks, tsAlice); return err },
		"emptying one alone in a team":            func(db *gorm.DB) error { _, err := emptyAccount(db, noTeamHooks, tsCarol); return err },
		"closing one kept, in a team with others": func(db *gorm.DB) error { return freeze(db, noTeamHooks, tsAlice) },
		"closing one kept, alone in a team":       func(db *gorm.DB) error { return freeze(db, noTeamHooks, tsErin) },
		"locking its rows": func(db *gorm.DB) error {
			return db.Transaction(func(tx *gorm.DB) error { return lockDeleted(tx, tsCarol) })
		},
		"erasing the address": func(db *gorm.DB) error {
			return db.Transaction(func(tx *gorm.DB) error { return eraseAddress(tx, "alice@x.io", teamT0) })
		},
	} {
		t.Run(what, func(t *testing.T) {
			forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
				seedAccounts(t, db)
				if err := markDeleted(db, tsCarol); err != nil {
					t.Fatal(err)
				}
				var seen, failAt atomic.Int64
				fail := func(tx *gorm.DB) {
					// A subquery is built by a dry run, not sent.
					if !tx.DryRun && seen.Add(1) == failAt.Load() {
						_ = tx.AddError(errTeamDB)
					}
				}
				cb := db.Callback()
				for _, err := range []error{
					cb.Create().Before("gorm:create").Register("test:nth", fail), cb.Update().Before("gorm:update").Register("test:nth", fail),
					cb.Delete().Before("gorm:delete").Register("test:nth", fail), cb.Query().Before("gorm:query").Register("test:nth", fail),
					cb.Raw().Before("gorm:raw").Register("test:nth", fail),
				} {
					if err != nil {
						t.Fatal(err)
					}
				}
				before, log := kept(db), activities(db, 1)
				n := int64(1)
				for ; ; n++ {
					failAt.Store(n)
					seen.Store(0)
					err := run(db)
					hit := seen.Load() >= n
					failAt.Store(0)
					if !hit {
						if err != nil {
							t.Errorf("with nothing failing: %v", err)
						}
						break
					}
					if !errors.Is(err, errTeamDB) {
						t.Fatalf("statement %d failing gave %v", n, err)
					}
					if kept(db) != before || !slices.Equal(activities(db, 1), log) {
						t.Fatalf("statement %d failing left a change behind", n)
					}
				}
				if n < 2 {
					t.Errorf("only %d statements were made", n-1)
				}
			})
		})
	}
	// An add-on's hook refusing does too.
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		seedAccounts(t, db)
		for _, hook := range []string{"MemberLeaving", "TeamDeleting"} {
			if _, err := deleteAccount(db, (&hookRecorder{fail: hook}).deps(), tsCarol); !errors.Is(err, errHookRefused) || teamVersion(db, 2) != 1 {
				t.Errorf("%s refusing gave %v, the team at version %d", hook, err, teamVersion(db, 2))
			}
		}
	})
}

// An account deleted before Teams heard of it: the address it answered at goes
// up to when it was deleted, and what is sent there since is another's.
func TestADeletedAccountsAddressGoesUpToItsDeletion(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		seedAccounts(t, db)
		const gone = int64(77)
		mail := "gone@x.io"
		before, since := invitation(8, mail, teamT0.Add(30*time.Minute)), invitation(9, mail, teamT0.Add(2*time.Hour))
		since.TeamID = 2 // a team has one open invitation to an address
		for _, row := range []any{&before, &since,
			&teammodel.TeamManagementActivity{ID: 30, TeamID: 1, ActorUserID: gone, Action: teammodel.TeamActivityInvitationDeclined, TargetEmail: &mail, Details: "{}", CreatedAt: teamT0}} {
			if err := db.Create(row).Error; err != nil {
				t.Fatal(err)
			}
		}
		// Cleared a day later, and again after that.
		for range 2 {
			if _, err := deleteAccount(db, noTeamHooks, gone); err != nil {
				t.Fatal(err)
			}
			var left []int64
			if err := db.Model(&teammodel.TeamInvitation{}).Where("email = ?", mail).Pluck("id", &left).Error; err != nil || !slices.Equal(left, []int64{9}) {
				t.Errorf("left invitations %v, %v, want the one sent since", left, err)
			}
			if n := countTeamRows(db, &teammodel.TeamManagementActivity{}, "target_email = ?", mail); n != 0 {
				t.Errorf("%d activities still name the address", n)
			}
		}
		got, err := r.DeletedAccounts(context.Background(), []int64{gone, tsBob})
		if err != nil || len(got) != 1 || !got[gone].Equal(teamT0.Add(time.Hour)) {
			t.Errorf("the deleted accounts are %v, %v", got, err)
		}
	})
}

// An account emptied stays in the teams it shares with others, which keep
// their version, what it did there and the invitations it sent. What it
// shared, chose and connected goes, and the log's lines that name those.
func TestEmptyAccountStaysInATeamWithOthers(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, _ *Repo) {
		seedAccounts(t, db)
		rec := &hookRecorder{}
		for _, when := range []string{"once", "again"} {
			got, err := emptyAccount(db, rec.deps(), tsAlice)
			if err != nil || len(got.Left)+len(got.Ended) != 0 || rec.took() != "" {
				t.Fatalf("%s: left %+v, %v", when, got, err)
			}
			if got, want := kept(db), "teams 3 members 5 shares 3 docs 1 choices 1 syncs 1 exclusions 2 invitations 5 skills 4"; got != want {
				t.Errorf("%s: kept %s\nwant %s", when, got, want)
			}
			want := []string{
				"team.created 10 {}", "member.invited 11 email:alice@x.io {}", "invitation.accepted 10 email:alice@x.io {}",
				`workspace.shared 11 {"workspaceName":"docs"}`, `teamSkill.created 10 {"skill":"deploy"}`,
			}
			if got := activities(db, 1); !slices.Equal(got, want) || teamVersion(db, 1) != 1 {
				t.Errorf("%s: the team is at version %d, its log reads\n%q\nwant\n%q", when, teamVersion(db, 1), got, want)
			}
		}
	})
}

// A team whose only member is emptied goes with all it holds, its
// invitations and its log; its files are kept track of. So does a membership
// whose team is gone. Nobody else's team changes.
func TestEmptyAccountEndsTheTeamItIsAloneIn(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		seedAccounts(t, db)
		rec, log := &hookRecorder{}, activities(db, 1)
		got, err := emptyAccount(db, rec.deps(), tsCarol)
		if err != nil || len(got.Left) != 0 || !slices.Equal(got.Ended, []int64{2}) {
			t.Fatalf("left %+v, %v", got, err)
		}
		if calls := rec.took(); !strings.HasPrefix(calls, "MemberLeaving 2 12 12") || !strings.Contains(calls, "TeamDeleting 2") {
			t.Errorf("ran the hooks %q", calls)
		}
		if got, want := kept(db), "teams 2 members 3 shares 4 docs 2 choices 2 syncs 2 exclusions 3 invitations 4 skills 3"; got != want {
			t.Errorf("kept %s\nwant %s", got, want)
		}
		if len(activities(db, 2)) != 0 || len(activities(db, 90)) != 0 || len(activities(db, 91)) != 1 || !slices.Equal(activities(db, 1), log) {
			t.Errorf("the logs read %q, %q, %q and %q", activities(db, 2), activities(db, 90), activities(db, 91), activities(db, 1))
		}
		if files, err := r.DeletedFiles(context.Background()); err != nil || !slices.Equal(files, []string{"t-600-skill"}) {
			t.Errorf("files to delete: %v, %v", files, err)
		}
		// Again finds nothing.
		before := kept(db)
		if got, err := emptyAccount(db, rec.deps(), tsCarol); err != nil || len(got.Left)+len(got.Ended) != 0 || kept(db) != before || rec.took() != "" {
			t.Errorf("again: %+v, %v", got, err)
		}
	})
}

// A team whose other member deleted their account ends with the two, though
// that member's rows go only after the emptying.
func TestEmptyAccountDoesNotCountADeletedMember(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, _ *Repo) {
		seedAccounts(t, db)
		if err := markDeleted(db, tsBob); err != nil {
			t.Fatal(err)
		}
		if got, err := emptyAccount(db, noTeamHooks, tsAlice); err != nil || !slices.Equal(got.Left, []int64{1}) || len(got.Ended) != 0 {
			t.Fatalf("left %+v, %v", got, err)
		}
		if got, err := deleteAccount(db, noTeamHooks, tsBob); err != nil || !slices.Contains(got.Ended, 1) {
			t.Errorf("then Bob left %+v, %v", got, err)
		}
		if n := countTeamRows(db, &teammodel.Team{}, "id = 1"); n != 0 {
			t.Error("the team has nobody left, and is still there")
		}
	})
}

// emptyAccount is the server's transaction emptying userID's account.
func emptyAccount(db *gorm.DB, deps Deps, userID int64) (AccountTeams, error) {
	var out AccountTeams
	err := db.Transaction(func(tx *gorm.DB) error {
		var err error
		out, err = New(nil, deps).EmptyAccount(tx, userID, teamT0.Add(25*time.Hour))
		return err
	})
	return out, err
}
