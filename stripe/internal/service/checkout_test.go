// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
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
	for _, email := range []string{"", "bob@example.com"} {
		if err := s.SaveCustomerEmail(ctx, id, email); err != nil || pretend.Customers()[0].Email != email {
			t.Errorf("%v, and Stripe writes to %q, want %q", err, pretend.Customers()[0].Email, email)
		}
	}
	if err := s.SaveCustomerEmail(ctx, "cus_gone", ""); !errors.Is(err, ErrGone) {
		t.Errorf("of nobody: %v", err)
	}
	first := open(t, s, id, 7)
	want := stripetest.Checkout{
		Made: 1, ID: first, Customer: id, Status: "open", Price: "price_1", Done: "https://app.example/done", Back: "https://app.example/back",
		Seats: 3, TrialDays: 7, Expires: expires.Unix(), Managed: true,
	}
	if got := pretend.Checkouts()[0]; got != want {
		t.Errorf("made %+v", got)
	}
	open(t, s, id, 0)
	third := open(t, s, id, 0)
	last := open(t, s, id, 0)
	// There is a newer one, whoever made it: it ends them all.
	if err := s.EndCheckouts(ctx, id, third); err != ErrReplaced || !slices.Equal(states(pretend), []string{"open", "open", "open", "open"}) {
		t.Errorf("%v, %v", states(pretend), err)
	}
	pretend.Stubborn(true)
	if err := s.EndCheckouts(ctx, id, last); !errors.Is(err, ErrNoAnswer) {
		t.Errorf("the older ones stay open: %v", err)
	}
	if err := s.EndCheckouts(ctx, id, ""); !errors.Is(err, ErrNoAnswer) {
		t.Errorf("they stay open: %v", err)
	}
	pretend.Stubborn(false)
	// One that is paid between the two questions is over too.
	pretend.BeforeAnswer(func() { pretend.Pay(third) })
	if err := s.EndCheckouts(ctx, id, ""); err != nil || !slices.Equal(states(pretend), []string{"expired", "expired", "complete", "expired"}) {
		t.Errorf("%v, %v", states(pretend), err)
	}
	for sub, want := range map[string]Ordered{"sub_of_" + third: {CheckoutID: third, Done: true}, "sub_by_hand": {}} {
		if page, err := s.CheckoutOf(ctx, sub); err != nil || page != want {
			t.Errorf("%s was bought on %+v, %v", sub, page, err)
		}
	}
	pretend.BreakRead("/v1/checkout/sessions", http.StatusInternalServerError)
	if page, err := s.CheckoutOf(ctx, "sub_of_"+third); !errors.Is(err, ErrNoAnswer) || page != (Ordered{}) {
		t.Errorf("without an answer: %+v, %v", page, err)
	}
	for status, done := range map[string]bool{"unpaid": false, "paid": true, "no_payment_required": true} {
		pretend.PaymentIs(status)
		if page, err := s.CheckoutOf(ctx, "sub_of_"+third); err != nil || page != (Ordered{CheckoutID: third, Done: done}) {
			t.Errorf("%s: %+v, %v", status, page, err)
		}
	}
	one := open(t, s, id, 0)
	for range 2 { // the second time it is over
		if err := s.EndCheckout(ctx, one); err != nil || states(pretend)[4] != "expired" {
			t.Errorf("%v, %v", states(pretend), err)
		}
	}
	pretend.Break("/v1/checkout/sessions/", http.StatusInternalServerError, false)
	if err := s.EndCheckout(ctx, one); !errors.Is(err, ErrNoAnswer) {
		t.Errorf("without an answer: %v", err)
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

// One that is refused is cancelled and stays told apart from one somebody
// cancelled, also when it is asked twice.
func TestRefuse(t *testing.T) {
	ctx := context.Background()
	pretend, s := selling(t)
	id, err := s.CreateCustomer(ctx, Customer{OrganizationID: 7})
	if err != nil {
		t.Fatal(err)
	}
	pretend.Hold(id, stripetest.Subscription{ID: "sub_1", Status: "trialing", Trial: true}, stripetest.Subscription{ID: "sub_2", Status: "trialing", Trial: true})
	for range 2 { // the second time it is over
		if err := s.Refuse(ctx, "sub_1"); err != nil {
			t.Error(err)
		}
	}
	if err := s.Cancel(ctx, "sub_2"); err != nil {
		t.Error(err)
	}
	subs, err := s.Subscriptions(ctx, id)
	if err != nil || len(subs) != 2 {
		t.Fatalf("%+v, %v", subs, err)
	}
	for _, sub := range subs {
		if !sub.Over || sub.Refused != (sub.ID == "sub_1") {
			t.Errorf("%s: over %v, refused %v", sub.ID, sub.Over, sub.Refused)
		}
	}
}

// It goes on until the time paid for is over, and Stripe has none with a
// schedule end so.
func TestCancelAtEnd(t *testing.T) {
	ctx := context.Background()
	pretend, s := selling(t)
	pretend.Hold("cus_1", stripetest.Subscription{ID: "sub_1", Status: "active", Seats: 1, PaidUntil: paidUntil})
	if err := s.CancelAtEnd(ctx, "sub_1"); err != nil {
		t.Error(err)
	}
	if is := one(t, s); is.Over || is.Status != StatusActive || !is.EndsAt.Equal(is.PaidUntil) || len(pretend.Canceled()) != 0 {
		t.Errorf("%+v", is)
	}
	pretend.Hold("cus_1", stripetest.Subscription{ID: "sub_1", Status: "active", Seats: 1, PaidUntil: paidUntil, Schedule: "s_1"})
	if err := s.CancelAtEnd(ctx, "sub_1"); !errors.Is(err, ErrNoAnswer) || !one(t, s).EndsAt.IsZero() {
		t.Errorf("with a schedule: %v", err)
	}
	pretend.Fail(http.StatusInternalServerError)
	if err := s.CancelAtEnd(ctx, "sub_1"); !errors.Is(err, ErrAway) || !errors.Is(err, ErrUnsure) {
		t.Errorf("without Stripe: %v", err)
	}
}

// Of two made in the same second, one alone is the newest, however the list has
// them: it is never both.
func TestCheckoutsOfOneSecond(t *testing.T) {
	ctx := context.Background()
	pretend, s := selling(t)
	pretend.SameSecond(true)
	id, err := s.CreateCustomer(ctx, Customer{OrganizationID: 7})
	if err != nil || pretend.Customers()[0].Email != "" {
		t.Fatalf("%+v, %v", pretend.Customers(), err)
	}
	first, second := open(t, s, id, 0), open(t, s, id, 0)
	if err := s.EndCheckouts(ctx, id, first); err != ErrReplaced {
		t.Errorf("the first: %v", err)
	}
	if err := s.EndCheckouts(ctx, id, second); err != nil || !slices.Equal(states(pretend), []string{"expired", "open"}) {
		t.Errorf("the second: %v, %v", states(pretend), err)
	}
	if err := s.EndCheckouts(ctx, id, first); err != ErrReplaced {
		t.Errorf("the first, once it is over: %v", err)
	}
	pretend.Pay(second)
	if err := s.EndCheckouts(ctx, id, second); err != ErrReplaced {
		t.Errorf("none is open: %v", err)
	}
}

// What has to be paid for a subscription to begin can be dropped, until it is.
func TestDrop(t *testing.T) {
	ctx := context.Background()
	pretend, s := selling(t)
	pretend.Hold("cus_1", stripetest.Subscription{ID: "sub_1", Status: "incomplete", Seats: 1}, stripetest.Subscription{ID: "sub_2", Status: "active", Seats: 1})
	subs, err := s.Subscriptions(ctx, "cus_1")
	if err != nil || subs[0].InvoiceID != "in_of_sub_1" || subs[0].Over || subs[1].InvoiceID != "" {
		t.Fatalf("%+v, %v", subs, err)
	}
	if err := s.Drop(ctx, subs[0].InvoiceID); err != nil {
		t.Error(err)
	}
	if err := s.Drop(ctx, "in_of_sub_2"); !errors.Is(err, ErrNoAnswer) {
		t.Errorf("one that is paid: %v", err)
	}
	if subs, err := s.Subscriptions(ctx, "cus_1"); err != nil || !subs[0].Over || subs[1].Status != StatusActive {
		t.Errorf("%+v, %v", subs, err)
	}
}

func TestSandbox(t *testing.T) {
	_, s := selling(t)
	if !Sandbox(s.Account()) || Sandbox("acct_1 live") {
		t.Error(s.Account())
	}
}

// A change is paid at once, which only a card can be sure to do. Where Stripe
// sells, it sees to that.
func TestCardsOnly(t *testing.T) {
	ctx := context.Background()
	pretend, s := selling(t)
	pretend.Hold("cus_1")
	open(t, s, "cus_1", 0)
	if _, err := s.CreateCheckout(ctx, Checkout{CustomerID: "cus_1", ExpiresAt: expires}); err != nil || pretend.Checkouts()[0].Only != "" || pretend.Checkouts()[1].Only != "card" {
		t.Errorf("%v, %+v", err, pretend.Checkouts())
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
		{"/v1/subscriptions/", func() error { return s.Refuse(ctx, "sub_1") }},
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

// With a key of another account nothing is made, and nobody is taken for gone.
func TestAKeyOfAnotherAccount(t *testing.T) {
	pretended, s := pretend(t)
	pretended.Hold("cus_1")
	ctx := context.Background()
	calls := map[string]func() error{
		"a product":     func() error { return s.SaveProduct(ctx, Product{ID: "p", Name: "Pro"}) },
		"its name":      func() error { return s.RenameProduct(ctx, "p", "Pro", "user") },
		"a customer":    func() error { _, err := s.CreateCustomer(ctx, Customer{}); return err },
		"its address":   func() error { return s.SaveCustomerEmail(ctx, "cus_9", "") },
		"subscriptions": func() error { _, err := s.Subscriptions(ctx, "cus_9"); return err },
		"checkouts":     func() error { return s.EndCheckouts(ctx, "cus_9", "") },
	}
	refused := func(why error) {
		t.Helper()
		for name, call := range calls {
			if err := call(); !errors.Is(err, why) || errors.Is(err, ErrGone) {
				t.Errorf("%s: %v", name, err)
			}
		}
	}
	pretended.OtherAccount(true)
	refused(ErrOtherAccount)
	refused(ErrAway) // it says nothing of who was asked about
	refused(ErrNoAnswer)
	if len(pretended.Customers()) != 0 || len(pretended.Products()) != 0 {
		t.Error("something was made in the other account")
	}
	pretended.OtherAccount(false)
	pretended.Fail(http.StatusForbidden)
	if err := s.SaveProduct(ctx, Product{ID: "p"}); !errors.Is(err, ErrRefused) {
		t.Errorf("a key that may not say: %v", err)
	}
	pretended.Fail(0)
	for _, want := range []int{2, 1} { // the second time the account is known
		asked := pretended.Asked()
		if _, err := s.Subscriptions(ctx, "cus_9"); err != ErrGone || pretended.Asked()-asked != want {
			t.Errorf("%v after %d", err, pretended.Asked()-asked)
		}
	}
}

func TestADeletedCustomer(t *testing.T) {
	pretended, s := pretend(t)
	pretended.Hold("cus_1", stripetest.Subscription{ID: "sub_1", Status: "active"})
	pretended.Delete("cus_1")
	ctx := context.Background()
	if subs, err := s.Subscriptions(ctx, "cus_1"); err != nil || len(subs) != 1 || !subs[0].Over {
		t.Errorf("%v, %v", subs, err)
	}
	if _, err := s.CreateCheckout(ctx, Checkout{CustomerID: "cus_1"}); err != ErrGone {
		t.Errorf("a checkout: %v", err)
	}
	if _, err := s.Portal(ctx, "cus_1", ""); err != ErrGone {
		t.Errorf("the portal: %v", err)
	}
	if err := s.EndCheckouts(ctx, "cus_1", ""); err != ErrGone {
		t.Errorf("its checkouts: %v", err)
	}
}

func TestPromotionCodes(t *testing.T) {
	p, s := selling(t)
	ctx := context.Background()
	id, err := s.CreateCustomer(ctx, Customer{OrganizationID: 7})
	if err != nil {
		t.Fatal(err)
	}
	for _, managed := range []bool{true, false} {
		page, err := s.CreateCheckout(ctx, Checkout{CustomerID: id, Items: []Item{{PriceID: "price_1", Quantity: 1}}, ExpiresAt: expires, Managed: managed, PromotionCodes: true})
		if err != nil || !p.ApplyCode(page.ID, "SAVE") || !p.Pay(page.ID) {
			t.Fatalf("checkout: %v", err)
		}
		order, err := s.CheckoutOf(ctx, "sub_of_"+page.ID)
		if err != nil || !order.Discounted {
			t.Fatalf("%+v %v", order, err)
		}
	}
}

// Without codes the request is the one that was sent before there were any, to
// the byte.
func TestTheRequestWithoutCodes(t *testing.T) {
	const before = "cancel_url=https%3A%2F%2Fapp.example%2Fback&customer=cus_1&expires_at=1800000000&line_items[0][price]=price_1&line_items[0][quantity]=3&managed_payments[enabled]=true&mode=subscription&payment_method_collection=always&subscription_data[trial_period_days]=14&success_url=https%3A%2F%2Fapp.example%2Fdone"
	var sent string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		sent = string(body)
		_, _ = io.WriteString(w, `{"object":"checkout.session","id":"cs_1","url":"https://checkout.example/cs_1"}`)
	}))
	defer server.Close()
	s, err := New(Params{Account: "acct_1", Key: "sk_test_1", URL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	for codes, want := range map[bool]string{false: before, true: "allow_promotion_codes=true&" + before} {
		if _, err := s.CreateCheckout(context.Background(), Checkout{
			CustomerID: "cus_1", Items: []Item{{PriceID: "price_1", Quantity: 3}}, TrialDays: 14, Managed: true, PromotionCodes: codes,
			DoneURL: "https://app.example/done", BackURL: "https://app.example/back", ExpiresAt: expires,
		}); err != nil || sent != want {
			t.Errorf("codes %v: %v, sent\n%s", codes, err, sent)
		}
	}
}
