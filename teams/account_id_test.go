// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teams

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/internal/accountid"
	"github.com/agentrq/agentrq-pro/internal/accountid/accountidtest"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/addon/servertest"
)

// The server's root, before its account is reset and since.
const rootWas, root = int64(482467435371298900), int64(1)

// licensedAddOn is Teams as a licensed server builds it.
func licensedAddOn() addon.AddOn {
	a := AddOn
	a.Build = func(h addon.Host) (addon.Parts, error) {
		h.LicenseEdition, h.LicenseKey, h.LicenseNames = "commercial", "good", []string{"agentrq.example"}
		return AddOn.Build(h)
	}
	return a
}

// Once the server resets root's id, root sees its teams, members, shares,
// invitations and log as before, and can change them, whatever Teams was at
// the reset: on, off, without a license or not linked. Bob, in the team too,
// sees the same as before.
func TestServer_RootKeepsItsTeamsAtItsNewID(t *testing.T) {
	workspace, email := int64(100), "carol@example.com"
	accountidtest.Reset{
		AddOn: licensedAddOn(), Root: rootWas,
		Before: func(t *testing.T, s *servertest.Server, _ string) {
			accountidtest.AddUser(t, s, rootWas, "Root")
			accountidtest.AddUser(t, s, bob, "Bob")
			s.AddWorkspace(workspace, rootWas, "roots")
			s.AddWorkspace(theirs, bob, "theirs")
			now := time.Now()
			w := workspace
			for _, row := range []any{
				&teammodel.Team{ID: core, Name: "core", Version: 1, CreatedAt: now},
				&teammodel.TeamMember{ID: 1, TeamID: core, UserID: rootWas, CreatedAt: now},
				&teammodel.TeamMember{ID: 2, TeamID: core, UserID: bob, CreatedAt: now},
				&teammodel.TeamWorkspace{ID: backend, TeamID: core, Name: "backend", NameKey: "backend", Version: 1},
				&teammodel.WorkspaceShare{ID: 1, TeamID: core, WorkspaceID: workspace, UserID: rootWas, TeamWorkspaceID: backend},
				&teammodel.WorkspaceShare{ID: 2, TeamID: core, WorkspaceID: theirs, UserID: bob, TeamWorkspaceID: backend},
				&teammodel.TeamInvitation{ID: 1, TeamID: core, Email: email, InvitedBy: rootWas, TokenHash: strings.Repeat("a", 64), ExpiresAt: now.Add(time.Hour), CreatedAt: now},
				&teammodel.TeamManagementActivity{ID: 1, TeamID: core, ActorUserID: rootWas, Action: teammodel.TeamActivityTeamCreated, Details: "{}", CreatedAt: now},
				&teammodel.TeamManagementActivity{ID: 2, TeamID: core, ActorUserID: rootWas, Action: teammodel.TeamActivityWorkspaceShared, TargetWorkspaceID: &w, Details: "{}", CreatedAt: now},
			} {
				if err := s.DB().Create(row).Error; err != nil {
					t.Fatal(err)
				}
			}
		},
		After: func(t *testing.T, sv *servertest.Server) {
			s := &served{Server: sv, t: t, db: sv.DB()}
			for _, member := range []int64{root, bob} {
				if got := each(s.ok(member, "GET", "/teams", ""), "name", "teams"); !slices.Equal(got, []string{"core"}) {
					t.Errorf("%d's teams are %q", member, got)
				}
			}
			// A session from before the reset is root's still.
			if got := each(s.ok(rootWas, "GET", "/teams", ""), "name", "teams"); !slices.Equal(got, []string{"core"}) {
				t.Errorf("signed in before the reset, root's teams are %q", got)
			}
			members := each(s.ok(root, "GET", teamPath("/members"), ""), "userId", "members")
			slices.Sort(members)
			want := []string{b62(root), b62(bob)}
			if slices.Sort(want); !slices.Equal(members, want) {
				t.Errorf("the members are %q, want %q", members, want)
			}
			if got := fmt.Sprint(s.ok(bob, "GET", teamPath("/activities"), "")); strings.Contains(got, b62(rootWas)) || strings.Count(got, "userId:"+b62(root)+"]") != 2 {
				t.Errorf("the log reads %s", got)
			}
			// Each change is the team's next version.
			s.ok(root, "PATCH", teamPath(""), `{"name":"renamed","version":1}`)
			s.ok(root, "DELETE", teamPath("/invitations/"+b62(1)+"?version=2"), "")
			s.ok(root, "PUT", "/workspaces/"+b62(workspace)+"/shares/"+b62(core), `{"version":3,"memory":false}`)
			s.ok(root, "DELETE", "/workspaces/"+b62(workspace)+"/shares/"+b62(core)+"?version=4", "")
			s.ok(root, "DELETE", teamPath("/members/"+b62(bob)+"?version=5"), "")
			s.ok(root, "DELETE", teamPath("?version=6"), "")
		},
	}.OnEveryServer(t)
}

// Built, Teams has moved its rows by the account id resets, before it starts
// and an event reaches an add-on on it; and those add-ons' rows with them, or
// neither: one that is off is not built, and a team's later changes find its
// rows by the id root has now.
func TestBuildMovesTheAddOnsOnTeams(t *testing.T) {
	added.mu.Lock()
	saved := added.all
	added.all = nil
	added.mu.Unlock()
	t.Cleanup(func() {
		added.mu.Lock()
		added.all = saved
		added.mu.Unlock()
		built.Store(false)
	})
	built.Store(false)
	db := teamDB(t)
	if err := db.Create(&teammodel.TeamMember{ID: 1, TeamID: 1, UserID: 42}).Error; err != nil {
		t.Fatal(err)
	}
	var refuse error
	var heard []string
	AddHooks(Hooks{})
	AddHooks(Hooks{AccountIDReset: func(tx *gorm.DB, oldID, newID int64) error {
		var member int64
		err := tx.Model(&teammodel.TeamMember{}).Pluck("user_id", &member).Error
		heard = append(heard, fmt.Sprint(oldID, newID, member))
		return errors.Join(err, refuse)
	}})
	h, _ := testHost(db, yamlConfig{yaml: "teams:\n  enabled: true\n"})
	h.AccountIDResets = func(context.Context, time.Time) ([]addon.AccountIDReset, error) {
		return []addon.AccountIDReset{{OldID: 42, NewID: 1}}, nil
	}
	for _, c := range []struct {
		refuse error
		want   int64
	}{{errors.New("refused"), 42}, {nil, 1}} {
		refuse, heard = c.refuse, nil
		_, err := build(h)
		var member int64
		if e := db.Model(&teammodel.TeamMember{}).Pluck("user_id", &member).Error; e != nil {
			t.Fatal(e)
		}
		if !errors.Is(err, c.refuse) || Built() != (c.refuse == nil) || member != c.want || !slices.Equal(heard, []string{"42 1 1"}) {
			t.Errorf("refused with %v: build = %v, the member is %d, and the add-on heard %q", c.refuse, err, member, heard)
		}
	}

	// Teams' own rows failing, the add-ons' are not asked for.
	heard = nil
	if err := db.Migrator().DropTable(&teammodel.TeamMember{}); err != nil {
		t.Fatal(err)
	}
	if _, err := build(h); !errors.Is(err, accountid.ErrMoveRows) || len(heard) != 0 {
		t.Errorf("without its members build = %v, and the add-on heard %q", err, heard)
	}
}
