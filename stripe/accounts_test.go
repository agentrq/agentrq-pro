// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package stripe

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq-pro/internal/accountid/accountidtest"
	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/stripe/internal/stripetest"
	"github.com/agentrq/agentrq/backend/addon/servertest"
)

// Cleo and Dan (dana) have accounts of their own in the organization of somebody else,
// which Dan is out of again. Cleo has one in a second organization too.
const (
	cleo, cleos, cleoElsewhere = int64(7001), int64(9100), int64(9102)
	dana, dans                 = int64(7002), int64(9101)
)

// organization is the one that the founder's account id is of.
func organization(t *testing.T, s *servertest.Server, id int64) (of int64) {
	t.Helper()
	must(t, s.DB().Raw("SELECT organization_id FROM addon_authn_members WHERE id = ?", id).Scan(&of).Error)
	return of
}

// joined has Cleo in the organization of first, Dan out of it, and Cleo in that
// of second, where one is given.
func joined(t *testing.T, s *servertest.Server, first, second int64) {
	t.Helper()
	s.AddUser(cleo, "Cleo")
	s.AddUser(dana, "Dan")
	const member = "INSERT INTO addon_authn_members (id, created_at, organization_id, user_id, role) VALUES (?, ?, ?, ?, 2)"
	must(t, s.DB().Exec(member, cleos, time.Now(), organization(t, s, first), cleo).Error,
		s.DB().Exec("INSERT INTO addon_authn_frozen (id, created_at, organization_id, user_id) VALUES (?, ?, ?, ?)", dans, time.Now(), organization(t, s, first), dana).Error)
	if second != 0 {
		must(t, s.DB().Exec(member, cleoElsewhere, time.Now(), organization(t, s, second), cleo).Error)
	}
}

// Every account of an organization is closed while it has no plan, and open
// while it has one; those of another organization go by their own.
func TestEveryAccountClosesWithItsOrganization(t *testing.T) {
	pretend := stripetest.New(t)
	stripeURL = pretend.URL
	t.Cleanup(func() { stripeURL = "" })
	accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		had := len(pretend.Checkouts())
		s := start(t, config, true, stripetest.Key, pretend)
		must(t, s.DB().Exec("UPDATE addon_stripe_plans SET state = 2 WHERE id = 2").Error)
		for id, name := range map[int64]string{ada: "Ada", bob: "Bob"} {
			s.AddUser(id, name)
			s.Call(id, "GET", "/organization", "")
		}
		joined(t, s, ada, bob)
		closed := func(want ...int64) {
			t.Helper()
			got, err := limit.ClosedAccounts(t.Context())
			slices.Sort(got)
			slices.Sort(want)
			if err != nil || !slices.Equal(got, want) {
				t.Errorf("closed are %v, %v, want %v", got, err, want)
			}
		}
		closed(ada, cleos, dans, bob, cleoElsewhere)

		if status, body := s.Call(ada, "POST", "/billing/checkout", order(2, trialOnSale(t, s))); status != http.StatusOK {
			t.Fatalf("%d %s", status, body)
		}
		pretend.Pay(pretend.Checkouts()[had].ID)
		if status, body := s.Call(ada, "POST", "/billing/refresh", ""); status != http.StatusOK || !strings.Contains(body, `"closed":false`) {
			t.Fatalf("%d %s", status, body)
		}
		closed(bob, cleoElsewhere)

		// The plan is over: they close again.
		must(t, s.DB().Exec("UPDATE addon_stripe_subscriptions SET status = 7, ended_at = ? WHERE organization_id = ?", time.Now().UTC(), organization(t, s, ada)).Error)
		closed(ada, cleos, dans, bob, cleoElsewhere)
	})
}

// The deletion after a cancellation takes every account of the organization,
// that of somebody who is out of it too, and nothing the same person has in
// another.
func TestEveryAccountOfAnOrganizationIsDeleted(t *testing.T) {
	pretend := stripetest.New(t)
	stripeURL = pretend.URL
	t.Cleanup(func() { stripeURL = "" })
	accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		s := start(t, config, true, stripetest.Key, pretend)
		must(t, s.DB().Exec("UPDATE addon_stripe_plans SET state = 2 WHERE id = 2").Error)
		works(t, s, pretend, bob, "Bob")
		works(t, s, pretend, eve, "Eve")
		of := organization(t, s, bob)
		joined(t, s, bob, eve)
		now := time.Now().UTC()
		for _, account := range []int64{cleos, dans, cleoElsewhere} {
			s.AddWorkspace(account+1000, account, "Work")
			must(t, s.DB().Table("tasks").Create(map[string]any{"id": account + 2000, "user_id": account, "workspace_id": account + 1000, "title": "work", "status": "completed", "created_at": now, "updated_at": now}).Error)
		}
		kept := func(s *servertest.Server, table string, want map[int64]int64) {
			t.Helper()
			for account, n := range want {
				var got int64
				must(t, s.DB().Table(table).Where("user_id = ?", account).Count(&got).Error)
				if got != n {
					t.Errorf("%d has %d %s, want %d", account, got, table, n)
				}
			}
		}
		if status, body := s.CallAdmin("GET", "/addons/stripe/canceled/"+monoflake.ID(of).String()+"/contents", ""); status != http.StatusOK || !strings.Contains(body, `"workspaces":3,"tasks":3`) {
			t.Errorf("what would go: %d %s", status, body)
		}

		// The pages they paid on are long over, and Bob's day has come.
		must(t, s.DB().Exec("UPDATE addon_stripe_subscriptions SET payable_until = ? WHERE payable_until IS NOT NULL", now.Add(-20*24*time.Hour)).Error,
			s.DB().Exec("UPDATE addon_stripe_subscriptions SET canceled_told = 3, canceled_ended_at = ended_at, canceled_deletes_at = ?, canceled_notice_at = ?, canceled_would_delete_at = NULL WHERE organization_id = ?", now.Add(-time.Hour), 1, of).Error,
			s.DB().Exec("UPDATE addon_stripe_subscriptions SET canceled_told = 3, canceled_ended_at = ended_at, canceled_deletes_at = ?, canceled_notice_at = ? WHERE organization_id <> ? AND ended_at IS NOT NULL", now.Add(48*time.Hour), now.Add(48*time.Hour).Unix(), of).Error)
		config["smtp"] = "enabled: true\nhost: 127.0.0.1\nport: 1\nusername: u\npassword: p\n"
		deletes = "true"
		t.Cleanup(func() { deletes = "" })
		s = start(t, config, true, stripetest.Key, pretend)
		for until, told := time.Now().Add(30*time.Second), 0; told != 4; time.Sleep(10 * time.Millisecond) {
			must(t, s.DB().Raw("SELECT canceled_told FROM addon_stripe_subscriptions WHERE organization_id = ?", of).Scan(&told).Error)
			if time.Now().After(until) {
				t.Fatalf("it is not deleted: %d", told)
			}
		}
		for _, table := range []string{"tasks", "workspaces"} {
			kept(s, table, map[int64]int64{bob: 0, cleos: 0, dans: 0, eve: 1, cleoElsewhere: 1})
		}
	})
}

// everyBillingRoute is each route of the Billing page, with order as what a
// checkout buys.
func everyBillingRoute(order string) [][3]string {
	return [][3]string{
		{"GET", "/billing"}, {"POST", "/billing/refresh"}, {"GET", "/billing/payment"}, {"POST", "/billing/portal"}, {"POST", "/billing/checkout", order},
		{"POST", "/billing/quote", `{"planId":2,"period":"month","seats":1}`}, {"POST", "/billing/change", `{"planId":2,"period":"month","seats":1,"quote":{"at":"` + time.Now().UTC().Format(time.RFC3339Nano) + `"}}`},
		{"POST", "/billing/change/undo", `{}`},
	}
}

// A member has no Billing in the organization they are a member of, whatever
// they are elsewhere, with the permissions add-on or without it.
func TestAMemberHasNoBilling(t *testing.T) {
	pretend := stripetest.New(t)
	stripeURL = pretend.URL
	t.Cleanup(func() { stripeURL, authorizing = "", false })
	for name, asked := range map[string]bool{"without permissions": false, "with permissions": true} {
		t.Run(name, func(t *testing.T) {
			authorizing = asked
			accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
				s := start(t, config, true, stripetest.Key, pretend)
				must(t, s.DB().Exec("UPDATE addon_stripe_plans SET state = 2 WHERE id = 2").Error)
				comes(t, s, ada, "Ada")
				comes(t, s, bob, "Bob")
				customer := subscribes(t, s, pretend, ada, 2, trialOnSale(t, s))
				subscribes(t, s, pretend, bob, 1, trialOnSale(t, s))
				// Bob's account in Ada's organization has the membership's id.
				const hers = int64(3)
				must(t, s.DB().Exec("INSERT INTO addon_authn_members (id, created_at, organization_id, user_id, role) VALUES (?, ?, ?, ?, 2)", hers, time.Now(), organization(t, s, ada), bob).Error)
				pages := len(pretend.Checkouts())
				refused := func(says string) {
					t.Helper()
					for _, c := range everyBillingRoute(order(2, 0)) {
						status, body := callOn(t, s, bob, hers, c[0], c[1], c[2])
						if status != http.StatusForbidden || !asked && !strings.Contains(body, says) || strings.Contains(body, "Amount") || strings.Contains(body, "Pro") {
							t.Errorf("a member's %s %s: %d %s", c[0], c[1], status, body)
						}
					}
				}
				// So a refused limit sends them to an admin.
				for account, want := range map[int64]bool{hers: true, bob: false} {
					if got, err := limit.IsMember(s.DB(), account); err != nil || got != want {
						t.Errorf("is %d a member: %v, %v", account, got, err)
					}
				}
				refused("Ask an admin of your organization.")
				if status, body := s.Call(bob, "GET", "/billing", ""); status != http.StatusOK || !strings.Contains(body, `"seats":1`) {
					t.Errorf("his own: %d %s", status, body)
				}
				held := pretend.Held(customer)[0]
				held.Status, held.Ended = "canceled", time.Now().Unix()
				pretend.Hold(customer, held)
				if status, body := s.Call(ada, "POST", "/billing/refresh", ""); status != http.StatusOK || !strings.Contains(body, `"closed":true`) {
					t.Fatalf("%d %s", status, body)
				}
				// The server reads who is closed a moment later.
				eventually(t, "his account there closes", func() bool {
					_, body := callOn(t, s, bob, hers, "GET", "/workspaces", "")
					return strings.Contains(body, `"account_closed"`)
				})
				refused("Your organization has no active plan. An admin can change that.")
				if n := len(pretend.Checkouts()); n != pages {
					t.Errorf("%d pages to pay on were made", n-pages)
				}
			})
		})
	}
}
