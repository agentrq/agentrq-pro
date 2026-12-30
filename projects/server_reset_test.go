// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projects

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/internal/accountid/accountidtest"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq-pro/teams"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/addon/servertest"
)

// A workspace works on its project when its id is reset, whatever Projects
// was then: on, off or not linked.
func TestServer_AWorkspaceStaysOnItsProjectAtItsNewID(t *testing.T) {
	const alice, workspace = int64(482467435371298817), int64(100)
	fakeCover(t)
	licensed := AddOn
	licensed.Build = func(h addon.Host) (addon.Parts, error) {
		h.LicenseEdition, h.LicenseKey, h.LicenseNames = "commercial", "good", []string{"agentrq.example"}
		return AddOn.Build(h)
	}
	// Teams without its license, which only its own tests can stand in for:
	// its tables, its hook, and its start's move of its own rows.
	team := teams.AddOn
	team.Build = func(h addon.Host) (addon.Parts, error) {
		return addon.Parts{Start: func(ctx context.Context) error {
			resets, err := h.WorkspaceIDResets(ctx, time.Time{})
			for _, r := range resets {
				if err == nil {
					err = teams.AddOn.Hooks.WorkspaceIDReset(h.DB(ctx), r.UserID, r.OldID, r.NewID)
				}
			}
			return err
		}}, nil
	}
	accountidtest.WorkspaceReset{
		AddOns: []addon.AddOn{team, licensed}, User: alice, Workspace: workspace,
		Before: func(t *testing.T, s *servertest.Server) {
			s.AddUser(alice, "Alice")
			s.AddWorkspace(workspace, alice, "alpha")
			for _, row := range []any{
				&teammodel.Team{ID: 10, Name: "core", Version: 1}, &teammodel.TeamMember{ID: 1, TeamID: 10, UserID: alice},
				&teammodel.TeamWorkspace{ID: 50, TeamID: 10, Name: "alpha", NameKey: "alpha", Version: 1},
				&teammodel.WorkspaceShare{ID: 1, TeamID: 10, WorkspaceID: workspace, UserID: alice, TeamWorkspaceID: 50},
				&projectmodel.TeamKey{TeamID: 10, IssueKey: "ENG"},
				&projectmodel.Project{ID: 20, TeamID: 10, Name: "Launch", NameKey: "launch", Status: projectmodel.ProjectStatusOngoing, CreatedByUserID: alice, CreatedByWorkspaceID: workspace, Version: 1},
				&projectmodel.ProjectWorkspace{ID: 1, TeamID: 10, ProjectID: 20, WorkspaceID: workspace, UserID: alice},
			} {
				if err := s.DB().Create(row).Error; err != nil {
					t.Fatal(err)
				}
			}
		},
		After: func(t *testing.T, s *servertest.Server, now int64) {
			code, body := s.Call(alice, "GET", "/teams/"+b62(10)+"/projects/"+b62(20), "")
			if code != http.StatusOK || !strings.Contains(body, `"`+b62(now)+`"`) || strings.Contains(body, `"`+b62(workspace)+`"`) {
				t.Errorf("the project reads %d %s", code, body)
			}
			var by int64
			if err := s.DB().Model(&projectmodel.Project{}).Pluck("created_by_workspace_id", &by).Error; err != nil || by != now {
				t.Errorf("the project was made by the agent of %d (%v), want %d", by, err, now)
			}
		},
	}.OnEveryServer(t)
}
