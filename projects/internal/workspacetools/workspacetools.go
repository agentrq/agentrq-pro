// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package workspacetools is the project and issue tools of a workspace's
// MCP server.
package workspacetools

import (
	"context"
	_ "embed"

	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmapper"
	"github.com/agentrq/agentrq-pro/projects/internal/reach"
	"github.com/agentrq/agentrq-pro/projects/internal/teamtools"
	"github.com/agentrq/agentrq/backend/addon"
)

// The project and issue tools: a workspace's agent works on the projects the
// workspace is on, and their issues, as the workspace's owner. A tool reads
// the call's payload, has the reach controller say what the call may read or
// change, and runs the project or issue controller the pages use. There are
// no deletes, and no archiving.

// TeamProjects are the project controller's methods the project tool runs,
// with those a workspace's calls are reached through.
type TeamProjects interface {
	reach.WorkspaceProjects
	GetProject(ctx context.Context, ref projectentity.ProjectRef) (projectentity.ProjectDetail, error)
	UpdateProject(ctx context.Context, req projectentity.UpdateProjectRequest) (projectentity.Project, error)
	CreateMilestone(ctx context.Context, ref projectentity.ProjectRef, f projectentity.MilestoneFields) (projectentity.ProjectMilestone, error)
	UpdateMilestone(ctx context.Context, ref projectentity.ProjectRef, f projectentity.MilestoneFields) (projectentity.ProjectMilestone, error)
}

// TeamIssues are the issue controller's methods the issue tool runs.
type TeamIssues interface {
	CreateIssue(ctx context.Context, req projectentity.CreateIssueRequest) (projectentity.IssueDetail, error)
	UpdateIssue(ctx context.Context, req projectentity.UpdateIssueRequest) (projectentity.Issue, error)
}

// TeamParts are what the project and issue tools run on: the project and
// issue controllers, and the controller of what a workspace's call reaches.
type TeamParts struct {
	Projects  TeamProjects
	Issues    TeamIssues
	Workspace *reach.Workspace
}

// workspaceTools are the project and issue tools of the workspace a call
// is made on.
type workspaceTools struct {
	teamParts TeamParts
}

//go:embed references/project.md
var projectReference string

//go:embed references/issue.md
var issueReference string

// Tools are the project and issue tools on p.
func Tools(p TeamParts) []addon.Tool {
	ps := &workspaceTools{teamParts: p}
	return []addon.Tool{
		{Name: "project", Summary: "The team projects this workspace works on, and their milestones.", Description: ProjectToolDescription,
			Title: "This workspace's team projects", Actions: ps.projectActions(), Reference: projectReference},
		{Name: "issue", Summary: "The issues of this workspace's projects.", Description: IssueToolDescription,
			Title: "Issues of this workspace's projects", Actions: ps.issueActions(), Reference: issueReference},
	}
}

// Get is what workspace get adds: the workspace's team projects.
func Get(p TeamParts) addon.WorkspaceGet {
	ps := &workspaceTools{teamParts: p}
	return addon.WorkspaceGet{Summary: "and its team projects", Text: ps.workspaceProjects}
}

type (
	WorkspaceGetProjectParams struct {
		teamtools.OneProject
	}
	WorkspaceCreateProjectParams struct {
		TeamID string `json:"teamId,omitempty" jsonschema:"The team, needed only when this workspace is shared with more than one"`
		teamtools.NewProject
		teamtools.FirstProjectKey
	}
	WorkspaceUpdateProjectParams struct {
		teamtools.ProjectEdit
		Status *string `json:"status,omitempty" jsonschema:"backlog, notstarted, ongoing, blocked, completed or rejected; archiving is left to people"`
		teamtools.ProjectPlanEdit
	}
	WorkspaceAddMilestoneParams struct {
		teamtools.NewMilestone
	}
	WorkspaceUpdateMilestoneParams struct {
		teamtools.MilestoneEdit
	}
	WorkspaceSearchIssuesParams struct {
		teamtools.IssueFilter
	}
	WorkspaceGetIssueParams struct {
		teamtools.OneIssue
	}
	WorkspaceCreateIssueParams struct {
		ProjectID string `json:"projectId,omitempty" jsonschema:"The project it is in; left out, the project of the issue your task is on, else this workspace's only project"`
		teamtools.NewIssue
	}
	WorkspaceUpdateIssueParams struct {
		teamtools.IssueEdit
		teamtools.IssuePlanEdit
	}
)

const (
	ProjectToolDescription = "The team projects this workspace works on, listed by workspace get, and their milestones. Two inputs: action, and payload, the action's fields; help gives an action's payload and an example. " +
		"get {projectId}: a project with its milestones, links, workspaces and version. " +
		"create {name}: a project in a team this workspace is shared with (teamId when more than one), with this workspace on it; at most 10 a minute; a team without an issue key needs issueKey first. " +
		"update {projectId, version}: changes only the fields sent; archiving, and changing an archived project, are left to people. " +
		"addMilestone {projectId, name}, updateMilestone {projectId, milestoneId, version}. " +
		"Any other project is not found. Nothing is deleted here. " +
		"Create a project or a milestone only when your task asks for one."
	IssueToolDescription = "The issues of this workspace's projects, named by id or identifier like ENG-42. Two inputs: action, and payload, the action's fields; help gives an action's payload and an example. " +
		"search {q, projectId, status, assignee, workedBy, parentId, blocked}: issues of projects that are not archived. " +
		"get {issueId}: an issue with its sub-issues, the tasks that worked on it, links, blockedBy, blocks and version. " +
		"create {title}: in projectId, else the project of the issue your task is on, else this workspace's only project; parentId makes a sub-issue; at most 10 a minute. " +
		"update {issueId, version}: changes only the fields sent; status is refused while a task is open on it, since it follows its tasks. " +
		"An issue of any other project is not found. Nothing is deleted here. " +
		"Work on an issue happens through the task on it: report there, and its status follows all its tasks. " +
		"create is for a finding outside your task: search for it first, and file one issue per finding."
)

func (ps *workspaceTools) projectActions() []addon.ToolAction {
	return []addon.ToolAction{
		withAction(addon.NewToolAction("get", "Get a project with its description, milestones, links, workspaces and version.", ps.handleGetProject), "Only the projects workspace get lists; any other is not found.", `{"projectId": "0nCjb0R908y"}`, true),
		withAction(addon.NewToolAction("create", "Create a project in a team this workspace is shared with, and put this workspace on it.", ps.handleCreateProject), "Only when your task asks for a project. The team is the one this workspace is shared with with its tasks visible; send teamId when there is more than one. The lead is the workspace's owner unless leadUserId names another member. Limited to 10 a minute per account, as on the page. A team needs its issue key, 3 capital letters set once, before its first project: send issueKey when the refusal asks for it.", `{"name": "Launch", "summary": "Ship the public beta", "status": "notstarted", "targetDate": "2027-02-01"}`, false),
		withAction(addon.NewToolAction("update", "Update a project: only the fields sent change.", ps.handleUpdateProject), "Send the version you read; a change made since is refused with the version now, and you read it again. A project is archived, changed while archived, or brought back only by people, on its page.", `{"projectId": "0nCjb0R908y", "version": 2, "status": "ongoing"}`, false),
		withAction(addon.NewToolAction("addMilestone", "Add a milestone to a project.", ps.handleAddMilestone), "Only when your task asks for a milestone.", `{"projectId": "0nCjb0R908y", "name": "Beta", "targetDate": "2027-01-20"}`, false),
		withAction(addon.NewToolAction("updateMilestone", "Update a milestone: only the fields sent change.", ps.handleUpdateMilestone), "", `{"projectId": "0nCjb0R908y", "milestoneId": "0nCmX7TfquC", "version": 1, "name": "Beta 1"}`, false),
	}
}

func (ps *workspaceTools) issueActions() []addon.ToolAction {
	return []addon.ToolAction{
		withAction(addon.NewToolAction("search", "Find issues of this workspace's projects by title words or identifier, and filters.", ps.handleSearchIssues), "Issues of archived projects are never listed; get still reads one. Without projectId it searches every project of the workspace in one team: send projectId when they are in more than one. Rows leave the description out. blockedByOpen counts the open issues (backlog, notstarted, ongoing or blocked) each is blocked by, and openBlockers gives the identifiers of the first three; blocked: true keeps only those with one, false those with none.", `{"q": "login", "status": "backlog,notstarted", "assignee": "unassigned"}`, true),
		withAction(addon.NewToolAction("get", "Get an issue with its parent, sub-issues, the tasks that worked on it, its links, and the issues it is blocked by and blocks.", ps.handleGetIssue), "", `{"issueId": "ENG-42"}`, true),
		withAction(addon.NewToolAction("create", "File an issue in one of this workspace's projects; with parentId, a sub-issue.", ps.handleCreateIssue), "For a finding outside your task: search for it first, and file one issue per finding. Without projectId it goes in the project of the issue your task is on, else in the workspace's only project. Limited to 10 a minute per account, as on the page. Sub-issues are one level deep, in their parent's project.", `{"title": "Fix the login redirect", "priority": "high", "parentId": "0nDT2iTEWWq"}`, false),
		withAction(addon.NewToolAction("update", "Update an issue: only the fields sent change.", ps.handleUpdateIssue), "Send the version you read; it is also refused when its sub-issues changed meanwhile: read it again and retry. The assignee is a team member. You set the status only while no task is open on the issue, your own included: it follows its tasks, blocked while one is and completed once all are. An issue stays in its project.", `{"issueId": "ENG-42", "version": 3, "assigneeUserId": "0ZzhYQG2qtl"}`, false),
	}
}

// withAction is a with its help: details, an example payload, and whether
// it only reads.
func withAction(a addon.ToolAction, details, example string, reads bool) addon.ToolAction {
	a.Details, a.Example, a.Reads = details, example, reads
	return a
}

// answer is a call's answer: body as text, or the refusal as the agent is
// told it.
func answer(body []byte, err error) (string, error) {
	if err != nil {
		return "", teamtools.Err(err)
	}
	return string(body), nil
}

// caller is who calls, as the reach controller takes it.
func caller(call addon.ToolCall) projectentity.AgentCall {
	return projectmapper.FromToolCallToAgentCallEntity(call)
}

// project is the ref of the project a call names by its id.
func (ps *workspaceTools) project(ctx context.Context, call addon.ToolCall, projectID string) (projectentity.ProjectRef, error) {
	id, err := projectmapper.FromToolIDToID("projectId", projectID)
	if err != nil {
		return projectentity.ProjectRef{}, err
	}
	return ps.teamParts.Workspace.Project(ctx, caller(call), id)
}

// openProject is project for a write.
func (ps *workspaceTools) openProject(ctx context.Context, call addon.ToolCall, projectID string) (projectentity.ProjectRef, error) {
	id, err := projectmapper.FromToolIDToID("projectId", projectID)
	if err != nil {
		return projectentity.ProjectRef{}, err
	}
	return ps.teamParts.Workspace.OpenProject(ctx, caller(call), id)
}

// issue is the issue a call names, by its id or its identifier, with its ref
// by id.
func (ps *workspaceTools) issue(ctx context.Context, call addon.ToolCall, issue string) (projectentity.IssueRef, projectentity.IssueDetail, error) {
	ref, err := projectmapper.FromToolIssueToIssueRefEntity(issue, call.UserID)
	if err != nil {
		return projectentity.IssueRef{}, projectentity.IssueDetail{}, err
	}
	return ps.teamParts.Workspace.Issue(ctx, caller(call), *ref)
}

func (ps *workspaceTools) handleGetProject(ctx context.Context, call addon.ToolCall, args WorkspaceGetProjectParams) (string, error) {
	ref, err := ps.project(ctx, call, args.ProjectID)
	if err != nil {
		return answer(nil, err)
	}
	d, err := ps.teamParts.Projects.GetProject(ctx, ref)
	return answer(projectmapper.FromProjectDetailEntityToHTTPResponse(d), err)
}

func (ps *workspaceTools) handleCreateProject(ctx context.Context, call addon.ToolCall, args WorkspaceCreateProjectParams) (string, error) {
	if err := ps.teamParts.Workspace.MayStatus(projectmapper.FromToolStatusToProjectStatusEntity(args.Status)); err != nil {
		return answer(nil, err)
	}
	f := args.NewProject.Fields()
	if f == nil {
		return answer(nil, teamtools.ErrLeadID)
	}
	teamID, err := projectmapper.FromNamedToolIDToID("teamId", args.TeamID)
	if err != nil {
		return answer(nil, err)
	}
	d, err := ps.teamParts.Workspace.CreateProject(ctx, caller(call), teamID, *f, args.IssueKey)
	return answer(projectmapper.FromProjectDetailEntityToHTTPResponse(d), err)
}

func (ps *workspaceTools) handleUpdateProject(ctx context.Context, call addon.ToolCall, args WorkspaceUpdateProjectParams) (string, error) {
	if err := ps.teamParts.Workspace.MayStatus(projectmapper.FromToolStatusToProjectStatusEntity(args.Status)); err != nil {
		return answer(nil, err)
	}
	f := teamtools.ProjectChanges(args.ProjectEdit, args.Status, args.ProjectPlanEdit, nil)
	if f == nil {
		return answer(nil, teamtools.ErrLeadID)
	}
	ref, err := ps.openProject(ctx, call, args.ProjectID)
	if err != nil {
		return answer(nil, err)
	}
	p, err := ps.teamParts.Projects.UpdateProject(ctx, projectentity.UpdateProjectRequest{UserID: ref.UserID, TeamID: ref.TeamID,
		ProjectID: ref.ProjectID, Version: args.Version, Fields: *f})
	return answer(projectmapper.FromProjectEntityToHTTPResponse(p), err)
}

func (ps *workspaceTools) handleAddMilestone(ctx context.Context, call addon.ToolCall, args WorkspaceAddMilestoneParams) (string, error) {
	ref, err := ps.openProject(ctx, call, args.ProjectID)
	if err != nil {
		return answer(nil, err)
	}
	m, err := ps.teamParts.Projects.CreateMilestone(ctx, ref, args.NewMilestone.Fields())
	return answer(projectmapper.FromProjectMilestoneEntityToHTTPResponse(m), err)
}

func (ps *workspaceTools) handleUpdateMilestone(ctx context.Context, call addon.ToolCall, args WorkspaceUpdateMilestoneParams) (string, error) {
	ref, err := ps.openProject(ctx, call, args.ProjectID)
	if err == nil {
		ref, err = args.MilestoneRef(ref)
	}
	if err != nil {
		return answer(nil, err)
	}
	m, err := ps.teamParts.Projects.UpdateMilestone(ctx, ref, args.MilestoneEdit.Fields())
	return answer(projectmapper.FromProjectMilestoneEntityToHTTPResponse(m), err)
}

func (ps *workspaceTools) handleSearchIssues(ctx context.Context, call addon.ToolCall, args WorkspaceSearchIssuesParams) (string, error) {
	reached, err := ps.teamParts.Workspace.SearchReach(ctx, caller(call))
	if err != nil {
		return answer(nil, err)
	}
	projectID, err := projectmapper.FromNamedToolIDToID("projectId", args.ProjectID)
	if err != nil {
		return answer(nil, err)
	}
	var key string
	if ref := projectmapper.FromPathToIssueRefEntity(args.Q, call.UserID, 0, true); ref != nil {
		key = ref.Key
	}
	scope, err := reached.Scope(projectID, key)
	if err != nil {
		return answer(nil, err)
	}
	if scope.TeamID == 0 {
		return answer(projectmapper.FromIssuePageEntityToHTTPResponse(projectentity.IssuePage{Issues: []projectentity.Issue{}}), nil)
	}
	rq := args.IssueFilter.Request(call.UserID, scope.TeamID)
	if rq == nil {
		return answer(nil, teamtools.ErrIssueFilter)
	}
	page, err := ps.teamParts.Workspace.SearchIssues(ctx, scope, *rq)
	return answer(projectmapper.FromIssuePageEntityToHTTPResponse(page), err)
}

func (ps *workspaceTools) handleGetIssue(ctx context.Context, call addon.ToolCall, args WorkspaceGetIssueParams) (string, error) {
	_, d, err := ps.issue(ctx, call, args.IssueID)
	if err != nil {
		return answer(nil, err)
	}
	return answer(projectmapper.FromIssueDetailEntityToHTTPResponse(d), nil)
}

func (ps *workspaceTools) handleCreateIssue(ctx context.Context, call addon.ToolCall, args WorkspaceCreateIssueParams) (string, error) {
	projectID, err := projectmapper.FromNamedToolIDToID("projectId", args.ProjectID)
	if err != nil {
		return answer(nil, err)
	}
	ref, err := ps.teamParts.Workspace.IssueProject(ctx, caller(call), projectID)
	if err != nil {
		return answer(nil, err)
	}
	f := args.NewIssue.Fields(monoflake.ID(ref.ProjectID).String())
	if f == nil {
		return answer(nil, teamtools.ErrIssueIDs)
	}
	d, err := ps.teamParts.Issues.CreateIssue(ctx, projectentity.CreateIssueRequest{UserID: ref.UserID, TeamID: ref.TeamID, Fields: *f})
	return answer(projectmapper.FromIssueDetailEntityToHTTPResponse(d), err)
}

func (ps *workspaceTools) handleUpdateIssue(ctx context.Context, call addon.ToolCall, args WorkspaceUpdateIssueParams) (string, error) {
	f := teamtools.IssueChanges(args.IssueEdit, nil, args.IssuePlanEdit, nil)
	if f == nil {
		return answer(nil, teamtools.ErrIssueIDs)
	}
	ref, _, err := ps.issue(ctx, call, args.IssueID)
	if err != nil {
		return answer(nil, err)
	}
	i, err := ps.teamParts.Issues.UpdateIssue(ctx, projectentity.UpdateIssueRequest{UserID: ref.UserID, TeamID: ref.TeamID,
		IssueID: ref.IssueID, Version: args.Version, Fields: *f})
	return answer(projectmapper.FromIssueEntityToHTTPResponse(i), err)
}

// workspaceProjects is what workspace get adds: the projects this
// workspace works on that are not archived, with their milestones, or
// nothing when there are none or they cannot be read.
func (ps *workspaceTools) workspaceProjects(ctx context.Context, call addon.ToolCall) (string, error) {
	projects := ps.teamParts.Workspace.Listed(ctx, caller(call))
	if len(projects) == 0 {
		return "", nil
	}
	return "\n\nProjects (the project and issue tools work on these):\n" + string(projectmapper.FromWorkspaceProjectEntitiesToHTTPResponse(projects)), nil
}
