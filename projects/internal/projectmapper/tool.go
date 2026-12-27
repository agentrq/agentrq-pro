// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectmapper

import (
	"fmt"

	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq/backend/addon"
)

// FromToolIDToID reads an id a tool's call names, field naming it.
func FromToolIDToID(field, id string) (int64, error) {
	n := monoflake.IDFromBase62(id).Int64()
	if n <= 0 {
		return 0, fmt.Errorf("%s %q is not an id", field, id)
	}
	return n, nil
}

// FromNamedToolIDToID is FromToolIDToID for an id a call may leave out: 0
// when it does.
func FromNamedToolIDToID(field, id string) (int64, error) {
	if id == "" {
		return 0, nil
	}
	return FromToolIDToID(field, id)
}

// FromToolIssueToIssueRefEntity reads the issue a tool's call names, by its
// id or its identifier (ENG-42).
func FromToolIssueToIssueRefEntity(issue string, userID int64) (*projectentity.IssueRef, error) {
	ref := FromPathToIssueRefEntity(issue, userID, 0, true)
	if ref == nil {
		return nil, fmt.Errorf("issueId %q is neither an issue's id nor an identifier like ENG-42", issue)
	}
	return ref, nil
}

// FromToolStatusToProjectStatusEntity is the status a tool's call gives a
// project, unknown when it gives none or one no project has.
func FromToolStatusToProjectStatusEntity(status *string) projectentity.ProjectStatus {
	if status == nil {
		return projectentity.ProjectStatusUnknown
	}
	return projectentity.ParseProjectStatus(*status)
}

// FromToolCallToAgentCallEntity is who calls a workspace's tool.
func FromToolCallToAgentCallEntity(c addon.ToolCall) projectentity.AgentCall {
	return projectentity.AgentCall{UserID: c.UserID, WorkspaceID: c.WorkspaceID, ContentID: c.ContentID, TaskID: c.TaskID}
}

// FromTeamRowModelToUserTeamEntity is a team the account is in.
func FromTeamRowModelToUserTeamEntity(t projectmodel.TeamRow) projectentity.UserTeam {
	return projectentity.UserTeam{ID: t.ID, Name: t.Name, IssueKey: t.IssueKey}
}

// FromShareRowModelToSharedTeamEntity is a team a workspace is shared with.
func FromShareRowModelToSharedTeamEntity(s projectmodel.ShareRow) projectentity.SharedTeam {
	return projectentity.SharedTeam{ID: s.TeamID, Name: s.TeamName, HideTasks: s.HideTasks}
}
