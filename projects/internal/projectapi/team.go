// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectapi

import (
	"github.com/gofiber/fiber/v3"

	"github.com/agentrq/agentrq-pro/projects/internal/projectmapper"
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
		ctx, cancel := h.newContext(c)
		defer cancel()
		key, err := h.projects.IssueKey(ctx, h.sessionUser(c), ids[0])
		return projectmapper.FromIssueKeyEntityToHTTPResponse(key), err
	})
}

func (h *handler) setIssueKey() fiber.Handler {
	return teamRoute(teamPathTeam, func(c fiber.Ctx, ids []int64) ([]byte, error) {
		asked, ok := projectmapper.FromHTTPRequestToIssueKey(c.Body())
		if !ok {
			return nil, errBadRequest
		}
		ctx, cancel := h.newContext(c)
		defer cancel()
		key, err := h.projects.SetIssueKey(ctx, h.sessionUser(c), ids[0], asked)
		return projectmapper.FromIssueKeyEntityToHTTPResponse(key), err
	})
}
