// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package service

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/stripe/internal/stripetest"
)

var expires = time.Unix(1800000000, 0)

func open(t *testing.T, s Service, customer string, trial int) string {
	t.Helper()
	page, err := s.CreateCheckout(context.Background(), Checkout{
		CustomerID: customer, Items: []Item{{PriceID: "price_1", Quantity: 3}}, TrialDays: trial, Managed: true,
		DoneURL: "https://app.example/done", BackURL: "https://app.example/back", ExpiresAt: expires,
	})
	if err != nil || page.URL != "https://checkout.example/"+page.ID {
		t.Fatalf("%+v, %v", page, err)
	}
	return page.ID
}

func states(s *stripetest.Stripe) (out []string) {
	for _, c := range s.Checkouts() {
		out = append(out, c.Status)
	}
	return out
}

func TestCheckout(t *testing.T) {
	ctx := context.Background()
	pretend, s := selling(t)
	id, err := s.CreateCustomer(ctx, Customer{OrganizationID: 7, Email: "ada@example.com"})
	if err != nil || !slices.Equal(pretend.Customers(), []stripetest.Customer{{ID: id, Email: "ada@example.com", Organization: "7"}}) {
		t.Fatalf("%q, %v: %+v", id, err, pretend.Customers())
	}
	first := open(t, s, id, 7)
	want := stripetest.Checkout{
		ID: first, Customer: id, Status: "open", Price: "price_1", Done: "https://app.example/done", Back: "https://app.example/back",
		Seats: 3, TrialDays: 7, Expires: expires.Unix(), Managed: true,
	}
	if got := pretend.Checkouts()[0]; got != want {
		t.Errorf("made %+v", got)
	}
	open(t, s, id, 0)
	third := open(t, s, id, 0)
	open(t, s, id, 0)
	// Only those before it, also over several pages of the list.
	if err := s.EndCheckouts(ctx, id, third); err != nil || !slices.Equal(states(pretend), []string{"expired", "expired", "open", "open"}) {
		t.Errorf("%v, %v", states(pretend), err)
	}
	// A newer one ended it.
	if err := s.EndCheckouts(ctx, id, first); err != nil || states(pretend)[3] != "open" {
		t.Errorf("%v, %v", states(pretend), err)
	}
	pretend.Stubborn(true)
	if err := s.EndCheckouts(ctx, id, ""); !errors.Is(err, ErrNoAnswer) {
		t.Errorf("they stay open: %v", err)
	}
	pretend.Stubborn(false)
	// One that is paid between the two questions is over too.
	pretend.BeforeAnswer(func() { pretend.Pay(third) })
	if err := s.EndCheckouts(ctx, id, ""); err != nil || !slices.Equal(states(pretend), []string{"expired", "expired", "complete", "expired"}) {
		t.Errorf("%v, %v", states(pretend), err)
	}
	subs, err := s.Subscriptions(ctx, id)
	if err != nil || len(subs) != 1 || !subs[0].PaidUntil.Equal(expires) {
		t.Fatalf("%+v, %v", subs, err)
	}
	for range 2 { // the second time it is over
		if err := s.Cancel(ctx, subs[0].ID); err != nil {
			t.Error(err)
		}
	}
	if subs, err := s.Subscriptions(ctx, id); err != nil || !subs[0].Over {
		t.Errorf("%+v, %v", subs, err)
	}
}

func TestVeryManyCheckouts(t *testing.T) {
	pretend, s := selling(t)
	pretend.Hold("cus_1")
	for range most + 1 {
		open(t, s, "cus_1", 0)
	}
	if err := s.EndCheckouts(context.Background(), "cus_1", ""); !errors.Is(err, ErrNoAnswer) {
		t.Errorf("more than can be read: %v", err)
	}
}

func TestPortal(t *testing.T) {
	ctx := context.Background()
	pretend, s := selling(t)
	for range 2 {
		if url, err := s.Portal(ctx, "cus_1", "https://app.example/back"); err != nil || url == "" {
			t.Errorf("%q, %v", url, err)
		}
	}
	asked := pretend.Portals()
	if len(asked) != 3 {
		t.Fatalf("its configuration is made once: %v", asked)
	}
	for field, want := range map[string]string{
		"features[subscription_cancel][enabled]": "true", "features[subscription_cancel][mode]": "at_period_end", "features[invoice_history][enabled]": "true",
		"features[payment_method_update][enabled]": "true", "features[subscription_update][enabled]": "",
	} {
		if got := asked[0].Get(field); got != want {
			t.Errorf("%s is %q", field, got)
		}
	}
	for _, a := range asked[1:] {
		if a.Get("configuration") != "bpc_1" || a.Get("customer") != "cus_1" || a.Get("return_url") != "https://app.example/back" {
			t.Errorf("asked for with %v", a)
		}
	}
}

// Whatever goes wrong, nothing is told as done.
func TestBuyingWithoutStripe(t *testing.T) {
	ctx := context.Background()
	pretend, s := selling(t)
	portal := func() error { _, err := s.Portal(ctx, "cus_1", ""); return err }
	calls := []struct {
		path string
		call func() error
	}{
		{"/v1/customers", func() error { _, err := s.CreateCustomer(ctx, Customer{}); return err }},
		{"/v1/checkout/sessions", func() error { _, err := s.CreateCheckout(ctx, Checkout{}); return err }},
		{"/v1/subscriptions/", func() error { return s.Cancel(ctx, "sub_1") }},
		// In this order: the configuration is made once.
		{"/v1/billing_portal/configurations", portal}, {"/v1/billing_portal/sessions", portal},
	}
	for _, c := range calls {
		pretend.Break(c.path, http.StatusForbidden, false)
		if err := c.call(); !errors.Is(err, ErrRefused) {
			t.Errorf("%s refused: %v", c.path, err)
		}
	}
	pretend.Fail(http.StatusInternalServerError)
	for _, c := range calls {
		if err := c.call(); !errors.Is(err, ErrNoAnswer) {
			t.Errorf("%s: %v", c.path, err)
		}
	}
	if err := s.EndCheckouts(ctx, "cus_1", ""); !errors.Is(err, ErrNoAnswer) {
		t.Errorf("the list: %v", err)
	}
}
