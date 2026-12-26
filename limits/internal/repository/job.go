// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"context"
	"time"

	"gorm.io/gorm/clause"

	"github.com/agentrq/agentrq-pro/authn"
	"github.com/agentrq/agentrq-pro/limits/internal/model"
)

func (r *repository) Accounts(ctx context.Context, after int64, most int) ([]int64, error) {
	var out []int64
	// What an account makes belongs to the membership with its own id.
	err := authn.Memberships(r.conn(ctx)).Where("id = user_id AND id > ?", after).Order("id").Limit(most).Pluck("id", &out).Error
	return out, err
}

func (r *repository) StartJob(ctx context.Context, name string, by int64, now, until time.Time) (bool, error) {
	db := r.conn(ctx)
	if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&model.Job{Name: name, CreatedAt: now}).Error; err != nil {
		return false, err
	}
	res := db.Model(&model.Job{}).Where("name = ? AND next_at <= ? AND held_until <= ?", name, now.Unix(), now.Unix()).
		UpdateColumns(map[string]any{"held_by": by, "held_until": until.Unix()})
	return res.RowsAffected == 1, res.Error
}

func (r *repository) HoldJob(ctx context.Context, name string, by int64, until time.Time) (bool, error) {
	res := r.conn(ctx).Model(&model.Job{}).Where("name = ? AND held_by = ?", name, by).UpdateColumn("held_until", until.Unix())
	return res.RowsAffected == 1, res.Error
}

func (r *repository) EndJob(ctx context.Context, name string, by int64, next time.Time) error {
	return r.conn(ctx).Model(&model.Job{}).Where("name = ? AND held_by = ?", name, by).
		UpdateColumns(map[string]any{"held_until": 0, "next_at": next.Unix()}).Error
}
