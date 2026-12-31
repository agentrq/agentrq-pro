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
	"github.com/agentrq/agentrq/backend/addon"
)

func onFree(db *gorm.DB) *gorm.DB {
	return db.Model(&model.Subscription{}).Where("status = ?", model.StatusFree)
}

// freeOver are those whose Free plan an admin ended, but for those that an admin
// has yet to decide on.
func freeOver(db *gorm.DB) *gorm.DB {
	return db.Model(&model.Subscription{}).Where("status = ? AND unknown_price = ? AND reopened = ? AND ended_at IS NOT NULL", model.StatusFreeEnded, false, false).
		Where("addon_stripe_subscriptions.organization_id IN (?)", authn.Organizations(db))
}

// freeDeletes is the date for the data of who has the Free plan or had it: the
// one that its admins were told after the end, which can be later than the one
// that an admin of the server set.
const freeDeletes = "CASE WHEN status = 8 THEN COALESCE(canceled_deletes_at, free_deletes_at) ELSE free_deletes_at END"

// isDate is whether the column has the time at, null for none.
func isDate(db *gorm.DB, column string, at *time.Time) *gorm.DB {
	if at == nil {
		return db.Where(column + " IS NULL")
	}
	return db.Where(column+" = ?", at.UTC())
}

func (r *repository) ListFreeEndings(ctx context.Context) (out []model.FreeEnding, err error) {
	err = onFree(r.conn(ctx)).Select("free_ends_at AS ends_at, free_deletes_at AS deletes_at, free_kept AS kept, COUNT(1) AS organizations, SUM(CASE WHEN free_told IN (0, 4, 5) OR free_deletes_at IS NOT NULL AND (free_deletes_told IS NULL OR free_deletes_told <> free_deletes_at) THEN 1 ELSE 0 END) AS untold").
		Group("free_ends_at, free_deletes_at, free_kept").Order("free_ends_at, free_deletes_at").Scan(&out).Error
	return out, err
}

func (r *repository) ListFreeDeletions(ctx context.Context) (out []model.FreeDeletion, err error) {
	err = freeOver(r.conn(ctx)).Select("free_deletes_at AS set_at, canceled_deletes_at AS told_at, canceled_told = 4 AS deleted, COUNT(1) AS organizations").
		Group("free_deletes_at, canceled_deletes_at, canceled_told = 4").Scan(&out).Error
	return out, err
}

func (r *repository) ListFreeOf(ctx context.Context, userID int64) (out []model.FreeOrganization, err error) {
	db := r.conn(ctx)
	err = freeOrganizations(db, db.Model(&model.Subscription{}).Where("status IN ? AND unknown_price = ? AND reopened = ?", []model.Status{model.StatusNone, model.StatusFree, model.StatusFreeEnded, model.StatusEnded}, false, false)).
		Where("addon_stripe_subscriptions.organization_id IN (?)", authn.Admins(db).Select("organization_id").Where("user_id = ?", userID)).
		Order("o.name, o.id").Scan(&out).Error
	return out, err
}

// freeOrganizations are of with their names.
func freeOrganizations(db, of *gorm.DB) *gorm.DB {
	return of.Select("addon_stripe_subscriptions.organization_id AS id, o.name, status, free_kept, free_ends_at, free_deletes_at, canceled_told, canceled_deletes_at, canceled_deleted_at").
		Joins("JOIN (?) AS o ON o.id = addon_stripe_subscriptions.organization_id", authn.OrganizationNames(db))
}

// holders are those that have the Free plan and those that had it.
func holders(db *gorm.DB) *gorm.DB {
	return db.Model(&model.Subscription{}).Where("status = ? OR status = ? AND unknown_price = ? AND reopened = ?", model.StatusFree, model.StatusFreeEnded, false, false)
}

func (r *repository) ListFree(ctx context.Context, most int) (out []model.FreeOrganization, n int64, err error) {
	db := r.conn(ctx)
	if err := holders(db).Where("organization_id IN (?)", authn.Organizations(db)).Count(&n).Error; err != nil {
		return nil, 0, err
	}
	// The databases do not agree on where a null goes.
	err = freeOrganizations(db, holders(db)).
		Order("CASE WHEN status = 8 AND canceled_told = 4 THEN 3 WHEN free_kept THEN 2 WHEN " + freeDeletes + " IS NULL THEN 1 ELSE 0 END, " + freeDeletes + ", o.id").
		Limit(most).Scan(&out).Error
	return out, n, err
}

func (r *repository) SaveFreeEnd(ctx context.Context, which model.FreeWhich, dates model.FreeDates, now time.Time) (int64, error) {
	db := onFree(r.conn(ctx)).Where("free_kept = ?", false)
	if which.OrganizationID != 0 {
		db = db.Where("organization_id = ?", which.OrganizationID)
	}
	if which.EndsAt != nil {
		db = isDate(isDate(db, "free_ends_at", which.EndsAt), "free_deletes_at", which.DeletesAt)
	}
	// Whoever was told of a date, or is being told now, is to hear when none
	// is left: 4 is ToldEarlier, and 5 ToldNobody. When they were first told stays,
	// or is now for whoever is being told: each email after it looks whether the
	// plan was named anew since.
	const nobody = "free_told = 5 OR free_told = 0 AND free_notice_at <= ?"
	told, at := "CASE WHEN "+nobody+" THEN 0 ELSE 4 END", dates.EndsAt
	set := map[string]any{"updated_at": now, "free_ends_at": at, "free_deletes_at": dates.DeletesAt, "free_notice_at": now.Unix(), "free_told": gorm.Expr(told, now.Unix()),
		"free_told_at": gorm.Expr("CASE WHEN free_told_at IS NOT NULL OR "+nobody+" THEN free_told_at ELSE ? END", now.Unix(), now),
		// So it is with the date for the data: whoever is being told of it, or may
		// have been, counts as told.
		// It is no time that can be set: the same date again is told anew.
		"free_deletes_told": gorm.Expr("CASE WHEN free_deletes_at IS NOT NULL AND free_notice_at > ? AND (free_deletes_told IS NULL OR free_deletes_told <> free_deletes_at) THEN ? ELSE free_deletes_told END", now.Unix(), time.Unix(0, 0).UTC())}
	if at == nil {
		db = db.Where("free_ends_at IS NOT NULL")
	} else {
		// With the same end only the word of the other date is to go.
		set["free_told"] = gorm.Expr("CASE WHEN free_ends_at = ? THEN free_told ELSE "+told+" END", at, now.Unix())
		if dates.DeletesAt == nil {
			db = db.Where("free_ends_at IS NULL OR free_ends_at <> ? OR free_deletes_at IS NOT NULL", at)
		} else {
			db = db.Where("free_ends_at IS NULL OR free_ends_at <> ? OR free_deletes_at IS NULL OR free_deletes_at <> ?", at, dates.DeletesAt)
		}
	}
	res := db.UpdateColumns(set)
	return res.RowsAffected, res.Error
}

func (r *repository) SaveFreeDeletion(ctx context.Context, was, deletesAt *time.Time, now time.Time) (int64, error) {
	// Not of whom a part is deleted already, nor of root's organization, whose
	// data never is.
	roots := authn.Admins(r.conn(ctx)).Select("organization_id").Where("user_id = ?", addon.RootAccountID)
	db := isDate(freeOver(r.conn(ctx)), "COALESCE(canceled_deletes_at, free_deletes_at)", was).Where("canceled_told <> ? AND canceled_emptied_at IS NULL", model.CanceledDeleted).Where("organization_id NOT IN (?)", roots)
	res := db.UpdateColumns(map[string]any{
		"updated_at": now, "free_deletes_at": deletesAt, "canceled_deletes_at": nil, "canceled_due_at": nil, "canceled_notice_at": now.Unix(),
		// Whoever is being told of a date now is to hear when none is left: 2 is
		// CanceledToldDate.
		"canceled_told": gorm.Expr("CASE WHEN canceled_told IN (0, 1) AND canceled_notice_at > ? AND free_deletes_at IS NOT NULL THEN 2 ELSE canceled_told END", now.Unix()),
	})
	return res.RowsAffected, res.Error
}

func (r *repository) SaveFreeKept(ctx context.Context, organizationID int64, kept bool, now time.Time) (bool, error) {
	db := r.conn(ctx).Model(&model.Subscription{}).Where("organization_id = ? AND free_kept = ?", organizationID, !kept)
	if kept {
		// Whoever is on it, and has no date any more.
		db = db.Where("status = ? AND free_ends_at IS NULL", model.StatusFree)
	}
	res := db.UpdateColumns(map[string]any{"free_kept": kept, "updated_at": now})
	return res.RowsAffected == 1, res.Error
}

func (r *repository) SaveFreeGiven(ctx context.Context, organizationID int64, free model.Subscription, now time.Time) (bool, error) {
	// Whoever's plan was ended is told that it goes on: 4 is ToldEarlier.
	set := freeColumns(free, now)
	set["free_told"], set["free_notice_at"] = gorm.Expr("CASE WHEN status = 8 THEN 4 ELSE 0 END"), now.Unix()
	// The date for the data that they were told, if any: it does not count now.
	set["free_deletes_told"] = gorm.Expr("CASE WHEN status = 8 THEN canceled_deletes_at END")
	res := r.conn(ctx).Model(&model.Subscription{}).
		Where("organization_id = ? AND status IN ? AND unknown_price = ? AND canceled_emptied_at IS NULL", organizationID, []model.Status{model.StatusNone, model.StatusFreeEnded, model.StatusEnded}, false).
		UpdateColumns(set)
	return res.RowsAffected == 1, res.Error
}

func (r *repository) ListFreeDue(ctx context.Context, now time.Time, most int) (out []model.Subscription, err error) {
	err = r.conn(ctx).Where("free_notice_at > 0 AND free_notice_at <= ?", now.Unix()).Order("free_notice_at, organization_id").Limit(most).Find(&out).Error
	return out, err
}

func (r *repository) SaveFreeUntoldDue(ctx context.Context, now, after time.Time) error {
	return onFree(r.conn(ctx)).Where("free_ends_at IS NOT NULL AND free_told IN ? AND free_notice_at > ?", []model.Told{model.ToldEarlier, model.ToldNobody}, after.Unix()).
		UpdateColumn("free_notice_at", now.Unix()).Error
}

func (r *repository) ClaimFree(ctx context.Context, s model.Subscription, until time.Time) (bool, error) {
	db := r.conn(ctx).Model(&model.Subscription{}).
		Where("organization_id = ? AND free_notice_at = ? AND readings = ? AND free_told = ?", s.OrganizationID, s.FreeNoticeAt, s.Readings, s.FreeTold)
	// A date set and taken back within one second leaves the rest as it was.
	db = isDate(isDate(db, "free_ends_at", s.FreeEndsAt), "free_deletes_at", s.FreeDeletesAt)
	// From here on somebody may be told: 0 is ToldNothing, 5 ToldNobody.
	res := db.UpdateColumns(map[string]any{"free_notice_at": until.Unix(), "free_told": gorm.Expr("CASE WHEN free_told = 5 THEN 0 ELSE free_told END")})
	return res.RowsAffected == 1, res.Error
}

func (r *repository) SaveFreeTold(ctx context.Context, s model.Subscription, claimed time.Time) error {
	return r.conn(ctx).Model(&model.Subscription{}).Where("organization_id = ? AND free_notice_at = ?", s.OrganizationID, claimed.Unix()).
		UpdateColumns(map[string]any{
			"updated_at": s.UpdatedAt, "free_deletes_at": s.FreeDeletesAt, "free_deletes_told": s.FreeDeletesTold, "free_ends_at": s.FreeEndsAt, "free_told": s.FreeTold, "free_told_at": s.FreeToldAt, "free_notice_at": s.FreeNoticeAt,
		}).Error
}

func (r *repository) SaveFreeEnded(ctx context.Context, s model.Subscription, claimed time.Time) (bool, error) {
	set := canceledColumns(s)
	for column, v := range map[string]any{
		"status": s.Status, "ended_at": s.EndedAt, "free_ends_at": nil, "free_told": model.ToldNothing, "free_told_at": s.FreeToldAt, "free_notice_at": 0,
		"free_deletes_at": s.FreeDeletesAt, "free_deletes_told": nil, "readings": s.Readings + 1,
	} {
		set[column] = v
	}
	res := r.conn(ctx).Model(&model.Subscription{}).Where("organization_id = ? AND free_notice_at = ? AND readings = ?", s.OrganizationID, claimed.Unix(), s.Readings).UpdateColumns(set)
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
