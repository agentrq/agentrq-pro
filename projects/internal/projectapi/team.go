// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectapi

import (
	"encoding/json"

	"github.com/gofiber/fiber/v3"

	"github.com/agentrq/agentrq-pro/projects/internal/projectview"
)

// registerTeamRoutes adds a team's issue key, which its issues are named
// by: "" until a member sets it, then set for good. A team the caller is
// not in is not found.
func (h *handler) registerTeamRoutes() {
	h.router.Get("/teams/:teamId/issue-key", h.getIssueKey()).Name("team_issue_key:read")
	h.router.Put("/teams/:teamId/issue-key", h.setIssueKey()).Name("team_issue_key:update")
}

func (h *handler) getIssueKey() fiber.Handler {
	return teamRoute(teamPathTeam, func(c fiber.Ctx, ids []int64) ([]byte, error) {
		ctx, cancel := newContext(c)
		defer cancel()
		key, err := h.projects.IssueKey(ctx, h.sessionUser(c), ids[0])
		b, _ := json.Marshal(projectview.IssueKeyResponse{IssueKey: key})
		return b, err
	})
}

func (h *handler) setIssueKey() fiber.Handler {
	return teamRoute(teamPathTeam, func(c fiber.Ctx, ids []int64) ([]byte, error) {
		var rq projectview.SetIssueKeyRequest
		if json.Unmarshal(c.Body(), &rq) != nil {
			return nil, errBadRequest
		}
		ctx, cancel := newContext(c)
		defer cancel()
		key, err := h.projects.SetIssueKey(ctx, h.sessionUser(c), ids[0], rq.IssueKey)
		b, _ := json.Marshal(projectview.IssueKeyResponse{IssueKey: key})
		return b, err
	})
}
