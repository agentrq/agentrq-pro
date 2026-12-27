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

// They come as Stripe has them, the newest first; which one counts is not
// decided here.
func TestSubscriptions(t *testing.T) {
	pretended, s := pretend(t)
	ended := time.Unix(1700000000, 0).UTC()
	var held []stripetest.Subscription
	var want []Subscription
	for name, status := range map[string]Status{
		"incomplete": StatusNotBegun, "incomplete_expired": StatusNotBegun, "trialing": StatusTrialing, "active": StatusActive,
		"past_due": StatusPastDue, "unpaid": StatusUnpaid, "paused": StatusUnpaid, "canceled": StatusEnded, "a new one": StatusOther,
	} {
		held = append(held, stripetest.Subscription{ID: name, Status: name, Seats: 2, Agents: 3})
		want = append(want, Subscription{ID: name, Status: status, Items: paid(2, 3)})
	}
	held = append(held, stripetest.Subscription{ID: "over", Status: "canceled", Seats: 1, Trial: true, Ended: ended.Unix()}, stripetest.Subscription{ID: "else", Status: "active", Foreign: true})
	want = append(want, Subscription{ID: "over", Status: StatusEnded, Items: paid(1, 0), Trial: true, EndedAt: ended},
		Subscription{ID: "else", Status: StatusActive, Items: []Item{{Quantity: 1}, {PriceID: "price_foreign", Quantity: 9}}})
	pretended.Hold("cus_1", held...)
	if got, err := s.Subscriptions(context.Background(), "cus_1"); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, %v, want %+v", got, err, want)
	}
	pretended.Hold("cus_1")
	if got, err := s.Subscriptions(context.Background(), "cus_1"); err != nil || len(got) != 0 {
		t.Errorf("nothing bought: %+v, %v", got, err)
	}
	pretended.Hold("cus_1", stripetest.Subscription{ID: "a", Status: "active", Seats: 1, Live: true})
	if got, err := s.Subscriptions(context.Background(), "cus_1"); !errors.Is(err, ErrNoAnswer) || got != nil {
		t.Errorf("a live one: %+v, %v", got, err)
	}
}

// Of very many, the newest hundred are read, and no more are asked for.
func TestVeryManySubscriptions(t *testing.T) {
	pretended, s := pretend(t)
	pretended.Hold("cus_1", make([]stripetest.Subscription, most+1)...)
	if got, err := s.Subscriptions(context.Background(), "cus_1"); err != nil || len(got) != most || pretended.Asked() != 1 {
		t.Errorf("%d, %v, asked %d times", len(got), err, pretended.Asked())
	}
}

// Whatever goes wrong is no answer, never "ended", and names no part of the
// key.
func TestNoAnswer(t *testing.T) {
	pretended, s := pretend(t)
	pretended.Hold("cus_1")
	check := func(name string, ctx context.Context, customer string) {
		t.Helper()
		got, err := s.Subscriptions(ctx, customer)
		if got != nil || !errors.Is(err, ErrNoAnswer) || strings.Contains(err.Error(), "sk_test") {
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
	if _, err := s.Subscriptions(stopped, "cus_1"); !errors.Is(err, context.Canceled) {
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
