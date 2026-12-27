// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamapi

import (
	"net/url"

	"github.com/gofiber/fiber/v3"

	"github.com/agentrq/agentrq-pro/teams/teammapper"
)

// registerTeamViewRoutes adds team mode: a team's shared work, read-only,
// and the two writes it allows. Each answers 404 to anyone not in the
// team, and for anything in a workspace the team no longer reads.
func (h *handler) registerTeamViewRoutes(router fiber.Router) {
	r := router.Group("/teams/:teamId")
	r.Get("/workspaces", h.listTeamWorkspaces()).Name("team_workspace:list")
	r.Get("/tasks", h.listTeamTasks()).Name("team_task:list")
	r.Get("/analytics", h.getTeamStats()).Name("team_stats:read")
	r.Get("/tasks/:taskId", h.getTeamTask()).Name("team_task:read")
	r.Get("/tasks/:taskId/attachments/:attachmentId", h.getTeamAttachment()).Name("team_task_attachment:read")
	r.Post("/tasks/:taskId/clone", h.cloneTeamTask()).Name("team_task:clone")
	r.Get("/pano", h.listTeamPanoDocs()).Name("team_pano:list")
	r.Get("/pano/:docId", h.getTeamPanoDoc()).Name("team_pano:read")
	r.Get("/pano/:docId/files/:fileId", h.getTeamPanoFile()).Name("team_pano_file:read")
	router.Get("/workspaces/:id/teammate-memories", h.listTeammateMemories()).Name("workspace_teammate_memory:list")
	router.Put("/workspaces/:id/teammate-memories/:userId", h.setTeammateMemory()).Name("workspace_teammate_memory:update")
	router.Get("/workspaces/:id/teammate-memories/:teammateWorkspaceId/memories", h.listTeammateMemoryNames()).Name("workspace_teammate_memory:list")
	router.Get("/workspaces/:id/teammate-memories/:teammateWorkspaceId/memories/:name", h.getTeammateMemory()).Name("workspace_teammate_memory:read")
}

var (
	teamPathTask     = []string{"teamId", "taskId"}
	teamPathPanoDoc  = []string{"teamId", "docId"}
	teamPathPanoFile = []string{"teamId", "docId", "fileId"}
)

func (h *handler) listTeamWorkspaces() fiber.Handler {
	return teamRoute(teamPathTeam, func(c fiber.Ctx, ids []int64) ([]byte, error) {
		ctx, cancel := h.p.Request(c)
		defer cancel()
		ws, err := h.p.Teams.ListTeamWorkspaces(ctx, h.userID(c), ids[0])
		return FromTeamWorkspaceEntitiesToHTTPResponse(ws), err
	})
}

func (h *handler) listTeamTasks() fiber.Handler {
	return teamRoute(teamPathTeam, func(c fiber.Ctx, ids []int64) ([]byte, error) {
		rq, ok := teammapper.FromQueryToTeamTasksRequestEntity(c, h.userID(c), ids[0])
		if !ok {
			return nil, errBadRequest
		}
		ctx, cancel := h.p.Request(c)
		defer cancel()
		tasks, err := h.p.View.ListTasks(ctx, rq)
		return FromTeamTaskEntitiesToHTTPResponse(tasks, ids[0]), err
	})
}

// getTeamStats is a workspace's analytics, in its shape, summed over the
// team's workspaces or over the team workspace ?workspace= names.
func (h *handler) getTeamStats() fiber.Handler {
	return teamRoute(teamPathTeam, func(c fiber.Ctx, ids []int64) ([]byte, error) {
		ctx, cancel := h.p.Request(c)
		defer cancel()
		rs, err := h.p.View.GetStats(ctx, teammapper.FromQueryToTeamStatsRequestEntity(c, h.userID(c), ids[0]))
		// The body is a workspace's analytics, so the same panels draw both.
		return rs, err
	})
}

func (h *handler) getTeamTask() fiber.Handler {
	return teamRoute(teamPathTask, func(c fiber.Ctx, ids []int64) ([]byte, error) {
		ctx, cancel := h.p.Request(c)
		defer cancel()
		d, err := h.p.View.GetTask(ctx, h.userID(c), ids[0], ids[1])
		return FromTeamTaskDetailEntityToHTTPResponse(d, ids[0]), err
	})
}

// getTeamAttachment serves a file of a teammate's task as the owner's own
// route does.
func (h *handler) getTeamAttachment() fiber.Handler {
	return func(c fiber.Ctx) error {
		ids, ok := pathIDs(c, teamPathTask...)
		if !ok || c.Params("attachmentId") == "" {
			return c.Status(fiber.StatusBadRequest).Send(_invalidPayload)
		}
		ctx, cancel := h.p.Request(c)
		defer cancel()
		res, err := h.p.View.GetAttachment(ctx, h.userID(c), ids[0], ids[1], c.Params("attachmentId"))
		if err != nil {
			return teamError(c, err)
		}
		return h.p.SendFile(c, res)
	}
}

func (h *handler) cloneTeamTask() fiber.Handler {
	return func(c fiber.Ctx) error {
		ids, ok := pathIDs(c, teamPathTask...)
		var rq CloneTeamTaskRequest
		if !ok || body(c, &rq) != nil {
			return c.Status(fiber.StatusBadRequest).Send(_invalidPayload)
		}
		req, ok := teammapper.FromViewToCloneTeamTaskRequestEntity(h.userID(c), ids[0], ids[1], rq.WorkspaceID, rq.Assignee)
		if !ok {
			return c.Status(fiber.StatusBadRequest).Send(_invalidPayload)
		}
		ctx, cancel := h.p.Request(c)
		defer cancel()
		rs, err := h.p.View.CloneTask(ctx, req)
		if err != nil {
			return teamError(c, err)
		}
		c.Set(_headerContentType, _mimeJSON)
		return c.Status(fiber.StatusCreated).Send(rs.Body)
	}
}

var (
	teamPathTeammate          = []string{"id", "userId"}
	teamPathTeammateWorkspace = []string{"id", "teammateWorkspaceId"}
)

func (h *handler) listTeammateMemories() fiber.Handler {
	return teamRoute(teamPathWorkspace, func(c fiber.Ctx, ids []int64) ([]byte, error) {
		ctx, cancel := h.p.Request(c)
		defer cancel()
		ms, err := h.p.View.ListTeammateMemories(ctx, h.userID(c), ids[0])
		return FromTeammateMemoryEntitiesToHTTPResponse(ms), err
	})
}

func (h *handler) setTeammateMemory() fiber.Handler {
	return teamRoute(teamPathTeammate, func(c fiber.Ctx, ids []int64) ([]byte, error) {
		var rq SetTeammateMemoryRequest
		if err := body(c, &rq); err != nil || rq.Included == nil {
			return nil, errBadRequest
		}
		ctx, cancel := h.p.Request(c)
		defer cancel()
		m, err := h.p.View.SetTeammateMemory(ctx, h.userID(c), ids[0], ids[1], *rq.Included)
		return FromTeammateMemoryEntityToHTTPResponse(m), err
	})
}

func (h *handler) listTeammateMemoryNames() fiber.Handler {
	return teamRoute(teamPathTeammateWorkspace, func(c fiber.Ctx, ids []int64) ([]byte, error) {
		ctx, cancel := h.p.Request(c)
		defer cancel()
		// The body is the owner's memory list, as their own route answers it.
		return h.p.View.ListTeammateMemoryNames(ctx, h.userID(c), ids[0], ids[1])
	})
}

func (h *handler) getTeammateMemory() fiber.Handler {
	return teamRoute(teamPathTeammateWorkspace, func(c fiber.Ctx, ids []int64) ([]byte, error) {
		name, err := url.PathUnescape(c.Params("name"))
		if err != nil {
			return nil, errBadRequest
		}
		ctx, cancel := h.p.Request(c)
		defer cancel()
		return h.p.View.GetTeammateMemory(ctx, h.userID(c), ids[0], ids[1], name)
	})
}

func (h *handler) listTeamPanoDocs() fiber.Handler {
	return teamRoute(teamPathTeam, func(c fiber.Ctx, ids []int64) ([]byte, error) {
		ctx, cancel := h.p.Request(c)
		defer cancel()
		docs, err := h.p.View.ListPanoDocs(ctx, h.userID(c), ids[0])
		return FromTeamPanoDocEntitiesToHTTPResponse(docs), err
	})
}

func (h *handler) getTeamPanoDoc() fiber.Handler {
	return teamRoute(teamPathPanoDoc, func(c fiber.Ctx, ids []int64) ([]byte, error) {
		ctx, cancel := h.p.Request(c)
		defer cancel()
		doc, err := h.p.View.GetPanoDoc(ctx, h.userID(c), ids[0], ids[1])
		return FromTeamPanoDocBodyToHTTPResponse(doc), err
	})
}

// getTeamPanoFile serves a shared doc's file, sandboxed as a task's
// attachment is.
func (h *handler) getTeamPanoFile() fiber.Handler {
	return func(c fiber.Ctx) error {
		ids, ok := pathIDs(c, teamPathPanoFile...)
		if !ok {
			return c.Status(fiber.StatusBadRequest).Send(_invalidPayload)
		}
		ctx, cancel := h.p.Request(c)
		defer cancel()
		res, err := h.p.View.GetPanoFile(ctx, h.userID(c), ids[0], ids[1], ids[2])
		if err != nil {
			return teamError(c, err)
		}
		return h.p.SendFile(c, res)
	}
}
