// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package stripe

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq-pro/internal/accountid/accountidtest"
	"github.com/agentrq/agentrq-pro/stripe/internal/stripetest"
	"github.com/agentrq/agentrq/backend/addon/servertest"
)

// subscribes has who buy the plan for n people, and answers their customer.
func subscribes(t *testing.T, s *servertest.Server, pretend *stripetest.Stripe, who int64, n, trialDays int) string {
	t.Helper()
	if status, body := s.Call(who, http.MethodPost, "/billing/checkout", order(n, trialDays)); status != http.StatusOK {
		t.Fatalf("%d %s", status, body)
	}
	made := pretend.Checkouts()
	page := made[len(made)-1]
	pretend.Pay(page.ID)
	if status, body := s.Call(who, http.MethodPost, "/billing/refresh", ""); status != http.StatusOK {
		t.Fatalf("%d %s", status, body)
	}
	return page.Customer
}

// order is one of Pro by the month, as the page sends it from a server without
// email and terms.
func order(seats, trialDays int) string {
	return fmt.Sprintf(`{"planId":2,"period":"month","seats":%d,"seatAmount":2000,"agentAmount":100,"trialDays":%d,"planName":"Pro","addsTax":true,"agreesToRenew":true,"renewal":"I agree that the subscription starts at once and renews by itself every month, and that I pay for it each time, until I cancel.","newPrice":"You are told 30 days before it changes."}`, seats, trialDays)
}

// trialOnSale is how many days of trial the plan on sale has, whatever a new
// plan starts with.
func trialOnSale(t *testing.T, s *servertest.Server) (days int) {
	t.Helper()
	must(t, s.DB().Table("addon_stripe_plans").Select("trial_days").Where("id = 2").Scan(&days).Error)
	return days
}

// worksIn has who be a member of the organization of the account of.
func worksIn(t *testing.T, s *servertest.Server, who, of int64) {
	t.Helper()
	must(t, s.DB().Exec("INSERT INTO addon_authn_members (id, created_at, organization_id, user_id, role) SELECT 900, ?, organization_id, ?, 2 FROM addon_authn_members WHERE id = ?", time.Now(), who, of).Error)
}

// Whoever deletes their own organization pays for it no longer, can buy
// nothing for it, works in it no more, and is remembered to have had a trial.
// Who else pays is left alone.
func TestADeletedOrganizationsSubscriptionIsCancelled(t *testing.T) {
	pretend := stripetest.New(t)
	stripeURL = pretend.URL
	t.Cleanup(func() { stripeURL = "" })
	accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		had := len(pretend.Checkouts())
		s := start(t, config, true, stripetest.Key, pretend)
		comes(t, s, ada, "Ada")
		comes(t, s, bob, "Bob")
		must(t, s.DB().Exec("UPDATE addon_stripe_plans SET state = 2 WHERE id = 2").Error)
		trial := trialOnSale(t, s)
		// Ada works in Bob's too.
		worksIn(t, s, ada, bob)
		adas, bobs := subscribes(t, s, pretend, ada, 1, trial), subscribes(t, s, pretend, bob, 2, trial)
		if n := len(pretend.Checkouts()) - had; n != 2 {
			t.Fatalf("%d checkouts", n)
		}

		if status, body := s.Call(ada, http.MethodDelete, "/organization", `{"name":"Personal"}`); status != http.StatusNoContent {
			t.Fatalf("%d %s", status, body)
		}
		// Long before the next round, which is every five minutes.
		for until := time.Now().Add(20 * time.Second); pretend.Held(adas)[0].Status != "canceled"; time.Sleep(20 * time.Millisecond) {
			if time.Now().After(until) {
				t.Fatal("she still pays")
			}
		}
		hers := func() (n int64) {
			t.Helper()
			must(t, s.DB().Table("addon_stripe_subscriptions").Where("organization_id = (SELECT organization_id FROM addon_authn_members WHERE id = ?)", ada).Count(&n).Error)
			return n
		}
		for until := time.Now().Add(20 * time.Second); hers() != 0; time.Sleep(20 * time.Millisecond) {
			if time.Now().After(until) {
				t.Fatalf("its row stays: %v", statuses(t, s))
			}
		}
		// She is in no organization of her own, with nothing to buy for it: not
		// even on the Billing page, which a closed account is otherwise left.
		if status, body := s.Call(ada, http.MethodGet, "/workspaces", ""); status != http.StatusForbidden || !strings.Contains(body, `"no_account"`) {
			t.Errorf("%d %s", status, body)
		}
		if status, body := s.Call(ada, http.MethodPost, "/billing/checkout", order(1, trial)); status != http.StatusForbidden {
			t.Errorf("a new checkout for a deleted organization: %d %s", status, body)
		}
		// The person stays, and had their trial: a new organization of theirs
		// gets no second one.
		var trials int64
		must(t, s.DB().Table("addon_stripe_trials").Where("user_id = ?", ada).Count(&trials).Error)
		if trials != 1 {
			t.Errorf("that Ada had a trial is kept %d times", trials)
		}
		if got := pretend.Held(bobs)[0].Status; got == "canceled" {
			t.Errorf("Bob's subscription is %s", got)
		}
		if status, body := s.Call(bob, http.MethodGet, "/workspaces", ""); status != http.StatusOK {
			t.Errorf("Bob: %d %s", status, body)
		}

		// Out of Bob's too, and long after, she makes a new one. It starts as
		// any new one does, without a plan, and buys without a second trial.
		if status, body := s.Call(bob, http.MethodDelete, "/organization/members/"+monoflake.ID(ada).String(), ""); status != http.StatusNoContent {
			t.Fatalf("%d %s", status, body)
		}
		must(t, s.DB().Exec("UPDATE addon_authn_organizations SET deleted_at = ? WHERE deleted_at IS NOT NULL", time.Now().UTC().Add(-time.Hour)).Error)
		if status, body := s.Call(ada, http.MethodPost, "/organization", ""); status != http.StatusOK {
			t.Fatalf("%d %s", status, body)
		}
		if status, body := s.Call(ada, http.MethodGet, "/workspaces", ""); status != http.StatusForbidden || !strings.Contains(body, `"account_closed"`) {
			t.Errorf("a new organization without a plan: %d %s", status, body)
		}
		if status, body := s.Call(ada, http.MethodGet, "/billing", ""); status != http.StatusOK || !strings.Contains(body, `"trialUsed":true`) {
			t.Errorf("her new organization's billing: %d %s", status, body)
		}
		if was := pretend.Held(adas); len(was) != 1 || was[0].Status != "canceled" {
			t.Errorf("what was cancelled is %+v", was)
		}
	})
}

// Nobody has to buy a plan for the organization they are about to delete.
func TestAnOrganizationWithoutAPlanCanBeDeleted(t *testing.T) {
	pretend := stripetest.New(t)
	stripeURL = pretend.URL
	t.Cleanup(func() { stripeURL = "" })
	accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		s := start(t, config, true, stripetest.Key, pretend)
		comes(t, s, bob, "Bob")
		must(t, s.DB().Exec("UPDATE addon_stripe_plans SET state = 2 WHERE id = 2").Error)
		// Ada comes with a plan on sale, and buys none.
		comes(t, s, ada, "Ada")
		// Ada works in Bob's too.
		worksIn(t, s, ada, bob)
		if status, body := s.Call(ada, http.MethodGet, "/workspaces", ""); status != http.StatusForbidden || !strings.Contains(body, "Nothing runs in this account: it has no plan that is paid for.") {
			t.Fatalf("without a plan: %d %s", status, body)
		}
		if status, body := s.Call(ada, http.MethodDelete, "/organization", `{"name":"Personal"}`); status != http.StatusNoContent {
			t.Fatalf("%d %s", status, body)
		}
		// Asked again, as by a page left open.
		if status, body := s.Call(ada, http.MethodDelete, "/organization", `{"name":"Personal"}`); status != http.StatusForbidden || !strings.Contains(body, `"no_account"`) {
			t.Errorf("again: %d %s", status, body)
		}
	})
}
