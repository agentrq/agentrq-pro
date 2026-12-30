// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teammapper

import (
	"encoding/json"
	"maps"
	"slices"
	"time"

	"github.com/agentrq/agentrq/backend/addon"

	"github.com/agentrq/agentrq-pro/internal/accountdata"
	"github.com/agentrq/agentrq-pro/teams/teamentity"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
)

// AccountDataVersion is the shape of the section below. Raise it when a field
// changes its meaning or goes, not when one is added.
const AccountDataVersion = 1

// maxAccountTeams is how many teams a section may name.
const maxAccountTeams = 100_000

// The section as the file has it. Its fields only grow: a file of an older
// server has to be read too.
type (
	accountSection struct {
		Teams []accountTeam `json:"teams"`
	}
	accountTeam struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
)

// FromTeamModelsToAccountData are the teams an account's file names.
func FromTeamModelsToAccountData(rows []teammodel.Team) (out teamentity.AccountData) {
	for _, t := range rows {
		out.Teams = append(out.Teams, teamentity.AccountTeam{ID: t.ID, Name: t.Name})
	}
	return out
}

// FromAccountDataEntityToSection is the account's section. It is there for an
// account in no team too: an import only asks the add-ons whose section a file
// has, and it may join the team, or bring it in, later.
func FromAccountDataEntityToSection(d teamentity.AccountData) json.RawMessage {
	out := accountSection{Teams: make([]accountTeam, len(d.Teams))}
	for i, t := range d.Teams {
		out.Teams[i] = accountTeam{ID: accountdata.FormatID(t.ID), Name: t.Name}
	}
	b, _ := json.Marshal(out) // texts: it cannot fail
	return b
}

// FromSectionToAccountDataImportEntity reads a section being imported, an
// *addon.Refusal when it is not one.
func FromSectionToAccountDataImportEntity(in addon.AccountDataImport) (teamentity.AccountDataImport, error) {
	var s accountSection
	if err := accountdata.Read("teams", in.Data, maxAccountTeams, &s); err != nil {
		return teamentity.AccountDataImport{}, err
	}
	out := teamentity.AccountDataImport{AccountID: in.AccountID, Workspaces: in.Workspaces}
	for _, t := range s.Teams {
		out.Teams = append(out.Teams, t.Name)
	}
	return out, nil
}

// ToImportedWorkspaceModels are what the account's workspaces were called in a
// file.
func ToImportedWorkspaceModels(in teamentity.AccountDataImport) []teammodel.ImportedWorkspace {
	out := make([]teammodel.ImportedWorkspace, 0, len(in.Workspaces))
	for _, old := range slices.Sorted(maps.Keys(in.Workspaces)) {
		out = append(out, teammodel.ImportedWorkspace{UserID: in.AccountID, FileWorkspaceID: old, WorkspaceID: in.Workspaces[old]})
	}
	return out
}

// ToWorkspaceShareModel is a share of parts of the account's workspace with a
// team.
func ToWorkspaceShareModel(id, accountID, teamID, teamWorkspaceID, workspaceID int64, parts teamentity.SharedParts, created, now time.Time) teammodel.WorkspaceShare {
	return teammodel.WorkspaceShare{
		ID: id, TeamID: teamID, TeamWorkspaceID: teamWorkspaceID, WorkspaceID: workspaceID, UserID: accountID, CreatedAt: created, UpdatedAt: now,
		HideTasks: !parts.Tasks, HideMemory: !parts.Memory, ManualTeamSkills: !parts.AutoOptInSkills,
		OwnMission: !parts.TeamMission, OwnSelfLearningNote: !parts.TeamSelfLearningNote,
	}
}

// ToWorkspaceSharedActivityModel is the record, under id, of a workspace named
// name shared as s says.
func ToWorkspaceSharedActivityModel(id int64, at time.Time, name string, s teammodel.WorkspaceShare) teammodel.TeamManagementActivity {
	on := func(off bool) string {
		if off {
			return "off"
		}
		return "on"
	}
	details, _ := json.Marshal(map[string]string{
		"workspaceName": name, "tasks": on(s.HideTasks), "memory": on(s.HideMemory), "autoOptInSkills": on(s.ManualTeamSkills),
		"teamMission": on(s.OwnMission), "teamSelfLearningNote": on(s.OwnSelfLearningNote),
	}) // strings only: it cannot fail
	return teammodel.TeamManagementActivity{
		ID: id, CreatedAt: at, TeamID: s.TeamID, ActorUserID: s.UserID, TargetWorkspaceID: &s.WorkspaceID,
		Action: teammodel.TeamActivityWorkspaceShared, Details: string(details),
	}
}

// ToTeamWorkspaceCreatedActivityModel is the record of a new team workspace,
// under its own id, as no other record has it.
func ToTeamWorkspaceCreatedActivityModel(at time.Time, accountID int64, w teammodel.TeamWorkspace) teammodel.TeamManagementActivity {
	details, _ := json.Marshal(map[string]string{"name": w.Name}) // strings only: it cannot fail
	return teammodel.TeamManagementActivity{
		ID: w.ID, CreatedAt: at, TeamID: w.TeamID, ActorUserID: accountID,
		Action: teammodel.TeamActivityTeamWorkspaceCreated, Details: string(details),
	}
}
