// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamrepo

import (
	"context"
	"errors"

	"gorm.io/gorm/clause"

	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq/backend/addon"
)

// GetGitSync is a team workspace's git sync, nil when it has none.
func (r *Repo) GetGitSync(ctx context.Context, teamWorkspaceID int64) (*teammodel.TeamWorkspaceGitSync, error) {
	row, err := first[teammodel.TeamWorkspaceGitSync](r.conn(ctx).Where("team_workspace_id = ?", teamWorkspaceID))
	if errors.Is(err, addon.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// SaveGitSync makes row its team workspace's git sync in place of any it
// had. The last push is forgotten, so a new target is pushed whole.
func (r *Repo) SaveGitSync(ctx context.Context, row teammodel.TeamWorkspaceGitSync) error {
	return r.conn(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "team_workspace_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"updated_at", "user_id", "provider", "repo", "branch", "digest", "last_synced_at", "last_commit", "last_url", "last_error"}),
	}).Create(&row).Error
}

// DeleteGitSync removes a team workspace's git sync; false when it has none.
func (r *Repo) DeleteGitSync(ctx context.Context, teamWorkspaceID int64) (bool, error) {
	res := r.conn(ctx).Where("team_workspace_id = ?", teamWorkspaceID).Delete(&teammodel.TeamWorkspaceGitSync{})
	return res.RowsAffected > 0, res.Error
}

// ListTeamWorkspaceGitSyncs is the git syncs of the team workspaces of the
// teams the account is in: those a change of its team skills can reach.
func (r *Repo) ListTeamWorkspaceGitSyncs(ctx context.Context, userID int64) ([]teammodel.TeamWorkspaceGitSync, error) {
	out := []teammodel.TeamWorkspaceGitSync{}
	teams := r.conn(ctx).Model(&teammodel.TeamMember{}).Select("team_id").Where("user_id = ?", userID)
	err := r.conn(ctx).Where("team_id IN (?)", teams).Order("id asc").Find(&out).Error
	return out, err
}

// ListTeamSharedWorkspaces are the workspaces shared with a team the
// account is in, whose syncs push its memory and the team's skills too.
func (r *Repo) ListTeamSharedWorkspaces(ctx context.Context, userID int64) ([]int64, error) {
	ids := []int64{}
	err := r.conn(ctx).Table("addon_teams_workspace_shares").
		Joins("JOIN addon_teams_members ON addon_teams_members.team_id = addon_teams_workspace_shares.team_id").
		Where("addon_teams_members.user_id = ?", userID).Distinct().Order("addon_teams_workspace_shares.workspace_id").
		Pluck("addon_teams_workspace_shares.workspace_id", &ids).Error
	return ids, err
}

// ListFailedTeamGitSyncAccounts is the members a team workspace sync whose
// last push failed, or was held back, pushes as.
func (r *Repo) ListFailedTeamGitSyncAccounts(ctx context.Context) ([]int64, error) {
	return failedGitSyncAccounts(r.conn(ctx), &teammodel.TeamWorkspaceGitSync{})
}

// HasFailedTeamGitSync reports whether a team workspace sync the account
// pushes as last failed, or was held back.
func (r *Repo) HasFailedTeamGitSync(ctx context.Context, userID int64) (bool, error) {
	return hasFailedGitSync(r.conn(ctx), &teammodel.TeamWorkspaceGitSync{}, userID)
}

// RecordTeamWorkspaceGitSync stores how a push of the sync went, as
// RecordWorkspaceGitSync does.
func (r *Repo) RecordTeamWorkspaceGitSync(ctx context.Context, row teammodel.TeamWorkspaceGitSync) error {
	return r.conn(ctx).Model(&teammodel.TeamWorkspaceGitSync{}).Where("id = ?", row.ID).Updates(map[string]any{
		"digest": row.Digest, "last_synced_at": row.LastSyncedAt, "last_commit": row.LastCommit,
		"last_url": row.LastURL, "last_error": row.LastError,
	}).Error
}
