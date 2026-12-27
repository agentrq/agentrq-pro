// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectmapper

import (
	"testing"

	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq/backend/addon"
)

func TestToolIDs(t *testing.T) {
	if ref, err := FromToolIssueToIssueRefEntity("ENG-42", 1); err != nil || ref.Key != "ENG" || ref.Number != 42 {
		t.Errorf("IssueRef = %+v, %v", ref, err)
	}
	if _, err := FromToolIssueToIssueRefEntity("!!", 1); err == nil {
		t.Error("IssueRef read !!")
	}
	if id, err := FromToolIDToID("projectId", monoflake.ID(3).String()); err != nil || id != 3 {
		t.Errorf("PartID = %d, %v", id, err)
	}
	if _, err := FromToolIDToID("projectId", "!!"); err == nil || err.Error() != `projectId "!!" is not an id` {
		t.Errorf("PartID refused with %v", err)
	}
	if id, err := FromNamedToolIDToID("teamId", ""); err != nil || id != 0 {
		t.Errorf("an id left out = %d, %v", id, err)
	}
	if id, err := FromNamedToolIDToID("teamId", monoflake.ID(4).String()); err != nil || id != 4 {
		t.Errorf("an id named = %d, %v", id, err)
	}
}

func TestToolRows(t *testing.T) {
	word := "archived"
	if FromToolStatusToProjectStatusEntity(&word) != projectentity.ProjectStatusArchived || FromToolStatusToProjectStatusEntity(nil) != projectentity.ProjectStatusUnknown {
		t.Error("a status")
	}
	call := FromToolCallToAgentCallEntity(addon.ToolCall{UserID: 1, WorkspaceID: 2, ContentID: 3, TaskID: 4})
	if call != (projectentity.AgentCall{UserID: 1, WorkspaceID: 2, ContentID: 3, TaskID: 4}) {
		t.Errorf("call = %+v", call)
	}
	team := FromTeamRowModelToUserTeamEntity(projectmodel.TeamRow{ID: 1, Name: "core", IssueKey: "ENG"})
	if team != (projectentity.UserTeam{ID: 1, Name: "core", IssueKey: "ENG"}) {
		t.Errorf("team = %+v", team)
	}
	share := FromShareRowModelToSharedTeamEntity(projectmodel.ShareRow{TeamID: 1, TeamName: "core", HideTasks: true})
	if share != (projectentity.SharedTeam{ID: 1, Name: "core", HideTasks: true}) {
		t.Errorf("share = %+v", share)
	}
}
