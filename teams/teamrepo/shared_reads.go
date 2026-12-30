// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamrepo

import (
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/teams/teammodel"
)

// The queries another add-on reads Teams' rows through, in its own
// transaction, tx, each selecting the columns it names.

// SelectMembers selects every team's members: team_id and user_id.
func SelectMembers(tx *gorm.DB) *gorm.DB {
	return tx.Model(&teammodel.TeamMember{}).Select("team_id, user_id")
}

// SelectTeams selects every team: id and name.
func SelectTeams(tx *gorm.DB) *gorm.DB {
	return tx.Model(&teammodel.Team{}).Select("id, name")
}

// SelectTeamsWithOthers selects the teams that somebody other than the account
// is in, or holds an open invitation to at now: id and name.
func SelectTeamsWithOthers(tx *gorm.DB, accountID int64, now time.Time) *gorm.DB {
	in := tx.Model(&teammodel.TeamMember{}).Select("team_id").Where("user_id <> ?", accountID)
	invited := tx.Model(&teammodel.TeamInvitation{}).Select("team_id").Where("expires_at > ? AND "+PendingInvitation, now)
	return SelectTeams(tx).Where("id IN (?) OR id IN (?)", in, invited)
}

// SelectWorkspaceShares selects every workspace shared with a team, as its owner
// shared it (a fork is never shared: it follows its parent): team_id,
// workspace_id, user_id (the owner), hide_tasks (its tasks held back from
// the team) and team_workspace_id (the team workspace it shows in).
func SelectWorkspaceShares(tx *gorm.DB) *gorm.DB {
	return tx.Model(&teammodel.WorkspaceShare{}).Select("team_id, workspace_id, user_id, hide_tasks, team_workspace_id")
}

// SelectTeamWorkspaces selects every team workspace: id, team_id, name, and
// name_key, which orders them as the team lists them.
func SelectTeamWorkspaces(tx *gorm.DB) *gorm.DB {
	return tx.Model(&teammodel.TeamWorkspace{}).Select("id, team_id, name, name_key")
}

// SelectPanoDocShares selects every Pano doc shared with a team: team_id, doc_id
// and user_id (its owner).
func SelectPanoDocShares(tx *gorm.DB) *gorm.DB {
	return tx.Model(&teammodel.PanoDocShare{}).Select("team_id, doc_id, user_id")
}
