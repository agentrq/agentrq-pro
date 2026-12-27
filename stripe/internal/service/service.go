// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package service asks Stripe. Its types are its own: nobody else sees
// Stripe's.
package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/stripe/stripe-go/v87"
)

const (
	// patience is how long one request to Stripe may take, and retries how
	// often it is sent again.
	patience, retries = 10 * time.Second, 2
	// page is how many subscriptions are read at once. A customer with more
	// than most is no clear answer.
	page, most = 100, 1000
)

type (
	// Params are what New makes a Service from.
	Params struct {
		// Account is the id of the account that Key is of.
		Account string
		// Key is the secret key, and WebhookSecret what webhooks are signed
		// with. Neither is ever part of an error.
		Key, WebhookSecret string
		// AllowLive allows a live key.
		AllowLive bool
		// URL is another address than Stripe's, for a test.
		URL string
	}

	// Service asks Stripe.
	Service interface {
		// Account names the account that is asked, and whether it is live: a
		// customer or a price of one is not known to another.
		Account() string
		// Subscriptions are the customer's, the newest first, also those that
		// ended. ErrNoAnswer when Stripe did not say, and ErrAway when it
		// could not be asked at all.
		Subscriptions(ctx context.Context, customerID string) ([]Subscription, error)
		// Customer is whose event a webhook tells of, once its signature is
		// checked; "" for one that is about no customer. ErrForged for one
		// that Stripe did not sign, or that is not of this key's mode.
		Customer(body []byte, signature string) (string, error)
		// SaveProduct has Stripe hold p, new or as it is now, and can be done
		// again. ArchiveProduct has nobody buy it any more.
		SaveProduct(ctx context.Context, p Product) error
		ArchiveProduct(ctx context.Context, id string) error
		// Price is Stripe's id of p. It is made if it is not there; the same p
		// is the same price, however often and whenever it is asked for.
		Price(ctx context.Context, p Price) (string, error)
		// CreateCustomer makes one, and is Stripe's id of it.
		CreateCustomer(ctx context.Context, c Customer) (string, error)
		// CreateCheckout makes a page of Stripe's to subscribe on. It is
		// ErrGone for a customer that was deleted in Stripe, as Portal is.
		CreateCheckout(ctx context.Context, c Checkout) (CheckoutPage, error)
		// EndCheckouts has nobody pay on the customer's pages any more that
		// were made before the page before, or on any with "". One that is
		// paid already is in Subscriptions from then on. It is ErrReplaced if
		// before is not the newest, or cannot be paid any more itself.
		EndCheckouts(ctx context.Context, customerID, before string) error
		// Drop has the invoice not be paid any more. It does nothing to one that
		// is paid.
		Drop(ctx context.Context, invoiceID string) error
		// Cancel ends a subscription at once, and pays nothing back.
		Cancel(ctx context.Context, subscriptionID string) error
		// Portal is the address of Stripe's page for the customer's card,
		// invoices and cancelling.
		Portal(ctx context.Context, customerID, returnURL string) (string, error)
	}

	service struct {
		client  *stripe.Client
		account string
		secret  string
		live    bool
		id      string      // the account's in Stripe
		owned   atomic.Bool // the key is of it
	}
)

const sandbox = " sandbox"

// CheckKey is whether key may be used: a sandbox's, or a live one if allowed.
func CheckKey(key string, allowLive bool) (live bool, _ error) {
	switch {
	case key == "":
		return false, ErrNoKey
	case strings.HasPrefix(key, "sk_test_"), strings.HasPrefix(key, "rk_test_"):
		return false, nil
	case !strings.HasPrefix(key, "sk_live_") && !strings.HasPrefix(key, "rk_live_"):
		return false, ErrNotAKey
	case !allowLive:
		return true, ErrLiveKey
	}
	return true, nil
}

// New is a Service on p, or why its key may not be used.
func New(p Params) (Service, error) {
	live, err := CheckKey(p.Key, p.AllowLive)
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(p.Account, "acct_") {
		return nil, ErrNoAccount
	}
	account := p.Account + sandbox
	if live {
		account = p.Account + " live"
	}
	config := &stripe.BackendConfig{
		HTTPClient:        &http.Client{Timeout: patience},
		MaxNetworkRetries: stripe.Int64(retries),
		EnableTelemetry:   stripe.Bool(false),
		// Stripe's error texts can hold a part of the key.
		LeveledLogger: &stripe.LeveledLogger{Level: stripe.LevelNull},
	}
	if p.URL != "" {
		config.URL = stripe.String(p.URL)
	}
	return &service{
		client:  stripe.NewClient(p.Key, stripe.WithBackends(stripe.NewBackendsWithConfig(config))),
		account: account, secret: p.WebhookSecret, live: live, id: p.Account,
	}, nil
}

// Sandbox is whether account, as Account names it, is one where nobody pays.
func Sandbox(account string) bool { return strings.HasSuffix(account, sandbox) }

func (s *service) Account() string { return s.account }

// own refuses a key of another account than the one that is set. It is asked
// before the first thing is made in Stripe, and before anybody is taken for
// gone there.
func (s *service) own(ctx context.Context) error {
	if s.owned.Load() {
		return nil
	}
	is, err := s.client.V1Accounts.Retrieve(ctx, nil)
	if err != nil {
		return refused(err)
	}
	if is.ID != s.id {
		return ErrOtherAccount
	}
	s.owned.Store(true)
	return nil
}

// gone is ErrGone for a customer that Stripe does not know, or why that says
// nothing.
func (s *service) gone(ctx context.Context) error {
	if err := s.own(ctx); err != nil {
		return err
	}
	return ErrGone
}

func (s *service) Subscriptions(ctx context.Context, customerID string) ([]Subscription, error) {
	params := &stripe.SubscriptionListParams{Customer: stripe.String(customerID), Status: stripe.String("all")}
	params.Limit = stripe.Int64(page)
	var out []Subscription
	for sub, err := range s.client.V1Subscriptions.List(ctx, params).All(ctx) {
		if is(err, stripe.ErrorCodeResourceMissing) {
			return nil, s.gone(ctx)
		}
		if err != nil {
			return nil, noAnswer(err)
		}
		if sub.Livemode != s.live {
			return nil, fmt.Errorf("%w: a subscription of the other mode", ErrNoAnswer)
		}
		if len(out) == most {
			return nil, fmt.Errorf("%w: a customer with more than %d subscriptions", ErrNoAnswer, most)
		}
		out = append(out, subscription(sub))
	}
	return out, nil
}

// statuses are Stripe's that this release knows.
var statuses = map[stripe.SubscriptionStatus]Status{
	stripe.SubscriptionStatusIncomplete:        StatusNotBegun,
	stripe.SubscriptionStatusIncompleteExpired: StatusNotBegun,
	stripe.SubscriptionStatusTrialing:          StatusTrialing,
	stripe.SubscriptionStatusActive:            StatusActive,
	stripe.SubscriptionStatusPastDue:           StatusPastDue,
	stripe.SubscriptionStatusUnpaid:            StatusUnpaid,
	stripe.SubscriptionStatusPaused:            StatusUnpaid,
	stripe.SubscriptionStatusCanceled:          StatusEnded,
}

func subscription(sub *stripe.Subscription) Subscription {
	out := Subscription{
		ID: sub.ID, Status: statuses[sub.Status], Trial: sub.TrialStart > 0, EndedAt: unix(sub.EndedAt),
		Over:   sub.Status == stripe.SubscriptionStatusCanceled || sub.Status == stripe.SubscriptionStatusIncompleteExpired,
		EndsAt: unix(sub.CancelAt),
	}
	if sub.Status == stripe.SubscriptionStatusIncomplete && sub.LatestInvoice != nil {
		out.InvoiceID = sub.LatestInvoice.ID
	}
	if sub.Items != nil {
		for _, item := range sub.Items.Data {
			paid := Item{Quantity: item.Quantity}
			// They all end together: one subscription is by the month or year.
			out.PaidUntil = unix(item.CurrentPeriodEnd)
			if item.Price != nil {
				paid.PriceID = item.Price.ID
			}
			out.Items = append(out.Items, paid)
		}
	}
	if sub.CancelAtPeriodEnd && out.EndsAt.IsZero() {
		out.EndsAt = out.PaidUntil
	}
	return out
}

// noAnswer is ErrNoAnswer, or ErrAway, with what may be said of why.
func noAnswer(err error) error {
	var said *stripe.Error
	if errors.As(err, &said) {
		why := ErrNoAnswer
		switch code := said.HTTPStatusCode; {
		case code == http.StatusUnauthorized, code == http.StatusForbidden, code == http.StatusTooManyRequests, code >= http.StatusInternalServerError:
			why = ErrAway
		}
		return fmt.Errorf("%w: status %d, type %s, code %s, request %s", why, said.HTTPStatusCode, said.Type, said.Code, said.RequestID)
	}
	if errors.Is(err, context.Canceled) {
		return fmt.Errorf("%w: %w", ErrAway, context.Canceled)
	}
	return fmt.Errorf("%w: no connection", ErrAway)
}

func (s *service) Customer(body []byte, signature string) (string, error) {
	// Only the customer is read, which every version of the API writes alike.
	event, err := s.client.ConstructEvent(body, signature, s.secret, stripe.WithIgnoreAPIVersionMismatch())
	if err != nil || event.Livemode != s.live {
		return "", ErrForged
	}
	if event.Data == nil {
		return "", nil
	}
	var about struct {
		ID, Object string
		Customer   json.RawMessage
	}
	if json.Unmarshal(event.Data.Raw, &about) != nil {
		return "", nil
	}
	if about.Object == "customer" {
		return about.ID, nil
	}
	var id string
	if json.Unmarshal(about.Customer, &id) == nil {
		return id, nil
	}
	var whole struct{ ID string }
	_ = json.Unmarshal(about.Customer, &whole)
	return whole.ID, nil
}
