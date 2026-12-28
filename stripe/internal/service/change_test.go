// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package service

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/stripe/stripe-go/v87"

	"github.com/agentrq/agentrq-pro/stripe/internal/stripetest"
)

const paidUntil = 1800000000

func one(t *testing.T, s Service) Subscription {
	t.Helper()
	subs, err := s.Subscriptions(context.Background(), "cus_1")
	if err != nil || len(subs) != 1 {
		t.Fatalf("%+v, %v", subs, err)
	}
	return subs[0]
}

// plain is an amount that no tax is added to.
func plain(cents int64) Amount { return Amount{Cents: cents, Total: cents} }

func TestPayer(t *testing.T) {
	ctx := context.Background()
	pretend, s := selling(t)
	const at = 1790000000
	from := time.Unix(at, 0).UTC()
	for name, tc := range map[string]struct {
		has  stripetest.Subscription
		want Payer
	}{
		"nothing known":         {stripetest.Subscription{}, Payer{}},
		"an address":            {stripetest.Subscription{Country: "GB", Card: "US"}, Payer{Countries: []string{"GB"}}},
		"a card alone":          {stripetest.Subscription{Card: "GB"}, Payer{Countries: []string{"GB"}}},
		"the customer's own":    {stripetest.Subscription{Lives: "GB", Card: "US"}, Payer{Countries: []string{"GB"}}},
		"the customer's method": {stripetest.Subscription{Country: "GB", Lives: "US", ByCustomer: true}, Payer{Countries: []string{"US", "GB"}}},
		"the customer's card":   {stripetest.Subscription{Card: "GB", ByCustomer: true}, Payer{Countries: []string{"GB"}}},
		"moved since": {stripetest.Subscription{Country: "GB", Lives: "GB", Paid: []stripetest.Invoice{{At: at - 86400, PaidAt: at - 86400, Country: "US"}}},
			Payer{Countries: []string{"US", "GB", "GB"}}},
		"an older address, and none now": {stripetest.Subscription{Card: "GB", Paid: []stripetest.Invoice{{At: at, PaidAt: at}, {At: at - 86400, PaidAt: at - 86400, Country: "US"}}},
			Payer{Countries: []string{"GB", "US"}, PaidAt: from}},
		"moved between two payments": {stripetest.Subscription{Lives: "US", Card: "US", Paid: []stripetest.Invoice{{At: at, PaidAt: at, Country: "US"}, {At: at - 86400, PaidAt: at - 86400, Country: "GB"}}},
			Payer{Countries: []string{"US", "US"}, PaidAt: from}},
		"an older address, and another one now": {stripetest.Subscription{Lives: "US", Card: "US", Paid: []stripetest.Invoice{{At: at, PaidAt: at}, {At: at - 86400, PaidAt: at - 86400, Country: "GB"}}},
			Payer{Countries: []string{"US", "GB"}, PaidAt: from}},
		"this one not paid": {stripetest.Subscription{Card: "GB", Paid: []stripetest.Invoice{{Total: 5, At: at}, {Total: 5, At: at - 3600, PaidAt: at - 3600}}}, Payer{Countries: []string{"GB"}}},
		"a change paid, and it not": {stripetest.Subscription{Card: "GB", Paid: []stripetest.Invoice{{Total: 5, At: at + 60, PaidAt: at + 60, Change: true}, {Total: 9, At: at}}},
			Payer{Countries: []string{"GB"}}},
		"paid the day after": {stripetest.Subscription{Card: "GB", Paid: []stripetest.Invoice{{Total: 5, At: at + 7*3600, PaidAt: at + 7*3600}}},
			Payer{Countries: []string{"GB"}}},
		"the first of it": {stripetest.Subscription{Card: "GB", Paid: []stripetest.Invoice{{Total: 5, At: at + 3600, PaidAt: at + 3600, Change: true}, {Total: 7, Credit: 3, At: at + 60, PaidAt: at + 90}, {Total: 9, At: at - 3600, PaidAt: at - 3600}}},
			Payer{Countries: []string{"GB"}, Paid: 4, PaidAt: from.Add(90 * time.Second)}},
		"a change right before it": {stripetest.Subscription{Card: "GB", Paid: []stripetest.Invoice{{Total: 7, At: at, PaidAt: at}, {Total: 2, At: at - 30, PaidAt: at - 30, Change: true}}},
			Payer{Countries: []string{"GB"}, Paid: 7, PaidAt: from}},
		"a change right before it, and it late": {stripetest.Subscription{Card: "GB", Paid: []stripetest.Invoice{{Total: 7, At: at + 120, PaidAt: at + 120}, {Total: 2, At: at - 30, PaidAt: at - 30, Change: true}}},
			Payer{Countries: []string{"GB"}, Paid: 7, PaidAt: from.Add(2 * time.Minute)}},
		"a change right after it": {stripetest.Subscription{Card: "GB", Paid: []stripetest.Invoice{{Total: 2, At: at + 7200, PaidAt: at + 7200, Change: true}, {Total: 7, At: at - 1, PaidAt: at}}},
			Payer{Countries: []string{"GB"}, Paid: 7, PaidAt: from}},
		"begun with a change": {stripetest.Subscription{Card: "GB", Paid: []stripetest.Invoice{{Total: 2, At: at + 7200, PaidAt: at + 7200, Change: true}, {Total: 7, At: at - 1, PaidAt: at, Change: true}}},
			Payer{Countries: []string{"GB"}, Paid: 7, PaidAt: from}},
		"begun with a change made anew": {stripetest.Subscription{Card: "GB", Paid: []stripetest.Invoice{{Total: 7, At: at + 60, PaidAt: at + 60, Change: true}, {Total: 9, At: at, Change: true, Void: true}}},
			Payer{Countries: []string{"GB"}, Paid: 7, PaidAt: from.Add(time.Minute)}},
		"changed to the year right after": {stripetest.Subscription{Card: "GB", Paid: []stripetest.Invoice{{Total: 7, At: at, PaidAt: at, Change: true}, {Total: 2, At: at - 30, PaidAt: at - 30}}},
			Payer{Countries: []string{"GB"}, Paid: 7, PaidAt: from}},
		"changed twice": {stripetest.Subscription{Card: "GB", Paid: []stripetest.Invoice{{Total: 7, At: at, PaidAt: at, Change: true}, {Total: 2, At: at - 30, PaidAt: at - 30, Change: true}}},
			Payer{Countries: []string{"GB"}, Paid: 7, PaidAt: from}},
		"made anew": {stripetest.Subscription{Card: "GB", Paid: []stripetest.Invoice{{Total: 7, At: at + 3600, PaidAt: at + 3600}, {Total: 9, At: at, Void: true}}},
			Payer{Countries: []string{"GB"}, Paid: 7, PaidAt: from.Add(time.Hour)}},
		"made anew, the other way round": {stripetest.Subscription{Card: "GB", Paid: []stripetest.Invoice{{Total: 9, At: at + 5, Void: true}, {Total: 7, At: at, PaidAt: at}}},
			Payer{Countries: []string{"GB"}, Paid: 7, PaidAt: from}},
		"waived, and a change paid": {stripetest.Subscription{Card: "GB", Paid: []stripetest.Invoice{{Total: 2, At: at + 7200, PaidAt: at + 7200, Change: true}, {Total: 9, At: at, Void: true}}},
			Payer{Countries: []string{"GB"}}},
		"paid days later":        {stripetest.Subscription{Card: "GB", Paid: []stripetest.Invoice{{Total: 7, At: at, PaidAt: at + 3*86400}}}, Payer{Countries: []string{"GB"}, Paid: 7, PaidAt: from.Add(72 * time.Hour)}},
		"nothing charged for it": {stripetest.Subscription{Card: "GB", Paid: []stripetest.Invoice{{Total: 7, Credit: 7, At: at, PaidAt: at}}}, Payer{Countries: []string{"GB"}, PaidAt: from}},
	} {
		tc.has.ID, tc.has.Status = "sub_1", "active"
		pretend.Hold("cus_1", tc.has)
		if got, err := s.Payer(ctx, "sub_1", from); err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %+v, %v, want %+v", name, got, err, tc.want)
		}
	}
	for _, path := range []string{"/v1/invoices", "/v1/subscriptions/"} {
		pretend.Hold("cus_1", stripetest.Subscription{ID: "sub_1", Status: "active"})
		pretend.BreakRead(path, http.StatusInternalServerError)
		if got, err := s.Payer(ctx, "sub_1", from); !errors.Is(err, ErrNoAnswer) || len(got.Countries) > 0 {
			t.Errorf("without %s: %+v, %v", path, got, err)
		}
	}
	paid := []stripetest.Invoice{{Total: 7, At: at, PaidAt: at}}
	pretend.Hold("cus_1", stripetest.Subscription{ID: "sub_1", Status: "trialing", Country: "GB", Paid: paid})
	if got, err := s.Payer(ctx, "sub_1", time.Time{}); err != nil || !reflect.DeepEqual(got, Payer{Countries: []string{"GB", "GB"}}) {
		t.Errorf("in a trial: %+v, %v", got, err)
	}
	// A restricted key that may not read what they pay with.
	pretend.Hold("cus_1", stripetest.Subscription{ID: "sub_1", Status: "active", Card: "GB", Paid: append(paid, stripetest.Invoice{At: at - 86400, PaidAt: at - 86400, Country: "GB"})})
	pretend.BreakRead("/v1/subscriptions/", http.StatusForbidden)
	if got, err := s.Payer(ctx, "sub_1", from); !errors.Is(err, ErrRefused) || !reflect.DeepEqual(got, Payer{Countries: []string{"GB"}, Paid: 7, PaidAt: from}) {
		t.Errorf("with a restricted key: %+v, %v", got, err)
	}
	// What is paid next says until when it is for.
	pretend.Hold("cus_1", stripetest.Subscription{ID: "sub_1", Status: "active", Seats: 1, Price: stripetest.SeatPrice, PaysUntil: 1790000000, ByHand: 1890000000})
	if next, err := s.NextPayment(ctx, "sub_1"); err != nil || !next.Until.Equal(time.Unix(1790000000, 0)) {
		t.Errorf("next %+v, %v", next, err)
	}
}

func TestChangeNow(t *testing.T) {
	ctx := context.Background()
	pretend, s := selling(t)
	pretend.Hold("cus_1", stripetest.Subscription{ID: "sub_1", Status: "active", Seats: 1, Price: stripetest.SeatPrice, PaidUntil: paidUntil})
	c := Change{SubscriptionID: "sub_1", At: time.Unix(1790000000, 0), Items: []Item{
		{ID: "sub_1_seat", PriceID: stripetest.SeatPrice, Quantity: 2}, {PriceID: stripetest.AgentPrice, Quantity: 5},
	}}
	due, err := s.Due(ctx, c)
	recurring, again := s.Recurring(ctx, c)
	next, then := s.NextPayment(ctx, "sub_1")
	if err != nil || again != nil || then != nil || due != plain(2500) || recurring != plain(4500) || next != plain(2000) {
		t.Errorf("due %v, then %v, and next %v: %v, %v, %v", due, recurring, next, err, again, then)
	}
	if asked := pretend.Previews()[0]; asked.Get("subscription_details[proration_date]") != "1790000000" || asked.Get("preview_mode") != "next" {
		t.Errorf("asked %v", asked)
	}
	if asked := pretend.Previews()[1]; asked.Has("subscription_details[proration_date]") || asked.Get("preview_mode") != "recurring" {
		t.Errorf("asked %v", asked)
	}
	if url, err := s.ChangeNow(ctx, c); err != nil || url != "" {
		t.Errorf("%q, %v", url, err)
	}
	want := []Item{{ID: "sub_1_seat", PriceID: stripetest.SeatPrice, Quantity: 2}, {ID: "sub_1_agent", PriceID: stripetest.AgentPrice, Quantity: 5}}
	if got := one(t, s).Items; !reflect.DeepEqual(got, want) {
		t.Errorf("then %+v", got)
	}
	// None any more is one that goes.
	c.Items = []Item{want[0], {ID: "sub_1_agent"}}
	if recurring, err := s.Recurring(ctx, c); err != nil || recurring != plain(4000) {
		t.Errorf("without agents %v, %v", recurring, err)
	}
	if _, err := s.ChangeNow(ctx, c); err != nil || len(one(t, s).Items) != 1 {
		t.Errorf("%+v, %v", one(t, s), err)
	}

	c.Items = []Item{{ID: "sub_1_seat", PriceID: stripetest.SeatPrice, Quantity: 9}}
	pretend.Decline(true)
	if url, err := s.ChangeNow(ctx, c); err != nil || url != "https://invoice.example/1" || one(t, s).Items[0].Quantity != 2 {
		t.Errorf("declined: %q, %v", url, err)
	}
	got := one(t, s)
	if got.InvoiceID != "in_of_sub_1" || time.Until(got.PendingUntil) < time.Hour {
		t.Errorf("it waits for its payment: %+v", got)
	}
	if err := s.Drop(ctx, got.InvoiceID); err != nil || !one(t, s).PendingUntil.IsZero() {
		t.Errorf("dropped: %v, %+v", err, one(t, s))
	}
	// An amount in another currency is not one in US dollars.
	pretend.Currency("eur")
	for i, asked := range []func() (Amount, error){
		func() (Amount, error) { return s.Due(ctx, c) }, func() (Amount, error) { return s.Recurring(ctx, c) }, func() (Amount, error) { return s.NextPayment(ctx, "sub_1") },
	} {
		if n, err := asked(); !errors.Is(err, ErrNoAnswer) || errors.Is(err, ErrAway) || n != plain(0) {
			t.Errorf("%d in euros: %v, %v", i, n, err)
		}
	}
	pretend.Currency("usd")
	pretend.Stubborn(true)
	if url, err := s.ChangeNow(ctx, c); !errors.Is(err, ErrNoAnswer) || url != "" {
		t.Errorf("declined, with no page: %q, %v", url, err)
	}
	// A customer's credit is paid from now, and is gone later.
	pretend.Credit(1000)
	c.Items[0].Quantity = 3
	due, err = s.Due(ctx, c)
	recurring, again = s.Recurring(ctx, c)
	if err != nil || again != nil || due != plain(1000) || recurring != plain(6000) {
		t.Errorf("with credit due %v, then %v: %v, %v", due, recurring, err, again)
	}
	// Tax is told of, and not how much it is, also where a credit left nothing
	// else. A credit that pays everything pays the tax too.
	pretend.Tax(300)
	recurring, again = s.Recurring(ctx, c)
	due, err = s.Due(ctx, c)
	if err != nil || again != nil || due != (Amount{Cents: 1000, Taxed: true, Total: 1300}) || recurring != (Amount{Cents: 6000, Taxed: true, Total: 6300}) {
		t.Errorf("with tax due %v, then %v: %v, %v", due, recurring, err, again)
	}
	pretend.Credit(2100)
	if due, err = s.Due(ctx, c); err != nil || due != (Amount{Taxed: true, Total: 200}) {
		t.Errorf("with more credit due %v, %v", due, err)
	}
	pretend.Credit(2300)
	if due, err = s.Due(ctx, c); err != nil || due != plain(0) {
		t.Errorf("with credit for all of it due %v, %v", due, err)
	}
	// Tax that is given back is not one that is added: what is paid is told.
	pretend.Credit(0)
	pretend.Tax(-300)
	recurring, again = s.Recurring(ctx, c)
	if again != nil || recurring != plain(5700) {
		t.Errorf("with tax given back %v, %v", recurring, again)
	}
	pretend.Credit(5000)
	if due, err = s.Due(ctx, c); err != nil || due != plain(0) {
		t.Errorf("with tax given back, and nothing to pay, due %v, %v", due, err)
	}
}

func TestChangeLater(t *testing.T) {
	ctx := context.Background()
	pretend, s := selling(t)
	pretend.Hold("cus_1", stripetest.Subscription{ID: "sub_1", Status: "active", Seats: 2, Agents: 5, Price: stripetest.SeatPrice, PaidUntil: paidUntil, Discount: "di_1"})
	if got := one(t, s); got.ScheduleID != "" || got.Ours || !got.NextFrom.IsZero() || got.Next != nil {
		t.Errorf("nothing to come: %+v", got)
	}
	c := Change{SubscriptionID: "sub_1", From: time.Unix(paidUntil, 0), Items: []Item{{ID: "sub_1_seat", PriceID: "price_year", Quantity: 1, WasPriceID: stripetest.SeatPrice}, {ID: "sub_1_agent"}}}
	// It was renewed since it was read, or an end was planned: nothing changes.
	moved := c
	moved.From = c.From.AddDate(0, -1, 0)
	if err := s.ChangeLater(ctx, moved, true); err != ErrMoved || one(t, s).ScheduleID != "" {
		t.Errorf("renewed: %v, %+v", err, one(t, s))
	}
	pretend.Hold("cus_1", stripetest.Subscription{ID: "sub_1", Status: "active", Seats: 2, Agents: 5, Price: stripetest.SeatPrice, PaidUntil: paidUntil, Discount: "di_1", Ends: "cancel"})
	if err := s.ChangeLater(ctx, c, true); err != ErrEnds || one(t, s).ScheduleID != "" {
		t.Errorf("ending: %v, %+v", err, one(t, s))
	}
	pretend.Hold("cus_1", stripetest.Subscription{ID: "sub_1", Status: "active", Seats: 2, Agents: 5, Price: stripetest.SeatPrice, PaidUntil: paidUntil, Discount: "di_1"})
	// It breaks off once the schedule is made: what was paid for stays, and
	// nothing is lost with it.
	pretend.Break("/v1/subscription_schedules/", http.StatusInternalServerError, false)
	if err := s.ChangeLater(ctx, c, true); !errors.Is(err, ErrNoAnswer) || one(t, s).ScheduleID != "" {
		t.Errorf("%v, %+v", err, one(t, s))
	}
	// Nor can it be let go: it is told as one that is left over.
	pretend.Hold("cus_1", stripetest.Subscription{ID: "sub_1", Status: "active", Seats: 2, Agents: 5, Price: stripetest.SeatPrice, PaidUntil: paidUntil, Discount: "di_1", Schedule: "sub_sched_sub_1", Made: 7})
	got := one(t, s)
	if got.ScheduleMade.Unix() != 7 || got.ScheduleID == "" || !got.Ours || !got.NextFrom.IsZero() {
		t.Fatalf("%+v", got)
	}
	if err := errors.Join(s.TakeBack(ctx, got.ScheduleID), s.ChangeLater(ctx, c, true)); err != nil {
		t.Fatal(err)
	}
	got = one(t, s)
	if !got.NextFrom.Equal(time.Unix(paidUntil, 0)) || !got.Ours || !reflect.DeepEqual(got.Next, []Item{{PriceID: "price_year", Quantity: 1}}) || got.Items[0].Quantity != 2 {
		t.Errorf("%+v", got)
	}
	if held := pretend.Held("cus_1")[0]; held.Next.ID != "year" {
		t.Errorf("for each %s", held.Next.ID)
	}
	if err := s.TakeBack(ctx, got.ScheduleID); err != nil || one(t, s).ScheduleID != "" {
		t.Errorf("%v, %+v", err, one(t, s))
	}
	if err := s.TakeBack(ctx, got.ScheduleID); !errors.Is(err, ErrNoAnswer) {
		t.Errorf("one that is gone: %v", err)
	}
	// By the month, with the agents.
	c.Items = []Item{{PriceID: "price_month", Quantity: 1}, {PriceID: "price_agent", Quantity: 3}}
	if err := s.ChangeLater(ctx, c, false); err != nil || len(one(t, s).Next) != 2 || pretend.Held("cus_1")[0].Next.ID != "month" {
		t.Errorf("%v, %+v", err, one(t, s))
	}
	// One made with a later phase is none that was made here.
	pretend.Hold("cus_1", stripetest.Subscription{ID: "sub_1", Status: "active", Seats: 1, PaidUntil: paidUntil, Next: &stripetest.Subscription{Seats: 1}})
	if err := s.ChangeLater(ctx, c, false); !errors.Is(err, ErrNoAnswer) {
		t.Errorf("two phases: %v", err)
	}
}

// What is in Stripe and was not made here is told apart.
func TestSchedulesOfOthers(t *testing.T) {
	pretend, s := selling(t)
	next := &stripetest.Subscription{Seats: 1}
	for name, tc := range map[string]struct {
		has  stripetest.Subscription
		want Subscription
	}{
		"a change to come":        {stripetest.Subscription{Next: next}, Subscription{ScheduleID: "s_1", NextFrom: time.Unix(paidUntil, 0)}},
		"made here":               {stripetest.Subscription{Next: next, Marked: true}, Subscription{ScheduleID: "s_1", Ours: true, NextFrom: time.Unix(paidUntil, 0)}},
		"left over":               {stripetest.Subscription{}, Subscription{ScheduleID: "s_1", Ours: true}},
		"before the next payment": {stripetest.Subscription{Next: next, NextAt: paidUntil - 9}, Subscription{ScheduleID: "s_1", NextFrom: time.Unix(paidUntil-9, 0)}},
		"an end":                  {stripetest.Subscription{Ends: "cancel"}, Subscription{ScheduleID: "s_1", EndsAt: time.Unix(paidUntil, 0)}},
		"cancelled before":        {stripetest.Subscription{Ends: "cancel", CancelAt: 7}, Subscription{ScheduleID: "s_1", EndsAt: time.Unix(7, 0)}},
		"over":                    {stripetest.Subscription{Status: "canceled", Ended: 5, Next: next}, Subscription{}},
		"over, still there":       {stripetest.Subscription{Status: "past_due", Next: next, Marked: true, Released: true}, Subscription{}},
	} {
		tc.has.ID, tc.has.Schedule, tc.has.PaidUntil = "sub_1", "s_1", paidUntil
		if tc.has.Status == "" {
			tc.has.Status = "active"
		}
		pretend.Hold("cus_1", tc.has)
		if got := one(t, s); got.ScheduleID != tc.want.ScheduleID || got.Ours != tc.want.Ours || !got.NextFrom.Equal(tc.want.NextFrom) || !got.EndsAt.Equal(tc.want.EndsAt) {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

// Stripe replaces the phases with what it is sent: whatever is left out of them
// is gone.
func TestWhatAScheduleKeeps(t *testing.T) {
	rates := []*stripe.TaxRate{{ID: "txr_1"}}
	got := phase(&stripe.SubscriptionSchedulePhase{
		Metadata: map[string]string{"a": "b"}, DefaultTaxRates: rates, AutomaticTax: &stripe.SubscriptionAutomaticTax{Enabled: true},
		DefaultPaymentMethod: &stripe.PaymentMethod{ID: "pm_1"}, CollectionMethod: new(stripe.SubscriptionCollectionMethodChargeAutomatically), Description: "for Ada",
		Discounts: []*stripe.SubscriptionSchedulePhaseDiscount{{Discount: &stripe.Discount{ID: "di_1"}, Coupon: &stripe.Coupon{ID: "c_1"}}, {Coupon: &stripe.Coupon{ID: "c_2"}}, {PromotionCode: &stripe.PromotionCode{ID: "promo_1"}}, {}},
	})
	if got.Metadata["a"] != "b" || *got.DefaultTaxRates[0] != "txr_1" || !*got.AutomaticTax.Enabled || len(got.Discounts) != 4 ||
		*got.Discounts[0].Discount != "di_1" || got.Discounts[0].Coupon != nil || *got.Discounts[1].Coupon != "c_2" || *got.Discounts[2].PromotionCode != "promo_1" {
		t.Errorf("%+v", got)
	}
	if got.DefaultPaymentMethod != nil || *got.CollectionMethod != "charge_automatically" || *got.Description != "for Ada" {
		t.Errorf("%+v", got)
	}
	item := phaseItem("price_1", 2, &stripe.SubscriptionSchedulePhaseItem{
		Metadata: map[string]string{"a": "b"}, TaxRates: rates, Discounts: []*stripe.SubscriptionSchedulePhaseItemDiscount{{Discount: &stripe.Discount{ID: "di_2"}}},
	})
	if item.Metadata["a"] != "b" || *item.TaxRates[0] != "txr_1" || *item.Discounts[0].Discount != "di_2" || *item.Quantity != 2 {
		t.Errorf("%+v", item)
	}
}

// Only an answer that says so tells that a thing was not done.
func TestUnsure(t *testing.T) {
	ctx := context.Background()
	pretend, s := selling(t)
	for status, unsure := range map[int]bool{
		http.StatusBadRequest: false, http.StatusPaymentRequired: false, http.StatusForbidden: false, http.StatusNotFound: false, http.StatusTooManyRequests: false,
		http.StatusConflict: true, http.StatusInternalServerError: true, http.StatusBadGateway: true,
	} {
		pretend.Fail(status)
		if err := s.TakeBack(ctx, "sub_sched_1"); err == nil || errors.Is(err, ErrUnsure) != unsure {
			t.Errorf("%d: %v", status, err)
		}
	}
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if err := s.TakeBack(gone, "sub_sched_1"); !errors.Is(err, ErrUnsure) || !errors.Is(err, context.Canceled) {
		t.Errorf("nobody waits: %v", err)
	}
	away, err := New(Params{Account: stripetest.Account, Key: stripetest.Key, URL: "http://127.0.0.1:1"})
	if err != nil {
		t.Fatal(err)
	}
	if err := away.TakeBack(ctx, "sub_sched_1"); !errors.Is(err, ErrUnsure) || !errors.Is(err, ErrAway) {
		t.Errorf("no connection: %v", err)
	}
}

func TestChangesWithoutStripe(t *testing.T) {
	ctx := context.Background()
	pretend, s := selling(t)
	pretend.Fail(http.StatusInternalServerError)
	c := Change{SubscriptionID: "sub_1", Items: []Item{{PriceID: "price_1", Quantity: 1}}}
	_, due := s.Due(ctx, c)
	_, recurring := s.Recurring(ctx, c)
	_, next := s.NextPayment(ctx, "sub_1")
	_, now := s.ChangeNow(ctx, c)
	for i, err := range []error{due, recurring, next, now, s.ChangeLater(ctx, c, false), s.TakeBack(ctx, "sub_sched_1"), s.Drop(ctx, "in_1")} {
		if !errors.Is(err, ErrNoAnswer) {
			t.Errorf("%d: %v", i, err)
		}
	}
}
