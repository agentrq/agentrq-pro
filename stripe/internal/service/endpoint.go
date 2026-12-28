// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package service

import (
	"context"
	"slices"

	"github.com/stripe/stripe-go/v87"
)

// Endpoint is an address that Stripe sends webhooks to. It says which secret
// they are signed with only when it is made.
type Endpoint struct{ ID, URL string }

// events are what a customer's plan changes with. Whatever one says, the
// subscriptions are read anew.
var events = []stripe.EventType{
	stripe.EventTypeCheckoutSessionCompleted,
	stripe.EventTypeCustomerDeleted,
	stripe.EventTypeCustomerSubscriptionCreated, stripe.EventTypeCustomerSubscriptionUpdated, stripe.EventTypeCustomerSubscriptionDeleted,
	stripe.EventTypeCustomerSubscriptionPaused, stripe.EventTypeCustomerSubscriptionResumed,
	stripe.EventTypeCustomerSubscriptionPendingUpdateApplied, stripe.EventTypeCustomerSubscriptionPendingUpdateExpired,
	stripe.EventTypeSubscriptionScheduleCreated, stripe.EventTypeSubscriptionScheduleUpdated, stripe.EventTypeSubscriptionScheduleReleased,
	stripe.EventTypeSubscriptionScheduleCanceled, stripe.EventTypeSubscriptionScheduleCompleted, stripe.EventTypeSubscriptionScheduleAborted,
}

func enabled() []*string {
	out := make([]*string, len(events))
	for i, e := range events {
		out[i] = stripe.String(string(e))
	}
	return out
}

func (s *service) Endpoints(ctx context.Context, url string) ([]Endpoint, error) {
	if err := s.own(ctx); err != nil {
		return nil, err
	}
	params := &stripe.WebhookEndpointListParams{}
	params.Limit = stripe.Int64(page)
	var out []Endpoint
	for e, err := range s.client.V1WebhookEndpoints.List(ctx, params).All(ctx) {
		if err != nil {
			return nil, refused(err)
		}
		if e.URL == url {
			out = append(out, Endpoint{ID: e.ID, URL: e.URL})
		}
	}
	return slices.Clip(out), nil
}

func (s *service) CreateEndpoint(ctx context.Context, url string) (Endpoint, string, error) {
	if err := s.own(ctx); err != nil {
		return Endpoint{}, "", err
	}
	made, err := s.client.V1WebhookEndpoints.Create(ctx, &stripe.WebhookEndpointCreateParams{
		URL: stripe.String(url), EnabledEvents: enabled(), APIVersion: stripe.String(stripe.APIVersion), Description: stripe.String("AgentRQ"),
	})
	if err != nil {
		return Endpoint{}, "", refused(err)
	}
	return Endpoint{ID: made.ID, URL: made.URL}, made.Secret, nil
}

func (s *service) SaveEndpoint(ctx context.Context, id string) error {
	_, err := s.client.V1WebhookEndpoints.Update(ctx, id, &stripe.WebhookEndpointUpdateParams{EnabledEvents: enabled(), Disabled: stripe.Bool(false)})
	return refused(err)
}

func (s *service) DeleteEndpoint(ctx context.Context, id string) error {
	_, err := s.client.V1WebhookEndpoints.Delete(ctx, id, nil)
	return refused(err)
}
