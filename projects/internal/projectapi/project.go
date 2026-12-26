// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectapi

import (
	"strconv"

	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmapper"
	"github.com/agentrq/agentrq-pro/projects/internal/projectview"
	"github.com/gofiber/fiber/v3"
	"github.com/mustafaturan/monoflake"
)

// registerProjectRoutes adds a team's projects, their milestones, links and
// workspaces (NOTES.md). A change sends the version of what
// it changes, in its body or as ?version= on a DELETE; a refusal answers as
// a team's does.
func (h *handler) registerProjectRoutes() {
	r := h.router.Group("/teams/:teamId/projects")
	r.Get("", h.searchProjects()).Name("project:list")
	r.Post("", h.createProject()).Name("project:create")
	r.Get("/:projectId", h.getProject()).Name("project:read")
	r.Patch("/:projectId", h.updateProject()).Name("project:update")
	r.Delete("/:projectId", h.deleteProject()).Name("project:delete")
	r.Post("/:projectId/milestones", h.createMilestone()).Name("project_milestone:create")
	r.Patch("/:projectId/milestones/:milestoneId", h.updateMilestone()).Name("project_milestone:update")
	r.Delete("/:projectId/milestones/:milestoneId", h.deleteMilestone()).Name("project_milestone:delete")
	r.Post("/:projectId/links", h.addProjectLink()).Name("project_link:create")
	r.Delete("/:projectId/links/:linkId", h.removeProjectLink()).Name("project_link:delete")
	r.Post("/:projectId/workspaces", h.addProjectWorkspace()).Name("project_workspace:create")
	r.Delete("/:projectId/workspaces/:workspaceId", h.removeProjectWorkspace()).Name("project_workspace:delete")
}

var (
	projectPath          = []string{"teamId", "projectId"}
	projectMilestonePath = []string{"teamId", "projectId", "milestoneId"}
	projectLinkPath      = []string{"teamId", "projectId", "linkId"}
	projectWorkspacePath = []string{"teamId", "projectId", "workspaceId"}
)

// projectRef is the project, or one of its parts, the path names, as the
// signed-in member; ?version= as a DELETE sends it.
func (h *handler) projectRef(c fiber.Ctx, ids []int64) projectentity.ProjectRef {
	ref := projectentity.ProjectRef{UserID: h.sessionUser(c), TeamID: ids[0], ProjectID: ids[1]}
	if len(ids) > 2 {
		ref.ID = ids[2]
	}
	ref.Version, _ = strconv.ParseInt(c.Query("version"), 10, 64)
	return ref
}

// created answers 201 with b, or the refusal.
func created(c fiber.Ctx, b []byte, err error) error {
	if err != nil {
		return teamError(c, err)
	}
	c.Set(_headerContentType, _mimeJSON)
	return c.Status(fiber.StatusCreated).Send(b)
}

func (h *handler) searchProjects() fiber.Handler {
	return teamRoute(teamPathTeam, func(c fiber.Ctx, ids []int64) ([]byte, error) {
		rq := projectmapper.FromHTTPRequestToSearchProjectsRequestEntity(func(k string) string { return c.Query(k) }, h.sessionUser(c), ids[0])
		if rq == nil {
			return nil, errBadRequest
		}
		ctx, cancel := newContext(c)
		defer cancel()
		page, err := h.projects.SearchProjects(ctx, *rq)
		return projectmapper.FromProjectPageEntityToHTTPResponse(page), err
	})
}

func (h *handler) getProject() fiber.Handler {
	return teamRoute(projectPath, func(c fiber.Ctx, ids []int64) ([]byte, error) {
		ctx, cancel := newContext(c)
		defer cancel()
		d, err := h.projects.GetProject(ctx, h.projectRef(c, ids))
		return projectmapper.FromProjectDetailEntityToHTTPResponse(d), err
	})
}

// projectFields reads a project's request body.
func projectFields(c fiber.Ctx) (projectview.ProjectRequest, *projectentity.ProjectFields, bool) {
	var rq projectview.ProjectRequest
	if !projectmapper.FromHTTPRequestToProjectRequestView(c.Body(), &rq) {
		return rq, nil, false
	}
	f := projectmapper.FromProjectRequestViewToProjectFieldsEntity(rq)
	return rq, f, f != nil
}

func (h *handler) createProject() fiber.Handler {
	return func(c fiber.Ctx) error {
		ids, ok := pathIDs(c, teamPathTeam...)
		rq, f, valid := projectFields(c)
		if !ok || !valid {
			return c.Status(fiber.StatusBadRequest).Send(_invalidPayload)
		}
		ctx, cancel := newContext(c)
		defer cancel()
		d, err := h.projects.CreateProject(ctx, projectentity.CreateProjectRequest{
			UserID: h.sessionUser(c), TeamID: ids[0], Fields: *f, IssueKey: rq.IssueKey,
		})
		return created(c, projectmapper.FromProjectDetailEntityToHTTPResponse(d), err)
	}
}

func (h *handler) updateProject() fiber.Handler {
	return teamRoute(projectPath, func(c fiber.Ctx, ids []int64) ([]byte, error) {
		rq, f, ok := projectFields(c)
		if !ok {
			return nil, errBadRequest
		}
		ctx, cancel := newContext(c)
		defer cancel()
		p, err := h.projects.UpdateProject(ctx, projectentity.UpdateProjectRequest{
			UserID: h.sessionUser(c), TeamID: ids[0], ProjectID: ids[1], Version: rq.Version, Fields: *f,
		})
		return projectmapper.FromProjectEntityToHTTPResponse(p), err
	})
}

func (h *handler) deleteProject() fiber.Handler {
	return teamRoute(projectPath, func(c fiber.Ctx, ids []int64) ([]byte, error) {
		ctx, cancel := newContext(c)
		defer cancel()
		return nil, h.projects.DeleteProject(ctx, h.projectRef(c, ids))
	})
}

// milestoneFields reads a milestone's request body.
func milestoneFields(c fiber.Ctx) (projectview.MilestoneRequest, bool) {
	var rq projectview.MilestoneRequest
	return rq, projectmapper.FromHTTPRequestToProjectRequestView(c.Body(), &rq)
}

func (h *handler) createMilestone() fiber.Handler {
	return func(c fiber.Ctx) error {
		ids, ok := pathIDs(c, projectPath...)
		rq, valid := milestoneFields(c)
		if !ok || !valid {
			return c.Status(fiber.StatusBadRequest).Send(_invalidPayload)
		}
		ctx, cancel := newContext(c)
		defer cancel()
		m, err := h.projects.CreateMilestone(ctx, h.projectRef(c, ids), projectmapper.FromMilestoneRequestViewToMilestoneFieldsEntity(rq))
		return created(c, projectmapper.FromProjectMilestoneEntityToHTTPResponse(m), err)
	}
}

func (h *handler) updateMilestone() fiber.Handler {
	return teamRoute(projectMilestonePath, func(c fiber.Ctx, ids []int64) ([]byte, error) {
		rq, ok := milestoneFields(c)
		if !ok {
			return nil, errBadRequest
		}
		ref := h.projectRef(c, ids)
		ref.Version = rq.Version
		ctx, cancel := newContext(c)
		defer cancel()
		m, err := h.projects.UpdateMilestone(ctx, ref, projectmapper.FromMilestoneRequestViewToMilestoneFieldsEntity(rq))
		return projectmapper.FromProjectMilestoneEntityToHTTPResponse(m), err
	})
}

func (h *handler) deleteMilestone() fiber.Handler {
	return teamRoute(projectMilestonePath, func(c fiber.Ctx, ids []int64) ([]byte, error) {
		ctx, cancel := newContext(c)
		defer cancel()
		return nil, h.projects.DeleteMilestone(ctx, h.projectRef(c, ids))
	})
}

func (h *handler) addProjectLink() fiber.Handler {
	return func(c fiber.Ctx) error {
		ids, ok := pathIDs(c, projectPath...)
		var v projectview.ProjectLinkRequest
		if !ok || !projectmapper.FromHTTPRequestToProjectRequestView(c.Body(), &v) {
			return c.Status(fiber.StatusBadRequest).Send(_invalidPayload)
		}
		rq := projectmapper.FromProjectLinkRequestViewToAddProjectLinkRequestEntity(v, h.projectRef(c, ids))
		if rq == nil {
			return c.Status(fiber.StatusBadRequest).Send(_invalidPayload)
		}
		ctx, cancel := newContext(c)
		defer cancel()
		l, err := h.projects.AddLink(ctx, *rq)
		return created(c, projectmapper.FromProjectLinkEntityToHTTPResponse(l), err)
	}
}

func (h *handler) removeProjectLink() fiber.Handler {
	return teamRoute(projectLinkPath, func(c fiber.Ctx, ids []int64) ([]byte, error) {
		ctx, cancel := newContext(c)
		defer cancel()
		return nil, h.projects.RemoveLink(ctx, h.projectRef(c, ids))
	})
}

func (h *handler) addProjectWorkspace() fiber.Handler {
	return func(c fiber.Ctx) error {
		ids, ok := pathIDs(c, projectPath...)
		var v projectview.ProjectWorkspaceRequest
		if !ok || !projectmapper.FromHTTPRequestToProjectRequestView(c.Body(), &v) {
			return c.Status(fiber.StatusBadRequest).Send(_invalidPayload)
		}
		ref := h.projectRef(c, ids)
		if ref.ID = monoflake.IDFromBase62(v.WorkspaceID).Int64(); ref.ID == 0 {
			return c.Status(fiber.StatusBadRequest).Send(_invalidPayload)
		}
		ctx, cancel := newContext(c)
		defer cancel()
		w, err := h.projects.AddWorkspace(ctx, ref)
		return created(c, projectmapper.FromProjectWorkspaceEntityToHTTPResponse(w), err)
	}
}

func (h *handler) removeProjectWorkspace() fiber.Handler {
	return teamRoute(projectWorkspacePath, func(c fiber.Ctx, ids []int64) ([]byte, error) {
		ctx, cancel := newContext(c)
		defer cancel()
		return nil, h.projects.RemoveWorkspace(ctx, h.projectRef(c, ids))
	})
}
