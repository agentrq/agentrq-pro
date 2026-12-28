// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectmcp

import (
	"context"
	"errors"
	"fmt"

	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmapper"
	"github.com/agentrq/agentrq-pro/projects/internal/projectview"
	"github.com/agentrq/agentrq-pro/projects/internal/teamtools"
	"github.com/agentrq/agentrq/backend/addon"
)

// The project tool: a team's projects, their milestones and links, run by
// the controller the pages use, so every rule, cap and limit holds here as
// there. There is no delete: a person deletes from the page.

type (
	SearchProjectsParams struct {
		TeamID string `json:"teamId,omitempty" jsonschema:"The team, from search results or the Teams page; needed only when the account is in more than one team"`
		Q      string `json:"q,omitempty" jsonschema:"Words of the project's name"`
		Status string `json:"status,omitempty" jsonschema:"Comma-separated: backlog, notstarted, ongoing, blocked, completed, rejected, or active for the first four. Archived projects are never listed"`
		Limit  int    `json:"limit,omitempty" jsonschema:"At most this many, 20 by default and 50 at most"`
		Cursor string `json:"cursor,omitempty" jsonschema:"nextCursor of the page before"`
	}
	GetProjectParams struct {
		TeamID string `json:"teamId,omitempty" jsonschema:"The team, from search results or the Teams page; needed only when the account is in more than one team"`
		teamtools.OneProject
	}
	CreateProjectParams struct {
		TeamID string `json:"teamId,omitempty" jsonschema:"The team, from search results or the Teams page; needed only when the account is in more than one team"`
		teamtools.NewProject
		teamtools.FirstProjectKey
	}
	UpdateProjectParams struct {
		TeamID string `json:"teamId,omitempty" jsonschema:"The team, from search results or the Teams page; needed only when the account is in more than one team"`
		teamtools.ProjectEdit
		Status *string `json:"status,omitempty" jsonschema:"backlog, notstarted, ongoing, blocked, archived, completed or rejected"`
		teamtools.ProjectPlanEdit
		SortOrder *float64 `json:"sortOrder,omitempty" jsonschema:"Its place among the team's projects"`
	}
	AddMilestoneParams struct {
		TeamID string `json:"teamId,omitempty" jsonschema:"The team, from search results or the Teams page; needed only when the account is in more than one team"`
		teamtools.NewMilestone
	}
	UpdateMilestoneParams struct {
		TeamID string `json:"teamId,omitempty" jsonschema:"The team, from search results or the Teams page; needed only when the account is in more than one team"`
		teamtools.MilestoneEdit
	}
	AddProjectLinkParams struct {
		TeamID    string `json:"teamId,omitempty" jsonschema:"The team, from search results or the Teams page; needed only when the account is in more than one team"`
		ProjectID string `json:"projectId" jsonschema:"The project's id"`
		URL       string `json:"url,omitempty" jsonschema:"An http or https URL, such as a pull request; send url or docId"`
		DocID     string `json:"docId,omitempty" jsonschema:"A Pano doc's id: one of the account's is shared with the team at the same time"`
		Title     string `json:"title,omitempty" jsonschema:"The link's title; worked out from the URL when left out"`
	}
	RemoveProjectLinkParams struct {
		TeamID    string `json:"teamId,omitempty" jsonschema:"The team, from search results or the Teams page; needed only when the account is in more than one team"`
		ProjectID string `json:"projectId" jsonschema:"The project's id"`
		LinkID    string `json:"linkId" jsonschema:"The link's id, from the project's get"`
	}
)

const projectToolDescription = "Plan a team's work: its projects, their milestones and links. A project belongs to a team the account is in, and every member, and this server, may change it; " +
	"its issues are in the issue tool. " + twoInputs +
	"Every action takes teamId when the account is in more than one team. " +
	"search (q, status, limit, cursor): the team's projects, with their progress; archived projects are never listed. " +
	"get (projectId): one project with its description, milestones, links and the workspaces working on it. " +
	"create (name, and optional summary, description, icon, color, status, priority, leadUserId, startDate, targetDate): at most 10 a minute; a team without an issue key needs issueKey first. " +
	"update (projectId, version): changes only the fields sent; a change since you read it is refused. " +
	"addMilestone (projectId, name), updateMilestone (projectId, milestoneId, version). " +
	"addLink (projectId, url or docId): a pull request, a page or a Pano doc; removeLink (projectId, linkId). " +
	"Projects and milestones are deleted only from the page."

func (s *supervisorTools) projectActions() []addon.ToolAction {
	return []addon.ToolAction{
		reads(action(addon.NewToolAction("search", "Find a team's projects, with their status, lead, dates and progress.", s.searchProjects),
			"Archived projects are never listed; get still reads one by its id. Rows leave the description out.",
			`{"q": "launch", "status": "active"}`)),
		reads(action(addon.NewToolAction("get", "Get a project with its description, milestones, links, workspaces and caps.", s.getProject),
			"", `{"projectId": "0nCjb0R908y"}`)),
		action(addon.NewToolAction("create", "Create a project in a team.", s.createProject),
			"Limited to 10 a minute per account, as on the page. A team needs its issue key, 3 capital letters set once, before its first project: send issueKey when the refusal asks for it.",
			`{"name": "Launch", "summary": "Ship the public beta", "status": "notstarted", "targetDate": "2027-02-01"}`),
		action(addon.NewToolAction("update", "Update a project: only the fields sent change.", s.updateProject),
			"Send the version you read; a change made since is refused with the version now, and you read it again.",
			`{"projectId": "0nCjb0R908y", "version": 2, "status": "ongoing"}`),
		action(addon.NewToolAction("addMilestone", "Add a milestone to a project.", s.addMilestone),
			"", `{"projectId": "0nCjb0R908y", "name": "Beta", "targetDate": "2027-01-20"}`),
		action(addon.NewToolAction("updateMilestone", "Update a milestone: only the fields sent change.", s.updateMilestone),
			"", `{"projectId": "0nCjb0R908y", "milestoneId": "0nCmX7TfquC", "version": 1, "name": "Beta 1"}`),
		action(addon.NewToolAction("addLink", "Link a URL or a Pano doc to a project.", s.addProjectLink),
			"Send url or docId. One of the account's own Pano docs is shared with the team at the same time; someone else's must already be. While several people work in the account, an agent cannot link a doc the team does not read yet.",
			`{"projectId": "0nCjb0R908y", "url": "https://github.com/o/r/pull/12"}`),
		action(addon.NewToolAction("removeLink", "Remove a link from a project. A Pano doc stays shared.", s.removeProjectLink),
			"", `{"projectId": "0nCjb0R908y", "linkId": "0nCwjwkkEqK"}`),
	}
}

// projectRef is the project a call names, in the team it works in.
func (s *supervisorTools) projectRef(ctx context.Context, userID int64, teamID, projectID string) (projectentity.ProjectRef, error) {
	ref := projectentity.ProjectRef{UserID: userID}
	var err error
	if ref.ProjectID, err = projectmapper.FromNamedToolIDToID("projectId", projectID); err != nil {
		return ref, err
	}
	ref.TeamID, err = s.teamID(ctx, userID, teamID)
	return ref, err
}

func (s *supervisorTools) searchProjects(ctx context.Context, call addon.ToolCall, args SearchProjectsParams) (string, error) {
	ref, err := s.projectRef(ctx, call.UserID, args.TeamID, "")
	if err != nil {
		return "", err
	}
	rq := projectmapper.FromHTTPRequestToSearchProjectsRequestEntity(func(name string) string {
		return map[string]string{"q": args.Q, "status": args.Status, "limit": teamtools.LimitText(args.Limit), "cursor": args.Cursor}[name]
	}, ref.UserID, ref.TeamID)
	if rq == nil {
		return "", errors.New("status names a status no project has, or cursor is not one a search answered")
	}
	page, err := s.account.SearchProjects(ctx, *rq)
	return answer(projectmapper.FromProjectPageEntityToHTTPResponse(page), err)
}

func (s *supervisorTools) getProject(ctx context.Context, call addon.ToolCall, args GetProjectParams) (string, error) {
	ref, err := s.projectRef(ctx, call.UserID, args.TeamID, args.ProjectID)
	if err != nil {
		return "", err
	}
	d, err := s.projects.GetProject(ctx, ref)
	return answer(projectmapper.FromProjectDetailEntityToHTTPResponse(d), err)
}

func (s *supervisorTools) createProject(ctx context.Context, call addon.ToolCall, args CreateProjectParams) (string, error) {
	ref, err := s.projectRef(ctx, call.UserID, args.TeamID, "")
	if err != nil {
		return "", err
	}
	f := args.NewProject.Fields()
	if f == nil {
		return "", teamtools.ErrLeadID
	}
	d, err := s.account.CreateProject(ctx, projectentity.CreateProjectRequest{UserID: ref.UserID, TeamID: ref.TeamID,
		Fields: *f, IssueKey: args.IssueKey})
	return answer(projectmapper.FromProjectDetailEntityToHTTPResponse(d), err)
}

func (s *supervisorTools) updateProject(ctx context.Context, call addon.ToolCall, args UpdateProjectParams) (string, error) {
	ref, err := s.projectRef(ctx, call.UserID, args.TeamID, args.ProjectID)
	if err != nil {
		return "", err
	}
	f := teamtools.ProjectChanges(args.ProjectEdit, args.Status, args.ProjectPlanEdit, args.SortOrder)
	if f == nil {
		return "", teamtools.ErrLeadID
	}
	p, err := s.projects.UpdateProject(ctx, projectentity.UpdateProjectRequest{UserID: ref.UserID, TeamID: ref.TeamID,
		ProjectID: ref.ProjectID, Version: args.Version, Fields: *f})
	return answer(projectmapper.FromProjectEntityToHTTPResponse(p), err)
}

func (s *supervisorTools) addMilestone(ctx context.Context, call addon.ToolCall, args AddMilestoneParams) (string, error) {
	ref, err := s.projectRef(ctx, call.UserID, args.TeamID, args.ProjectID)
	if err != nil {
		return "", err
	}
	m, err := s.projects.CreateMilestone(ctx, ref, args.NewMilestone.Fields())
	return answer(projectmapper.FromProjectMilestoneEntityToHTTPResponse(m), err)
}

func (s *supervisorTools) updateMilestone(ctx context.Context, call addon.ToolCall, args UpdateMilestoneParams) (string, error) {
	ref, err := s.projectRef(ctx, call.UserID, args.TeamID, args.ProjectID)
	if err != nil {
		return "", err
	}
	if ref, err = args.MilestoneRef(ref); err != nil {
		return "", err
	}
	m, err := s.projects.UpdateMilestone(ctx, ref, args.MilestoneEdit.Fields())
	return answer(projectmapper.FromProjectMilestoneEntityToHTTPResponse(m), err)
}

func (s *supervisorTools) addProjectLink(ctx context.Context, call addon.ToolCall, args AddProjectLinkParams) (string, error) {
	ref, err := s.projectRef(ctx, call.UserID, args.TeamID, args.ProjectID)
	if err != nil {
		return "", err
	}
	rq := projectmapper.FromProjectLinkRequestViewToAddProjectLinkRequestEntity(projectview.ProjectLinkRequest{URL: args.URL, DocID: args.DocID, Title: args.Title}, ref)
	if rq == nil {
		return "", fmt.Errorf("docId %q is not an id", args.DocID)
	}
	l, err := s.projects.AddLink(teamtools.Sharing(ctx, call), *rq)
	return answer(projectmapper.FromProjectLinkEntityToHTTPResponse(l), err)
}

func (s *supervisorTools) removeProjectLink(ctx context.Context, call addon.ToolCall, args RemoveProjectLinkParams) (string, error) {
	ref, err := s.projectRef(ctx, call.UserID, args.TeamID, args.ProjectID)
	if err != nil {
		return "", err
	}
	if ref.ID, err = projectmapper.FromToolIDToID("linkId", args.LinkID); err != nil {
		return "", err
	}
	if err := s.projects.RemoveLink(ctx, ref); err != nil {
		return "", teamtools.Err(err)
	}
	return "link removed", nil
}
