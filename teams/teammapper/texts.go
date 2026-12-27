// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teammapper

import (
	"encoding/json"
	"time"

	"github.com/agentrq/agentrq-pro/teams/teamentity"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
)

// FromTeamWorkspaceModelToTextsEntity is a stored team workspace's mission
// and self-learning note.
func FromTeamWorkspaceModelToTextsEntity(tw teammodel.TeamWorkspace) teamentity.TeamWorkspaceTexts {
	return teamentity.TeamWorkspaceTexts{
		TeamID: tw.TeamID, TeamWorkspaceID: tw.ID, Name: tw.Name,
		Mission: tw.Mission, SelfLearningLoopNote: tw.SelfLearningLoopNote, UpdatedAt: tw.UpdatedAt,
	}
}

// FromSharedTextsModelToEntity is a shared workspace's texts as a copy of
// them into a team workspace reads them.
func FromSharedTextsModelToEntity(s teammodel.SharedTexts) teamentity.SharedTexts {
	return teamentity.SharedTexts{
		Mission: s.Description, SelfLearningLoopNote: s.SelfLearningLoopNote, OwnerID: s.UserID,
		OwnMission: s.OwnMission, OwnSelfLearningNote: s.OwnSelfLearningNote,
	}
}

// ToTeamWorkspaceTextsActivityModel is the record, under id, of a team
// workspace's texts changed.
func ToTeamWorkspaceTextsActivityModel(id int64, at time.Time, teamID, userID int64, name string) teammodel.TeamManagementActivity {
	details, _ := json.Marshal(map[string]string{"name": name}) // strings only: it cannot fail
	return teammodel.TeamManagementActivity{
		ID: id, CreatedAt: at, TeamID: teamID, ActorUserID: userID,
		Action: teammodel.TeamActivityTeamWorkspaceTexts, Details: string(details),
	}
}
