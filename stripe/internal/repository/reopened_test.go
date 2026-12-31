// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"slices"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/stripe/internal/model"
)

func TestSeen(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		r := repo(db)
		must(t, db.Create(&model.Plan{ID: 1}).Error)
		again := func(at, before time.Time, want bool) {
			t.Helper()
			if got, err := r.SaveSeenAgain(ctx, 1, at, before); err != nil || got != want {
				t.Errorf("at %v, before %v: %v, %v", at, before, got, err)
			}
		}
		again(now, now, false) // it never ran
		must(t, r.SaveSeen(ctx, 1, now))
		must(t, r.SaveSeen(ctx, 1, now.Add(-time.Hour))) // a server whose clock is behind
		again(now.Add(time.Hour), now, false)
		again(now.Add(time.Hour), now.Add(time.Second), true)
		again(now.Add(time.Hour), now.Add(time.Second), false)
	})
}

func TestStripeIsAway(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		r := repo(db)
		must(t, db.Create(&[]model.Plan{{ID: 1}, {ID: 2}}).Error)
		is := func(want model.Away) {
			t.Helper()
			if got, err := r.GetAway(ctx, 1); err != nil || got != want {
				t.Errorf("away %+v, %v, want %+v", got, err, want)
			}
		}
		is(model.Away{})
		at := func(d time.Duration) time.Time { return now.Add(d) }
		must(t, r.SaveAway(ctx, 1, now, at(-time.Hour)))
		is(model.Away{AwaySince: now.Unix(), AwayAt: now.Unix()})
		must(t, r.SaveAway(ctx, 1, at(time.Hour), now))
		is(model.Away{AwaySince: now.Unix(), AwayAt: at(time.Hour).Unix()})
		must(t, r.SaveAnswered(ctx, 2))
		is(model.Away{AwaySince: now.Unix(), AwayAt: at(time.Hour).Unix()})
		// The one before is too long ago.
		must(t, r.SaveAway(ctx, 1, at(3*time.Hour), at(2*time.Hour)))
		is(model.Away{AwaySince: at(3 * time.Hour).Unix(), AwayAt: at(3 * time.Hour).Unix()})
		must(t, r.SaveAnswered(ctx, 1))
		is(model.Away{})
		if two, err := r.GetAway(ctx, 2); err != nil || two != (model.Away{}) {
			t.Errorf("the other plan has %+v, %v", two, err)
		}
	})
}

func TestReopened(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		r := repo(db)
		organization(t, db, 1, 2, 3, 4)
		id, ends := "cus_1", now
		rows := []model.Subscription{
			{OrganizationID: 1, Status: model.StatusEnded, CustomerID: &id, SubscriptionID: "sub_1", PriceID: "price_1", AgentPriceID: "price_2", PlanID: 2, Seats: 3, ExtraAgents: 4, EndedAt: &ends, PaidUntil: &ends, EndsAt: &ends},
			{OrganizationID: 2, Status: model.StatusFreeEnded, FreeTold: model.ToldDay, FreeEndsAt: &ends, FreeToldAt: &ends, FreeNoticeAt: 4},
			{OrganizationID: 3, Status: model.StatusEnded, UnknownPrice: true},
			{OrganizationID: 4, Status: model.StatusActive},
		}
		must(t, db.Create(&rows).Error)
		planless := []model.Status{model.StatusNone, model.StatusEnded, model.StatusFreeEnded}
		running := []model.Status{model.StatusActive}
		counts := func(closed, reopened int64) {
			t.Helper()
			c, err := r.CountClosed(ctx, planless)
			must(t, err)
			if n, err := r.CountReopened(ctx, planless); err != nil || c != closed || n != reopened {
				t.Errorf("%d closed and %d reopened, %v, want %d and %d", c, n, err, closed, reopened)
			}
		}
		counts(2, 0)
		before, err := r.GetByOrganization(ctx, 1)
		must(t, err)
		for range 2 {
			must(t, r.SaveReopened(ctx, slices.Concat(running, planless), now))
		}
		counts(0, 2)
		// A reading that began before would write that nobody waits.
		if saved, err := r.SaveReading(ctx, before); err != nil || saved {
			t.Errorf("an older reading: %v, %v", saved, err)
		}
		free := model.Subscription{Status: model.StatusFree, PlanID: 1, PlanSince: &now}
		for _, want := range []int64{2, 0} {
			if n, err := r.SaveDecided(ctx, planless, &free, now); err != nil || n != want {
				t.Errorf("decided on %d, %v, want %d", n, err, want)
			}
		}
		counts(0, 0)
		for _, id := range []int64{1, 2} {
			s, err := r.GetByOrganization(ctx, id)
			must(t, err)
			if s.Status != model.StatusFree || s.PlanID != 1 || s.PlanSince == nil || s.PriceID+s.AgentPriceID != "" || s.Seats+s.ExtraAgents+s.FreeNoticeAt != 0 || s.EndedAt != nil || s.PaidUntil != nil || s.EndsAt != nil ||
				s.FreeEndsAt != nil || s.FreeTold != 0 || (s.FreeToldAt != nil) != (id == 2) || s.Readings != 2 || id == 1 && (s.SubscriptionID != "sub_1" || s.CustomerID == nil) {
				t.Errorf("%d has %+v", id, s)
			}
		}

		// One that ran is asked about once it is read as over.
		if s, err := r.GetByOrganization(ctx, 4); err != nil || !s.Reopened || s.Status != model.StatusActive {
			t.Errorf("4 has %+v, %v", s, err)
		}
		must(t, db.Exec("UPDATE addon_stripe_subscriptions SET status = ? WHERE organization_id = 4", model.StatusEnded).Error)
		counts(0, 1)
		must(t, db.Exec("DELETE FROM addon_stripe_subscriptions WHERE organization_id = 4").Error)

		// With no plan each stays where it was.
		must(t, db.Exec("UPDATE addon_stripe_subscriptions SET status = ? WHERE organization_id = 1", model.StatusEnded).Error)
		must(t, r.SaveReopened(ctx, planless, now))
		if n, err := r.SaveDecided(ctx, planless, nil, now); err != nil || n != 1 {
			t.Errorf("decided on %d, %v", n, err)
		}
		if s, err := r.GetByOrganization(ctx, 1); err != nil || s.Status != model.StatusEnded || s.Reopened || s.PlanID != 1 {
			t.Errorf("then %+v, %v", s, err)
		}
		counts(1, 0)
		// Of data that is gone it is still known, before and after the decision,
		// also where a server was to look whether there is any again.
		for _, told := range []model.CanceledTold{model.CanceledDeleted, model.CanceledUntold} {
			must(t, db.Exec("UPDATE addon_stripe_subscriptions SET canceled_told = ?, canceled_notice_at = 5, ended_at = ?, canceled_ended_at = ?, canceled_deleted_at = ? WHERE organization_id = 1", told, now, now, now).Error)
			must(t, r.SaveReopened(ctx, planless, now))
			counts(0, 1)
			if due, err := r.ListCanceledDue(ctx, now, 9); err != nil || len(due) != 0 {
				t.Errorf("looked at before the decision: %+v, %v", due, err)
			}
			_, err = r.SaveDecided(ctx, planless, nil, now)
			must(t, err)
			if s, err := r.GetByOrganization(ctx, 1); err != nil || s.CanceledTold != model.CanceledUntold || s.CanceledDeletedAt == nil || s.CanceledEndedAt == nil {
				t.Errorf("the deletion is forgotten: %+v, %v", s, err)
			}
			if due, err := r.ListCanceledDue(ctx, now, 9); err != nil || len(due) != 1 {
				t.Errorf("not looked at after it: %+v, %v", due, err)
			}
		}
	})
}
