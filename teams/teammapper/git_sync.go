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

// FromSaveTeamGitSyncEntityToModel is the row of the git sync a member sets,
// of the target as the git host names it.
func FromSaveTeamGitSyncEntityToModel(req teamentity.SaveTeamGitSyncRequest, id int64, repo, branch string, at time.Time) teammodel.TeamWorkspaceGitSync {
	return teammodel.TeamWorkspaceGitSync{
		ID: id, CreatedAt: at, UpdatedAt: at, TeamID: req.TeamID, TeamWorkspaceID: req.TeamWorkspaceID,
		UserID: req.UserID, Provider: req.Provider, Repo: repo, Branch: branch,
	}
}

// FromTeamGitSyncModelToEntity is a stored git sync, and how its last push
// went.
func FromTeamGitSyncModelToEntity(t teammodel.TeamWorkspaceGitSync) *teamentity.TeamGitSync {
	return &teamentity.TeamGitSync{
		Enabled: true, Provider: t.Provider, Repo: t.Repo, Branch: t.Branch,
		LastSyncedAt: t.LastSyncedAt, LastCommit: t.LastCommit, LastURL: t.LastURL, LastError: t.LastError,
	}
}

// ToTeamGitSyncActivityModel is the record, under id, of a team workspace's
// git sync set, or stopped when repo is empty, so the team sees who sends its
// skills where.
func ToTeamGitSyncActivityModel(id int64, at time.Time, teamID, userID int64, name, provider, repo, branch string) teammodel.TeamManagementActivity {
	details, _ := json.Marshal(map[string]string{"name": name, "provider": provider, "repo": repo, "branch": branch}) // strings only: it cannot fail
	return teammodel.TeamManagementActivity{
		ID: id, CreatedAt: at, TeamID: teamID, ActorUserID: userID,
		Action: teammodel.TeamActivityTeamWorkspaceGitSync, Details: string(details),
	}
}
