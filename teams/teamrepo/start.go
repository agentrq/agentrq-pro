// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamrepo

import (
	"context"
	"errors"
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

// MarkStart records a start that began at at. One that began before the start
// recorded, as when two instances start together, leaves it.
func (r *Repo) MarkStart(ctx context.Context, at time.Time) error {
	err := r.conn(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&teammodel.Start{ID: teammodel.StartID, CaughtUpAt: at}).Error
	if err != nil {
		return err
	}
	return r.conn(ctx).Model(&teammodel.Start{}).Where("id = ? AND caught_up_at < ?", teammodel.StartID, at).
		UpdateColumn("caught_up_at", at).Error
}

// MoveWorkspaceIDs moves the team rows still under a workspace's former id to
// the one it has now, in one transaction; moved already, nothing moves. Each
// workspace with a row to move is held, as a change of its shares holds it, so
// none starts using a team's mission beside a share that moves; no other is.
func (r *Repo) MoveWorkspaceIDs(ctx context.Context, resets []addon.WorkspaceIDReset) error {
	if len(resets) == 0 {
		return nil
	}
	return r.conn(ctx).Transaction(func(tx *gorm.DB) error {
		named, err := namedWorkspaces(tx)
		if err != nil {
			return err
		}
		for _, m := range workspaceid.Moves(named, resets) {
			var held []int64
			if err := tx.Model(&Workspace{}).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", m.New).Pluck("id", &held).Error; err != nil {
				return err
			}
			if err := MoveWorkspaceID(tx, m.Old, m.New); err != nil {
				return err
			}
		}
		return nil
	})
}

// namedWorkspaces are the ids of the workspaces that MoveWorkspaceID's rows
// name.
func namedWorkspaces(tx *gorm.DB) ([]int64, error) {
	var named []int64
	pluck := func(m any, column string) error {
		var ids []int64
		err := tx.Model(m).Where(column+" IS NOT NULL").Distinct().Pluck(column, &ids).Error
		named = append(named, ids...)
		return err
	}
	errs := []error{pluck(&teammodel.TeamManagementActivity{}, "target_workspace_id")}
	for _, m := range WorkspaceRows {
		errs = append(errs, pluck(m, "workspace_id"))
	}
	return named, errors.Join(errs...)
}

// SharedWorkspaceOwners are the accounts with a workspace shared with a
// team, each once.
func (r *Repo) SharedWorkspaceOwners(ctx context.Context) ([]int64, error) {
	ids := []int64{}
	err := r.conn(ctx).Model(&teammodel.WorkspaceShare{}).Distinct().Order("user_id").Pluck("user_id", &ids).Error
	return ids, err
}
