// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package stripetest is a pretend Stripe for the tests: it answers what a test
// has it hold, late or not at all, and signs webhooks.
package stripetest

import (
	"cmp"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	// Key is a sandbox's key, and Secret what its webhooks are signed with.
	Key = "sk_test_pretend"
	// Account is the id of its account.
	Account = "acct_pretend"
	Secret  = "whsec_pretend"
	// accountPath says whose the key is.
	accountPath = "/v1/account"
	// SeatPrice and AgentPrice are what its subscriptions are paid at.
	SeatPrice, AgentPrice = "price_seat", "price_agent"
)

type (
	// Subscription is one that Stripe holds.
	Subscription struct {
		ID, Status    string
		Seats, Agents int64
		// Trial is whether it began with one, and Ended when it ended.
		// Began is when it did.
		Trial        bool
		Ended, Began int64
		// Why is what was said of its cancellation; "" for nothing.
		Why string
		// Live is one of the live mode, and Foreign one with prices that
		// were not made here.
		Live, Foreign bool
		// Price is what a person is paid at; "" for SeatPrice. AgentsAt is
		// the same for agents, "" for AgentPrice.
		Price, AgentsAt string
		// Next is what it becomes at PaidUntil, and Schedule the id of the
		// schedule that has it so; one without Next was not filled in. Marked
		// is whether it has metadata, and Ends what it does at its end, ""
		// for "release".
		// Made is when the schedule was made, and NextAt when Next begins if
		// that is not PaidUntil.
		Schedule     string
		Next         *Subscription
		Made, NextAt int64
		Marked       bool
		Ends         string
		// Released is a schedule that no longer does anything.
		Released bool
		// Discount is the id of one it has.
		Discount string
		// Pending is until when a change waits for its payment.
		Pending int64
		// PaidUntil is when the next payment is due, PaidFrom when that period
		// began, CancelAt when it ends, and AtPeriodEnd whether it ends then.
		PaidFrom, PaidUntil, CancelAt int64
		// PaysUntil is until when the next payment is for, and ByHand until
		// when an item is that somebody added to it by hand; 0 for none.
		PaysUntil, ByHand int64
		// TrialEnd is when its trial ended, Country of whoever pays, Lives that
		// of the customer alone and Card that of their card, which is the
		// customer's with ByCustomer. Paid are their invoices, the newest
		// first, and Managed is whether Stripe is the seller.
		TrialEnd             int64
		Country, Lives, Card string
		// OnItsWay is whether its newest invoice is not paid yet.
		OnItsWay bool
		// ByInvoice is whether Stripe emails its invoices to be paid by hand.
		ByInvoice bool
		// Pays is the currency that Stripe turns its payments into; "" for none.
		Pays                string
		ByCustomer, Managed bool
		Paid                []Invoice
		AtPeriodEnd         bool
	}

	// Invoice is one of a subscription, and whether it was for a renewal.
	Invoice struct {
		// Total is before Credit, At when it was made and PaidAt when it was paid,
		// 0 for not yet. Void is that nobody has to pay it, and Change that it
		// is for a change and not for the period. Country is the address then; ""
		// for the one now. Tax is that much of Total.
		Total, Credit, At, PaidAt, Tax int64
		Country                        string
		Void, Change                   bool
	}

	// Customer is one that was made, and Checkout a page to subscribe on. Payment is
	// what Stripe says of it, "" for "paid", as it says of a trial too.
	Customer struct{ ID, Email, Organization string }
	Checkout struct {
		ID, Customer, Status, Price, Done, Back, Only string
		Seats, TrialDays, Expires, Made               int64
		Managed                                       bool
		PromotionCodes                                string
		Discount                                      string
		Payment                                       string
	}

	// Product and Price are what it was asked to make.
	Product struct {
		Name, Description, Unit, TaxCode string
		Archived                         bool
	}
	Price struct {
		ID, Key, Product, Interval, Currency, Tax string
		// AgentAmount is what it says of the extra agents, in its metadata.
		AgentAmount string
		Amount      int64
		Archived    bool
	}

	// Stripe is a pretend one.
	Stripe struct {
		// URL is its address.
		URL string

		mu     sync.Mutex
		held   map[string][]Subscription
		status int
		asked  int
		before func()

		products map[string]Product
		prices   []Price
		breaks   []breaking
		// said is what a POST with an idempotency key was answered.
		said map[string]said

		customers []Customer
		checkouts []Checkout
		canceled  []string
		// endings are those that were asked to end with their period.
		endings []string
		portals []url.Values
		// previews are what was asked for the price of, declined is whether
		// the next payment does not go through, and tax what every invoice has
		// on top, in cents.
		previews []url.Values
		declined bool
		tax      int64
		credit   int64
		currency string
		// stubborn is one whose subscriptions and checkouts go on after they
		// were ended.
		stubborn   bool
		sameSecond bool
		account    string          // the id of the key's
		deleted    map[string]bool // the customers that were

		endpoints     []Endpoint
		endpointsMade int
	}

	said struct {
		status int
		body   []byte
	}

	// breaking is a request that goes wrong, once.
	breaking struct {
		path   string
		status int
		done   bool
		// read is for a GET, and else for any other.
		read bool
	}
)

// New is a Stripe with nobody in it, until t ends.
func New(t testing.TB) *Stripe {
	s := &Stripe{held: map[string][]Subscription{}, products: map[string]Product{}, said: map[string]said{}, account: Account, deleted: map[string]bool{}, currency: "usd"}
	server := httptest.NewServer(s)
	t.Cleanup(server.Close)
	s.URL = server.URL
	return s
}

// Hold has customer have subs, the newest first.
func (s *Stripe) Hold(customer string, subs ...Subscription) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.held[customer] = subs
}

// Fail has every request answered with status, 0 for as it should be.
func (s *Stripe) Fail(status int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status = status
}

// Customers and Checkouts are those made, the first first, and Portals what
// its own page was asked for with.
func (s *Stripe) Customers() []Customer {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.customers)
}

func (s *Stripe) Checkouts() []Checkout {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.checkouts)
}

func (s *Stripe) Portals() []url.Values {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.portals)
}

// Held are the customer's subscriptions, the newest first.
func (s *Stripe) Held(customer string) []Subscription {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.held[customer])
}

// Canceled are the ids of the subscriptions that were cancelled when asked, one
// for each time, the first first.
func (s *Stripe) Canceled() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.canceled)
}

// Endings are the ids of the subscriptions that were asked to end with their
// period, one for each time, the first first.
func (s *Stripe) Endings() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.endings)
}

// SameSecond has every checkout that is made from now on be made in one
// second, or not. Of two such, the list has the older one first.
func (s *Stripe) SameSecond(is bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sameSecond = is
}

// Currency has every invoice from now on be in another one than US dollars.
func (s *Stripe) Currency(is string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.currency = is
}

// Stubborn has what is ended go on.
func (s *Stripe) Stubborn(is bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stubborn = is
}

// Previews are what was asked for the price of, the first first.
func (s *Stripe) Previews() []url.Values {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.previews)
}

// Decline has no payment for a change go through, Tax puts an amount on top
// of every invoice, and Credit is what the customers have, which is taken first.
func (s *Stripe) Decline(is bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.declined = is
}

func (s *Stripe) Credit(cents int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.credit = cents
}

func (s *Stripe) Tax(cents int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tax = cents
}

// ApplyCode simulates Stripe accepting a code on an open checkout.
func (s *Stripe) ApplyCode(id, code string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, c := range s.checkouts {
		if c.ID == id && c.Status == "open" && c.PromotionCodes == "true" && code == "SAVE" {
			s.checkouts[i].Discount = "di_checkout"
			return true
		}
	}
	return false
}

// discounts are those of a checkout, with the code that was typed in.
func discounts(id string) []map[string]string {
	if id == "" {
		return nil
	}
	return []map[string]string{{"id": id, "promotion_code": "promo_test"}}
}

// Pay has the customer of an open checkout subscribe on it, and is whether it
// was open.
func (s *Stripe) Pay(checkout string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.checkouts, func(c Checkout) bool { return c.ID == checkout && c.Status == "open" })
	if i < 0 {
		return false
	}
	c := &s.checkouts[i]
	c.Status = "complete"
	sub := Subscription{Discount: c.Discount, ID: "sub_of_" + c.ID, Status: "active", Seats: c.Seats, Price: c.Price, PaidUntil: c.Expires, Began: c.Made}
	if c.TrialDays > 0 {
		sub.Status, sub.Trial = "trialing", true
	}
	s.held[c.Customer] = append([]Subscription{sub}, s.held[c.Customer]...)
	return true
}

// PaymentIs has every page say of its payment that it is "unpaid", which is on its
// way still, "paid" or "no_payment_required".
func (s *Stripe) PaymentIs(status string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.checkouts {
		s.checkouts[i].Payment = status
	}
}

// Break has the next POST or DELETE to a path that begins with path answered
// with status, once: before anything is done, or with done after it was, as when only the
// answer is lost.
func (s *Stripe) Break(path string, status int, done bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.breaks = append(s.breaks, breaking{path: path, status: status, done: done})
}

// BreakRead has the next GET of a path that begins with path answered with
// status, once.
func (s *Stripe) BreakRead(path string, status int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.breaks = append(s.breaks, breaking{path: path, status: status, read: true})
}

// Breaks is whether a request to exactly path is still to go wrong.
func (s *Stripe) Breaks(path string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.ContainsFunc(s.breaks, func(b breaking) bool { return b.path == path })
}

// Products are those made, by id, and Prices those made, the first first.
func (s *Stripe) Products() map[string]Product {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.products)
}

func (s *Stripe) Prices() []Price {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.prices)
}

// Edit has somebody change the price id, as in Stripe's dashboard.
func (s *Stripe) Edit(id string, change func(*Price)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.prices {
		if s.prices[i].ID == id {
			change(&s.prices[i])
		}
	}
}

// BeforeAnswer runs f once, after the next answer is made up and before it is
// sent: it is late then, and says what was so before f.
func (s *Stripe) BeforeAnswer(f func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.before = f
}

// Asked is how often it was asked.
func (s *Stripe) Asked() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.asked
}

// ServeHTTP answers what the add-on asks: the list of a customer's
// subscriptions, and to make products and prices.
func (s *Stripe) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	status, body := s.answer(r)
	s.mu.Lock()
	before := s.before
	if r.URL.Path == accountPath {
		before = nil // asked once, whenever that is
	} else {
		s.before = nil
	}
	s.mu.Unlock()
	if before != nil {
		before()
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Stripe-Should-Retry", "false")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func (s *Stripe) answer(r *http.Request) (int, []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked++
	if s.status != 0 {
		return wrong(s.status, "pretend_failure")
	}
	if r.Header.Get("Authorization") != "Bearer "+Key {
		return wrong(http.StatusBadRequest, "not_pretended")
	}
	if r.Method == http.MethodGet {
		if i := slices.IndexFunc(s.breaks, func(b breaking) bool { return b.read && strings.HasPrefix(r.URL.Path, b.path) }); i >= 0 {
			status := s.breaks[i].status
			s.breaks = slices.Delete(s.breaks, i, i+1)
			return wrong(status, "pretend_failure")
		}
	} else {
		// A key that comes again gets the first answer, an error too.
		key := r.Header.Get("Idempotency-Key")
		if was, again := s.said[key]; again {
			return was.status, was.body
		}
		status, body := s.post(r)
		if key != "" {
			s.said[key] = said{status, body}
		}
		return status, body
	}
	if r.URL.Path == accountPath {
		return http.StatusOK, fmt.Appendf(nil, `{"object":"account","id":%q}`, s.account)
	}
	if r.URL.Path == endpointsPath {
		return s.listEndpoints()
	}
	if r.URL.Path == "/v1/prices" {
		return s.pricesByKey(r.URL.Query().Get("lookup_keys[0]"))
	}
	if r.URL.Path == "/v1/checkout/sessions" && r.URL.Query().Has("subscription") {
		return s.checkoutOf(r.URL.Query().Get("subscription"))
	}
	if r.URL.Path == "/v1/checkout/sessions" && r.URL.Query().Get("status") == "open" {
		return s.openCheckouts(r.URL.Query().Get("customer"), r.URL.Query().Get("starting_after"))
	}
	if r.URL.Path == "/v1/billing_portal/configurations" && r.URL.Query().Get("active") == "true" {
		return s.configurations()
	}
	if id, one := strings.CutPrefix(r.URL.Path, "/v1/subscriptions/"); one {
		sub := s.find(func(sub *Subscription) bool { return sub.ID == id })
		if sub == nil {
			return wrong(http.StatusNotFound, "resource_missing")
		}
		out, by := sub.json(), map[string]any{}
		_ = json.Unmarshal([]byte(Payer), &by)
		by["billing_details"], by["card"] = map[string]any{"address": map[string]any{"country": sub.Country}}, map[string]any{"country": sub.Card}
		// Without an address there is none at all.
		customer := map[string]any{"object": "customer", "id": "cus_of_" + sub.ID}
		if sub.Lives != "" {
			customer["address"] = map[string]any{"country": sub.Lives}
		}
		if sub.ByCustomer {
			out["default_payment_method"], customer["invoice_settings"] = nil, map[string]any{"default_payment_method": by}
		} else {
			out["default_payment_method"] = by
		}
		out["customer"] = customer
		body, _ := json.Marshal(out)
		return http.StatusOK, body
	}
	if r.URL.Path == "/v1/invoices" && r.URL.Query().Has("subscription") {
		sub := s.find(func(sub *Subscription) bool { return sub.ID == r.URL.Query().Get("subscription") })
		if sub == nil {
			return wrong(http.StatusNotFound, "resource_missing")
		}
		paid := []map[string]any{}
		for i, one := range sub.Paid {
			status := "paid"
			if one.PaidAt == 0 {
				status = "open"
			}
			why := "subscription_cycle"
			if one.Change {
				why = "subscription_update"
			}
			if one.Void {
				status = "void"
			}
			paid = append(paid, map[string]any{"object": "invoice", "id": fmt.Sprintf("in_%d", i), "total": one.Total, "total_taxes": []map[string]any{{"amount": one.Tax, "tax_behavior": "exclusive"}}, "amount_due": one.Total - one.Credit, "created": one.At, "status": status, "billing_reason": why, "status_transitions": map[string]any{"paid_at": one.PaidAt}, "customer_address": map[string]any{"country": cmp.Or(one.Country, sub.Country)}})
		}
		body, _ := json.Marshal(map[string]any{"object": "list", "data": paid, "has_more": false})
		return http.StatusOK, body
	}
	if r.URL.Path == "/v1/invoices" && r.URL.Query().Get("status") == "open" {
		open := []map[string]any{}
		for _, sub := range s.held[r.URL.Query().Get("customer")] {
			if sub.OnItsWay || slices.ContainsFunc(sub.Paid, func(one Invoice) bool { return one.PaidAt == 0 && !one.Void }) {
				open = append(open, map[string]any{"object": "invoice", "id": "in_of_" + sub.ID, "status": "open"})
			}
		}
		body, _ := json.Marshal(map[string]any{"object": "list", "data": open, "has_more": false})
		return http.StatusOK, body
	}
	if r.URL.Path != "/v1/subscriptions" || r.URL.Query().Get("status") != "all" {
		return wrong(http.StatusBadRequest, "not_pretended")
	}
	subs, there := s.held[r.URL.Query().Get("customer")]
	if !there {
		return wrong(http.StatusBadRequest, "resource_missing")
	}
	if after := r.URL.Query().Get("starting_after"); after != "" {
		subs = subs[1+slices.IndexFunc(subs, func(s Subscription) bool { return s.ID == after }):]
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	more := limit > 0 && len(subs) > limit
	if more {
		subs = subs[:limit]
	}
	list := make([]map[string]any, len(subs))
	for i, sub := range subs {
		list[i] = sub.json()
	}
	body, _ := json.Marshal(map[string]any{"object": "list", "data": list, "has_more": more})
	return http.StatusOK, body
}

// post does a POST or DELETE, unless it is to go wrong.
func (s *Stripe) post(r *http.Request) (int, []byte) {
	for i, b := range s.breaks {
		if !b.read && strings.HasPrefix(r.URL.Path, b.path) {
			s.breaks = slices.Delete(s.breaks, i, i+1)
			if b.done {
				s.make(r)
			}
			return wrong(b.status, "pretend_failure")
		}
	}
	return s.make(r)
}

func wrong(status int, code string) (int, []byte) {
	return status, fmt.Appendf(nil, `{"error":{"type":"invalid_request_error","code":%q,"message":"Invalid API Key provided: %s","payment_method":%s}}`, code, Key, Payer)
}

func noCustomer() (int, []byte) {
	return http.StatusBadRequest, []byte(`{"error":{"type":"invalid_request_error","code":"resource_missing","param":"customer"}}`)
}

// OtherAccount has the key be of another account than Account, or not.
func (s *Stripe) OtherAccount(other bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.account = Account; other {
		s.account = "acct_other"
	}
}

// Delete deletes a customer, as somebody can in Stripe: its subscriptions are
// cancelled and still listed, and it takes no more requests.
func (s *Stripe) Delete(customer string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deleted[customer] = true
	s.held[customer] = slices.Clone(s.held[customer])
	for i := range s.held[customer] {
		s.held[customer][i].Status, s.held[customer][i].Ended = "canceled", 1
	}
}

func (s *Stripe) pricesByKey(key string) (int, []byte) {
	list := []map[string]any{}
	for _, p := range s.prices {
		if p.Key == key {
			list = append(list, map[string]any{
				"object": "price", "id": p.ID, "active": !p.Archived, "product": p.Product, "unit_amount": p.Amount, "currency": p.Currency, "tax_behavior": p.Tax,
				"metadata": map[string]string{"agentrq_agent_amount": p.AgentAmount}, "billing_scheme": "per_unit", "recurring": map[string]any{"interval": p.Interval, "interval_count": 1, "usage_type": "licensed"},
			})
		}
	}
	body, _ := json.Marshal(map[string]any{"object": "list", "data": list})
	return http.StatusOK, body
}

// make does a POST or DELETE.
func (s *Stripe) make(r *http.Request) (int, []byte) {
	_ = r.ParseForm()
	if id, is := strings.CutPrefix(r.URL.Path, endpointsPath); is {
		return s.endpoint(r, id)
	}
	if id, is := strings.CutPrefix(r.URL.Path, "/v1/subscriptions/"); is && r.Method == http.MethodDelete {
		return s.cancel(id, r.Form.Get("cancellation_details[comment]"))
	}
	if id, is := strings.CutSuffix(strings.TrimPrefix(r.URL.Path, "/v1/checkout/sessions/"), "/expire"); is {
		return s.expire(id)
	}
	if id, is := strings.CutPrefix(r.URL.Path, "/v1/subscriptions/"); is {
		return s.update(id, r.Form)
	}
	if id, is := strings.CutPrefix(r.URL.Path, "/v1/subscription_schedules"); is {
		return s.schedule(strings.TrimPrefix(id, "/"), r.Form)
	}
	if id, is := strings.CutSuffix(strings.TrimPrefix(r.URL.Path, "/v1/invoices/in_of_"), "/void"); is {
		return s.void(id)
	}
	if id, is := strings.CutPrefix(r.URL.Path, "/v1/customers/"); is {
		i := slices.IndexFunc(s.customers, func(c Customer) bool { return c.ID == id })
		if _, held := s.held[id]; !held || s.deleted[id] {
			return wrong(http.StatusBadRequest, "resource_missing")
		}
		if i >= 0 { // One of Hold's has no address here.
			change(r, "email", &s.customers[i].Email)
		}
		return http.StatusOK, fmt.Appendf(nil, `{"object":"customer","id":%q}`, id)
	}
	switch r.URL.Path {
	case "/v1/invoices/create_preview":
		return s.preview(r.Form)
	case "/v1/customers":
		c := Customer{fmt.Sprintf("cus_new_%d", len(s.customers)+1), r.Form.Get("email"), r.Form.Get("metadata[agentrq_organization]")}
		s.customers = append(s.customers, c)
		s.held[c.ID] = nil
		return http.StatusOK, fmt.Appendf(nil, `{"object":"customer","id":%q}`, c.ID)
	case "/v1/checkout/sessions":
		return s.checkout(r)
	case "/v1/billing_portal/configurations", "/v1/billing_portal/sessions":
		if s.deleted[r.Form.Get("customer")] {
			return noCustomer()
		}
		s.portals = append(s.portals, r.Form)
		return http.StatusOK, fmt.Appendf(nil, `{"id":"bpc_%d","url":"https://billing.example/%d"}`, len(s.portals), len(s.portals))
	}
	id, one := strings.CutPrefix(r.URL.Path, "/v1/products/")
	product, there := s.products[id]
	switch {
	case one && !there:
		return wrong(http.StatusNotFound, "resource_missing")
	case one:
		change(r, "name", &product.Name)
		change(r, "description", &product.Description)
		change(r, "unit_label", &product.Unit)
		change(r, "tax_code", &product.TaxCode)
		if r.Form.Has("active") {
			product.Archived = r.Form.Get("active") == "false"
		}
	case r.URL.Path == "/v1/products":
		if id = r.Form.Get("id"); s.products[id].Name != "" {
			return wrong(http.StatusBadRequest, "resource_already_exists")
		}
		if r.Form.Has("description") && r.Form.Get("description") == "" {
			return wrong(http.StatusBadRequest, "parameter_invalid_empty")
		}
		product = Product{Name: r.Form.Get("name"), Description: r.Form.Get("description"), Unit: r.Form.Get("unit_label"), TaxCode: r.Form.Get("tax_code")}
	case r.URL.Path == "/v1/prices":
		return s.price(r)
	case strings.HasPrefix(r.URL.Path, "/v1/prices/"):
		return s.changePrice(strings.TrimPrefix(r.URL.Path, "/v1/prices/"), r.Form.Get("active") == "false")
	default:
		return wrong(http.StatusBadRequest, "not_pretended")
	}
	s.products[id] = product
	return http.StatusOK, fmt.Appendf(nil, `{"object":"product","id":%q}`, id)
}

func change(r *http.Request, field string, value *string) {
	if r.Form.Has(field) {
		*value = r.Form.Get(field)
	}
}

func (s *Stripe) price(r *http.Request) (int, []byte) {
	p := Price{
		ID: fmt.Sprintf("price_%d", len(s.prices)+1), Key: r.Form.Get("lookup_key"), Product: r.Form.Get("product"),
		Interval: r.Form.Get("recurring[interval]"), Currency: r.Form.Get("currency"), Tax: r.Form.Get("tax_behavior"),
		AgentAmount: r.Form.Get("metadata[agentrq_agent_amount]"),
	}
	p.Amount, _ = strconv.ParseInt(r.Form.Get("unit_amount"), 10, 64)
	holds := slices.IndexFunc(s.prices, func(o Price) bool { return o.Key == p.Key })
	moves := r.Form.Get("transfer_lookup_key") == "true"
	if _, there := s.products[p.Product]; !there || holds >= 0 && !moves {
		return wrong(http.StatusBadRequest, "pretend_refusal")
	}
	if holds >= 0 {
		s.prices[holds].Key = ""
	}
	s.prices = append(s.prices, p)
	return http.StatusOK, fmt.Appendf(nil, `{"object":"price","id":%q}`, p.ID)
}

func (s *Stripe) checkout(r *http.Request) (int, []byte) {
	c := Checkout{
		ID: fmt.Sprintf("cs_%d", len(s.checkouts)+1), Customer: r.Form.Get("customer"), Status: "open", Price: r.Form.Get("line_items[0][price]"),
		PromotionCodes: r.Form.Get("allow_promotion_codes"), Only: r.Form.Get("allowed_payment_method_types[0]"), Done: r.Form.Get("success_url"), Back: r.Form.Get("cancel_url"), Managed: r.Form.Get("managed_payments[enabled]") == "true",
	}
	c.Seats, _ = strconv.ParseInt(r.Form.Get("line_items[0][quantity]"), 10, 64)
	c.Expires, _ = strconv.ParseInt(r.Form.Get("expires_at"), 10, 64)
	if days := r.Form.Get("subscription_data[trial_period_days]"); days != "" {
		// Stripe takes no 0 here.
		if c.TrialDays, _ = strconv.ParseInt(days, 10, 64); c.TrialDays < 1 {
			return wrong(http.StatusBadRequest, "parameter_invalid_integer")
		}
	}
	if s.deleted[c.Customer] {
		return noCustomer()
	}
	if _, there := s.held[c.Customer]; !there || r.Form.Get("mode") != "subscription" || r.Form.Get("payment_method_collection") != "always" {
		return wrong(http.StatusBadRequest, "resource_missing")
	}
	if c.Made = int64(len(s.checkouts) + 1); s.sameSecond && c.Made > 1 {
		c.Made = s.checkouts[len(s.checkouts)-1].Made
	}
	s.checkouts = append(s.checkouts, c)
	return http.StatusOK, fmt.Appendf(nil, `{"object":"checkout.session","id":%q,"url":"https://checkout.example/%s"}`, c.ID, c.ID)
}

// checkoutOf is the page that a subscription was bought on, or an empty list.
func (s *Stripe) checkoutOf(subscription string) (int, []byte) {
	list := []map[string]any{}
	for _, c := range s.checkouts {
		if "sub_of_"+c.ID == subscription {
			list = append(list, map[string]any{"object": "checkout.session", "id": c.ID, "created": c.Made, "status": c.Status, "discounts": discounts(c.Discount), "payment_status": cmp.Or(c.Payment, "paid")})
		}
	}
	body, _ := json.Marshal(map[string]any{"object": "list", "data": list, "has_more": false})
	return http.StatusOK, body
}

// openCheckouts are at most two at once, whatever was asked for.
func (s *Stripe) openCheckouts(customer, after string) (int, []byte) {
	if _, there := s.held[customer]; !there || s.deleted[customer] {
		return wrong(http.StatusBadRequest, "resource_missing")
	}
	list, more, seen := []map[string]any{}, false, after == ""
	all := slices.Clone(s.checkouts)
	slices.SortStableFunc(all, func(a, b Checkout) int { return cmp.Compare(b.Made, a.Made) })
	for _, c := range all {
		// Its place in the list stays, whatever became of it.
		if seen && c.Customer == customer && c.Status == "open" {
			if more = len(list) == 2; more {
				break
			}
			list = append(list, map[string]any{"object": "checkout.session", "id": c.ID, "created": c.Made})
		}
		seen = seen || c.ID == after
	}
	body, _ := json.Marshal(map[string]any{"object": "list", "data": list, "has_more": more})
	return http.StatusOK, body
}

func (s *Stripe) expire(id string) (int, []byte) {
	i := slices.IndexFunc(s.checkouts, func(c Checkout) bool { return c.ID == id })
	if i < 0 || s.checkouts[i].Status != "open" {
		return wrong(http.StatusBadRequest, "not_open")
	}
	if !s.stubborn {
		s.checkouts[i].Status = "expired"
	}
	return http.StatusOK, fmt.Appendf(nil, `{"object":"checkout.session","id":%q}`, id)
}

// void has the invoice of the subscription id not be paid any more, nor the
// change that waits for it be made. It is refused for one that was paid.
func (s *Stripe) void(id string) (int, []byte) {
	sub := s.find(func(o *Subscription) bool { return o.ID == id && (o.Status == "incomplete" || o.Pending > 0) })
	if sub == nil {
		return wrong(http.StatusBadRequest, "invoice_not_open")
	}
	if !s.stubborn {
		if sub.Pending = 0; sub.Status == "incomplete" {
			sub.Status, sub.Ended = "incomplete_expired", time.Now().Unix()
		}
	}
	return http.StatusOK, fmt.Appendf(nil, `{"object":"invoice","id":"in_of_%s"}`, id)
}

func (s *Stripe) cancel(id, why string) (int, []byte) {
	for _, subs := range s.held {
		for i := range subs {
			if subs[i].ID == id && subs[i].Status != "canceled" {
				if !s.stubborn {
					subs[i].Status, subs[i].Ended, subs[i].Why = "canceled", time.Now().Unix(), why
					s.canceled = append(s.canceled, id)
				}
				return http.StatusOK, fmt.Appendf(nil, `{"object":"subscription","id":%q}`, id)
			}
		}
	}
	return wrong(http.StatusNotFound, "resource_missing")
}

func (s *Stripe) configurations() (int, []byte) {
	list := []map[string]any{{"object": "billing_portal.configuration", "id": "bpc_other"}}
	for i, p := range s.portals {
		if version := p.Get("metadata[agentrq_portal]"); version != "" {
			list = append(list, map[string]any{"object": "billing_portal.configuration", "id": fmt.Sprintf("bpc_%d", i+1), "metadata": map[string]any{"agentrq_portal": version}})
		}
	}
	body, _ := json.Marshal(map[string]any{"object": "list", "data": list})
	return http.StatusOK, body
}

// find is the subscription that is so; nil for none.
func (s *Stripe) find(is func(*Subscription) bool) *Subscription {
	for _, subs := range s.held {
		for i := range subs {
			if is(&subs[i]) {
				return &subs[i]
			}
		}
	}
	return nil
}

// amount is what a price costs; those that every subscription starts with cost
// 2000 and 100.
func (s *Stripe) amount(price string) int64 {
	for _, p := range s.prices {
		if p.ID == price {
			return p.Amount
		}
	}
	return map[string]int64{SeatPrice: 2000, AgentPrice: 100}[price]
}

func (s *Stripe) costs(sub Subscription) int64 {
	return s.tax + sub.Seats*s.amount(sub.seatPrice()) + sub.Agents*s.amount(sub.agentPrice())
}

func (s Subscription) seatPrice() string {
	if s.Price == "" {
		return SeatPrice
	}
	return s.Price
}

func (s Subscription) agentPrice() string {
	if s.AgentsAt == "" {
		return AgentPrice
	}
	return s.AgentsAt
}

// changed is sub with the items that a form has under prefix, as Stripe takes
// them: one without a quantity is for 1, and one with a new id is added. false
// for a form that Stripe refuses.
func (s *Stripe) changed(sub Subscription, form url.Values, prefix string) (Subscription, bool) {
	for i := 0; form.Has(fmt.Sprintf("%s[%d][id]", prefix, i)) || form.Has(fmt.Sprintf("%s[%d][price]", prefix, i)); i++ {
		at := func(field string) string { return form.Get(fmt.Sprintf("%s[%d][%s]", prefix, i, field)) }
		quantity := int64(1)
		if at("quantity") != "" {
			quantity, _ = strconv.ParseInt(at("quantity"), 10, 64)
		}
		if at("deleted") == "true" {
			quantity = 0
		}
		switch id := at("id"); {
		case id == sub.ID+"_seat":
			sub.Seats, sub.Price = quantity, at("price")
		case id == sub.ID+"_agent":
			if sub.Agents, sub.AgentsAt = quantity, at("price"); quantity == 0 {
				sub.AgentsAt = "gone"
			}
		case id != "" || sub.Agents > 0:
			return sub, false // none such, or a second one at that price
		default:
			sub.Agents, sub.AgentsAt = quantity, at("price")
		}
	}
	return sub, true
}

// preview costs the difference, with no thought of the time: what matters is
// that it is what is charged.
func (s *Stripe) preview(form url.Values) (int, []byte) {
	s.previews = append(s.previews, form)
	sub := s.find(func(o *Subscription) bool { return o.ID == form.Get("subscription") })
	if sub == nil {
		return wrong(http.StatusNotFound, "resource_missing")
	}
	next, ok := s.changed(*sub, form, "subscription_details[items]")
	if !ok {
		return wrong(http.StatusBadRequest, "pretend_refusal")
	}
	if at, _ := strconv.ParseInt(form.Get("subscription_details[proration_date]"), 10, 64); at > 0 && at < sub.PaidFrom {
		return wrong(http.StatusBadRequest, "pretend_refusal") // before the period that is paid
	}
	due := s.costs(next)
	if form.Get("subscription_details[proration_behavior]") == "always_invoice" {
		due = s.due(*sub, next)
	} else if form.Get("preview_mode") == "" && sub.Next != nil {
		due = s.costs(*sub.Next)
	}
	if sub.Discount == "di_checkout" && form.Get("preview_mode") == "" {
		due = 0
	}
	lines := fmt.Sprintf(`{"object":"line_item","parent":{"type":"subscription_item_details"},"period":{"start":%d,"end":%d}}`, sub.PaidUntil, sub.PaysUntil)
	if sub.ByHand > 0 {
		lines += fmt.Sprintf(`,{"object":"line_item","parent":{"type":"invoice_item_details"},"period":{"start":%d,"end":%d}}`, sub.PaidUntil, sub.ByHand)
	}
	return http.StatusOK, fmt.Appendf(nil, `{"object":"invoice","currency":%q,"total":%d,"amount_due":%d,"total_taxes":[{"amount":%d,"tax_behavior":"exclusive"},{"amount":1,"tax_behavior":"inclusive"}],"lines":{"object":"list","data":[%s]}}`,
		s.currency, due, max(due-s.credit, 0), s.tax, lines)
}

func (s *Stripe) due(was, is Subscription) int64 {
	if was.Status == "trialing" {
		// Nothing is charged, and what is previewed is the first payment.
		return s.costs(is)
	}
	return s.tax + s.costs(is) - s.costs(was)
}

func (s *Stripe) update(id string, form url.Values) (int, []byte) {
	sub := s.find(func(o *Subscription) bool { return o.ID == id })
	if sub == nil {
		return wrong(http.StatusNotFound, "resource_missing")
	}
	if form.Get("cancel_at_period_end") == "true" {
		if len(form) != 1 || sub.Schedule != "" || sub.Pending > 0 || sub.Status == "canceled" {
			return wrong(http.StatusBadRequest, "pretend_refusal")
		}
		s.endings = append(s.endings, id)
		if !s.stubborn {
			sub.AtPeriodEnd, sub.CancelAt = true, sub.PaidUntil
		}
		return http.StatusOK, fmt.Appendf(nil, `{"object":"subscription","id":%q}`, id)
	}
	next, ok := s.changed(*sub, form, "items")
	if !ok || form.Get("proration_behavior") != "always_invoice" || form.Get("payment_behavior") != "pending_if_incomplete" || form.Get("proration_date") == "" {
		return wrong(http.StatusBadRequest, "pretend_refusal")
	}
	if sub.Schedule != "" {
		return wrong(http.StatusBadRequest, "pretend_refusal") // it would go on by its own dates
	}
	if s.declined {
		sub.Pending = time.Now().Add(23 * time.Hour).Unix()
		page := fmt.Sprintf(`{"object":"invoice","id":"in_of_%s","hosted_invoice_url":"https://invoice.example/1"}`, id)
		if s.stubborn {
			page = "null"
		}
		return http.StatusOK, fmt.Appendf(nil, `{"object":"subscription","id":%q,"pending_update":{"expires_at":1},"latest_invoice":%s}`, id, page)
	}
	*sub = next
	return http.StatusOK, fmt.Appendf(nil, `{"object":"subscription","id":%q}`, id)
}

// schedule makes one for a subscription, fills in what comes next, or lets it go.
func (s *Stripe) schedule(id string, form url.Values) (int, []byte) {
	if id == "" {
		sub := s.find(func(o *Subscription) bool { return o.ID == form.Get("from_subscription") })
		if sub == nil || sub.Schedule != "" || sub.AtPeriodEnd {
			return wrong(http.StatusBadRequest, "pretend_refusal")
		}
		sub.Schedule, sub.Made = "sub_sched_"+sub.ID, time.Now().Unix()
		return http.StatusOK, sub.scheduleBody()
	}
	id, release := strings.CutSuffix(id, "/release")
	sub := s.find(func(o *Subscription) bool { return o.Schedule == id })
	if sub == nil {
		return wrong(http.StatusNotFound, "resource_missing")
	}
	if release {
		sub.Schedule, sub.Next, sub.Marked, sub.Ends = "", nil, false, ""
		return http.StatusOK, fmt.Appendf(nil, `{"object":"subscription_schedule","id":%q}`, id)
	}
	seats, _ := strconv.ParseInt(form.Get("phases[1][items][0][quantity]"), 10, 64)
	agents, _ := strconv.ParseInt(form.Get("phases[1][items][1][quantity]"), 10, 64)
	// What runs now has to be told again as it is.
	if form.Get("phases[0][items][0][price]") != sub.seatPrice() || form.Get("phases[0][items][0][quantity]") != fmt.Sprint(sub.Seats) ||
		form.Get("phases[0][end_date]") != fmt.Sprint(sub.PaidUntil) || form.Get("phases[1][start_date]") != fmt.Sprint(sub.PaidUntil) || form.Get("end_behavior") != "release" ||
		form.Get("phases[0][discounts][0][discount]") != sub.Discount || form.Get("phases[1][discounts][0][discount]") != sub.Discount {
		return wrong(http.StatusBadRequest, "pretend_refusal")
	}
	sub.Marked = form.Get("metadata[agentrq_change]") != ""
	sub.Next = &Subscription{ID: form.Get("phases[1][duration][interval]"), Seats: seats, Price: form.Get("phases[1][items][0][price]"), Agents: agents, AgentsAt: form.Get("phases[1][items][1][price]")}
	return http.StatusOK, sub.scheduleBody()
}

func (s Subscription) scheduleBody() []byte {
	body, _ := json.Marshal(s.scheduleJSON())
	return body
}

func (s Subscription) scheduleJSON() map[string]any {
	phase := func(o Subscription, start, end int64) map[string]any {
		items := []map[string]any{{"price": o.seatPrice(), "quantity": o.Seats}}
		if o.Agents > 0 {
			items = append(items, map[string]any{"price": o.agentPrice(), "quantity": o.Agents})
		}
		out := map[string]any{"start_date": start, "end_date": end, "items": items}
		if s.Discount != "" {
			out["discounts"] = []any{map[string]any{"discount": s.Discount}}
		}
		return out
	}
	until := s.PaidUntil
	if s.NextAt > 0 {
		until = s.NextAt
	}
	phases := []map[string]any{phase(s, 1, until)}
	if s.Next != nil {
		phases = append(phases, phase(*s.Next, until, until+1))
	}
	out := map[string]any{"object": "subscription_schedule", "id": s.Schedule, "phases": phases, "created": s.Made, "current_phase": map[string]int64{"start_date": 1, "end_date": until}, "status": "active", "end_behavior": "release", "metadata": map[string]string{}}
	if s.Released {
		out["status"] = "released"
	}
	if s.Ends != "" {
		out["end_behavior"] = s.Ends
	}
	if s.Marked {
		out["metadata"] = map[string]string{"agentrq_change": "1"}
	}
	return out
}

func (s *Stripe) changePrice(id string, archived bool) (int, []byte) {
	i := slices.IndexFunc(s.prices, func(p Price) bool { return p.ID == id })
	if i < 0 {
		return wrong(http.StatusNotFound, "resource_missing")
	}
	s.prices[i].Archived = archived
	return http.StatusOK, fmt.Appendf(nil, `{"object":"price","id":%q}`, id)
}

func (s Subscription) json() map[string]any {
	item := func(price string, n int64) map[string]any {
		id := s.ID + "_seat"
		if price == s.agentPrice() {
			id = s.ID + "_agent"
		}
		return map[string]any{"object": "subscription_item", "id": id, "quantity": n, "current_period_start": s.PaidFrom, "current_period_end": s.PaidUntil, "price": map[string]any{"object": "price", "id": price}}
	}
	items := []map[string]any{item(s.seatPrice(), s.Seats)}
	if s.Agents > 0 || s.Price == "" {
		items = append(items, item(s.agentPrice(), s.Agents))
	}
	if s.Foreign {
		items = []map[string]any{{"object": "subscription_item", "quantity": 1}, item("price_foreign", 9)}
	}
	out := map[string]any{"object": "subscription", "id": s.ID, "status": s.Status, "livemode": s.Live, "cancel_at_period_end": s.AtPeriodEnd, "cancel_at": s.CancelAt, "items": map[string]any{"object": "list", "data": items}}
	out["default_payment_method"] = json.RawMessage(Payer)
	out["collection_method"] = map[bool]string{true: "send_invoice", false: "charge_automatically"}[s.ByInvoice]
	if s.Discount != "" {
		out["discounts"] = []string{s.Discount} // the ids alone, unless they are asked for whole
	}
	out["managed_payments"] = map[string]any{"enabled": s.Managed}
	if out["currency"] = "usd"; s.Pays != "" {
		out["presentment_details"] = map[string]any{"presentment_currency": s.Pays}
	}
	out["latest_invoice"] = map[string]any{"object": "invoice", "id": "in_of_" + s.ID, "status": map[bool]string{true: "open", false: "paid"}[s.OnItsWay]}
	if s.Status == "incomplete" {
		out["latest_invoice"] = "in_of_" + s.ID
	}
	if s.Trial {
		out["trial_start"], out["trial_end"] = 1, s.TrialEnd
	}
	if s.Schedule != "" {
		out["schedule"] = s.scheduleJSON()
	}
	if s.Pending > 0 {
		out["pending_update"], out["latest_invoice"] = map[string]any{"expires_at": s.Pending}, "in_of_"+s.ID
	}
	if s.Ended != 0 {
		out["ended_at"] = s.Ended
	}
	if s.Began != 0 {
		out["start_date"] = s.Began
	}
	if s.Why != "" {
		out["cancellation_details"] = map[string]any{"comment": s.Why}
	}
	return out
}

// Payer is how somebody pays, as Stripe tells it with a subscription, in a
// webhook or with a refusal. Nothing of it may be kept or shown by the add-on.
// Its values are such that no time or id can hold one by chance.
const Payer = `{"id":"pm_payer","object":"payment_method","type":"card","billing_details":{"name":"Zebulon Payer","address":{"postal_code":"ZC-7731"}},` +
	`"card":{"brand":"brand_of_payer","last4":"last_of_payer","exp_month":11,"exp_year":7731093209347,"fingerprint":"print_of_payer"}}`

// OfPayer is what is told by nothing else than Payer.
var OfPayer = []string{"pm_payer", "Zebulon", "ZC-7731", "brand_of_payer", "last_of_payer", "7731093209347", "print_of_payer"}

// Event is a webhook about object, as JSON, with its signature.
func Event(object string, live bool) (body []byte, signature string) {
	// Another version of the API than the library's, as an endpoint may have.
	return Sign(fmt.Appendf(nil, `{"id":"evt_1","object":"event","type":"pretend","api_version":"2025-03-31.basil","livemode":%v,"data":{"object":%s}}`, live, object), Secret)
}

// Sign is body with the signature that secret makes of it now, as Stripe's
// documentation has it.
func Sign(body []byte, secret string) ([]byte, string) {
	at := time.Now().Unix()
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = fmt.Fprintf(mac, "%d.%s", at, body)
	return body, fmt.Sprintf("t=%d,v1=%x", at, mac.Sum(nil))
}

// Changed is a webhook that says that a subscription of customer changed.
func Changed(customer string) (body []byte, signature string) {
	return Event(fmt.Sprintf(`{"id":"sub_1","object":"subscription","customer":%q}`, customer), false)
}
