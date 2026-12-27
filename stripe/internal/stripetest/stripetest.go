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
		Trial bool
		Ended int64
		// Live is one of the live mode, and Foreign one with prices that
		// were not made here.
		Live, Foreign bool
		// Price is what a person is paid at; "" for SeatPrice.
		Price string
		// PaidUntil is when the next payment is due, CancelAt when it ends,
		// and AtPeriodEnd whether it ends then.
		PaidUntil, CancelAt int64
		AtPeriodEnd         bool
	}

	// Customer is one that was made, and Checkout a page to subscribe on.
	Customer struct{ ID, Email, Organization string }
	Checkout struct {
		ID, Customer, Status, Price, Done, Back string
		Seats, TrialDays, Expires, Made         int64
		Managed                                 bool
	}

	// Product and Price are what it was asked to make.
	Product struct {
		Name, Description, Unit, TaxCode string
		Archived                         bool
	}
	Price struct {
		ID, Key, Product, Interval, Currency, Tax string
		Amount                                    int64
		Archived                                  bool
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
		portals   []url.Values
		// stubborn is one whose subscriptions and checkouts go on after they
		// were ended.
		stubborn   bool
		sameSecond bool
		account    string          // the id of the key's
		deleted    map[string]bool // the customers that were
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
	}
)

// New is a Stripe with nobody in it, until t ends.
func New(t testing.TB) *Stripe {
	s := &Stripe{held: map[string][]Subscription{}, products: map[string]Product{}, said: map[string]said{}, account: Account, deleted: map[string]bool{}}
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

// SameSecond has every checkout that is made from now on be made in one
// second, or not. Of two such, the list has the older one first.
func (s *Stripe) SameSecond(is bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sameSecond = is
}

// Stubborn has what is ended go on.
func (s *Stripe) Stubborn(is bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stubborn = is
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
	sub := Subscription{ID: "sub_of_" + c.ID, Status: "active", Seats: c.Seats, Price: c.Price, PaidUntil: c.Expires}
	if c.TrialDays > 0 {
		sub.Status, sub.Trial = "trialing", true
	}
	s.held[c.Customer] = append([]Subscription{sub}, s.held[c.Customer]...)
	return true
}

// Break has the next POST or DELETE to a path that begins with path answered
// with status, once: before anything is done, or with done after it was, as when only the
// answer is lost.
func (s *Stripe) Break(path string, status int, done bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.breaks = append(s.breaks, breaking{path, status, done})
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
	if r.Method != http.MethodGet {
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
	if r.URL.Path == "/v1/prices" {
		return s.pricesByKey(r.URL.Query().Get("lookup_keys[0]"))
	}
	if r.URL.Path == "/v1/checkout/sessions" && r.URL.Query().Get("status") == "open" {
		return s.openCheckouts(r.URL.Query().Get("customer"), r.URL.Query().Get("starting_after"))
	}
	if r.URL.Path == "/v1/billing_portal/configurations" && r.URL.Query().Get("active") == "true" {
		return s.configurations()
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
		if strings.HasPrefix(r.URL.Path, b.path) {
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
	return status, fmt.Appendf(nil, `{"error":{"type":"invalid_request_error","code":%q,"message":"Invalid API Key provided: %s"}}`, code, Key)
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
				"billing_scheme": "per_unit", "recurring": map[string]any{"interval": p.Interval, "interval_count": 1, "usage_type": "licensed"},
			})
		}
	}
	body, _ := json.Marshal(map[string]any{"object": "list", "data": list})
	return http.StatusOK, body
}

// make does a POST or DELETE.
func (s *Stripe) make(r *http.Request) (int, []byte) {
	_ = r.ParseForm()
	if id, is := strings.CutPrefix(r.URL.Path, "/v1/subscriptions/"); is && r.Method == http.MethodDelete {
		return s.cancel(id)
	}
	if id, is := strings.CutSuffix(strings.TrimPrefix(r.URL.Path, "/v1/checkout/sessions/"), "/expire"); is {
		return s.expire(id)
	}
	if id, is := strings.CutSuffix(strings.TrimPrefix(r.URL.Path, "/v1/invoices/in_of_"), "/void"); is {
		return s.void(id)
	}
	switch r.URL.Path {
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
		product.Archived = r.Form.Get("active") == "false"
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
		Done: r.Form.Get("success_url"), Back: r.Form.Get("cancel_url"), Managed: r.Form.Get("managed_payments[enabled]") == "true",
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

// void has the invoice of the subscription id not be paid any more, which is
// refused for one that was.
func (s *Stripe) void(id string) (int, []byte) {
	for _, subs := range s.held {
		for i := range subs {
			if subs[i].ID == id && subs[i].Status == "incomplete" {
				if !s.stubborn {
					subs[i].Status, subs[i].Ended = "incomplete_expired", time.Now().Unix()
				}
				return http.StatusOK, fmt.Appendf(nil, `{"object":"invoice","id":"in_of_%s"}`, id)
			}
		}
	}
	return wrong(http.StatusBadRequest, "invoice_not_open")
}

func (s *Stripe) cancel(id string) (int, []byte) {
	for _, subs := range s.held {
		for i := range subs {
			if subs[i].ID == id && subs[i].Status != "canceled" {
				if !s.stubborn {
					subs[i].Status, subs[i].Ended = "canceled", time.Now().Unix()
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
		return map[string]any{"object": "subscription_item", "quantity": n, "current_period_end": s.PaidUntil, "price": map[string]any{"object": "price", "id": price}}
	}
	seat := SeatPrice
	if s.Price != "" {
		seat = s.Price
	}
	items := []map[string]any{item(seat, s.Seats)}
	if s.Agents > 0 || s.Price == "" {
		items = append(items, item(AgentPrice, s.Agents))
	}
	if s.Foreign {
		items = []map[string]any{{"object": "subscription_item", "quantity": 1}, item("price_foreign", 9)}
	}
	out := map[string]any{"object": "subscription", "id": s.ID, "status": s.Status, "livemode": s.Live, "cancel_at_period_end": s.AtPeriodEnd, "cancel_at": s.CancelAt, "items": map[string]any{"object": "list", "data": items}}
	if s.Status == "incomplete" {
		out["latest_invoice"] = "in_of_" + s.ID
	}
	if s.Trial {
		out["trial_start"] = 1
	}
	if s.Ended != 0 {
		out["ended_at"] = s.Ended
	}
	return out
}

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
