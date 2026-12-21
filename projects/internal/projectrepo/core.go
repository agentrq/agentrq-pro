// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectrepo

import (
	"context"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/projects/internal/coredb"
	"github.com/agentrq/agentrq-pro/projects/internal/coremodel"
	"github.com/agentrq/agentrq/backend/addons/teams"
	"github.com/agentrq/agentrq/backend/addons/teams/teammodel"
)

// What the add-on reads of the Teams add-on's teams, through its API
// (package teams), in the add-on's own transactions: its SQL names none of
// Teams' tables, and joins Teams' queries as derived tables named as the
// tables were, workspace_shares and team_workspaces.

// teamsOf selects the ids of the teams userID is in, for a read's IN (?).
func teamsOf(tx *gorm.DB, userID int64) *gorm.DB {
	return teams.Members(tx).Select("team_id").Where("user_id = ?", userID)
}

// fromShares reads from Teams' workspace shares, as workspace_shares.
func fromShares(tx *gorm.DB) *gorm.DB {
	return tx.Table("(?) AS workspace_shares", teams.WorkspaceShares(tx))
}

// TeamWorkspaceRow is a workspace with the name it is shared under, its
// parent's for a fork, and its owner's name and picture.
type TeamWorkspaceRow struct {
	ID           int64
	Name         string
	ForkOfID     int64
	UserID       int64
	SharedName   string
	OwnerName    string
	OwnerPicture string
}

// TeamRow is a team the user is in, with its issue key, "" while unset.
type TeamRow struct {
	ID       int64
	Name     string
	IssueKey string
}

// ShareRow is a team a workspace is shared with, and whether its tasks are
// held back from it.
type ShareRow struct {
	TeamID    int64
	TeamName  string
	HideTasks bool
}

// GetTeamMember is the user's membership of the team; ErrNotFound when
// they are not in it.
func (r *repository) GetTeamMember(ctx context.Context, teamID, userID int64) (teammodel.TeamMember, error) {
	return teams.Member(r.conn(ctx), teamID, userID)
}

// CanReadTasksInTeam is whether the user, in the team, reads the
// workspace's tasks: it is shared with the team, not archived, with its
// tasks visible.
func (r *repository) CanReadTasksInTeam(ctx context.Context, userID, teamID, workspaceID int64) (bool, error) {
	var n int64
	db := r.conn(ctx)
	err := db.Model(&coremodel.Workspace{}).
		Joins("JOIN (?) AS workspace_shares ON workspace_shares.workspace_id = CASE WHEN workspaces.fork_of_id <> 0 THEN workspaces.fork_of_id ELSE workspaces.id END",
			teams.WorkspaceShares(db)).
		Where("workspace_shares.team_id = ? AND workspace_shares.hide_tasks = ?", teamID, false).
		Where("workspace_shares.team_id IN (?)", teamsOf(db, userID)).
		Where("workspaces.id = ? AND workspaces.archived_at IS NULL", workspaceID).
		Count(&n).Error
	return n > 0, err
}

// TeamWorkspaceInfo is a workspace as a team names it: ErrNotFound when it
// is gone.
func (r *repository) TeamWorkspaceInfo(ctx context.Context, workspaceID int64) (TeamWorkspaceRow, error) {
	return coredb.First[TeamWorkspaceRow](r.conn(ctx).Model(&coremodel.Workspace{}).
		Select("workspaces.id, workspaces.name, workspaces.fork_of_id, workspaces.user_id, "+
			"COALESCE(parent.name, workspaces.name) AS shared_name, COALESCE(users.name, '') AS owner_name, COALESCE(users.picture, '') AS owner_picture").
		Joins("LEFT JOIN workspaces AS parent ON parent.id = workspaces.fork_of_id").
		Joins("LEFT JOIN users ON users.id = workspaces.user_id").
		Where("workspaces.id = ?", workspaceID))
}

// ListTeamMemberIDs is the team's members.
func (r *repository) ListTeamMemberIDs(ctx context.Context, teamID int64) ([]int64, error) {
	ids := []int64{}
	err := teams.Members(r.conn(ctx)).Select("user_id").Where("team_id = ?", teamID).Order("user_id").Pluck("user_id", &ids).Error
	return ids, err
}

// ListUserTeams is the teams the user is in, by name, with their issue
// keys.
func (r *repository) ListUserTeams(ctx context.Context, userID int64) ([]TeamRow, error) {
	rows := []TeamRow{}
	db := r.conn(ctx)
	err := db.Table("(?) AS teams", teams.Teams(db)).
		Select("teams.id, teams.name, COALESCE(addon_projects_team_keys.issue_key, '') AS issue_key").
		Joins("LEFT JOIN addon_projects_team_keys ON addon_projects_team_keys.team_id = teams.id").
		Where("teams.id IN (?)", teamsOf(db, userID)).
		Order("teams.name ASC, teams.id ASC").Scan(&rows).Error
	return rows, err
}

// ListWorkspaceShares is the teams the owner's workspace is shared with, by
// name.
func (r *repository) ListWorkspaceShares(ctx context.Context, userID, workspaceID int64) ([]ShareRow, error) {
	rows := []ShareRow{}
	db := r.conn(ctx)
	err := fromShares(db).
		Select("workspace_shares.team_id, teams.name AS team_name, workspace_shares.hide_tasks").
		Joins("JOIN (?) AS teams ON teams.id = workspace_shares.team_id", teams.Teams(db)).
		Where("workspace_shares.workspace_id = ? AND workspace_shares.user_id = ?", workspaceID, userID).
		Order("teams.name ASC, teams.id ASC").Scan(&rows).Error
	return rows, err
}
