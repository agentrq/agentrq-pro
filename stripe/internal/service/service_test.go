// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package service

import (
	"context"
	"errors"
	"fmt"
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
	if s, err := New(Params{Key: "sk_test_1"}); s != nil || err != ErrNoAccount {
		t.Errorf("no account: %v, %v", s, err)
	}
	// Stripe's own address, which nothing here asks. What is of a sandbox is
	// not of the live mode, also where the two share an id.
	live, err := New(Params{Account: "acct_1", Key: "sk_live_1", AllowLive: true})
	sandbox, other := New(Params{Account: "acct_1", Key: "sk_test_1"})
	if err != nil || other != nil || live.Account() == sandbox.Account() {
		t.Errorf("an allowed one: %v, %v", err, other)
	}
}

func pretend(t *testing.T) (*stripetest.Stripe, Service) {
	t.Helper()
	pretended := stripetest.New(t)
	s, err := New(Params{Account: stripetest.Account, Key: stripetest.Key, WebhookSecret: stripetest.Secret, URL: pretended.URL})
	if err != nil {
		t.Fatal(err)
	}
	return pretended, s
}

// paid are the items of the pretend subscription id.
func paid(id string, seats, agents int64) []Item {
	return []Item{{ID: id + "_seat", PriceID: stripetest.SeatPrice, Quantity: seats}, {ID: id + "_agent", PriceID: stripetest.AgentPrice, Quantity: agents}}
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
		sub := Subscription{ID: name, Status: status, Items: paid(name, 2, 3), Over: name == "canceled" || name == "incomplete_expired"}
		if name == "incomplete" {
			sub.InvoiceID = "in_of_incomplete"
		}
		want = append(want, sub)
	}
	held = append(held, stripetest.Subscription{ID: "over", Status: "canceled", Seats: 1, Trial: true, Began: ended.Unix() - 60, Ended: ended.Unix()}, stripetest.Subscription{ID: "else", Status: "active", Foreign: true})
	want = append(want, Subscription{ID: "over", Status: StatusEnded, Items: paid("over", 1, 0), Trial: true, BeganAt: ended.Add(-time.Minute), EndedAt: ended, Over: true},
		Subscription{ID: "else", Status: StatusActive, Items: []Item{{Quantity: 1}, {ID: "else_seat", PriceID: "price_foreign", Quantity: 9}}})
	held = append(held, stripetest.Subscription{ID: "to end", Status: "active", Seats: 1, PaidUntil: ended.Unix(), AtPeriodEnd: true},
		stripetest.Subscription{ID: "to end sooner", Status: "active", Seats: 1, PaidUntil: ended.Unix(), CancelAt: ended.Unix() - 60})
	want = append(want, Subscription{ID: "to end", Status: StatusActive, Items: paid("to end", 1, 0), PaidUntil: ended, EndsAt: ended},
		Subscription{ID: "to end sooner", Status: StatusActive, Items: paid("to end sooner", 1, 0), PaidUntil: ended, EndsAt: ended.Add(-time.Minute)})
	held = append(held, stripetest.Subscription{ID: "in pounds", Status: "active", Seats: 1, Pays: "gbp"}, stripetest.Subscription{ID: "in dollars", Status: "active", Seats: 1, Pays: "usd"})
	want = append(want, Subscription{ID: "in pounds", Status: StatusActive, Items: paid("in pounds", 1, 0), Currency: "GBP"}, Subscription{ID: "in dollars", Status: StatusActive, Items: paid("in dollars", 1, 0)})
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

// An old invoice counts too, behind newer ones and once the subscription is over.
func TestOwes(t *testing.T) {
	pretended, s := pretend(t)
	ctx := context.Background()
	for _, c := range []struct {
		paid []stripetest.Invoice
		want bool
	}{{nil, false}, {[]stripetest.Invoice{{At: 2, PaidAt: 2}, {At: 1, Void: true}}, false}, {[]stripetest.Invoice{{At: 3, Void: true}, {At: 2}, {At: 1, PaidAt: 1}}, true}} {
		pretended.Hold("cus_1", stripetest.Subscription{ID: "sub_1", Status: "canceled", Paid: c.paid})
		if got, err := s.Owes(ctx, "cus_1"); err != nil || got != c.want {
			t.Errorf("%+v: %v, %v", c.paid, got, err)
		}
	}
	pretended.BreakRead("/v1/invoices", 503)
	if owes, err := s.Owes(ctx, "cus_1"); owes || !errors.Is(err, ErrAway) {
		t.Errorf("away: %v, %v", owes, err)
	}
}

// All of a customer's are read, over several pages: an old one may be the one
// that runs. Beyond what is read there is no clear answer.
func TestVeryManySubscriptions(t *testing.T) {
	pretended, s := pretend(t)
	held := make([]stripetest.Subscription, most+1)
	for i := range held {
		held[i] = stripetest.Subscription{ID: fmt.Sprint("sub_", i), Status: "canceled"}
	}
	pretended.Hold("cus_1", held[:most]...)
	if got, err := s.Subscriptions(context.Background(), "cus_1"); err != nil || len(got) != most || got[most-1].ID != held[most-1].ID || pretended.Asked() != most/page {
		t.Errorf("%d, %v, asked %d times", len(got), err, pretended.Asked())
	}
	pretended.Hold("cus_1", held...)
	if got, err := s.Subscriptions(context.Background(), "cus_1"); !errors.Is(err, ErrNoAnswer) || got != nil {
		t.Errorf("too many: %d, %v", len(got), err)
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
	if got, err := s.Subscriptions(ctx, "cus_2"); got != nil || err != ErrGone {
		t.Errorf("a customer Stripe does not know: %+v, %v", got, err)
	}
	if err := s.EndCheckouts(ctx, "cus_2", ""); err != ErrGone {
		t.Errorf("a customer Stripe does not know: %v", err)
	}
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusTooManyRequests, http.StatusInternalServerError} {
		pretended.Fail(status)
		check(http.StatusText(status), ctx, "cus_1")
		if _, err := s.Subscriptions(ctx, "cus_1"); !errors.Is(err, ErrAway) {
			t.Errorf("%d: %v", status, err)
		}
	}
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	check("the server stops", stopped, "cus_1")
	if _, err := s.Subscriptions(stopped, "cus_1"); !errors.Is(err, context.Canceled) {
		t.Errorf("the server stops: %v", err)
	}
	away, err := New(Params{Account: stripetest.Account, Key: stripetest.Key, URL: "http://127.0.0.1:1"})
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
	open, err := New(Params{Account: stripetest.Account, Key: stripetest.Key})
	if err != nil {
		t.Fatal(err)
	}
	body, signature = stripetest.Sign(body, "")
	if _, err := open.Customer(body, signature); err != ErrForged {
		t.Errorf("with no secret: %v", err)
	}
}

// A payment from a bank account takes days: the subscription runs meanwhile, and
// its invoice is open. One that did not go through, or belongs to a change, is
// told another way.
func TestAPaymentOnItsWay(t *testing.T) {
	pretended, s := pretend(t)
	for _, c := range []struct {
		is   stripetest.Subscription
		want bool
	}{
		{stripetest.Subscription{Status: "active", OnItsWay: true}, true}, {stripetest.Subscription{Status: "active"}, false},
		{stripetest.Subscription{Status: "active", OnItsWay: true, ByInvoice: true}, false}, {stripetest.Subscription{Status: "past_due", OnItsWay: true}, false}, {stripetest.Subscription{Status: "active", OnItsWay: true, Pending: 1800000000}, false},
	} {
		c.is.ID, c.is.Seats = "sub_1", 1
		pretended.Hold("cus_1", c.is)
		if got, err := s.Subscriptions(context.Background(), "cus_1"); err != nil || got[0].OnItsWay != c.want {
			t.Errorf("%+v: %+v, %v", c.is, got, err)
		}
	}
}
