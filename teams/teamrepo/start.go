// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamrepo

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/agentrq/agentrq-pro/internal/workspaceid"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq/backend/addon"
)

// LastStart is when the add-on's last start began, and false when it never
// started.
func (r *Repo) LastStart(ctx context.Context) (time.Time, bool, error) {
	var rows []teammodel.Start
	if err := r.conn(ctx).Where("id = ?", teammodel.StartID).Limit(1).Find(&rows).Error; err != nil {
		return time.Time{}, false, err
	}
	if len(rows) == 0 {
		return time.Time{}, false, nil
	}
	return rows[0].CaughtUpAt, true, nil
}

// MarkStart records a start that began at at, which the next start catches
// up from. One that began before the start recorded, as when two instances
// start together, leaves it.
func (r *Repo) MarkStart(ctx context.Context, at time.Time) error {
	err := r.conn(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&teammodel.Start{ID: teammodel.StartID, CaughtUpAt: at}).Error
	if err != nil {
		return err
	}
	return r.conn(ctx).Model(&teammodel.Start{}).Where("id = ? AND caught_up_at < ?", teammodel.StartID, at).
		UpdateColumn("caught_up_at", at).Error
}

// MoveWorkspaceIDs moves the team rows, and the team log's targets, by the
// workspace id resets, in tx. Moving again changes nothing.
//
// A share made again after a reset is its owner's last word: the one before
// goes, with the skill choices made for it, and one with another team uses
// that team's mission and note only where no later share uses its team's.
func MoveWorkspaceIDs(tx *gorm.DB, resets []addon.WorkspaceIDReset) error {
	if err := settleShares(tx, workspaceid.Latest(resets), workspaceid.Age(resets)); err != nil {
		return err
	}
	return workspaceid.Columns(tx, resets, teammodel.Models()...)
}

// settleShares readies the shares of the workspaces reset to be those of
// one id. It holds their teams first, as every team change does.
func settleShares(tx *gorm.DB, now map[int64]int64, age map[int64]int) error {
	ids, err := workspaceid.Held(tx, teammodel.WorkspaceShare{}.TableName(), "workspace_id", now)
	if err != nil || len(ids) == 0 {
		return err
	}
	for _, id := range ids {
		ids = append(ids, now[id])
	}
	of := func() *gorm.DB { return tx.Model(&teammodel.WorkspaceShare{}).Where("workspace_id IN ?", ids) }
	var teamIDs []int64
	if err := of().Distinct().Order("team_id").Pluck("team_id", &teamIDs).Error; err != nil {
		return err
	}
	for _, id := range teamIDs {
		if err := LockTeam(tx, id); err != nil && !errors.Is(err, addon.ErrNotFound) {
			return err
		}
	}
	var shares []teammodel.WorkspaceShare
	if err := of().Order("id").Find(&shares).Error; err != nil {
		return err
	}
	slices.SortStableFunc(shares, func(a, b teammodel.WorkspaceShare) int {
		return cmp.Compare(age[a.WorkspaceID], age[b.WorkspaceID])
	})
	type key struct{ workspace, team int64 }
	again := map[key]bool{}
	mission, note := map[int64]bool{}, map[int64]bool{}
	for _, s := range shares {
		workspace := s.WorkspaceID
		if to, reset := now[workspace]; reset {
			workspace = to
		}
		k := key{workspace, s.TeamID}
		if again[k] {
			if err := dropTeamSkillChoices(tx, s.TeamID, []int64{s.WorkspaceID}); err != nil {
				return err
			}
			continue
		}
		again[k] = true
		own := map[string]any{}
		if !s.OwnMission && mission[workspace] {
			own["own_mission"] = true
		}
		if !s.OwnSelfLearningNote && note[workspace] {
			own["own_self_learning_note"] = true
		}
		mission[workspace] = mission[workspace] || !s.OwnMission
		note[workspace] = note[workspace] || !s.OwnSelfLearningNote
		if len(own) == 0 {
			continue
		}
		if err := tx.Model(&teammodel.WorkspaceShare{}).Where("id = ?", s.ID).UpdateColumns(own).Error; err != nil {
			return err
		}
	}
	return nil
}

// SharedWorkspaceOwners are the accounts with a workspace shared with a
// team, each once.
func (r *Repo) SharedWorkspaceOwners(ctx context.Context) ([]int64, error) {
	ids := []int64{}
	err := r.conn(ctx).Model(&teammodel.WorkspaceShare{}).Distinct().Order("user_id").Pluck("user_id", &ids).Error
	return ids, err
}
