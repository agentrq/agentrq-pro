// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"context"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/authn"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
)

func onFree(db *gorm.DB) *gorm.DB {
	return db.Model(&model.Subscription{}).Where("status = ?", model.StatusFree)
}

func (r *repository) ListFreeEndings(ctx context.Context) (out []model.FreeEnding, err error) {
	err = onFree(r.conn(ctx)).Select("free_ends_at AS ends_at, COUNT(1) AS organizations, SUM(CASE WHEN free_told = 0 THEN 1 ELSE 0 END) AS untold").
		Group("free_ends_at").Order("free_ends_at").Scan(&out).Error
	return out, err
}

func (r *repository) ListFreeOf(ctx context.Context, userID int64) (out []model.FreeOrganization, err error) {
	db := r.conn(ctx)
	err = onFree(db).Select("addon_stripe_subscriptions.organization_id AS id, o.name, addon_stripe_subscriptions.free_ends_at").
		Joins("JOIN (?) AS o ON o.id = addon_stripe_subscriptions.organization_id", authn.OrganizationNames(db)).
		Where("addon_stripe_subscriptions.organization_id IN (?)", authn.Admins(db).Select("organization_id").Where("user_id = ?", userID)).
		Order("o.name, o.id").Scan(&out).Error
	return out, err
}

func (r *repository) SaveFreeEnd(ctx context.Context, which model.FreeWhich, endsAt *time.Time, now time.Time) (int64, error) {
	db := onFree(r.conn(ctx))
	if which.OrganizationID != 0 {
		db = db.Where("organization_id = ?", which.OrganizationID)
	}
	if which.EndsAt != nil {
		db = db.Where("free_ends_at = ?", which.EndsAt)
	}
	set := map[string]any{"updated_at": now, "free_ends_at": endsAt, "free_notice_at": now.Unix(), "free_told_at": nil, "free_told": model.ToldNothing}
	if endsAt == nil {
		// Whoever was told of the date, or is being told now, is told that it
		// is off: 1 is ToldFirst.
		db = db.Where("free_ends_at IS NOT NULL")
		set["free_told"] = gorm.Expr("CASE WHEN free_told = 0 AND free_notice_at <= ? THEN 0 ELSE 1 END", now.Unix())
	}
	res := db.UpdateColumns(set)
	return res.RowsAffected, res.Error
}

func (r *repository) ListFreeDue(ctx context.Context, now time.Time, most int) (out []model.Subscription, err error) {
	err = r.conn(ctx).Where("free_notice_at > 0 AND free_notice_at <= ?", now.Unix()).Order("free_notice_at, organization_id").Limit(most).Find(&out).Error
	return out, err
}

func (r *repository) ClaimFree(ctx context.Context, s model.Subscription, until time.Time) (bool, error) {
	res := r.conn(ctx).Model(&model.Subscription{}).Where("organization_id = ? AND free_notice_at = ? AND readings = ?", s.OrganizationID, s.FreeNoticeAt, s.Readings).
		UpdateColumn("free_notice_at", until.Unix())
	return res.RowsAffected == 1, res.Error
}

func (r *repository) SaveFree(ctx context.Context, s model.Subscription, claimed time.Time) (bool, error) {
	res := r.conn(ctx).Model(&model.Subscription{}).Where("organization_id = ? AND free_notice_at = ? AND readings = ?", s.OrganizationID, claimed.Unix(), s.Readings).
		UpdateColumns(map[string]any{
			"updated_at": s.UpdatedAt, "status": s.Status, "ended_at": s.EndedAt, "free_ends_at": s.FreeEndsAt, "free_told": s.FreeTold, "free_told_at": s.FreeToldAt,
			"free_notice_at": s.FreeNoticeAt, "readings": s.Readings + 1,
		})
	return res.RowsAffected == 1, res.Error
}

func (r *repository) ListAdmins(ctx context.Context, organizationID int64) (ids []int64, err error) {
	err = authn.Admins(r.conn(ctx)).Where("organization_id = ?", organizationID).Order("user_id").Pluck("user_id", &ids).Error
	return ids, err
}

func (r *repository) OrganizationName(ctx context.Context, organizationID int64) (name string, err error) {
	err = authn.OrganizationNames(r.conn(ctx)).Where("id = ?", organizationID).Select("name").Scan(&name).Error
	return name, err
}
