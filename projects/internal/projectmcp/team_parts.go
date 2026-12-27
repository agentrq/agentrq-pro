// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package projectmcp is the project and issue tools of the account's
// supervisor server.
package projectmcp

import (
	"context"
	_ "embed"

	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmapper"
	"github.com/agentrq/agentrq-pro/projects/internal/reach"
	"github.com/agentrq/agentrq-pro/projects/internal/teamtools"
	"github.com/agentrq/agentrq/backend/addon"
)

// The supervisor reaches every project of the person's teams. A tool reads
// the call's payload, has the reach controller say which team or issue it
// means, and runs the project or issue controller the pages use. AgentRQ
// counts each call and sets its context as the change of the agent calling.

// ProjectTools are the project controller's methods the project tool runs.
type ProjectTools interface {
	GetProject(ctx context.Context, ref projectentity.ProjectRef) (projectentity.ProjectDetail, error)
	UpdateProject(ctx context.Context, req projectentity.UpdateProjectRequest) (projectentity.Project, error)
	CreateMilestone(ctx context.Context, ref projectentity.ProjectRef, f projectentity.MilestoneFields) (projectentity.ProjectMilestone, error)
	UpdateMilestone(ctx context.Context, ref projectentity.ProjectRef, f projectentity.MilestoneFields) (projectentity.ProjectMilestone, error)
	AddLink(ctx context.Context, req projectentity.AddProjectLinkRequest) (projectentity.ProjectLink, error)
	RemoveLink(ctx context.Context, ref projectentity.ProjectRef) error
}

// IssueTools are the issue controller's methods the issue tool runs.
type IssueTools interface {
	GetIssue(ctx context.Context, ref projectentity.IssueRef) (projectentity.IssueDetail, error)
	CreateIssue(ctx context.Context, req projectentity.CreateIssueRequest) (projectentity.IssueDetail, error)
	UpdateIssue(ctx context.Context, req projectentity.UpdateIssueRequest) (projectentity.Issue, error)
	WorkOnIssue(ctx context.Context, req projectentity.WorkOnIssueRequest) (projectentity.WorkOnIssueResponse, error)
	ListHistory(ctx context.Context, ref projectentity.IssueRef) (projectentity.IssueActivityPage, error)
	AddLink(ctx context.Context, req projectentity.AddIssueLinkRequest) (projectentity.IssueLink, error)
	RemoveLink(ctx context.Context, ref projectentity.IssueRef) error
	AddBlocker(ctx context.Context, req projectentity.IssueBlockerRequest) (projectentity.IssueDetail, error)
	RemoveBlocker(ctx context.Context, req projectentity.IssueBlockerRequest) (projectentity.IssueDetail, error)
}

// Parts are what the tools run on: the project and issue controllers, and
// the controller of what an account's call reaches.
type Parts struct {
	Projects ProjectTools
	Issues   IssueTools
	Account  *reach.Account
}

// supervisorTools are the project and issue tools of the account's server.
type supervisorTools struct {
	projects ProjectTools
	issues   IssueTools
	account  *reach.Account
}

// twoInputs is how every action tool's description tells of its inputs, as
// AgentRQ's own tools tell it.
const twoInputs = "Two inputs: action, one of the enum, and payload, an object with that action's fields; leave payload out when the action takes none. " +
	"Run action help for every action, or help with payload {\"topic\": \"<action>\"} for one action's fields and an example. "

// Instructions is the supervisor's line on the tools.
const Instructions = "- `project`, `issue`: the person's teams' projects and issues; `issue` workOn starts a task on one.\n"

var (
	//go:embed references/project.md
	projectReference string
	//go:embed references/issue.md
	issueReference string
)

// Tools are the project and issue tools on p, for the account's server.
func Tools(p Parts) []addon.Tool {
	s := &supervisorTools{projects: p.Projects, issues: p.Issues, account: p.Account}
	return []addon.Tool{
		{Name: "project", Summary: "A team's projects, their milestones and links.", Description: projectToolDescription,
			Title: "Manage a team's projects", Overwrites: true, Actions: s.projectActions(),
			Setup: "Plan a team's projects, their milestones and links.", Reference: projectReference},
		{Name: "issue", Summary: "A team's issues, and starting work on one.", Description: issueToolDescription,
			Title: "Manage a team's issues", Overwrites: true, Actions: s.issueActions(),
			Setup: "File, find and start work on a team's issues.", Reference: issueReference},
	}
}

// action is a with the details help adds below its summary, and the
// payload it prints as a call.
func action(a addon.ToolAction, details, example string) addon.ToolAction {
	a.Details, a.Example = details, example
	return a
}

// reads marks an action that changes nothing.
func reads(a addon.ToolAction) addon.ToolAction {
	a.Reads = true
	return a
}

// answer is a tool's answer: the text, or the refusal as an agent is told it.
func answer(b []byte, err error) (string, error) {
	if err != nil {
		return "", teamtools.Err(err)
	}
	return string(b), nil
}

// teamID is the team a call works in: the one it names, else the account's
// only team.
func (s *supervisorTools) teamID(ctx context.Context, userID int64, named string) (int64, error) {
	id, err := projectmapper.FromNamedToolIDToID("teamId", named)
	if err != nil {
		return 0, err
	}
	return s.account.Team(ctx, userID, id)
}

// issueRef is the issue a call names, by its id or its identifier (ENG-42),
// in the team it works in.
func (s *supervisorTools) issueRef(ctx context.Context, userID int64, teamID, issue string) (projectentity.IssueRef, error) {
	ref, err := projectmapper.FromToolIssueToIssueRefEntity(issue, userID)
	if err != nil {
		return projectentity.IssueRef{}, err
	}
	team, err := projectmapper.FromNamedToolIDToID("teamId", teamID)
	if err != nil {
		return projectentity.IssueRef{}, err
	}
	return s.account.IssueTeam(ctx, *ref, team)
}

// issueID is the issue a write names, as its id.
func (s *supervisorTools) issueID(ctx context.Context, userID int64, teamID, issue string) (projectentity.IssueRef, error) {
	ref, err := s.issueRef(ctx, userID, teamID, issue)
	if err != nil {
		return ref, err
	}
	return s.account.IssueID(ctx, ref)
}
