// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mapper

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq-pro/stripe/internal/service"
)

var big = entity.Plan{
	ID: 5, Name: "Big", Description: "For many", Kind: entity.PlanSold, State: entity.PlanOnSale, Position: 3, TrialDays: 7,
	AgentsIncluded: 10, AgentsMost: 500, SeatMonth: 1, SeatYear: 2, AgentMonth: 3, AgentYear: 4, Revision: 6,
}

func TestPlan(t *testing.T) {
	at := time.Unix(9, 0)
	got := PlanToModel(big, at)
	if got != (model.Plan{
		ID: 5, CreatedAt: at, UpdatedAt: at, Name: "Big", Description: "For many", Kind: model.PlanSold, State: model.PlanOnSale, Position: 3,
		TrialDays: 7, AgentsIncluded: 10, AgentsMost: 500, SeatMonth: 1, SeatYear: 2, AgentMonth: 3, AgentYear: 4, Revision: 6,
	}) {
		t.Errorf("%+v", got)
	}
	if back := PlanToEntity(got); back != big {
		t.Errorf("read as %+v", back)
	}
	if p := PlanToEntity(model.Plan{Kind: 9, State: 9}); p.Kind != 0 || p.State != 0 {
		t.Errorf("a later release's: %+v", p)
	}
}

func TestDecideRequest(t *testing.T) {
	type said struct {
		d       entity.Decision
		missing string
	}
	for body, want := range map[string]said{
		`{"free":true}`:                  {entity.Decision{Free: true}, ""},
		`{"free":false,"selling":true}`:  {entity.Decision{Selling: true}, ""},
		`{"free":false,"selling":false}`: {},
		`{"free":false}`:                 {missing: "selling"},
		`{}`:                             {missing: "free"},
		`{`:                              {missing: "free"},
	} {
		if d, missing := DecideRequestToEntity([]byte(body)); (said{d, missing}) != want {
			t.Errorf("%s: %+v, %q", body, d, missing)
		}
	}
}

func TestPlanRequest(t *testing.T) {
	ends := time.Unix(9, 0)
	seen := PlansToView(entity.Plans{Undecided: 8, Reopened: 5, Waiting: 6, UnknownPrice: 3, FreeEnds: entity.FreeEnding{EndsAt: ends, Organizations: 4}, Plans: []entity.PlanInUse{{Plan: big, Organizations: 12}, {Plan: entity.Plan{ID: 1, Kind: entity.PlanGiven, State: entity.PlanOffSale}}}})
	if seen.Undecided != 8 || seen.Reopened != 5 || seen.Waiting != 6 || seen.UnknownPrice != 3 || !seen.FreeEndsAt.Equal(ends) || seen.FreeEnding != 4 || seen.Plans[0].Organizations != 12 || seen.Plans[0].State != "onSale" || seen.Plans[1].State != "given" {
		t.Errorf("shown as %+v", seen)
	}
	// What was read can be sent back. The path says which plan it is, and the
	// stored one its kind.
	body, _ := json.Marshal(seen.Plans[0])
	want := big
	want.ID, want.Kind = 0, 0
	if got, ok := PlanRequestToEntity(body); !ok || got != want {
		t.Errorf("sent back as %+v, %v", got, ok)
	}
	if got, ok := PlanRequestToEntity([]byte(`{"state":"given"}`)); !ok || got.State != 0 {
		t.Errorf("given: %+v, %v", got, ok)
	}
	if _, ok := PlanRequestToEntity([]byte("{")); ok {
		t.Error("no JSON is taken for a plan")
	}
}

func TestPlanCountsAndStatuses(t *testing.T) {
	if got := PlanCountsToEntity([]model.PlanCount{{PlanID: 2, Organizations: 5}}); !reflect.DeepEqual(got, map[int16]int64{2: 5}) {
		t.Errorf("%v", got)
	}
	if got := StatusesToModel(entity.StatusFree, entity.StatusUnpaid); !reflect.DeepEqual(got, []model.Status{model.StatusFree, model.StatusUnpaid}) {
		t.Errorf("%v", got)
	}
}

func TestProductAndPrice(t *testing.T) {
	at := time.Unix(9, 0)
	product := entity.Product{ID: "agentrq_1", PlanID: 5, Item: entity.ItemAgent}
	stored := ProductsToModel([]entity.Product{product}, "acct_1 live", at)
	if !reflect.DeepEqual(stored, []model.Product{{ID: "agentrq_1", StripeAccount: "acct_1 live", PlanID: 5, Item: model.ItemAgent, CreatedAt: at}}) {
		t.Errorf("stored as %+v", stored)
	}
	if back := ProductsToEntity(stored); !reflect.DeepEqual(back, []entity.Product{product}) {
		t.Errorf("read as %+v", back)
	}
	if got := ProductToService(product, "Big", "For many", "agent"); got != (service.Product{ID: "agentrq_1", Name: "Big", Description: "For many", Unit: "agent"}) {
		t.Errorf("asked for %+v", got)
	}
	price := entity.Price{ID: "price_1", PlanID: 5, Item: entity.ItemAgent, Period: entity.PeriodYear, Amount: 4}
	row := PriceToModel(price, "acct_1 live", at)
	if row != (model.Price{ID: "price_1", StripeAccount: "acct_1 live", CreatedAt: at, OfferedAt: at, PlanID: 5, Item: model.ItemAgent, Period: model.PeriodYear, Amount: 4}) || PriceToEntity(row) != price {
		t.Errorf("stored as %+v", row)
	}
	if got := PriceToService(price, "agentrq_1"); got != (service.Price{ProductID: "agentrq_1", Yearly: true, Amount: 4}) {
		t.Errorf("asked for %+v", got)
	}
	price.Item, price.AgentAmount = entity.ItemSeat, 7
	if row := PriceToModel(price, "acct_1 live", at); row.AgentAmount != 7 || PriceToEntity(row) != price || PriceToService(price, "").AgentAmount != 7 {
		t.Errorf("with its agents stored as %+v", row)
	}
}

func TestPlanToLimit(t *testing.T) {
	at := time.Unix(9, 0)
	got := PlanToLimit(big, entity.Subscription{Seats: 2, ExtraAgents: 3, PlanSince: at, UnknownPrice: true}, 4, 3)
	if got != (limit.Plan{ID: 5, Agents: 10, People: 4, Seats: 3, Extra: 3, Since: at, KeepsData: true}) {
		t.Errorf("%+v", got)
	}
	if got := PlanToNamed(big); got != (limit.NamedPlan{ID: 5, Name: "Big", Agents: 10}) {
		t.Errorf("%+v", got)
	}
}

func TestRevisionToEntity(t *testing.T) {
	if n, ok := RevisionToEntity("4"); n != 4 || !ok {
		t.Errorf("%d %v", n, ok)
	}
	for _, none := range []string{"", "x"} {
		if _, ok := RevisionToEntity(none); ok {
			t.Errorf("%q names one", none)
		}
	}
}

func TestDecidedToView(t *testing.T) {
	got := DecidedToView(entity.Plans{Undecided: 1, UnknownPrice: 2}, 3)
	if got.Undecided != 1 || got.UnknownPrice != 2 || got.FreeEndsAt != nil || got.Decided != 3 || len(got.Plans) != 0 {
		t.Errorf("%+v", got)
	}
}
