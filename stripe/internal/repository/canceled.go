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

// canceled are those whose subscription ended, but for those that an admin has
// yet to decide on. That of a deleted account stays
// until Stripe has ended its customer, and is of nobody.
func canceled(db *gorm.DB) *gorm.DB {
	return db.Model(&model.Subscription{}).Where("status = ? AND unknown_price = ? AND reopened = ? AND ended_at IS NOT NULL", model.StatusEnded, false, false).
		Where("addon_stripe_subscriptions.organization_id IN (?)", authn.Organizations(db))
}

func (r *repository) CountCanceled(ctx context.Context) (n int64, err error) {
	err = canceled(r.conn(ctx)).Count(&n).Error
	return n, err
}

func (r *repository) ListCanceled(ctx context.Context, most int) (out []model.CanceledOrganization, err error) {
	db := r.conn(ctx)
	err = canceled(db).Select("organization_id AS id, o.name, ended_at, canceled_ended_at AS told_of, canceled_deletes_at AS deletes_at, canceled_would_delete_at AS would_delete_at, canceled_confirmed_at AS confirmed_at").
		Joins("JOIN (?) AS o ON o.id = addon_stripe_subscriptions.organization_id", authn.OrganizationNames(db)).
		// The databases do not agree on where a null goes.
		Order("CASE WHEN canceled_ended_at = ended_at AND canceled_confirmed_at IS NOT NULL THEN 2 WHEN canceled_ended_at = ended_at AND COALESCE(canceled_deletes_at, canceled_would_delete_at) IS NOT NULL THEN 0 ELSE 1 END, CASE WHEN canceled_ended_at = ended_at AND canceled_confirmed_at IS NULL THEN COALESCE(canceled_deletes_at, canceled_would_delete_at) END, ended_at DESC, organization_id").
		Limit(most).Scan(&out).Error
	return out, err
}

func (r *repository) ListCanceledDue(ctx context.Context, now time.Time, most int) (out []model.Subscription, err error) {
	db := r.conn(ctx)
	other := canceled(db).Select("organization_id").Where("canceled_ended_at IS NULL OR canceled_ended_at <> ended_at")
	// What a later release wrote is left to that release.
	err = db.Where("status <= ? AND canceled_told <= ?", model.StatusLast, model.CanceledLast).
		Where("canceled_notice_at > 0 AND canceled_notice_at <= ? OR organization_id IN (?)", now.Unix(), other).
		Order("canceled_notice_at, organization_id").Limit(most).Find(&out).Error
	return out, err
}

func (r *repository) ListAdminsOf(ctx context.Context, organizations []int64) (out []model.Admin, err error) {
	err = authn.Admins(r.conn(ctx)).Where("organization_id IN ?", organizations).Select("organization_id, user_id").Order("organization_id, user_id").Scan(&out).Error
	return out, err
}

func canceledColumns(s model.Subscription) map[string]any {
	return map[string]any{
		"updated_at": s.UpdatedAt, "canceled_ended_at": s.CanceledEndedAt, "canceled_told": s.CanceledTold, "canceled_deletes_at": s.CanceledDeletesAt, "canceled_would_delete_at": s.CanceledWouldDeleteAt, "canceled_confirmed_at": s.CanceledConfirmedAt, "canceled_would_warn": s.CanceledWouldWarn, "canceled_notice_at": s.CanceledNoticeAt,
	}
}

func (r *repository) ClaimCanceled(ctx context.Context, was, is model.Subscription) (bool, error) {
	res := r.conn(ctx).Model(&model.Subscription{}).
		Where("organization_id = ? AND canceled_notice_at = ? AND canceled_told = ? AND readings = ?", was.OrganizationID, was.CanceledNoticeAt, was.CanceledTold, was.Readings).
		UpdateColumns(canceledColumns(is))
	return res.RowsAffected == 1, res.Error
}

func (r *repository) SaveCanceled(ctx context.Context, is, claim model.Subscription) error {
	return r.conn(ctx).Model(&model.Subscription{}).
		Where(map[string]any{"organization_id": claim.OrganizationID, "canceled_notice_at": claim.CanceledNoticeAt, "canceled_ended_at": claim.CanceledEndedAt}).
		UpdateColumns(canceledColumns(is)).Error
}

func (r *repository) SaveCanceledDue(ctx context.Context, told []model.CanceledTold, now, after time.Time) error {
	// An older release leaves the date it would have been on as it was, and
	// has nobody look again.
	const lost = "canceled_told = ? AND (canceled_would_delete_at IS NULL OR canceled_notice_at = 0 AND (canceled_confirmed_at IS NULL OR canceled_confirmed_at < canceled_ended_at))"
	return canceled(r.conn(ctx)).Where("(canceled_told IN ? OR "+lost+") AND (canceled_notice_at = 0 OR canceled_notice_at > ?)", told, model.CanceledToldEnd, after.Unix()).
		UpdateColumn("canceled_notice_at", now.Unix()).Error
}
