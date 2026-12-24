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
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/teams/teammodel"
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

// A deletion that fails fails the server's transaction, which tries again,
// and leaves nothing in the trail.
func TestAccountDeletedFails(t *testing.T) {
	db := teamDB(t)
	down := errors.New("database unavailable")
	if err := db.Callback().Query().Before("gorm:query").Register("test:fail", func(tx *gorm.DB) { _ = tx.AddError(down) }); err != nil {
		t.Fatal(err)
	}
	if err := AddOn.Hooks.AccountDeleted(db.WithContext(context.Background()), alice, time.Now()); !errors.Is(err, down) {
		t.Errorf("AccountDeleted = %v", err)
	}
}
