// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package model

import (
	"testing"

	"github.com/agentrq/agentrq-pro/internal/accountid/accountidtest"
)

// No column names an account, so nothing here moves when root's id does.
func TestEveryAccountColumnMoves(t *testing.T) {
	for _, problem := range accountidtest.Problems([]any{&Subscription{}, &Start{}}, accountidtest.Columns{
		Others: map[string]string{
			"addon_stripe_subscriptions.organization_id": "an organization",
			"addon_stripe_subscriptions.customer_id":     "Stripe's",
			"addon_stripe_subscriptions.subscription_id": "Stripe's",
			"addon_stripe_subscriptions.seats":           "a number of people",
			"addon_stripe_subscriptions.extra_agents":    "a number of agents",
			"addon_stripe_subscriptions.next_sync_at":    "a time",
			"addon_stripe_subscriptions.readings":        "a counter",
			"addon_stripe_starts.id":                     "always 1",
		},
	}) {
		t.Error(problem)
	}
}
