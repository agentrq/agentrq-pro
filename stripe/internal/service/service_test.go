// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package service

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/stripe/internal/stripetest"
)

func TestCheckKey(t *testing.T) {
	for key, want := range map[string]struct {
		live          bool
		err, onceLive error
	}{
		"":                {false, ErrNoKey, ErrNoKey},
		"sk_test_1":       {false, nil, nil},
		"rk_test_1":       {false, nil, nil},
		"sk_live_1":       {true, ErrLiveKey, nil},
		"rk_live_1":       {true, ErrLiveKey, nil},
		"pk_test_1":       {false, ErrNotAKey, ErrNotAKey},
		"a secret of old": {false, ErrNotAKey, ErrNotAKey},
	} {
		if live, err := CheckKey(key, false); live != want.live || err != want.err {
			t.Errorf("%q: %v, %v", key, live, err)
		}
		if _, err := CheckKey(key, true); err != want.onceLive {
			t.Errorf("%q with a live key allowed: %v", key, err)
		}
	}
	if s, err := New(Params{Key: "sk_live_very_secret"}); s != nil || err != ErrLiveKey {
		t.Errorf("a live key: %v, %v", s, err)
	}
	// Stripe's own address, which nothing here asks.
	if s, err := New(Params{Key: "sk_live_1", AllowLive: true}); s == nil || err != nil {
		t.Errorf("an allowed one: %v, %v", s, err)
	}
}

func pretend(t *testing.T) (*stripetest.Stripe, Service) {
	t.Helper()
	pretended := stripetest.New(t)
	s, err := New(Params{Key: stripetest.Key, WebhookSecret: stripetest.Secret, URL: pretended.URL})
	if err != nil {
		t.Fatal(err)
	}
	return pretended, s
}

// paid are the items of a pretend subscription.
func paid(seats, agents int64) []Item {
	return []Item{{PriceID: stripetest.SeatPrice, Quantity: seats}, {PriceID: stripetest.AgentPrice, Quantity: agents}}
}

func TestSubscription(t *testing.T) {
	type sub = stripetest.Subscription
	ended := time.Unix(1700000000, 0).UTC()
	for name, tc := range map[string]struct {
		held []sub
		want Subscription
		err  bool
	}{
		"nothing bought":            {nil, Subscription{}, false},
		"a trial":                   {[]sub{{ID: "a", Status: "trialing", Seats: 1, Trial: true}}, Subscription{ID: "a", Status: StatusTrialing, Items: paid(1, 0), TrialUsed: true}, false},
		"paid, with agents":         {[]sub{{ID: "a", Status: "active", Seats: 3, Agents: 5}}, Subscription{ID: "a", Status: StatusActive, Items: paid(3, 5)}, false},
		"a payment is tried again":  {[]sub{{ID: "a", Status: "past_due", Seats: 1}}, Subscription{ID: "a", Status: StatusPastDue, Items: paid(1, 0)}, false},
		"no longer collected":       {[]sub{{ID: "a", Status: "unpaid", Seats: 1}}, Subscription{ID: "a", Status: StatusUnpaid, Items: paid(1, 0)}, false},
		"paused":                    {[]sub{{ID: "a", Status: "paused", Seats: 1}}, Subscription{ID: "a", Status: StatusUnpaid, Items: paid(1, 0)}, false},
		"ended":                     {[]sub{{ID: "a", Status: "canceled", Seats: 1, Ended: ended.Unix()}}, Subscription{ID: "a", Status: StatusEnded, Items: paid(1, 0), EndedAt: ended}, false},
		"ended at no time":          {[]sub{{ID: "a", Status: "canceled", Seats: 1}}, Subscription{}, true},
		"the first payment open":    {[]sub{{ID: "a", Status: "incomplete", Seats: 1}}, Subscription{}, false},
		"the first payment expired": {[]sub{{ID: "a", Status: "incomplete_expired", Seats: 1, Trial: true}}, Subscription{TrialUsed: true}, false},
		"a status of tomorrow":      {[]sub{{ID: "a", Status: "resting", Seats: 1}}, Subscription{}, true},
		"tomorrow's, and one ended": {[]sub{{ID: "b", Status: "canceled", Seats: 1, Ended: 5}, {ID: "a", Status: "resting", Seats: 1}}, Subscription{}, true},
		"at prices of others":       {[]sub{{ID: "a", Status: "active", Foreign: true}}, Subscription{ID: "a", Status: StatusActive, Items: []Item{{Quantity: 1}, {PriceID: "price_foreign", Quantity: 9}}}, false},
		"a live one":                {[]sub{{ID: "a", Status: "active", Seats: 1, Live: true}}, Subscription{}, true},
		"one that runs beside a newer one that ended": {
			[]sub{{ID: "c", Status: "incomplete", Seats: 9}, {ID: "b", Status: "canceled", Seats: 2, Ended: 5}, {ID: "a", Status: "active", Seats: 1, Trial: true}},
			Subscription{ID: "a", Status: StatusActive, Items: paid(1, 0), TrialUsed: true}, false},
		"an unpaid one beside a newer one that ended": {
			[]sub{{ID: "b", Status: "canceled", Seats: 1, Ended: 5}, {ID: "a", Status: "unpaid", Seats: 1}},
			Subscription{ID: "a", Status: StatusUnpaid, Items: paid(1, 0)}, false},
		"the newest of two that ended": {
			[]sub{{ID: "b", Status: "canceled", Seats: 2, Ended: ended.Unix()}, {ID: "a", Status: "canceled", Seats: 1, Ended: 5}},
			Subscription{ID: "b", Status: StatusEnded, Items: paid(2, 0), EndedAt: ended}, false},
	} {
		t.Run(name, func(t *testing.T) {
			pretended, s := pretend(t)
			pretended.Hold("cus_1", tc.held...)
			got, err := s.Subscription(context.Background(), "cus_1")
			if !reflect.DeepEqual(got, tc.want) || errors.Is(err, ErrNoAnswer) != tc.err || (err != nil) != tc.err {
				t.Errorf("%+v, %v", got, err)
			}
		})
	}
}

// Of very many, the newest hundred are read, and no more are asked for.
func TestSubscriptionOfVeryMany(t *testing.T) {
	pretended, s := pretend(t)
	held := make([]stripetest.Subscription, most+1)
	for i := range held {
		held[i] = stripetest.Subscription{ID: "old", Status: "canceled", Seats: 1, Ended: 5}
	}
	held[most] = stripetest.Subscription{ID: "older", Status: "active", Seats: 1}
	pretended.Hold("cus_1", held...)
	if got, err := s.Subscription(context.Background(), "cus_1"); err != nil || got.ID != "old" || pretended.Asked() != 1 {
		t.Errorf("%+v, %v, asked %d times", got, err, pretended.Asked())
	}
}

// Whatever goes wrong is no answer, never "ended", and names no part of the
// key.
func TestNoAnswer(t *testing.T) {
	pretended, s := pretend(t)
	pretended.Hold("cus_1")
	check := func(name string, ctx context.Context, customer string) {
		t.Helper()
		got, err := s.Subscription(ctx, customer)
		if !reflect.DeepEqual(got, Subscription{}) || !errors.Is(err, ErrNoAnswer) || strings.Contains(err.Error(), "sk_test") {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
	ctx := context.Background()
	check("a customer Stripe does not know", ctx, "cus_2")
	for _, status := range []int{http.StatusUnauthorized, http.StatusTooManyRequests, http.StatusInternalServerError} {
		pretended.Fail(status)
		check(http.StatusText(status), ctx, "cus_1")
	}
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	check("the server stops", stopped, "cus_1")
	if _, err := s.Subscription(stopped, "cus_1"); !errors.Is(err, context.Canceled) {
		t.Errorf("the server stops: %v", err)
	}
	away, err := New(Params{Key: stripetest.Key, URL: "http://127.0.0.1:1"})
	if err != nil {
		t.Fatal(err)
	}
	s = away
	check("nobody there", ctx, "cus_1")
}

func TestCustomer(t *testing.T) {
	_, s := pretend(t)
	for name, tc := range map[string]struct{ object, want string }{
		"a subscription":    {`{"id":"sub_1","object":"subscription","customer":"cus_1"}`, "cus_1"},
		"one written whole": {`{"id":"in_1","object":"invoice","customer":{"id":"cus_1","object":"customer"}}`, "cus_1"},
		"the customer":      {`{"id":"cus_1","object":"customer"}`, "cus_1"},
		"nobody's":          {`{"id":"price_1","object":"price"}`, ""},
		"nobody, said so":   {`{"id":"cs_1","object":"checkout.session","customer":null}`, ""},
		"no object":         {`{"id":5}`, ""},
	} {
		body, signature := stripetest.Event(tc.object, false)
		if got, err := s.Customer(body, signature); err != nil || got != tc.want {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
	empty, signature := stripetest.Sign([]byte(`{"id":"evt_1","object":"event"}`), stripetest.Secret)
	if got, err := s.Customer(empty, signature); err != nil || got != "" {
		t.Errorf("no data: %q, %v", got, err)
	}

	body, signature := stripetest.Changed("cus_1")
	_, others := stripetest.Sign(body, "whsec_other")
	live, ofLive := stripetest.Event(`{"id":"cus_1","object":"customer"}`, true)
	for name, tc := range map[string]struct {
		body      []byte
		signature string
	}{
		"no signature":         {body, ""},
		"another secret's":     {body, others},
		"a changed body":       {append([]byte(" "), body...), signature},
		"one of the live mode": {live, ofLive},
	} {
		if got, err := s.Customer(tc.body, tc.signature); got != "" || err != ErrForged {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
	// With no secret, nothing can be checked, so nothing is believed.
	open, err := New(Params{Key: stripetest.Key})
	if err != nil {
		t.Fatal(err)
	}
	body, signature = stripetest.Sign(body, "")
	if _, err := open.Customer(body, signature); err != ErrForged {
		t.Errorf("with no secret: %v", err)
	}
}
