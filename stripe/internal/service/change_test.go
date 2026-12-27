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
	if err != nil || again != nil || then != nil || due != 2500 || recurring != 4500 || next != 2000 {
		t.Errorf("due %d, then %d, and next %d: %v, %v, %v", due, recurring, next, err, again, then)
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
	if recurring, err := s.Recurring(ctx, c); err != nil || recurring != 4000 {
		t.Errorf("without agents %d, %v", recurring, err)
	}
	if _, err := s.ChangeNow(ctx, c); err != nil || len(one(t, s).Items) != 1 {
		t.Errorf("%+v, %v", one(t, s), err)
	}

	c.Items = []Item{{ID: "sub_1_seat", PriceID: stripetest.SeatPrice, Quantity: 9}}
	pretend.Decline(true)
	if url, err := s.ChangeNow(ctx, c); err != nil || url != "https://invoice.example/1" || one(t, s).Items[0].Quantity != 2 {
		t.Errorf("declined: %q, %v", url, err)
	}
	pretend.Stubborn(true)
	if url, err := s.ChangeNow(ctx, c); !errors.Is(err, ErrNoAnswer) || url != "" {
		t.Errorf("declined, with no page: %q, %v", url, err)
	}
}

func TestChangeLater(t *testing.T) {
	ctx := context.Background()
	pretend, s := selling(t)
	hold := func(live bool) {
		pretend.Hold("cus_1", stripetest.Subscription{ID: "sub_1", Status: "active", Seats: 2, Agents: 5, Price: stripetest.SeatPrice, PaidUntil: paidUntil, Live: live})
	}
	hold(false)
	if got := one(t, s); got.ScheduleID != "" || !got.NextFrom.IsZero() || got.Next != nil {
		t.Errorf("nothing to come: %+v", got)
	}
	c := Change{SubscriptionID: "sub_1", Items: []Item{{ID: "sub_1_seat", PriceID: "price_year", Quantity: 1}, {ID: "sub_1_agent"}}}
	// It breaks off once the schedule is made: what was paid for stays, and
	// the next try fills it in.
	pretend.Break("/v1/subscription_schedules/", http.StatusInternalServerError, false)
	if err := s.ChangeLater(ctx, c, "", true); !errors.Is(err, ErrNoAnswer) {
		t.Errorf("%v", err)
	}
	got := one(t, s)
	if got.ScheduleID == "" || !got.NextFrom.IsZero() {
		t.Fatalf("%+v", got)
	}
	if err := s.ChangeLater(ctx, c, got.ScheduleID, true); err != nil {
		t.Fatal(err)
	}
	got = one(t, s)
	if !got.NextFrom.Equal(time.Unix(paidUntil, 0)) || !reflect.DeepEqual(got.Next, []Item{{PriceID: "price_year", Quantity: 1}}) || got.Items[0].Quantity != 2 {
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
	if err := s.ChangeLater(ctx, c, "", false); err != nil || len(one(t, s).Next) != 2 || pretend.Held("cus_1")[0].Next.ID != "month" {
		t.Errorf("%v, %+v", err, one(t, s))
	}
	hold(true) // which the pretend one gives no current phase
	if err := s.ChangeLater(ctx, c, "", false); !errors.Is(err, ErrNoAnswer) {
		t.Errorf("no current phase: %v", err)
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
	for i, err := range []error{due, recurring, next, now, s.ChangeLater(ctx, c, "", false), s.ChangeLater(ctx, c, "sub_sched_1", false), s.TakeBack(ctx, "sub_sched_1")} {
		if !errors.Is(err, ErrNoAnswer) {
			t.Errorf("%d: %v", i, err)
		}
	}
}
