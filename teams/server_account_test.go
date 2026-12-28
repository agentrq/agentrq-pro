// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teams

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq-pro/teams/teamrepo"
	"github.com/agentrq/agentrq/backend/addon"
)

// deleteAccount has user delete their account, as its page does, and waits
// until the server has deleted the rest behind the answer.
func (s *served) deleteAccount(user int64) {
	s.t.Helper()
	if status, body := s.Call(user, "DELETE", "/account", `{"confirmation":"DELETE ALL MY DATA"}`); status != http.StatusNoContent {
		s.t.Fatalf("deleting the account answered %d %s", status, body)
	}
	waitFor(s.t, func() bool {
		var left int64
		s.db.Model(&teammodel.TeamMember{}).Where("user_id = ?", user).Count(&left)
		return left == 0
	})
}

// A person deleting their account leaves the team to the others, who see
// neither them nor their workspaces; the last one's takes the team, its
// skills' files too. Each team left is in the audit trail.
func TestServer_DeletingAnAccount(t *testing.T) {
	s := serve(t, serving{})
	s.save(theirs, "skill://deploy", md("deploy", "About deploy."), 0)
	s.wantBlobs("before", 1, 0)

	mail := "alice@example.com"
	s.rows(&teammodel.TeamInvitation{ID: 1, TeamID: ops, Email: mail, InvitedBy: dave, TokenHash: "h", ExpiresAt: time.Now().Add(time.Hour), CreatedAt: time.Now()},
		&teammodel.TeamManagementActivity{ID: 1000, TeamID: ops, ActorUserID: dave, Action: teammodel.TeamActivityMemberInvited, TargetEmail: &mail, Details: "{}"})
	s.deleteAccount(alice)
	var invited, named int64
	s.db.Model(&teammodel.TeamInvitation{}).Where("email = ?", mail).Count(&invited)
	s.db.Model(&teammodel.TeamManagementActivity{}).Where("target_email = ?", mail).Count(&named)
	if invited+named != 0 {
		t.Errorf("%d invitations and %d activities still hold the address", invited, named)
	}
	if got := quoted(s.ok(bob, "GET", teamPath("/members"), "")); strings.Contains(got, b62(alice)) || !strings.Contains(got, b62(bob)) {
		t.Errorf("the members are %s", got)
	}
	s.wantTrail("team.leave", alice, core)
	s.wantBlobs("with Bob still in it", 1, 0)

	s.deleteAccount(bob)
	s.wantTrail("team.delete", bob, core)
	waitFor(t, func() bool { team, _ := s.blobs(); return len(team) == 0 })
	var teams []int64
	s.db.Model(&teammodel.Team{}).Pluck("id", &teams)
	if !slices.Equal(teams, []int64{ops}) {
		t.Errorf("the teams left are %v, want ops alone", teams)
	}
}

// Emptying an account ends the team its person was alone in, with its open
// invitation and its skills' files, and leaves them in the team they share,
// which keeps its own.
func TestServer_EmptyingAnAccount(t *testing.T) {
	var host addon.Host
	s := serve(t, serving{host: func(h *addon.Host) { host = *h }})
	s.rows(&teammodel.TeamInvitation{ID: 1, TeamID: ops, Email: "erin@example.com", InvitedBy: dave, TokenHash: "h", ExpiresAt: time.Now().Add(time.Hour), CreatedAt: time.Now()},
		&teammodel.WorkspaceShare{ID: 4, TeamID: ops, WorkspaceID: daves, UserID: dave, TeamWorkspaceID: infra})
	s.save(alpha, "skill://deploy", md("deploy", "About deploy."), 0)
	s.save(daves, "skill://build", md("build", "About build."), 0)
	s.wantBlobs("before", 2, 0)

	for _, who := range []int64{alice, dave} {
		if err := host.EmptyAccount(context.Background(), who, func(*gorm.DB) error { return nil }); err != nil {
			t.Fatal(err)
		}
	}
	s.wantTrail("team.delete", dave, ops)
	waitFor(t, func() bool { team, _ := s.blobs(); return len(team) == 1 })
	var teams, members, shared []int64
	s.db.Model(&teammodel.Team{}).Pluck("id", &teams)
	s.db.Model(&teammodel.TeamMember{}).Order("user_id").Pluck("user_id", &members)
	s.db.Model(&teammodel.WorkspaceShare{}).Pluck("workspace_id", &shared)
	var invited int64
	s.db.Model(&teammodel.TeamInvitation{}).Count(&invited)
	if !slices.Equal(teams, []int64{core}) || !slices.Equal(members, []int64{alice, bob}) || !slices.Equal(shared, []int64{theirs}) || invited != 0 {
		t.Errorf("teams %v, members %v, shared workspaces %v, %d invitations", teams, members, shared, invited)
	}
	if got := quoted(s.ok(alice, "GET", teamPath("/members"), "")); !strings.Contains(got, b62(alice)) || !strings.Contains(got, b62(bob)) {
		t.Errorf("Alice is told the members are %s", got)
	}
	if s.teamSkill("deploy") == nil {
		t.Error("the team lost a skill Alice's agent saved for it")
	}
}

// Somebody who joins the team just as its only member's account is emptied
// keeps it: the emptying counts the members again. Only Postgres lets the two
// overlap.
func TestServer_JoiningATeamWhileItsMemberIsEmptied(t *testing.T) {
	var host addon.Host
	s := serve(t, serving{host: func(h *addon.Host) { host = *h }})
	if s.db.Name() != "postgres" {
		t.Skip("SQLite takes one change at a time")
	}
	now := time.Now()
	s.rows(&teammodel.TeamInvitation{ID: 1, TeamID: ops, Email: "bob@example.com", InvitedBy: dave, TokenHash: "h", ExpiresAt: now.Add(time.Hour), CreatedAt: now})
	var started atomic.Bool // joining asks about members too
	joined := errors.New("nobody joined")
	s.FailDB(func(op string, tx *gorm.DB) error {
		// The first the emptying asks about its teams, its one moment taken.
		if op == "query" && tx.Statement.Table == "addon_teams_members" && started.CompareAndSwap(false, true) {
			joined = teamrepo.New(host.DB, hookDeps(nil)).AcceptTeamInvitation(context.Background(), 1,
				teammodel.TeamMember{ID: 4, TeamID: ops, UserID: bob, CreatedAt: now, UpdatedAt: now}, now, 0, teammodel.TeamManagementActivity{ID: 1000, Details: "{}", CreatedAt: now})
		}
		return nil
	})
	err := host.EmptyAccount(context.Background(), dave, func(*gorm.DB) error { return nil })
	s.FailDB(nil)
	if err := errors.Join(err, joined); err != nil {
		t.Fatal(err)
	}
	var members []int64
	s.db.Model(&teammodel.TeamMember{}).Where("team_id = ?", ops).Order("user_id").Pluck("user_id", &members)
	if !slices.Equal(members, []int64{bob, dave}) {
		t.Errorf("the team's members are %v, want Bob and Dave", members)
	}
}

// wantTrail waits for the audit line of action, by the server, on user and
// team.
func (s *served) wantTrail(action string, user, team int64) {
	s.t.Helper()
	waitFor(s.t, func() bool {
		return slices.ContainsFunc(s.Log(), func(l map[string]any) bool {
			return l["audit"] == float64(1) && l["action"] == action && l["outcome"] == "success" && l["user_id"] == b62(user) && l["team_id"] == b62(team)
		})
	})
}

// A deletion or emptying that fails fails the server's transaction, which tries again,
// and leaves nothing in the trail.
func TestAccountDeletedFails(t *testing.T) {
	db := teamDB(t)
	down := errors.New("database unavailable")
	if err := db.Callback().Query().Before("gorm:query").Register("test:fail", func(tx *gorm.DB) { _ = tx.AddError(down) }); err != nil {
		t.Fatal(err)
	}
	for name, hook := range map[string]func(*gorm.DB, int64, time.Time) error{"AccountDeleted": AddOn.Hooks.AccountDeleted, "AccountEmptied": AddOn.Hooks.AccountEmptied} {
		if err := hook(db.WithContext(context.Background()), alice, time.Now()); !errors.Is(err, down) {
			t.Errorf("%s = %v", name, err)
		}
	}
}
