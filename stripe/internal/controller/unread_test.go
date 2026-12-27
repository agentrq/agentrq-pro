// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"errors"
	"net/http"
	"testing"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
)

// keeps is whether the data of the organization is kept whatever its age. What
// an account makes belongs to the membership with its own id: Ada's is 107.
func (w *world) keeps(t *testing.T) bool {
	t.Helper()
	got, err := PlanOf(ctx, w.repo, 107, now)
	must(t, err)
	return got.KeepsData
}

// Who may have paid for more, and was not read since, keeps what they have:
// the plan that is stored may keep it for less long than the one paid for.
func TestNothingGoesWhileAPaymentIsNotRead(t *testing.T) {
	t.Run("a page to pay on", func(t *testing.T) {
		w := selling(t)
		must(t, w.db.Model(&model.Subscription{}).Where("organization_id = 1").UpdateColumns(map[string]any{"status": model.StatusFree, "plan_id": entity.PlanFree}).Error)
		if w.keeps(t) {
			t.Fatal("Free alone keeps everything")
		}
		page := w.buy(t, entity.Order{PlanID: entity.PlanPro, Period: entity.PeriodMonth})
		// Paid, and neither the webhook nor the reading comes.
		if !w.stripe.Pay(page.ID) || !w.keeps(t) {
			t.Error("Free's number of days counts for who may have paid")
		}
		if b, err := w.RefreshBilling(ctx, ada); err != nil || b.Plan.ID != entity.PlanPro || w.keeps(t) {
			t.Errorf("once read: %+v, %v", b, err)
		}
	})
	t.Run("a change with no answer", func(t *testing.T) {
		w := subscribed(t, entity.PeriodMonth)
		more := entity.Change{PlanID: studio, Period: entity.PeriodMonth}
		q, err := w.Quote(ctx, ada, more)
		must(t, err)
		if w.keeps(t) {
			t.Fatal("a plan that runs keeps everything")
		}
		// Made, the answer lost, and it cannot be read either.
		w.stripe.Break("/v1/subscriptions/", http.StatusInternalServerError, true)
		w.repo.fails, w.repo.spares = "SaveReading", new(int)
		*w.repo.spares = 1 // the reading before the change
		if _, err := w.Change(ctx, ada, more, q); !errors.Is(err, entity.ErrUnclear) {
			t.Fatalf("%v", err)
		}
		w.repo.fails, w.repo.spares = "", nil
		if !w.keeps(t) {
			t.Error("the old plan's number of days counts for who may have another")
		}
	})
	t.Run("a payment that waits", func(t *testing.T) {
		w := subscribed(t, entity.PeriodMonth)
		more := entity.Change{PlanID: studio, Period: entity.PeriodMonth}
		q, err := w.Quote(ctx, ada, more)
		must(t, err)
		w.stripe.Decline(true)
		if url, err := w.Change(ctx, ada, more, q); err != nil || url == "" {
			t.Fatalf("%q, %v", url, err)
		}
		// They pay on Stripe's page, and nothing tells of it.
		if !w.keeps(t) {
			t.Error("the old plan's number of days counts while a payment for another waits")
		}
	})
}
