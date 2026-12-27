// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/stripe/internal/model"
)

func TestPlans(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		_, r := In(db.WithContext(ctx))
		if id, err := r.LastPlanID(ctx); err != nil || id != 0 {
			t.Errorf("the last of none is %d: %v", id, err)
		}
		if _, err := r.GetPlan(ctx, 1); !errors.Is(err, ErrNotFound) {
			t.Errorf("no plan: %v", err)
		}
		for _, p := range []model.Plan{{ID: 1, Name: "Free", Position: 2}, {ID: 2, Name: "Pro", Position: 1, Kind: model.PlanSold, CreatedAt: now}, {ID: 7, Name: "Team", Position: 1}} {
			if made, err := r.CreatePlan(ctx, p); err != nil || !made {
				t.Fatalf("%v, %v", made, err)
			}
		}
		if id, err := r.LastPlanID(ctx); err != nil || id != 7 {
			t.Errorf("the last is %d: %v", id, err)
		}
		plans, err := r.ListPlans(ctx)
		must(t, err)
		if len(plans) != 3 || plans[0].ID != 2 || plans[1].ID != 7 || plans[2].ID != 1 {
			t.Errorf("in the order %+v", plans)
		}
		p := plans[0]
		p.Name, p.State, p.SeatMonth, p.Kind, p.UpdatedAt = "Prime", model.PlanOnSale, 5, model.PlanGiven, now
		if saved, err := r.SavePlan(ctx, p); err != nil || !saved {
			t.Errorf("saved %v: %v", saved, err)
		}
		if saved, err := r.SavePlan(ctx, p); err != nil || saved {
			t.Errorf("an older one was saved: %v, %v", saved, err)
		}
		got, err := r.GetPlan(ctx, 2)
		must(t, err)
		if got.Name != "Prime" || got.State != model.PlanOnSale || got.SeatMonth != 5 || got.Kind != model.PlanSold || !got.CreatedAt.Equal(now) || got.Revision != 1 {
			t.Errorf("saved as %+v", got)
		}

		for i, s := range []model.Subscription{{PlanID: 2, Status: model.StatusActive}, {PlanID: 2, Status: model.StatusTrial}, {PlanID: 2, Status: model.StatusEnded}, {PlanID: 1, Status: model.StatusFree}, {CheckoutPlanID: 2, Status: model.StatusNone}, {Status: model.StatusActive, UnknownPrice: true}, {Status: model.StatusEnded, UnknownPrice: true}} {
			s.OrganizationID = int64(i + 1)
			must(t, db.Create(&s).Error)
		}
		counts, err := r.ListPlanCounts(ctx, []model.Status{model.StatusActive, model.StatusTrial})
		slices.SortFunc(counts, func(a, b model.PlanCount) int { return int(a.PlanID - b.PlanID) })
		if err != nil || !slices.Equal(counts, []model.PlanCount{{Organizations: 1}, {PlanID: 2, Organizations: 2}}) {
			t.Errorf("counted %v: %v", counts, err)
		}
		if n, err := r.CountOfUnknownPrice(ctx, []model.Status{model.StatusActive, model.StatusTrial}); err != nil || n != 1 {
			t.Errorf("%d at a price that is not known: %v", n, err)
		}
		if n, err := r.CountOfPlan(ctx, 2); err != nil || n != 4 {
			t.Errorf("%d have, had or buy it: %v", n, err)
		}
	})
}

// Changes of the plans run one after the other, also on Postgres, where two
// transactions that only read see nothing of each other.
func TestHoldPlan(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		r := New(func(context.Context) *gorm.DB { return db })
		_, err := r.CreatePlan(ctx, model.Plan{ID: 1, Name: "Free"})
		must(t, err)
		var wg sync.WaitGroup
		for range 5 {
			wg.Go(func() {
				if err := r.Transaction(ctx, func(r Repository) error {
					if err := r.HoldPlan(ctx, 1); err != nil {
						return err
					}
					last, err := r.LastPlanID(ctx)
					if err != nil {
						return err
					}
					time.Sleep(20 * time.Millisecond)
					if made, err := r.CreatePlan(ctx, model.Plan{ID: last + 1}); err != nil || !made {
						return fmt.Errorf("the id %d was taken: %w", last+1, err)
					}
					return nil
				}); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
	})
}

func TestProductsAndPrices(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		_, r := In(db.WithContext(ctx))
		must(t, r.CreateProducts(ctx, []model.Product{{ID: "p1", StripeAccount: "a", PlanID: 2, Item: model.ItemAgent}, {ID: "p2", StripeAccount: "b", PlanID: 2, Item: model.ItemAgent}}),
			// The one that is there stays, and the other one is added.
			r.CreateProducts(ctx, []model.Product{{ID: "p3", StripeAccount: "a", PlanID: 2, Item: model.ItemAgent}, {ID: "p4", StripeAccount: "a", PlanID: 2, Item: model.ItemSeat}, {ID: "p5", StripeAccount: "a", PlanID: 3, Item: model.ItemSeat}}))
		products, err := r.ListProducts(ctx, "a", 2)
		if err != nil || len(products) != 2 || products[0].ID != "p4" || products[1].ID != "p1" {
			t.Errorf("products %+v: %v", products, err)
		}
		for _, p := range []model.Price{{ID: "1", StripeAccount: "a", PlanID: 2, Amount: 5}, {ID: "1", StripeAccount: "a", PlanID: 2, Amount: 6}, {ID: "2", StripeAccount: "b", PlanID: 2}, {ID: "3", StripeAccount: "a", PlanID: 3}} {
			must(t, r.SavePrice(ctx, p))
		}
		prices, err := r.ListPricesOfPlan(ctx, "a", 2)
		if err != nil || len(prices) != 1 || prices[0].ID != "1" || prices[0].Amount != 5 {
			t.Errorf("prices %+v: %v", prices, err)
		}
		// The one offered last is the first, also when it was there before.
		for i, id := range []string{"1", "4", "1"} {
			must(t, r.SavePrice(ctx, model.Price{ID: id, StripeAccount: "a", CreatedAt: time.Unix(int64(i), 0), OfferedAt: time.Unix(int64(i), 0), PlanID: 2, Amount: 5}))
			if prices, err := r.ListPricesOfPlan(ctx, "a", 2); err != nil || prices[0].ID != id || prices[0].CreatedAt.Unix() == 2 {
				t.Errorf("%d: %+v, %v", i, prices, err)
			}
		}
	})
}
