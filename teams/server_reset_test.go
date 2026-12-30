// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teams

import (
	"net/http"
	"strings"
	"testing"

	"github.com/agentrq/agentrq-pro/internal/accountid/accountidtest"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/addon/servertest"
)

// A workspace stays shared with its team when its id is reset, whatever
// Teams was then: on, off or not linked.
func TestServer_AWorkspaceStaysSharedAtItsNewID(t *testing.T) {
	licensed := AddOn
	licensed.Build = func(h addon.Host) (addon.Parts, error) {
		h.LicenseEdition, h.LicenseKey, h.LicenseNames = "commercial", "good", []string{"agentrq.example"}
		return AddOn.Build(h)
	}
	accountidtest.WorkspaceReset{
		AddOns: []addon.AddOn{licensed}, User: alice, Workspace: alpha,
		Before: func(t *testing.T, s *servertest.Server) {
			s.AddUser(alice, "Alice")
			s.AddUser(bob, "Bob")
			s.AddWorkspace(alpha, alice, "alpha")
			for _, row := range []any{
				&teammodel.Team{ID: core, Name: "core", Version: 1},
				&teammodel.TeamMember{ID: 1, TeamID: core, UserID: alice}, &teammodel.TeamMember{ID: 2, TeamID: core, UserID: bob},
				&teammodel.TeamWorkspace{ID: backend, TeamID: core, Name: "backend", NameKey: "backend", Version: 1},
				&teammodel.WorkspaceShare{ID: 1, TeamID: core, WorkspaceID: alpha, UserID: alice, TeamWorkspaceID: backend},
			} {
				if err := s.DB().Create(row).Error; err != nil {
					t.Fatal(err)
				}
			}
		},
		After: func(t *testing.T, s *servertest.Server, now int64) {
			code, body := s.Call(bob, "GET", "/teams/"+b62(core)+"/workspaces", "")
			if code != http.StatusOK || !strings.Contains(body, `"`+b62(now)+`"`) || strings.Contains(body, `"`+b62(alpha)+`"`) {
				t.Errorf("Bob's team has the workspaces %d %s", code, body)
			}
		},
	}.OnEveryServer(t)
}
