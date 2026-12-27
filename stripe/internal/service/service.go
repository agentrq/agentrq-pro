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
	"time"

	"github.com/stripe/stripe-go/v87"
)

const (
	// patience is how long one request to Stripe may take, and retries how
	// often it is sent again.
	patience, retries = 10 * time.Second, 2
	// most is how many of a customer's subscriptions are read, the newest.
	most = 100
	// metadataKey names, on a price, what is bought with it: seats or
	// agents. The setup script writes it.
	metadataKey          = "agentrq"
	itemSeats, itemAgent = "seats", "agents"
)

type (
	// Params are what New makes a Service from.
	Params struct {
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
		// Subscription is the subscription of the customer that counts: one
		// that runs before one that ended, and the newest of those.
		// ErrNoAnswer when Stripe did not say so clearly.
		Subscription(ctx context.Context, customerID string) (Subscription, error)
		// Customer is whose event a webhook tells of, once its signature is
		// checked; "" for one that is about no customer. ErrForged for one
		// that Stripe did not sign, or that is not of this key's mode.
		Customer(body []byte, signature string) (string, error)
	}

	service struct {
		client *stripe.Client
		secret string
		live   bool
	}
)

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
		client: stripe.NewClient(p.Key, stripe.WithBackends(stripe.NewBackendsWithConfig(config))),
		secret: p.WebhookSecret, live: live,
	}, nil
}

func (s *service) Subscription(ctx context.Context, customerID string) (Subscription, error) {
	params := &stripe.SubscriptionListParams{Customer: stripe.String(customerID), Status: stripe.String("all")}
	params.Limit = stripe.Int64(most)
	var best *stripe.Subscription
	trial, read := false, 0
	for sub, err := range s.client.V1Subscriptions.List(ctx, params).All(ctx) {
		if err != nil {
			return Subscription{}, noAnswer(err)
		}
		if sub.Livemode != s.live {
			return Subscription{}, fmt.Errorf("%w: a subscription of the other mode", ErrNoAnswer)
		}
		if sub.TrialStart > 0 {
			trial = true
		}
		// The newest comes first, so the first of the best rank stays.
		if best == nil || rank(sub.Status) > rank(best.Status) {
			best = sub
		}
		if read++; read == most {
			break
		}
	}
	if best == nil {
		return Subscription{}, nil
	}
	return subscription(best, trial)
}

// rank orders a customer's subscriptions by what they say: one that runs,
// then one that ended, then one whose first payment never came.
func rank(s stripe.SubscriptionStatus) int {
	switch s {
	case stripe.SubscriptionStatusIncomplete, stripe.SubscriptionStatusIncompleteExpired:
		return 0
	case stripe.SubscriptionStatusCanceled:
		return 1
	case stripe.SubscriptionStatusUnpaid, stripe.SubscriptionStatusPaused:
		return 2
	}
	// One that this release does not know too: it is no clear answer.
	return 3
}

// subscription is what sub says, and ErrNoAnswer when that is not clear.
func subscription(sub *stripe.Subscription, trial bool) (Subscription, error) {
	out := Subscription{ID: sub.ID, TrialUsed: trial}
	switch sub.Status {
	case stripe.SubscriptionStatusIncomplete, stripe.SubscriptionStatusIncompleteExpired:
		return Subscription{TrialUsed: trial}, nil
	case stripe.SubscriptionStatusTrialing:
		out.Status = StatusTrialing
	case stripe.SubscriptionStatusActive:
		out.Status = StatusActive
	case stripe.SubscriptionStatusPastDue:
		out.Status = StatusPastDue
	case stripe.SubscriptionStatusUnpaid, stripe.SubscriptionStatusPaused:
		out.Status = StatusUnpaid
	case stripe.SubscriptionStatusCanceled:
		if sub.EndedAt <= 0 {
			return Subscription{}, fmt.Errorf("%w: a subscription ended at no time", ErrNoAnswer)
		}
		out.Status, out.EndedAt = StatusEnded, time.Unix(sub.EndedAt, 0).UTC()
	default:
		return Subscription{}, fmt.Errorf("%w: a subscription with the status %q", ErrNoAnswer, sub.Status)
	}
	if sub.Items != nil {
		for _, item := range sub.Items.Data {
			if item.Price == nil {
				continue
			}
			switch item.Price.Metadata[metadataKey] {
			case itemSeats:
				out.Seats += item.Quantity
			case itemAgent:
				out.ExtraAgents += item.Quantity
			}
		}
	}
	if out.Seats < 1 {
		return Subscription{}, fmt.Errorf("%w: a subscription with no price of AgentRQ's", ErrNoAnswer)
	}
	return out, nil
}

// noAnswer is ErrNoAnswer with what may be said of why.
func noAnswer(err error) error {
	var said *stripe.Error
	if errors.As(err, &said) {
		return fmt.Errorf("%w: status %d, type %s, code %s, request %s", ErrNoAnswer, said.HTTPStatusCode, said.Type, said.Code, said.RequestID)
	}
	if errors.Is(err, context.Canceled) {
		return fmt.Errorf("%w: %w", ErrNoAnswer, context.Canceled)
	}
	return fmt.Errorf("%w: it could not be reached", ErrNoAnswer)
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
