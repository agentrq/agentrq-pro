// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teammapper

import (
	"encoding/json"
	"time"

	"github.com/agentrq/agentrq/backend/addon"

	"github.com/agentrq/agentrq-pro/internal/accountdata"
	"github.com/agentrq/agentrq-pro/teams/teamentity"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
)

// AccountDataVersion is the shape of the section below. Raise it when a field
// changes its meaning or goes, not when one is added.
const AccountDataVersion = 1

// maxAccountRecords is how many teams, team workspaces, shares and names a
// section may hold.
const maxAccountRecords = 100_000

// The section as the file has it. Its fields only grow: a file of an older
// server has to be read too.
type (
	accountSection struct {
		Teams []accountTeam `json:"teams"`
	}
	accountTeam struct {
		ID           string                 `json:"id"`
		Name         string                 `json:"name"`
		CreatedAt    time.Time              `json:"createdAt"`
		OtherMembers int                    `json:"otherMembers"`
		Invitations  int                    `json:"openInvitations"`
		Workspaces   []accountTeamWorkspace `json:"teamWorkspaces"`
		Shares       []accountShare         `json:"sharedWorkspaces"`
		Docs         []accountDocShare      `json:"sharedPanoDocs"`
	}
	accountTeamWorkspace struct {
		ID                   string    `json:"id"`
		Name                 string    `json:"name"`
		Mission              string    `json:"mission"`
		SelfLearningLoopNote string    `json:"selfLearningLoopNote"`
		CreatedAt            time.Time `json:"createdAt"`
		// Skills are the names of what does not come along.
		Skills  []string `json:"skillNames"`
		GitSync bool     `json:"gitSync"`
	}
	accountShare struct {
		WorkspaceID          string    `json:"workspaceId"`
		TeamWorkspaceID      string    `json:"teamWorkspaceId"`
		CreatedAt            time.Time `json:"createdAt"`
		Tasks                bool      `json:"tasks"`
		Memory               bool      `json:"memory"`
		AutoOptInSkills      bool      `json:"autoOptInSkills"`
		TeamMission          bool      `json:"teamMission"`
		TeamSelfLearningNote bool      `json:"teamSelfLearningNote"`
	}
	accountDocShare struct {
		DocID     string    `json:"docId"`
		CreatedAt time.Time `json:"createdAt"`
	}
)

// FromAccountDataEntityToSection is the account's section, nil when it is in
// no team.
func FromAccountDataEntityToSection(d teamentity.AccountData) json.RawMessage {
	if len(d.Teams) == 0 {
		return nil
	}
	out := accountSection{Teams: make([]accountTeam, len(d.Teams))}
	for i, t := range d.Teams {
		v := accountTeam{
			ID: accountdata.FormatID(t.ID), Name: t.Name, CreatedAt: t.CreatedAt.UTC(), OtherMembers: t.OtherMembers, Invitations: t.Invitations,
			Workspaces: make([]accountTeamWorkspace, len(t.Workspaces)), Shares: make([]accountShare, len(t.Shares)), Docs: make([]accountDocShare, len(t.Docs)),
		}
		for j, w := range t.Workspaces {
			v.Workspaces[j] = accountTeamWorkspace{
				ID: accountdata.FormatID(w.ID), Name: w.Name, Mission: w.Mission, SelfLearningLoopNote: w.SelfLearningLoopNote,
				CreatedAt: w.CreatedAt.UTC(), Skills: append([]string{}, w.Skills...), GitSync: w.GitSync,
			}
		}
		for j, s := range t.Shares {
			v.Shares[j] = accountShare{
				WorkspaceID: accountdata.FormatID(s.WorkspaceID), TeamWorkspaceID: accountdata.FormatID(s.TeamWorkspaceID), CreatedAt: s.CreatedAt.UTC(),
				Tasks: s.Parts.Tasks, Memory: s.Parts.Memory, AutoOptInSkills: s.Parts.AutoOptInSkills,
				TeamMission: s.Parts.TeamMission, TeamSelfLearningNote: s.Parts.TeamSelfLearningNote,
			}
		}
		for j, s := range t.Docs {
			v.Docs[j] = accountDocShare{DocID: accountdata.FormatID(s.DocID), CreatedAt: s.CreatedAt.UTC()}
		}
		out.Teams[i] = v
	}
	b, _ := json.Marshal(out) // texts, numbers and times of rows: it cannot fail
	return b
}

// FromSectionToAccountDataImportEntity reads a section being imported, an
// *addon.Refusal when it is not one. An id that is none reads as -1.
func FromSectionToAccountDataImportEntity(in addon.AccountDataImport) (teamentity.AccountDataImport, error) {
	var s accountSection
	if err := accountdata.Read("teams", in.Data, maxAccountRecords, &s); err != nil {
		return teamentity.AccountDataImport{}, err
	}
	out := teamentity.AccountDataImport{AccountID: in.AccountID, Cutoff: in.Cutoff, Workspaces: in.Workspaces}
	for _, t := range s.Teams {
		e := teamentity.AccountTeam{ID: accountdata.ParseID(t.ID), Name: t.Name, CreatedAt: t.CreatedAt, OtherMembers: t.OtherMembers, Invitations: t.Invitations}
		for _, w := range t.Workspaces {
			e.Workspaces = append(e.Workspaces, teamentity.AccountTeamWorkspace{
				ID: accountdata.ParseID(w.ID), Name: w.Name, Mission: w.Mission, SelfLearningLoopNote: w.SelfLearningLoopNote,
				CreatedAt: w.CreatedAt, Skills: w.Skills, GitSync: w.GitSync,
			})
		}
		for _, w := range t.Shares {
			e.Shares = append(e.Shares, teamentity.AccountShare{
				WorkspaceID: accountdata.ParseID(w.WorkspaceID), TeamWorkspaceID: accountdata.ParseID(w.TeamWorkspaceID), CreatedAt: w.CreatedAt,
				Parts: teamentity.SharedParts{Tasks: w.Tasks, Memory: w.Memory, AutoOptInSkills: w.AutoOptInSkills, TeamMission: w.TeamMission, TeamSelfLearningNote: w.TeamSelfLearningNote},
			})
		}
		for _, d := range t.Docs {
			e.Docs = append(e.Docs, teamentity.AccountDocShare{DocID: accountdata.ParseID(d.DocID), CreatedAt: d.CreatedAt})
		}
		out.Data.Teams = append(out.Data.Teams, e)
	}
	return out, nil
}

// FromAccountTeamsModelToEntity puts what is in each team into it.
func FromAccountTeamsModelToEntity(rows teammodel.AccountTeams) teamentity.AccountData {
	skills, synced := map[int64][]string{}, map[int64]bool{}
	for _, s := range rows.Skills {
		skills[s.TeamWorkspaceID] = append(skills[s.TeamWorkspaceID], s.Name)
	}
	for _, id := range rows.GitSyncs {
		synced[id] = true
	}
	out := teamentity.AccountData{Teams: make([]teamentity.AccountTeam, len(rows.Teams))}
	at := make(map[int64]*teamentity.AccountTeam, len(rows.Teams))
	for i, t := range rows.Teams {
		out.Teams[i] = teamentity.AccountTeam{ID: t.ID, Name: t.Name, CreatedAt: t.CreatedAt, OtherMembers: max(rows.Members[t.ID]-1, 0), Invitations: rows.Invitations[t.ID]}
		at[t.ID] = &out.Teams[i]
	}
	for _, w := range rows.Workspaces {
		t := at[w.TeamID]
		t.Workspaces = append(t.Workspaces, teamentity.AccountTeamWorkspace{
			ID: w.ID, Name: w.Name, Mission: w.Mission, SelfLearningLoopNote: w.SelfLearningLoopNote, CreatedAt: w.CreatedAt,
			Skills: skills[w.ID], GitSync: synced[w.ID],
		})
	}
	for _, s := range rows.Shares {
		t := at[s.TeamID]
		t.Shares = append(t.Shares, teamentity.AccountShare{
			WorkspaceID: s.WorkspaceID, TeamWorkspaceID: s.TeamWorkspaceID, CreatedAt: s.CreatedAt,
			Parts: teamentity.SharedParts{
				Tasks: !s.HideTasks, Memory: !s.HideMemory, AutoOptInSkills: !s.ManualTeamSkills,
				TeamMission: !s.OwnMission, TeamSelfLearningNote: !s.OwnSelfLearningNote,
			},
		})
	}
	for _, s := range rows.Docs {
		t := at[s.TeamID]
		t.Docs = append(t.Docs, teamentity.AccountDocShare{DocID: s.DocID, CreatedAt: s.CreatedAt})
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
