// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"context"
	"time"

	"gorm.io/gorm/clause"

	"github.com/agentrq/agentrq-pro/stripe/internal/model"
)

// unsent are the subscriptions whose notice nobody sent and nobody sees to now:
// of the kind and the time that the condition before it has.
const (
	paidUnsent   = "NOT EXISTS (SELECT 1 FROM addon_stripe_notices n WHERE n.organization_id = addon_stripe_subscriptions.organization_id AND n.kind = ? AND n.about = addon_stripe_subscriptions.paid_until AND (n.sent_at IS NOT NULL OR n.skipped_at IS NOT NULL OR n.claimed_until > ?))"
	paidUnheard  = "NOT EXISTS (SELECT 1 FROM addon_stripe_notices n WHERE n.organization_id = addon_stripe_subscriptions.organization_id AND n.kind = ? AND n.about = addon_stripe_subscriptions.renewed_at AND (n.sent_at IS NOT NULL OR n.skipped_at IS NOT NULL OR n.claimed_until > ?))"
	beganUnheard = "NOT EXISTS (SELECT 1 FROM addon_stripe_notices n WHERE n.organization_id = addon_stripe_subscriptions.organization_id AND n.kind = ? AND n.about = addon_stripe_subscriptions.began_at AND (n.sent_at IS NOT NULL OR n.skipped_at IS NOT NULL OR n.claimed_until > ?))"
	// unreminded are those who were told of no other payment for some time.
	unreminded = "NOT EXISTS (SELECT 1 FROM addon_stripe_notices n WHERE n.organization_id = addon_stripe_subscriptions.organization_id AND n.kind IN ? AND n.about < addon_stripe_subscriptions.paid_until AND n.about > ? AND (n.sent_at IS NOT NULL OR n.skipped_at IS NOT NULL))"
	// yearNext are those whose next payment is for a year or ends one, monthNext
	// all others: a change can be planned for that payment.
	// One that somebody planned in Stripe for before it is not told of here.
	yearNext  = "(price_id IN (?) OR next_from = paid_until AND next_price_id IN (?))"
	monthNext = "price_id NOT IN (?) AND (next_from IS NULL OR next_from <> paid_until OR next_price_id NOT IN (?))"
	// toldBefore are those who got the email of the kind about the same payment by
	// then.
	toldBefore  = "EXISTS (SELECT 1 FROM addon_stripe_notices n WHERE n.organization_id = addon_stripe_subscriptions.organization_id AND n.kind = ? AND n.about = addon_stripe_subscriptions.paid_until AND COALESCE(n.sent_at, n.skipped_at) <= ?)"
	endedUnsent = "NOT EXISTS (SELECT 1 FROM addon_stripe_notices n WHERE n.organization_id = addon_stripe_subscriptions.organization_id AND n.kind = ? AND n.about = addon_stripe_subscriptions.ends_at AND (n.sent_at IS NOT NULL OR n.skipped_at IS NOT NULL OR n.claimed_until > ?))"
)

func (r *repository) ListNoticesDue(ctx context.Context, d model.NoticesDue) (out []model.Subscription, err error) {
	db := r.conn(ctx).Where("stripe_account = ? AND unknown_price = ?", d.StripeAccount, false).Order("organization_id").Limit(d.Most)
	now, until := d.Now.UTC(), d.Until.UTC()
	switch d.Kind {
	case model.NoticeCoolingOff:
		db = db.Where("status IN ? AND renewed_at <= ? AND renewed_at > ?", []model.Status{model.StatusActive, model.StatusPastDue}, now, d.Since.UTC()).Where(paidUnheard, d.Kind, now.Unix())
	case model.NoticeBegun:
		db = db.Where("status IN ? AND began_at <= ? AND began_at > ?", []model.Status{model.StatusTrial, model.StatusActive, model.StatusPastDue}, now, d.Since.UTC()).Where(beganUnheard, d.Kind, now.Unix())
	case model.NoticeCanceled:
		db = db.Where("status IN ? AND ends_at > ?", []model.Status{model.StatusTrial, model.StatusActive, model.StatusPastDue}, now).Where(endedUnsent, d.Kind, now.Unix())
	default:
		db = db.Where("paid_until > ? AND paid_until <= ? AND (ends_at IS NULL OR ends_at > paid_until)", now, until).Where(paidUnsent, d.Kind, now.Unix())
	}
	yearly := r.conn(ctx).Model(&model.Price{}).Select("id").Where("period = ?", model.PeriodYear)
	switch d.Kind {
	case model.NoticeTrialEnds:
		db = db.Where("status = ?", model.StatusTrial)
	case model.NoticeReminds:
		// Never on the same day as the other email about that payment, which says
		// the same: it goes a day after the one for a year, however late that
		// went, and a day before the one at the end of a trial. Nor on the day on
		// which they are told what they agreed to.
		db = db.Where(r.conn(ctx).Where("status = ? AND began_at <= ? AND paid_until > ? AND "+yearNext, model.StatusTrial, now.Add(-d.Apart), now.Add(d.Law), yearly, yearly).
			Or("status = ? AND "+yearNext+" AND "+toldBefore, model.StatusActive, yearly, yearly, model.NoticeRenews, now.Add(-d.Apart)).
			Or("status = ? AND began_at <= ? AND "+monthNext+" AND "+unreminded, model.StatusActive, d.Since.UTC(), yearly, yearly, []model.NoticeKind{model.NoticeTrialEnds, model.NoticeReminds}, d.Since.UTC()))
	case model.NoticeRenews:
		db = db.Where("status = ? AND "+yearNext, model.StatusActive, yearly, yearly)
	}
	err = db.Find(&out).Error
	return out, err
}

func (r *repository) ClaimNotice(ctx context.Context, n model.Notice, now time.Time) (bool, error) {
	res := r.conn(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "organization_id"}, {Name: "kind"}, {Name: "about"}},
		DoUpdates: clause.AssignmentColumns([]string{"claimed_until"}),
		Where:     clause.Where{Exprs: []clause.Expression{clause.Expr{SQL: "addon_stripe_notices.sent_at IS NULL AND addon_stripe_notices.skipped_at IS NULL AND addon_stripe_notices.claimed_until <= ?", Vars: []any{now.Unix()}}}},
	}).Create(&n)
	return res.RowsAffected == 1, res.Error
}

func (r *repository) SaveNotice(ctx context.Context, n model.Notice) error {
	return r.conn(ctx).Model(&model.Notice{}).Where("organization_id = ? AND kind = ? AND about = ? AND sent_at IS NULL AND skipped_at IS NULL", n.OrganizationID, n.Kind, n.About).
		UpdateColumns(map[string]any{"claimed_until": n.ClaimedUntil, "sent_at": n.SentAt, "skipped_at": n.SkippedAt}).Error
}

func (r *repository) IsNoticeOver(ctx context.Context, organizationID int64, kind model.NoticeKind, about time.Time) (bool, error) {
	var n int64
	err := r.conn(ctx).Model(&model.Notice{}).Where("organization_id = ? AND kind = ? AND about = ? AND (sent_at IS NOT NULL OR skipped_at IS NOT NULL)", organizationID, kind, about.UTC()).Count(&n).Error
	return n > 0, err
}

func (r *repository) DeleteNoticesOf(ctx context.Context, organizationID int64, kind model.NoticeKind) error {
	return r.conn(ctx).Where("organization_id = ? AND kind = ?", organizationID, kind).Delete(&model.Notice{}).Error
}

func (r *repository) DeleteNotices(ctx context.Context) error {
	return r.conn(ctx).Where("organization_id NOT IN (?)", r.conn(ctx).Model(&model.Subscription{}).Select("organization_id")).Delete(&model.Notice{}).Error
}
