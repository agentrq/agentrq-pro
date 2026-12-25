// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teams

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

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
			s.AddUser(rootWas, "Root")
			s.AddUser(bob, "Bob")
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
