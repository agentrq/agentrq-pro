// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq/backend/addon"
)

// planOf is PlanOf, which PlansOf says too, of that account among others.
func (w *world) planOf(t *testing.T, account int64, at time.Time) (limit.Plan, error) {
	t.Helper()
	plan, err := PlanOf(ctx, w.repo, w.Terms, account, at)
	if err != nil {
		return plan, err
	}
	if all, of := PlansOf(ctx, w.repo, w.Terms, []int64{account, 98}, at); of != nil || len(all) != 2 || !reflect.DeepEqual(all[account], plan) || all[98] != (limit.Plan{}) {
		t.Errorf("of several: %+v, %v, want %+v", all, of, plan)
	}
	return plan, nil
}

// Of several accounts nothing is said unless all that it needs is read.
func TestPlansOfUnread(t *testing.T) {
	w := planned(t)
	w.organizations(t, 1)
	must(t, w.db.Exec("INSERT INTO addon_authn_members (id, created_at, organization_id, user_id, role) VALUES (7, ?, 1, 7, 1)", now).Error,
		w.db.Create(&model.Subscription{OrganizationID: 1, CreatedAt: now, UpdatedAt: now, Status: model.StatusActive, PlanID: entity.PlanPro, Seats: 3}).Error)
	for _, step := range []string{"ListPlaces", "ListByOrganizations", "ListFounders", "CountPeopleIn", "ListPlans"} {
		w.repo.fails = step
		if all, err := PlansOf(ctx, w.repo, w.Terms, []int64{7}, now); !errors.Is(err, down) || all != nil {
			t.Errorf("without %s: %+v, %v", step, all, err)
		}
	}
	w.repo.fails = ""
	// A plan that is not there is an error for one account, and for several.
	must(t, w.db.Model(&model.Subscription{}).Where("organization_id = 1").UpdateColumn("plan_id", 77).Error)
	_, want := PlanOf(ctx, w.repo, w.Terms, 7, now)
	if _, err := PlansOf(ctx, w.repo, w.Terms, []int64{7}, now); want == nil || !errors.Is(err, want) {
		t.Errorf("of no plan there is: %v, want %v", err, want)
	}
}

// Which limits count for an organization, wherever it stands. No clear answer
// ever has its data deleted.
func TestPlanOf(t *testing.T) {
	w := planned(t)
	must(t, w.change(t, entity.PlanPro, onSale))
	w.organizations(t, 1, 2)
	// What an account makes belongs to the membership with its own id.
	for _, m := range [][2]int64{{7, 1}, {8, 1}, {9, 2}} {
		must(t, w.db.Exec("INSERT INTO addon_authn_members (id, created_at, organization_id, user_id, role) VALUES (?, ?, ?, ?, 1)", m[0], now, m[1], m[0]).Error)
	}
	since := now.Add(-time.Hour)
	pro := limit.Plan{ID: entity.PlanPro, Agents: 10, Seats: 3, Extra: 4, Since: since}
	kept := pro
	// What was bought is not known here: whoever is in stays, and nobody joins.
	kept.KeepsData, kept.SeatsUnknown = true, true
	closed := limit.Plan{KeepsData: true, Closed: true}
	for name, c := range map[string]struct {
		status  model.Status
		plan    int16
		unknown bool
		want    limit.Plan
	}{
		"free, for everybody there is":  {model.StatusFree, entity.PlanFree, false, limit.Plan{ID: entity.PlanFree, Extra: 4, Since: since}},
		"trial":                         {model.StatusTrial, entity.PlanPro, false, pro},
		"active":                        {model.StatusActive, entity.PlanPro, false, pro},
		"past due":                      {model.StatusPastDue, entity.PlanPro, false, pro},
		"of no plan here, it had one":   {model.StatusActive, entity.PlanPro, true, kept},
		"of no plan here, it had none":  {model.StatusNone, 0, true, limit.Plan{KeepsData: true, SeatsUnknown: true}},
		"none":                          {model.StatusNone, 0, false, closed},
		"unpaid":                        {model.StatusUnpaid, entity.PlanPro, false, closed},
		"ended":                         {model.StatusEnded, entity.PlanPro, false, closed},
		"free that ended":               {model.StatusFreeEnded, entity.PlanFree, false, closed},
		"one a later release writes of": {99, entity.PlanPro, false, limit.Plan{KeepsData: true, SeatsUnknown: true}},
	} {
		must(t, w.db.Where("organization_id = 1").Delete(&model.Subscription{}).Error,
			w.db.Create(&model.Subscription{OrganizationID: 1, CreatedAt: now, UpdatedAt: now, Status: c.status, PlanID: c.plan, PlanSince: &since, SyncedAt: &since, Seats: 3, ExtraAgents: 4, UnknownPrice: c.unknown}).Error)
		got, err := w.planOf(t, 7, now)
		if got.Since.Equal(c.want.Since) {
			got.Since = c.want.Since
		}
		if err != nil || got != c.want {
			t.Errorf("%s: %+v, %v, want %+v", name, got, err, c.want)
		}
	}
	// Alone in the organization, a person has the agents of every seat they pay
	// for; with others each has the plan's number.
	must(t, w.db.Where("organization_id IN (1, 2)").Delete(&model.Subscription{}).Error)
	for organization, account := range map[int64]int64{1: 7, 2: 9} {
		must(t, w.db.Create(&model.Subscription{OrganizationID: organization, CreatedAt: now, UpdatedAt: now, Status: model.StatusActive, PlanID: entity.PlanPro, PlanSince: &since, SyncedAt: &since, Seats: 3}).Error)
		got, err := w.planOf(t, account, now)
		if want := int64(map[int64]int{7: 10, 9: 30}[account]); err != nil || got.Agents != want || got.Times != int64(map[int64]int{9: 3}[account]) {
			t.Errorf("of %d: %d agents %d times, %v, want %d", account, got.Agents, got.Times, err, want)
		}
	}
	w.repo.fails = "CountPeople"
	if _, err := w.planOf(t, 7, now); !errors.Is(err, down) {
		t.Errorf("the people cannot be counted: %v", err)
	}
	w.repo.fails = ""
	must(t, w.db.Where("organization_id = 2").Delete(&model.Subscription{}).Error,
		w.db.Model(&model.Subscription{}).Where("organization_id = 1").UpdateColumn("extra_agents", 4).Error)
	// Seats that go with the next payment still count for the agents, and
	// nobody new gets one.
	must(t, w.db.Model(&model.Subscription{}).Where("organization_id = 1").UpdateColumns(map[string]any{"status": model.StatusActive, "plan_id": entity.PlanPro, "unknown_price": false, "next_from": now.Add(time.Hour), "next_seats": 2}).Error)
	if got, err := w.planOf(t, 7, now); err != nil || got.Seats != 2 {
		t.Errorf("with fewer to come: %+v, %v", got, err)
	}
	// How many there will be is not known while a change is at Stripe, nor when
	// its time is over and nobody has read Stripe since; nor once what was to
	// come has.
	for until, want := range map[time.Time]bool{now.Add(time.Second): true, since.Add(time.Second): true, since: false, time.Unix(0, 0): false} {
		must(t, w.db.Model(&model.Subscription{}).Where("organization_id = 1").UpdateColumn("changing_until", until.Unix()).Error)
		if got, err := w.planOf(t, 7, now); err != nil || got.SeatsUnknown != want {
			t.Errorf("changed until %v: %+v, %v", until, got, err)
		}
	}
	must(t, w.db.Model(&model.Subscription{}).Where("organization_id = 1").UpdateColumn("changing_until", 0).Error)
	if got, err := w.planOf(t, 7, now.Add(time.Hour)); err != nil || !got.SeatsUnknown {
		t.Errorf("once fewer came: %+v, %v", got, err)
	}
	// Without a plan it is closed as long as it can buy one, and nobody has let
	// it work without: that has no limit, and is not closed.
	set := func(columns map[string]any) {
		t.Helper()
		must(t, w.db.Model(&model.Subscription{}).Where("organization_id = 1").UpdateColumns(columns).Error)
	}
	says := func(name string, account int64, want limit.Plan) {
		t.Helper()
		if got, err := w.planOf(t, account, now); err != nil || got != want {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
	open := limit.Plan{KeepsData: true}
	set(map[string]any{"status": model.StatusEnded, "next_from": nil, "next_seats": 0})
	says("ended", 7, closed)
	set(map[string]any{"reopened": true})
	says("let work without one", 7, open)
	set(map[string]any{"checkout_plan_id": 2, "checkout_seats": 5, "payable_until": now})
	says("let work without one, and ordered", 7, limit.Plan{KeepsData: true, Ordered: 5})
	set(map[string]any{"reopened": false})
	says("ended, and ordered", 7, closed)
	set(map[string]any{"checkout_plan_id": 0, "checkout_seats": 0, "payable_until": nil})
	sold := w.Terms
	w.Terms.Version = ""
	says("nobody can subscribe, for want of the terms' version", 7, open)
	w.Terms = sold
	says("ended, and terms that lack nothing", 7, closed)
	must(t, w.db.Model(&model.Plan{}).Where("1 = 1").UpdateColumn("state", model.PlanDraft).Error)
	says("nothing is sold", 7, open)
	set(map[string]any{"status": model.StatusUnpaid})
	says("unpaid, with nothing sold", 7, closed)
	must(t, w.db.Exec("INSERT INTO addon_authn_members (id, created_at, organization_id, user_id, role) VALUES (?, ?, 55, ?, 1)", addon.RootAccountID, now, addon.RootAccountID).Error,
		w.db.Create(&model.Subscription{OrganizationID: 55, CreatedAt: now, UpdatedAt: now, Status: model.StatusUnpaid}).Error)
	says("root's, which the server never closes", addon.RootAccountID, open)
	set(map[string]any{"status": model.StatusEnded})
	w.repo.fails = "ListPlans"
	if got, err := w.planOf(t, 7, now); !errors.Is(err, down) || got != (limit.Plan{}) {
		t.Errorf("the plans cannot be read: %+v, %v", got, err)
	}
	w.repo.fails = ""
	for name, account := range map[string]int64{"undecided": 9, "nobody's": 99} {
		if got, err := w.planOf(t, account, now); err != nil || got != (limit.Plan{}) {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
	// A plan that runs, and that nobody could read for days, may be over or
	// another one by now.
	must(t, w.db.Where("organization_id = 1").Delete(&model.Subscription{}).Error,
		w.db.Create(&model.Subscription{OrganizationID: 1, CreatedAt: now, UpdatedAt: now, Status: model.StatusActive, PlanID: entity.PlanPro, PlanSince: &since, SyncedAt: &since, Seats: 3}).Error)
	for after, want := range map[time.Duration]bool{2 * 24 * time.Hour: false, 2*24*time.Hour + time.Second: true} {
		if got, err := w.planOf(t, 7, since.Add(after)); err != nil || got.KeepsData != want {
			t.Errorf("unread for %v: %+v, %v", after, got, err)
		}
	}
	// And what cannot be read is no answer.
	must(t, w.db.Model(&model.Subscription{}).Where("organization_id = 1").UpdateColumns(map[string]any{"status": model.StatusFree, "plan_id": entity.PlanFree}).Error)
	for _, table := range []string{"addon_stripe_plans", "addon_stripe_subscriptions", "addon_authn_members"} {
		must(t, w.db.Migrator().RenameTable(table, "away"))
		if got, err := w.planOf(t, 7, now); err == nil || got != (limit.Plan{}) {
			t.Errorf("without %s: %+v, %v", table, got, err)
		}
		must(t, w.db.Migrator().RenameTable("away", table))
	}
}

func TestLimitedPlans(t *testing.T) {
	w := planned(t)
	must(t, w.db.Create(&[]model.Plan{{ID: 5, Name: "Gone", Kind: model.PlanSold, State: model.PlanDeleted}, {ID: 6, Name: "Draft", Kind: model.PlanSold, State: model.PlanDraft, Position: 9, AgentsIncluded: 40}}).Error)
	got, err := w.LimitedPlans(ctx)
	if want := []limit.NamedPlan{{ID: entity.PlanFree, Name: "Free"}, {ID: entity.PlanPro, Name: "Pro", Agents: 10}, {ID: 6, Name: "Draft", Agents: 40}}; err != nil || !reflect.DeepEqual(got, want[1:]) {
		t.Errorf("with Free of nobody: %+v, %v", got, err)
	} else {
		// As long as an admin can give it, and as long as somebody has it.
		w.organizations(t, 1)
		if got, err := w.LimitedPlans(ctx); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("with one to decide on: %+v, %v", got, err)
		}
		if _, err := w.Decide(ctx, entity.Decision{Free: true}); err != nil {
			t.Error(err)
		}
		if got, err := w.LimitedPlans(ctx); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("with one on it: %+v, %v", got, err)
		}
	}
	must(t, w.db.Exec("DELETE FROM addon_authn_organizations").Error, w.db.Exec("DELETE FROM addon_stripe_subscriptions").Error)
	for _, fails := range []string{"ListPlanCounts", "CountOrganizationsWithoutRow"} {
		w.repo.fails = fails
		if _, err := w.LimitedPlans(ctx); !errors.Is(err, down) {
			t.Errorf("%s: %v", fails, err)
		}
	}
	w.repo.fails = ""
	must(t, w.db.Migrator().DropTable(&model.Plan{}))
	if _, err := w.LimitedPlans(ctx); err == nil {
		t.Error("listed without a table")
	}
}

// Since when they have a plan, which gives its number of days a day before it
// deletes anything.
func TestPlanSince(t *testing.T) {
	prices := map[string]entity.Price{"p2": {ID: "p2", PlanID: 2, Item: entity.ItemSeat}, "p3": {ID: "p3", PlanID: 3, Item: entity.ItemSeat}}
	long := now.Add(-time.Hour)
	for name, c := range map[string]struct {
		was  entity.Subscription
		is   entity.Status
		at   string
		want time.Time
	}{
		"the first":       {entity.Subscription{Status: entity.StatusNone}, entity.StatusTrial, "p2", now},
		"the same":        {entity.Subscription{Status: entity.StatusTrial, PlanID: 2, PlanSince: long}, entity.StatusActive, "p2", long},
		"another":         {entity.Subscription{Status: entity.StatusActive, PlanID: 2, PlanSince: long}, entity.StatusActive, "p3", now},
		"known again":     {entity.Subscription{Status: entity.StatusActive, PlanID: 2, PlanSince: long, UnknownPrice: true}, entity.StatusActive, "p2", now},
		"Free again":      {entity.Subscription{Status: entity.StatusFree, PlanID: 1, PlanSince: long, UnknownPrice: true}, entity.StatusNone, "p2", now},
		"Free":            {entity.Subscription{Status: entity.StatusFree, PlanID: 1, PlanSince: long}, entity.StatusNone, "p2", long},
		"the same, again": {entity.Subscription{Status: entity.StatusUnpaid, PlanID: 2, PlanSince: long}, entity.StatusActive, "p2", now},
	} {
		got, _, err := apply(c.was, []entity.Bought{{ID: "sub_1", Status: c.is, Items: []entity.Paid{{PriceID: c.at, Quantity: 1}}}}, prices, now)
		if err != nil || !got.PlanSince.Equal(c.want) {
			t.Errorf("%s: since %s, %v", name, got.PlanSince, err)
		}
	}
}

// The page is told what each plan it shows allows, and how many agents run.
func TestBillingSaysWhatIsAllowed(t *testing.T) {
	w := selling(t)
	b, err := w.Billing(ctx, ada)
	if err != nil || b.ActiveAgents != ada.UserID || !reflect.DeepEqual(b.Allowed, map[int16]map[string]int64{entity.PlanPro: {"data": 200, "machines": -1}}) {
		t.Errorf("%+v, %v", b, err)
	}
	w.limits = down
	_, limits := w.Billing(ctx, ada)
	w.limits, w.count = nil, down
	_, count := w.Billing(ctx, ada)
	if !errors.Is(limits, down) || !errors.Is(count, down) {
		t.Errorf("not known: %v, %v", limits, count)
	}
	// Free is for everybody there is.
	w.count = nil
	w.member(t, 1, 8, 2)
	must(t, w.db.Model(&model.Subscription{}).Where("organization_id = 1").UpdateColumns(map[string]any{"status": model.StatusFree, "plan_id": entity.PlanFree}).Error)
	if b, err := w.Billing(ctx, ada); err != nil || b.Seats != 2 || b.Plan.ID != entity.PlanFree {
		t.Errorf("on Free: %+v, %v", b, err)
	}
	w.repo.fails = "CountPlaces"
	if _, err := w.Billing(ctx, ada); !errors.Is(err, down) {
		t.Errorf("the people cannot be counted: %v", err)
	}
}

// An organization has a subscription while one runs, or an admin gave it a
// plan. Where nothing is for sale, none is asked for one.
func TestUnsubscribed(t *testing.T) {
	w := planned(t)
	w.organizations(t, 1)
	must(t, w.db.Exec("INSERT INTO addon_authn_members (id, created_at, organization_id, user_id, role) VALUES (7, ?, 1, 7, 1)", now).Error)
	wants := func(what string, account int64, want bool) {
		t.Helper()
		if got, err := Unsubscribed(ctx, w.repo, w.Terms, "acct", account); err != nil || got != want {
			t.Errorf("%s: %v, %v", what, got, err)
		}
	}
	wants("nothing is for sale", 7, false)
	must(t, w.change(t, entity.PlanPro, onSale))
	wants("an account of no organization", 8, false)
	wants("no admin has decided on it", 7, false)
	stands := func(row model.Subscription) {
		t.Helper()
		row.OrganizationID, row.CreatedAt, row.UpdatedAt = 1, now, now
		must(t, w.db.Where("organization_id = 1").Delete(&model.Subscription{}).Error, w.db.Create(&row).Error)
	}
	for what, c := range map[string]struct {
		status model.Status
		want   bool
	}{
		"never subscribed": {model.StatusNone, true}, "trial": {model.StatusTrial, false}, "active": {model.StatusActive, false}, "past due": {model.StatusPastDue, false},
		"given": {model.StatusFree, false}, "unpaid": {model.StatusUnpaid, true}, "ended": {model.StatusEnded, true}, "given no more": {model.StatusFreeEnded, true},
	} {
		stands(model.Subscription{Status: c.status, StripeAccount: "acct"})
		wants(what, 7, c.want)
	}
	// Billing sells these nothing.
	stands(model.Subscription{Status: model.StatusNone, UnknownPrice: true})
	wants("paid at a price unknown here", 7, false)
	stands(model.Subscription{Status: model.StatusUnpaid, StripeAccount: "another"})
	wants("unpaid in another account of Stripe's", 7, false)
	stands(model.Subscription{Status: model.StatusEnded, StripeAccount: "another"})
	wants("ended in another account", 7, true)
	for _, call := range []string{"OrganizationOf", "ListPlans", "GetByOrganization"} {
		w.repo.fails = call
		if got, err := Unsubscribed(ctx, w.repo, w.Terms, "acct", 7); got || !errors.Is(err, down) {
			t.Errorf("%s: %v, %v", call, got, err)
		}
	}
	w.repo.fails = ""
}
