// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package repository reads and writes the Stripe add-on's tables.
package repository

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/agentrq/agentrq-pro/authn"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
)

// page is how many organizations are written at once.
const page = 500

type (
	// Repository reads and writes what the organizations bought.
	Repository interface {
		// FirstPlans makes plans, unless the first of them is there: then
		// this is no first start, and an admin may have deleted another.
		// The first is therefore one that is never deleted.
		FirstPlans(ctx context.Context, plans []model.Plan) error
		// Prices are those of ids that were made here.
		Prices(ctx context.Context, ids []string) ([]model.Price, error)

		// Undecided is how many organizations have no row: they were there
		// before the add-on was turned on, and no admin has decided on them.
		Undecided(ctx context.Context) (int64, error)
		// Decide gives each of those a row with status and plan, all or
		// none, and is how many.
		Decide(ctx context.Context, status model.Status, plan int16, now time.Time) (int, error)

		// ByOrganization and ByCustomer are a row; ErrNotFound for none.
		ByOrganization(ctx context.Context, id int64) (model.Subscription, error)
		ByCustomer(ctx context.Context, customerID string) (model.Subscription, error)
		// SaveReading writes what was read from Stripe, if nobody saved
		// anything since s was read, and is whether it did.
		SaveReading(ctx context.Context, s model.Subscription) (bool, error)
		// Due are the rows Stripe is to be asked about again, up to most,
		// those that wait longest first.
		Due(ctx context.Context, now time.Time, most int) ([]model.Subscription, error)
		// Claim gives a due row to whoever asks first, until next.
		Claim(ctx context.Context, s model.Subscription, next time.Time) (bool, error)
	}

	repository struct {
		db func(ctx context.Context) *gorm.DB
	}
)

// New is a Repository on db, the server's database, in the transaction ctx
// carries if any.
func New(db func(ctx context.Context) *gorm.DB) Repository { return &repository{db} }

func (r *repository) conn(ctx context.Context) *gorm.DB { return r.db(ctx).WithContext(ctx) }

func (r *repository) FirstPlans(ctx context.Context, plans []model.Plan) error {
	return r.conn(ctx).Transaction(func(tx *gorm.DB) error {
		// Another server that starts waits here until this one is done.
		res := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&plans[0])
		if res.Error != nil || res.RowsAffected == 0 {
			return res.Error
		}
		return tx.Create(plans[1:]).Error
	})
}

func (r *repository) Prices(ctx context.Context, ids []string) (out []model.Price, _ error) {
	return out, r.conn(ctx).Where("id IN ?", ids).Find(&out).Error
}

// undecided selects the organizations with no row.
func undecided(db *gorm.DB) *gorm.DB {
	return db.Table("(?) AS o", authn.Organizations(db)).
		Where("NOT EXISTS (?)", db.Model(&model.Subscription{}).Select("1").Where("addon_stripe_subscriptions.organization_id = o.id"))
}

func (r *repository) Undecided(ctx context.Context) (n int64, _ error) {
	return n, undecided(r.conn(ctx)).Count(&n).Error
}

func (r *repository) Decide(ctx context.Context, status model.Status, plan int16, now time.Time) (int, error) {
	n := 0
	err := r.conn(ctx).Transaction(func(tx *gorm.DB) error {
		// A write of nothing first: SQLite then waits for another's write,
		// where a transaction begun with a read fails with "database is locked".
		if err := tx.Model(&model.Subscription{}).Where("organization_id = 0").UpdateColumn("readings", 0).Error; err != nil {
			return err
		}
		for last := int64(0); ; {
			var ids []int64
			if err := undecided(tx).Where("o.id > ?", last).Order("o.id").Limit(page).Pluck("o.id", &ids).Error; err != nil || len(ids) == 0 {
				return err
			}
			rows := make([]model.Subscription, len(ids))
			for i, id := range ids {
				rows[i] = model.Subscription{OrganizationID: id, CreatedAt: now, UpdatedAt: now, Status: status, PlanID: plan}
			}
			// Another admin's answer that came first stands.
			res := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&rows)
			if res.Error != nil {
				return res.Error
			}
			n, last = n+int(res.RowsAffected), ids[len(ids)-1]
		}
	})
	if err != nil {
		return 0, err
	}
	return n, nil
}

// Made gives an organization made just now, in tx, the status none: it may
// subscribe, and nothing else.
func Made(tx *gorm.DB, id int64) error {
	now := time.Now()
	return tx.Clauses(clause.OnConflict{DoNothing: true}).
		Create(&model.Subscription{OrganizationID: id, CreatedAt: now, UpdatedAt: now, Status: model.StatusNone}).Error
}

// AccountDeleted deletes the rows of organizations that are gone, whether the
// add-on is on or not. One with a customer stays: their subscription has to be
// cancelled first, or Stripe goes on charging.
func AccountDeleted(tx *gorm.DB, _ int64, _ time.Time) error {
	return tx.Where("customer_id IS NULL AND NOT EXISTS (?)",
		tx.Table("(?) AS o", authn.Organizations(tx)).Select("1").Where("o.id = addon_stripe_subscriptions.organization_id")).
		Delete(&model.Subscription{}).Error
}

func (r *repository) one(ctx context.Context, where string, value any) (model.Subscription, error) {
	var rows []model.Subscription
	err := r.conn(ctx).Where(where, value).Limit(1).Find(&rows).Error
	if err == nil && len(rows) == 0 {
		err = ErrNotFound
	}
	if err != nil {
		return model.Subscription{}, err
	}
	return rows[0], nil
}

func (r *repository) ByOrganization(ctx context.Context, id int64) (model.Subscription, error) {
	return r.one(ctx, "organization_id = ?", id)
}

func (r *repository) ByCustomer(ctx context.Context, customerID string) (model.Subscription, error) {
	return r.one(ctx, "customer_id = ?", customerID)
}

func (r *repository) SaveReading(ctx context.Context, s model.Subscription) (bool, error) {
	res := r.conn(ctx).Model(&model.Subscription{}).Where("organization_id = ? AND readings = ?", s.OrganizationID, s.Readings).
		UpdateColumns(map[string]any{
			"updated_at": s.UpdatedAt, "subscription_id": s.SubscriptionID, "plan_id": s.PlanID, "price_id": s.PriceID, "unknown_price": s.UnknownPrice, "status": s.Status, "seats": s.Seats,
			"extra_agents": s.ExtraAgents, "trial_used": s.TrialUsed, "ended_at": s.EndedAt, "synced_at": s.SyncedAt,
			"next_sync_at": s.NextSyncAt, "readings": s.Readings + 1,
		})
	return res.RowsAffected == 1, res.Error
}

func (r *repository) Due(ctx context.Context, now time.Time, most int) ([]model.Subscription, error) {
	var out []model.Subscription
	err := r.conn(ctx).Where("next_sync_at <= ? AND customer_id IS NOT NULL", now.Unix()).
		Order("next_sync_at, organization_id").Limit(most).Find(&out).Error
	return out, err
}

func (r *repository) Claim(ctx context.Context, s model.Subscription, next time.Time) (bool, error) {
	res := r.conn(ctx).Model(&model.Subscription{}).Where("organization_id = ? AND next_sync_at = ?", s.OrganizationID, s.NextSyncAt).
		UpdateColumn("next_sync_at", next.Unix())
	return res.RowsAffected == 1, res.Error
}
