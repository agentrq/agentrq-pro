// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/agentrq/agentrq-pro/limits/internal/model"
)

func (r *repository) job(ctx context.Context, name string) *gorm.DB {
	return r.conn(ctx).Model(&model.Job{}).Where("name = ?", name)
}

func (r *repository) CreateJob(ctx context.Context, name string, at time.Time) error {
	return r.conn(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&model.Job{Name: name, CreatedAt: at}).Error
}

func (r *repository) SaveJobSeen(ctx context.Context, name string, at time.Time) error {
	return r.job(ctx, name).UpdateColumn("seen_at", at.Unix()).Error
}

func (r *repository) SaveStaleJobSeen(ctx context.Context, name string, before, at time.Time) (bool, error) {
	res := r.job(ctx, name).Where("seen_at < ?", before.Unix()).UpdateColumn("seen_at", at.Unix())
	return res.RowsAffected > 0, res.Error
}

func (r *repository) HoldDueJob(ctx context.Context, name string, by int64, now, until time.Time) (bool, error) {
	res := r.job(ctx, name).Where("next_at <= ? AND held_until <= ?", now.Unix(), now.Unix()).
		UpdateColumns(map[string]any{"run": by, "held_until": until.Unix()})
	return res.RowsAffected == 1, res.Error
}

func (r *repository) HoldJob(ctx context.Context, name string, by int64, now, until time.Time) (bool, error) {
	// Whoever does it looks at it too.
	res := r.job(ctx, name).Where("run = ?", by).
		UpdateColumns(map[string]any{"held_until": until.Unix(), "seen_at": now.Unix()})
	return res.RowsAffected == 1, res.Error
}

func (r *repository) SaveJobEnd(ctx context.Context, name string, by int64, next time.Time) error {
	return r.job(ctx, name).Where("run = ?", by).
		UpdateColumns(map[string]any{"held_until": 0, "next_at": next.Unix()}).Error
}
