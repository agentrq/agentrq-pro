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
	err = canceled(db).Select("organization_id AS id, o.name, ended_at, canceled_ended_at AS told_of, canceled_deletes_at AS deletes_at, canceled_would_delete_at AS would_delete_at, canceled_confirmed_at AS confirmed_at, canceled_deleted_at AS deleted_at").
		Joins("JOIN (?) AS o ON o.id = addon_stripe_subscriptions.organization_id", authn.OrganizationNames(db)).
		// The databases do not agree on where a null goes.
		Order("CASE WHEN canceled_ended_at = ended_at AND canceled_confirmed_at IS NOT NULL THEN 2 WHEN canceled_ended_at = ended_at AND COALESCE(canceled_deletes_at, canceled_would_delete_at) IS NOT NULL THEN 0 ELSE 1 END, CASE WHEN canceled_ended_at = ended_at AND canceled_confirmed_at IS NULL THEN COALESCE(canceled_deletes_at, canceled_would_delete_at) END, ended_at DESC, organization_id").
		Limit(most).Scan(&out).Error
	return out, err
}

func (r *repository) ListCanceledDue(ctx context.Context, now time.Time, most int) (out []model.Subscription, err error) {
	db := r.conn(ctx)
	// Also whoever was told nothing, and nobody is to look at: what they had may
	// have been deleted before they could work again.
	const unseen = "canceled_ended_at IS NULL OR canceled_ended_at <> ended_at OR canceled_told = ? AND canceled_notice_at = 0"
	other := canceled(db).Select("organization_id").Where(unseen, model.CanceledUntold)
	// After Free only where there is a date: without one there is nothing to tell.
	free := freeOver(db).Select("organization_id").Where("free_deletes_at IS NOT NULL").Where(unseen, model.CanceledUntold)
	// What a later release wrote is left to that release.
	err = db.Where("status <= ? AND canceled_told <= ?", model.StatusLast, model.CanceledLast).
		Where("canceled_notice_at > 0 AND canceled_notice_at <= ? OR organization_id IN (?) OR organization_id IN (?)", now.Unix(), other, free).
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
		"canceled_due_at": s.CanceledDueAt, "canceled_deleting_at": s.CanceledDeletingAt, "canceled_deleted_at": s.CanceledDeletedAt,
		// That an account was emptied is of the end it was emptied for.
		"canceled_emptied_at": gorm.Expr("CASE WHEN canceled_ended_at = ? THEN canceled_emptied_at END", s.CanceledEndedAt),
	}
}

// goneColumns are for one whose data was deleted, and that could work since:
// that it was stays known whatever else is forgotten, or an email would say that
// it is there. Whether there is any again is looked at before the next one.
func goneColumns(now time.Time) map[string]any {
	return map[string]any{"updated_at": now, "canceled_told": model.CanceledUntold, "canceled_notice_at": 0}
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
	// Their date was taken from them, and nobody told them so.
	const undated = "canceled_told IN (2, 3) AND canceled_deletes_at IS NULL"
	return canceled(r.conn(ctx)).Where("(canceled_told IN ? OR "+lost+" OR "+undated+") AND (canceled_notice_at = 0 OR canceled_notice_at > ?)", told, model.CanceledToldEnd, after.Unix()).
		UpdateColumn("canceled_notice_at", now.Unix()).Error
}

func (r *repository) HoldDeletions(ctx context.Context, plan int16) error {
	return r.conn(ctx).Model(&model.Plan{}).Where("id = ?", plan).UpdateColumn("seen_at", gorm.Expr("seen_at")).Error
}

func (r *repository) CountDeletions(ctx context.Context, organizationID int64, since, sinceFree, now time.Time) (n model.Deletions, err error) {
	err = r.conn(ctx).Model(&model.Subscription{}).Where("canceled_deleted_at IS NOT NULL OR canceled_deleting_at IS NOT NULL").
		Select("COUNT(CASE WHEN canceled_deleted_at > ? AND status <> 8 THEN 1 END) AS done, COUNT(CASE WHEN canceled_deleted_at >= ? AND status = 8 THEN 1 END) AS after_free, COUNT(CASE WHEN canceled_deleting_at IS NOT NULL AND canceled_notice_at > ? AND organization_id <> ? THEN 1 END) AS running", since, sinceFree, now.Unix(), organizationID).
		Scan(&n).Error
	return n, err
}

// stillDue is the row of claim, if the data of its organization is still to be
// deleted at the time at: nobody has read it since it had readings. Once one of
// its accounts is emptied a reading stops nothing.
func stillDue(db *gorm.DB, claim model.Subscription, readings int64, at time.Time) *gorm.DB {
	over := canceled(db)
	if claim.Status == model.StatusFreeEnded {
		over = freeOver(db).Where("free_deletes_at IS NOT NULL")
	}
	return over.Where("free_kept = ?", false).
		Where("addon_stripe_subscriptions.organization_id = ? AND canceled_notice_at = ? AND canceled_ended_at = ? AND ended_at = canceled_ended_at", claim.OrganizationID, claim.CanceledNoticeAt, claim.CanceledEndedAt).
		Where("canceled_told = ? AND canceled_deletes_at <= ? AND canceled_deleting_at IS NOT NULL", model.CanceledWarned, at).
		Where("(readings = ? OR canceled_emptied_at IS NOT NULL) AND checkout_plan_id = 0 AND (payable_until IS NULL OR payable_until < ?)", readings, at)
}

func (r *repository) SaveEmptying(ctx context.Context, claim model.Subscription, readings int64, at time.Time) (bool, error) {
	res := stillDue(r.conn(ctx), claim, readings, at).UpdateColumn("canceled_emptied_at", at)
	return res.RowsAffected == 1, res.Error
}

func (r *repository) SaveDeleted(ctx context.Context, is, claim model.Subscription, readings int64) (bool, error) {
	set := canceledColumns(is)
	// A reading that is under way read the row before: it is overtaken.
	set["readings"], set["canceled_emptied_at"] = gorm.Expr("readings + 1"), nil
	// What they make from here on, as while no plan is on sale, has no date.
	set["free_deletes_at"] = nil
	res := stillDue(r.conn(ctx), claim, readings, is.UpdatedAt).UpdateColumns(set)
	return res.RowsAffected == 1, res.Error
}

func (r *repository) SaveCanceledUndated(ctx context.Context, due time.Time) error {
	// Not after Free: that date is an admin's, and none of the setting's.
	return r.conn(ctx).Model(&model.Subscription{}).Where("status <> ? AND canceled_told IN ? AND canceled_deletes_at IS NOT NULL", model.StatusFreeEnded, []model.CanceledTold{model.CanceledToldDate, model.CanceledWarned}).
		UpdateColumns(map[string]any{"canceled_deletes_at": nil, "canceled_due_at": nil, "canceled_notice_at": due.Unix()}).Error
}

func (r *repository) SaveCanceledAnew(ctx context.Context, now time.Time) error {
	return r.conn(ctx).Model(&model.Subscription{}).
		Where("canceled_told IN ? AND (canceled_deletes_at IS NOT NULL OR canceled_would_delete_at IS NOT NULL)", []model.CanceledTold{model.CanceledToldEnd, model.CanceledToldDate, model.CanceledWarned}).
		UpdateColumns(map[string]any{
			"canceled_deletes_at": nil, "canceled_due_at": nil, "canceled_would_delete_at": nil, "canceled_confirmed_at": nil, "canceled_would_warn": false, "canceled_notice_at": now.Unix(),
		}).Error
}

func (r *repository) SaveCanceledMissed(ctx context.Context, now time.Time, waiting bool) error {
	// Where an account is emptied already, no email may say that all is there.
	return r.conn(ctx).Model(&model.Subscription{}).Where("canceled_emptied_at IS NULL AND canceled_told = ? AND canceled_deletes_at <= ? AND (canceled_due_at IS NULL OR ?)", model.CanceledWarned, now, waiting).
		UpdateColumns(map[string]any{"canceled_told": model.CanceledToldDate, "canceled_due_at": nil, "canceled_notice_at": now.Unix()}).Error
}

func (r *repository) SaveDeletedAgain(ctx context.Context, now time.Time) error {
	return r.conn(ctx).Model(&model.Subscription{}).Where("canceled_told = ?", model.CanceledDeleted).
		UpdateColumns(map[string]any{"canceled_told": model.CanceledUntold, "canceled_notice_at": now.Unix()}).Error
}

func (r *repository) ForgetCanceled(ctx context.Context, organizationID int64, now time.Time) error {
	row := func() *gorm.DB {
		return r.conn(ctx).Model(&model.Subscription{}).Where("organization_id = ?", organizationID)
	}
	return errors.Join(
		row().Where("canceled_deleted_at IS NULL").UpdateColumns(canceledColumns(model.Subscription{UpdatedAt: now})).Error,
		row().Where("canceled_deleted_at IS NOT NULL").UpdateColumns(goneColumns(now)).Error,
	)
}
