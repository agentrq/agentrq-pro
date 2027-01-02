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
	for _, problem := range accountidtest.Problems([]any{&Subscription{}, &Plan{}, &Product{}, &Price{}, &Record{}, &Trial{}, &Consent{}, &Notice{}, &Lead{}, &LeadTold{}, &LeadAlert{}, &Unsubscribe{}, &MailKey{}, &MailPerson{}}, accountidtest.Columns{
		Accounts: []string{"addon_stripe_subscriptions.checkout_user_id", "addon_stripe_trials.user_id", "addon_stripe_consents.user_id", "addon_stripe_leads.contacted_user_id", "addon_stripe_mail_people.user_id"},
		Unique:   []string{"addon_stripe_trials.user_id", "addon_stripe_mail_people.user_id"},
		Others: map[string]string{
			"addon_stripe_leads.organization_id":            "an organization",
			"addon_stripe_leads.contacted_admin_id":         "an admin of the server, who is no account",
			"addon_stripe_leads.done_admin_id":              "an admin of the server, who is no account",
			"addon_stripe_leads.revision":                   "a counter",
			"addon_stripe_leads.note":                       "an admin's words",
			"addon_stripe_lead_tolds.organization_id":       "an organization",
			"addon_stripe_lead_alerts.id":                   "its one row's",
			"addon_stripe_mail_keys.id":                     "its one row's",
			"addon_stripe_lead_alerts.next_at":              "a time",
			"addon_stripe_lead_alerts.seen_at":              "a time",
			"addon_stripe_mail_people.contacted_admin_id":   "an admin of the server, who is no account",
			"addon_stripe_unsubscribes.hash":                "a hash of an address",
			"addon_stripe_mail_keys.secret":                 "a key",
			"addon_stripe_subscriptions.organization_id":    "an organization",
			"addon_stripe_subscriptions.stripe_account":     "Stripe's",
			"addon_stripe_prices.stripe_account":            "Stripe's",
			"addon_stripe_subscriptions.customer_id":        "Stripe's",
			"addon_stripe_subscriptions.subscription_id":    "Stripe's",
			"addon_stripe_subscriptions.seats":              "a number of people",
			"addon_stripe_subscriptions.extra_agents":       "a number of agents",
			"addon_stripe_subscriptions.next_sync_at":       "a time",
			"addon_stripe_subscriptions.readings":           "a counter",
			"addon_stripe_subscriptions.price_id":           "Stripe's",
			"addon_stripe_subscriptions.plan_id":            "a plan",
			"addon_stripe_subscriptions.agent_price_id":     "Stripe's",
			"addon_stripe_subscriptions.next_price_id":      "Stripe's",
			"addon_stripe_subscriptions.next_plan_id":       "a plan",
			"addon_stripe_subscriptions.next_seats":         "a number of people",
			"addon_stripe_subscriptions.next_extra_agents":  "a number of agents",
			"addon_stripe_subscriptions.changing_until":     "a time",
			"addon_stripe_subscriptions.checkout_plan_id":   "a plan",
			"addon_stripe_subscriptions.checkout_seats":     "a number of people",
			"addon_stripe_subscriptions.free_notice_at":     "a time",
			"addon_stripe_subscriptions.canceled_notice_at": "a time",
			"addon_stripe_consents.refunds":                 "words that were shown",
			"addon_stripe_consents.renewal":                 "words that were shown",
			"addon_stripe_consents.new_price":               "words that were shown",
			"addon_stripe_consents.reminders":               "words that were shown",
			"addon_stripe_consents.reminders_shown":         "words that were shown",
			"addon_stripe_records.organization_id":          "an organization",
			"addon_stripe_records.stripe_account":           "Stripe's",
			"addon_stripe_records.customer_id":              "Stripe's",
			"addon_stripe_records.subscription_id":          "Stripe's",
			"addon_stripe_records.plan_id":                  "a plan",
			"addon_stripe_records.plan_name":                "the plan's",
			"addon_stripe_records.price_id":                 "Stripe's",
			"addon_stripe_consents.organization_id":         "an organization",
			"addon_stripe_consents.checkout_id":             "Stripe's",
			"addon_stripe_consents.plan_id":                 "a plan",
			"addon_stripe_consents.plan_name":               "the plan's",
			"addon_stripe_consents.terms_url":               "an address",
			"addon_stripe_consents.terms_version":           "which terms",
			"addon_stripe_consents.seats":                   "a number of people",
			"addon_stripe_consents.seat_amount":             "a price",
			"addon_stripe_consents.agent_amount":            "a price",
			"addon_stripe_notices.organization_id":          "an organization",
			"addon_stripe_notices.claimed_until":            "a time",
			"addon_stripe_plans.id":                         "a plan",
			"addon_stripe_plans.agents_included":            "a number of agents",
			"addon_stripe_plans.name":                       "the plan's",
			"addon_stripe_plans.description":                "the plan's",
			"addon_stripe_plans.agents_most":                "a number of agents",
			"addon_stripe_plans.seat_month":                 "a price",
			"addon_stripe_plans.seat_year":                  "a price",
			"addon_stripe_plans.agent_month":                "a price",
			"addon_stripe_plans.agent_year":                 "a price",
			"addon_stripe_plans.revision":                   "a counter",
			"addon_stripe_plans.seen_at":                    "a time",
			"addon_stripe_plans.away_since":                 "a time",
			"addon_stripe_plans.away_at":                    "a time",
			"addon_stripe_products.id":                      "a product's in Stripe",
			"addon_stripe_products.stripe_account":          "Stripe's",
			"addon_stripe_products.plan_id":                 "a plan",
			"addon_stripe_prices.id":                        "Stripe's",
			"addon_stripe_prices.plan_id":                   "a plan",
			"addon_stripe_prices.amount":                    "a price",
			"addon_stripe_prices.agent_amount":              "a price",
		},
	}) {
		t.Error(problem)
	}
}

// Its table is the server's, which this add-on only reads.
func TestTelemetry(t *testing.T) {
	if got := (Telemetry{}).TableName(); got != "telemetries" {
		t.Errorf("it reads %s", got)
	}
}
