// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package stripetest is a pretend Stripe for the tests: it answers what a test
// has it hold, late or not at all, and signs webhooks.
package stripetest

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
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
	}
)

// New is a Stripe with nobody in it, until t ends.
func New(t testing.TB) *Stripe {
	s := &Stripe{held: map[string][]Subscription{}}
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

// ServeHTTP answers the list of a customer's subscriptions.
func (s *Stripe) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	status, body := s.answer(r)
	s.mu.Lock()
	before := s.before
	s.before = nil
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
	wrong := func(status int, code string) (int, []byte) {
		return status, fmt.Appendf(nil, `{"error":{"type":"invalid_request_error","code":%q,"message":"Invalid API Key provided: %s"}}`, code, Key)
	}
	subs, there := s.held[r.URL.Query().Get("customer")]
	switch {
	case s.status != 0:
		return wrong(s.status, "pretend_failure")
	case r.Header.Get("Authorization") != "Bearer "+Key, r.URL.Path != "/v1/subscriptions", r.URL.Query().Get("status") != "all":
		return wrong(http.StatusBadRequest, "not_pretended")
	case !there:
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

func (s Subscription) json() map[string]any {
	item := func(price string, n int64) map[string]any {
		return map[string]any{"object": "subscription_item", "quantity": n, "price": map[string]any{"object": "price", "id": price}}
	}
	items := []map[string]any{item(SeatPrice, s.Seats), item(AgentPrice, s.Agents)}
	if s.Foreign {
		items = []map[string]any{{"object": "subscription_item", "quantity": 1}, item("price_foreign", 9)}
	}
	out := map[string]any{"object": "subscription", "id": s.ID, "status": s.Status, "livemode": s.Live, "items": map[string]any{"object": "list", "data": items}}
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
