// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/authn"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
)

func (r *repository) SaveSeen(ctx context.Context, plan int16, now time.Time) error {
	return r.conn(ctx).Model(&model.Plan{}).Where("id = ? AND seen_at < ?", plan, now.Unix()).UpdateColumn("seen_at", now.Unix()).Error
}

func (r *repository) SaveSeenAgain(ctx context.Context, plan int16, now, before time.Time) (bool, error) {
	res := r.conn(ctx).Model(&model.Plan{}).Where("id = ? AND seen_at > 0 AND seen_at < ?", plan, before.Unix()).UpdateColumn("seen_at", now.Unix())
	return res.RowsAffected == 1, res.Error
}

func (r *repository) SaveAway(ctx context.Context, plan int16, now, last time.Time) error {
	return r.conn(ctx).Model(&model.Plan{}).Where("id = ?", plan).UpdateColumns(map[string]any{
		"away_since": gorm.Expr("CASE WHEN away_since = 0 OR away_at < ? THEN ? ELSE away_since END", last.Unix(), now.Unix()),
		"away_at":    now.Unix(),
	}).Error
}

func (r *repository) GetAway(ctx context.Context, plan int16) (out model.Away, err error) {
	err = r.conn(ctx).Model(&model.Plan{}).Where("id = ?", plan).Select("away_since, away_at").Scan(&out).Error
	return out, err
}

func (r *repository) SaveAnswered(ctx context.Context, plan int16) error {
	return r.conn(ctx).Model(&model.Plan{}).Where("id = ?", plan).UpdateColumns(map[string]any{"away_since": 0, "away_at": 0}).Error
}

// closed are the organizations at one of statuses, but for those that pay a
// price not known here, and those that an admin has yet to decide on. That of a
// deleted account stays until Stripe has ended its customer, and is of nobody.
func closed(db *gorm.DB, statuses []model.Status) *gorm.DB {
	return db.Model(&model.Subscription{}).Where("status IN ? AND unknown_price = ? AND reopened = ? AND organization_id IN (?)", statuses, false, false, authn.Organizations(db))
}

func (r *repository) CountClosed(ctx context.Context, statuses []model.Status) (n int64, err error) {
	err = closed(r.conn(ctx), statuses).Count(&n).Error
	return n, err
}

func (r *repository) SaveReopened(ctx context.Context, statuses []model.Status, now time.Time) error {
	// They go on working: a date they were told for their data does not stand,
	// and once an admin has decided they are told anew.
	set := canceledColumns(model.Subscription{UpdatedAt: now})
	set["reopened"], set["readings"] = true, gorm.Expr("readings + 1")
	set["free_deletes_at"], set["free_deletes_told"] = nil, nil
	gone := goneColumns(now)
	gone["reopened"], gone["readings"] = true, set["readings"]
	gone["free_deletes_at"], gone["free_deletes_told"] = nil, nil
	return r.conn(ctx).Transaction(func(tx *gorm.DB) error {
		return errors.Join(
			closed(tx, statuses).Where("canceled_deleted_at IS NULL").UpdateColumns(set).Error,
			closed(tx, statuses).UpdateColumns(gone).Error,
		)
	})
}

// reopened are those at one of statuses that an admin has yet to decide on.
func reopened(db *gorm.DB, statuses []model.Status) *gorm.DB {
	return db.Model(&model.Subscription{}).Where("reopened = ? AND status IN ? AND organization_id IN (?)", true, statuses, authn.Organizations(db))
}

func (r *repository) CountReopened(ctx context.Context, statuses []model.Status) (n int64, err error) {
	err = reopened(r.conn(ctx), statuses).Count(&n).Error
	return n, err
}

// freeColumns are those of an organization that gets the Free plan as free has
// it. The subscription's id stays: it tells a later reading that this one was
// over before. So does when they were first told of an end of the plan, for an
// email that has another name for it.
func freeColumns(free model.Subscription, now time.Time) map[string]any {
	return map[string]any{
		"reopened": false, "updated_at": now, "readings": gorm.Expr("readings + 1"),
		"status": free.Status, "plan_id": free.PlanID, "plan_since": free.PlanSince, "price_id": "", "agent_price_id": "",
		"seats": 0, "extra_agents": 0, "ended_at": nil, "paid_until": nil, "ends_at": nil,
		"free_ends_at": nil, "free_told": 0, "free_notice_at": 0, "free_deletes_at": nil, "free_deletes_told": nil,
	}
}

func (r *repository) SaveDecided(ctx context.Context, statuses []model.Status, free *model.Subscription, now time.Time) (int64, error) {
	set := map[string]any{"reopened": false, "updated_at": now, "readings": gorm.Expr("readings + 1")}
	if free != nil {
		set = freeColumns(*free, now)
	}
	res := reopened(r.conn(ctx), statuses).UpdateColumns(set)
	return res.RowsAffected, res.Error
}
