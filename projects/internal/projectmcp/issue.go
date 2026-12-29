// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectmcp

import (
	"context"
	"fmt"

	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmapper"
	"github.com/agentrq/agentrq-pro/projects/internal/projectview"
	"github.com/agentrq/agentrq-pro/projects/internal/teamtools"
	"github.com/agentrq/agentrq/backend/addon"
)

// The issue tool: a team's issues, run by the controller the pages use. An
// issue is named by its id or its identifier (ENG-42), which is looked up in
// the account's teams. workOn starts a task on it in one of the person's
// workspaces, as the page's "Work on it in my workspace" does; from then on
// the issue follows that task, with any others on it. There is no delete and no linking of a task
// that did not start from the issue.

type (
	SearchIssuesParams struct {
		TeamID string `json:"teamId,omitempty" jsonschema:"The team; needed only when the account is in more than one team and q is not an identifier"`
		teamtools.IssueFilter
	}
	GetIssueParams struct {
		TeamID string `json:"teamId,omitempty" jsonschema:"The team; needed only for an id when the account is in more than one team"`
		teamtools.OneIssue
	}
	CreateIssueParams struct {
		TeamID    string `json:"teamId,omitempty" jsonschema:"The team; needed only when the account is in more than one team"`
		ProjectID string `json:"projectId" jsonschema:"The project it is in, which is not archived"`
		teamtools.NewIssue
	}
	UpdateIssueParams struct {
		TeamID string `json:"teamId,omitempty" jsonschema:"The team; needed only for an id when the account is in more than one team"`
		teamtools.IssueEdit
		ProjectID *string `json:"projectId,omitempty" jsonschema:"Moves it, with its sub-issues, to another project of the team"`
		teamtools.IssuePlanEdit
		SortOrder *float64 `json:"sortOrder,omitempty" jsonschema:"Its place in its status's column"`
	}
	WorkOnIssueParams struct {
		TeamID           string `json:"teamId,omitempty" jsonschema:"The team; needed only for an id when the account is in more than one team"`
		IssueID          string `json:"issueId" jsonschema:"The issue's id, or its identifier like ENG-42"`
		WorkspaceID      string `json:"workspaceId" jsonschema:"One of the account's workspaces, shared with the team with its tasks visible; put on the project if it is not yet"`
		Assignee         string `json:"assignee,omitempty" jsonschema:"enum: agent, human. Defaults to agent"`
		AllowAllCommands bool   `json:"allowAllCommands,omitempty" jsonschema:"Let the task run commands without asking for permission"`
		ChosenAgent      string `json:"chosenAgent,omitempty" jsonschema:"The agent to run it, as the workspace's task form names it"`
		ChosenModel      string `json:"chosenModel,omitempty" jsonschema:"The model to run it with"`
		ChosenEffort     string `json:"chosenEffort,omitempty" jsonschema:"The reasoning level to run it at"`
	}
	AddIssueLinkParams struct {
		TeamID  string `json:"teamId,omitempty" jsonschema:"The team; needed only for an id when the account is in more than one team"`
		IssueID string `json:"issueId" jsonschema:"The issue's id, or its identifier like ENG-42"`
		URL     string `json:"url,omitempty" jsonschema:"An http or https URL, such as a pull request; send url or docId"`
		DocID   string `json:"docId,omitempty" jsonschema:"A Pano doc's id: one of the account's is shared with the team at the same time"`
		Title   string `json:"title,omitempty" jsonschema:"The link's title; worked out from the URL when left out"`
	}
	RemoveIssueLinkParams struct {
		TeamID  string `json:"teamId,omitempty" jsonschema:"The team; needed only for an id when the account is in more than one team"`
		IssueID string `json:"issueId" jsonschema:"The issue's id, or its identifier like ENG-42"`
		LinkID  string `json:"linkId" jsonschema:"The link's id, from the issue's get"`
	}
	IssueBlockerParams struct {
		TeamID string `json:"teamId,omitempty" jsonschema:"The team; needed only for an id when the account is in more than one team"`
		teamtools.IssueBlocker
	}
	IssueHistoryParams struct {
		TeamID  string `json:"teamId,omitempty" jsonschema:"The team; needed only for an id when the account is in more than one team"`
		IssueID string `json:"issueId" jsonschema:"The issue's id, or its identifier like ENG-42"`
		Limit   int    `json:"limit,omitempty" jsonschema:"At most this many, 20 by default and 50 at most"`
		Cursor  string `json:"cursor,omitempty" jsonschema:"nextCursor of the page before"`
	}
)

const issueToolDescription = "File, find and dispatch a team's issues. An issue is in a project (see the project tool) and is named by its id or its identifier, like ENG-42; " +
	"once tasks work on it, its status follows them all. " + twoInputs +
	"Every action takes teamId when the account is in more than one team, except with an identifier, whose key names the team. " +
	"search (q: title words or an identifier, projectId, milestoneId, status, priority, assignee, workedBy, parentId, blocked, limit, cursor): issues of projects that are not archived; blockedByOpen counts the open issues each is blocked by, and openBlockers names the first three. " +
	"get (issueId): one issue with its parent, sub-issues, the tasks that worked on it, blockedBy and blocks. " +
	"create (projectId, title, and optional description, status, priority, milestoneId, parentId for a sub-issue, assigneeUserId, dueDate): at most 10 a minute. " +
	"update (issueId, version): changes only the fields sent; status is refused while a task is open on it. " +
	"workOn (issueId, workspaceId): starts a task on it in one of the account's workspaces shared with the team, beside any already open on it; the answer's openBlockers lists the open issues it is still blocked by. " +
	"addLink (issueId, url or docId) and removeLink (issueId, linkId): links its tasks' messages do not already bring; a removed link stays removed. " +
	"addBlocker and removeBlocker (issueId, blockerId): the issue is blocked by another of the team until that one is completed or rejected; one that would close a loop is refused, naming it. " +
	"history (issueId): what changed, and who did it. Issues are deleted only from the page."

func (s *supervisorTools) issueActions() []addon.ToolAction {
	return []addon.ToolAction{
		reads(action(addon.NewToolAction("search", "Find a team's issues by title words or identifier, and filters.", s.searchIssues),
			"Issues of archived projects are never listed; get still reads one. Rows leave the description out. blockedByOpen counts the open issues (backlog, notstarted, ongoing or blocked) each is blocked by, and openBlockers gives the identifiers of the first three by number; blocked: true keeps only those with one, false those with none.",
			`{"q": "login", "status": "backlog,notstarted", "assignee": "unassigned"}`)),
		reads(action(addon.NewToolAction("get", "Get an issue with its parent, sub-issues and the tasks that worked on it.", s.getIssue),
			"", `{"issueId": "ENG-42"}`)),
		action(addon.NewToolAction("create", "File an issue in a project; with parentId, a sub-issue.", s.createIssue),
			"Limited to 10 a minute per account, as on the page. Sub-issues are one level deep, in their parent's project.",
			`{"projectId": "0nCjb0R908y", "title": "Fix the login redirect", "priority": "high", "parentId": "0nDT2iTEWWq"}`),
		action(addon.NewToolAction("update", "Update an issue: only the fields sent change.", s.updateIssue),
			"Send the version you read; it is also refused when its sub-issues changed meanwhile: read it again and retry. The assignee is a team member. An agent sets the status only while no task is open on the issue: it follows its tasks, blocked while one is and completed once all are. A person sets it at any time on the page, and statusByHand says it is theirs.",
			`{"issueId": "ENG-42", "version": 3, "assigneeUserId": "0ZzhYQG2qtl"}`),
		action(addon.NewToolAction("workOn", "Start a task on an issue in one of the account's workspaces.", s.workOnIssue),
			"As the page's Work on it in my workspace: the workspace is shared with the team with its tasks visible, and is put on the project if it is not yet. The task carries the issue's identifier, title, description and link; the issue gets the person as its assignee if it has none, and follows all its tasks from then on. Another task may be open on it already: get lists them, and the issue is completed once all are. Refused when the issue moved to another project meanwhile: get it again and retry. An issue still blocked by open issues starts all the same: openBlockers in the answer names them, and you decide whether the work can go on.",
			`{"issueId": "ENG-42", "workspaceId": "0ZzhYQG2qtl"}`),
		action(addon.NewToolAction("addLink", "Link a URL or a Pano doc to an issue.", s.addIssueLink),
			"Links in its tasks' messages are copied onto it without a call. Send url or docId; one of the account's own Pano docs is shared with the team at the same time.",
			`{"issueId": "ENG-42", "url": "https://github.com/o/r/pull/12"}`),
		action(addon.NewToolAction("removeLink", "Remove a link from an issue; a later mention of it does not bring it back.", s.removeIssueLink),
			"", `{"issueId": "ENG-42", "linkId": "0nCwjwkkEqK"}`),
		action(addon.NewToolAction("addBlocker", "Mark an issue blocked by another issue of the same team.", s.addIssueBlocker),
			"The issue waits on blockerId until that one is completed or rejected; its own status does not change. Refused when it is already blocked by it, for the issue itself, for another team's issue, at the cap of blockers, and when blockerId already waits on the issue, directly or through others: the refusal names that chain.",
			`{"issueId": "ENG-42", "blockerId": "ENG-3"}`),
		action(addon.NewToolAction("removeBlocker", "Stop an issue being blocked by another.", s.removeIssueBlocker),
			"", `{"issueId": "ENG-42", "blockerId": "ENG-3"}`),
		reads(action(addon.NewToolAction("history", "Read an issue's history, oldest first: who changed what, with which agent.", s.issueHistory),
			"", `{"issueId": "ENG-42"}`)),
	}
}

func (s *supervisorTools) searchIssues(ctx context.Context, call addon.ToolCall, args SearchIssuesParams) (string, error) {
	userID := call.UserID
	named, err := projectmapper.FromNamedToolIDToID("teamId", args.TeamID)
	if err != nil {
		return "", err
	}
	var key string
	if ref := projectmapper.FromPathToIssueRefEntity(args.Q, userID, 0, true); ref != nil {
		key = ref.Key
	}
	teamID, none, err := s.account.SearchTeam(ctx, userID, named, key)
	if err != nil {
		return "", err
	}
	if none {
		return string(projectmapper.FromIssuePageEntityToHTTPResponse(projectentity.IssuePage{Issues: []projectentity.Issue{}})), nil
	}
	rq := args.IssueFilter.Request(userID, teamID)
	if rq == nil {
		return "", teamtools.ErrIssueFilter
	}
	page, err := s.account.SearchIssues(ctx, *rq)
	return answer(projectmapper.FromIssuePageEntityToHTTPResponse(page), err)
}

func (s *supervisorTools) getIssue(ctx context.Context, call addon.ToolCall, args GetIssueParams) (string, error) {
	ref, err := s.issueRef(ctx, call.UserID, args.TeamID, args.IssueID)
	if err != nil {
		return "", err
	}
	d, err := s.issues.GetIssue(ctx, ref)
	return answer(projectmapper.FromIssueDetailEntityToHTTPResponse(d), err)
}

func (s *supervisorTools) createIssue(ctx context.Context, call addon.ToolCall, args CreateIssueParams) (string, error) {
	teamID, err := s.teamID(ctx, call.UserID, args.TeamID)
	if err != nil {
		return "", err
	}
	f := args.NewIssue.Fields(args.ProjectID)
	if f == nil {
		return "", teamtools.ErrIssueIDs
	}
	d, err := s.issues.CreateIssue(ctx, projectentity.CreateIssueRequest{UserID: call.UserID, TeamID: teamID, Fields: *f})
	return answer(projectmapper.FromIssueDetailEntityToHTTPResponse(d), err)
}

func (s *supervisorTools) updateIssue(ctx context.Context, call addon.ToolCall, args UpdateIssueParams) (string, error) {
	f := teamtools.IssueChanges(args.IssueEdit, args.ProjectID, args.IssuePlanEdit, args.SortOrder)
	if f == nil {
		return "", teamtools.ErrIssueIDs
	}
	ref, err := s.issueID(ctx, call.UserID, args.TeamID, args.IssueID)
	if err != nil {
		return "", teamtools.Err(err)
	}
	i, err := s.issues.UpdateIssue(ctx, projectentity.UpdateIssueRequest{UserID: ref.UserID, TeamID: ref.TeamID,
		IssueID: ref.IssueID, Version: args.Version, Fields: *f})
	return answer(projectmapper.FromIssueEntityToHTTPResponse(i), err)
}

func (s *supervisorTools) workOnIssue(ctx context.Context, call addon.ToolCall, args WorkOnIssueParams) (string, error) {
	ref, err := s.issueID(ctx, call.UserID, args.TeamID, args.IssueID)
	if err != nil {
		return "", teamtools.Err(err)
	}
	rq := projectmapper.FromWorkOnIssueRequestViewToWorkOnIssueRequestEntity(projectview.WorkOnIssueRequest{WorkspaceID: args.WorkspaceID,
		Assignee: args.Assignee, AllowAllCommands: args.AllowAllCommands, ChosenAgent: args.ChosenAgent,
		ChosenModel: args.ChosenModel, ChosenEffort: args.ChosenEffort}, ref)
	if rq == nil {
		return "", fmt.Errorf("workspaceId %q is not an id: take one from workspace list", args.WorkspaceID)
	}
	rq.BySupervisor = true
	res, err := s.issues.WorkOnIssue(ctx, *rq)
	return answer(projectmapper.FromWorkOnIssueResponseEntityToHTTPResponse(res), err)
}

func (s *supervisorTools) issueHistory(ctx context.Context, call addon.ToolCall, args IssueHistoryParams) (string, error) {
	ref, err := s.issueID(ctx, call.UserID, args.TeamID, args.IssueID)
	if err != nil {
		return "", teamtools.Err(err)
	}
	ref.Limit = args.Limit
	if args.Cursor != "" {
		if ref.Cursor, err = projectmapper.FromToolIDToID("cursor", args.Cursor); err != nil {
			return "", err
		}
	}
	page, err := s.issues.ListHistory(ctx, ref)
	return answer(projectmapper.FromIssueActivityPageEntityToHTTPResponse(page), err)
}

func (s *supervisorTools) addIssueLink(ctx context.Context, call addon.ToolCall, args AddIssueLinkParams) (string, error) {
	ref, err := s.issueID(ctx, call.UserID, args.TeamID, args.IssueID)
	if err != nil {
		return "", teamtools.Err(err)
	}
	rq := projectmapper.FromIssueLinkRequestViewToAddIssueLinkRequestEntity(projectview.IssueLinkRequest{URL: args.URL, DocID: args.DocID, Title: args.Title}, ref)
	if rq == nil {
		return "", fmt.Errorf("docId %q is not an id", args.DocID)
	}
	l, err := s.issues.AddLink(ctx, *rq)
	return answer(projectmapper.FromIssueLinkEntityToHTTPResponse(l), err)
}

func (s *supervisorTools) removeIssueLink(ctx context.Context, call addon.ToolCall, args RemoveIssueLinkParams) (string, error) {
	ref, err := s.issueID(ctx, call.UserID, args.TeamID, args.IssueID)
	if err != nil {
		return "", teamtools.Err(err)
	}
	if ref.ID, err = projectmapper.FromToolIDToID("linkId", args.LinkID); err != nil {
		return "", err
	}
	if err := s.issues.RemoveLink(ctx, ref); err != nil {
		return "", teamtools.Err(err)
	}
	return "link removed", nil
}

func (s *supervisorTools) addIssueBlocker(ctx context.Context, call addon.ToolCall, args IssueBlockerParams) (string, error) {
	return s.changeIssueBlocker(ctx, call, args, s.issues.AddBlocker)
}

func (s *supervisorTools) removeIssueBlocker(ctx context.Context, call addon.ToolCall, args IssueBlockerParams) (string, error) {
	return s.changeIssueBlocker(ctx, call, args, s.issues.RemoveBlocker)
}

// changeIssueBlocker runs an edge change, on the issue that waits, as writes
// name it, and its blocker by id or identifier, and answers the issue that
// waits as it is now.
func (s *supervisorTools) changeIssueBlocker(ctx context.Context, call addon.ToolCall, args IssueBlockerParams,
	change func(context.Context, projectentity.IssueBlockerRequest) (projectentity.IssueDetail, error)) (string, error) {
	ref, err := s.issueID(ctx, call.UserID, args.TeamID, args.IssueID)
	if err != nil {
		return "", teamtools.Err(err)
	}
	rq, err := args.IssueBlocker.Request(ref)
	if err != nil {
		return "", err
	}
	d, err := change(ctx, rq)
	return answer(projectmapper.FromIssueDetailEntityToHTTPResponse(d), err)
}
