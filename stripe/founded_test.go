// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package stripe

import (
	"net/http"
	"regexp"
	"testing"
	"time"

	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq-pro/internal/accountid/accountidtest"
	"github.com/agentrq/agentrq-pro/stripe/internal/stripetest"
)

// Whoever founded an organization cancels its subscription wherever they work
// now, also as a member alone and with the permissions add-on. Nobody else does,
// not even another admin of it, and to them it is not there.
func TestAFounderCancelsFromAnywhere(t *testing.T) {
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
				subscribes(t, s, pretend, ada, 1, trialOnSale(t, s))
				customer := subscribes(t, s, pretend, bob, 2, trialOnSale(t, s))
				const member = "INSERT INTO addon_authn_members (id, created_at, organization_id, user_id, role) VALUES (?, ?, ?, ?, ?)"
				const bobsAtAdas, adasAtBobs = int64(3), int64(4)
				must(t, s.DB().Exec(member, bobsAtAdas, time.Now(), organization(t, s, ada), bob, 2).Error, s.DB().Exec(member, adasAtBobs, time.Now(), organization(t, s, bob), ada, 1).Error)
				bobs := monoflake.ID(organization(t, s, bob)).String()

				status, body := callOn(t, s, bob, bobsAtAdas, "GET", "/billing/founded", "")
				found := regexp.MustCompile(`^{"subscriptions":\[{"organizationId":"` + bobs + `","name":"[^"]+","standing":"runs","trial":true,"until":("[^"]+")}\]}$`).FindStringSubmatch(body)
				if status != http.StatusOK || found == nil {
					t.Fatalf("what he founded: %d %s", status, body)
				}
				path, until := "/billing/founded/"+bobs+"/cancel", `{"until":`+found[1]+`}`
				for _, account := range []int64{ada, adasAtBobs} {
					if status, body := callOn(t, s, ada, account, "POST", path, until); status != http.StatusNotFound {
						t.Errorf("Ada cancels Bob's: %d %s", status, body)
					}
				}
				if pretend.Held(customer)[0].AtPeriodEnd {
					t.Fatal("somebody else cancelled it")
				}
				for range 2 {
					if status, body := callOn(t, s, bob, bobsAtAdas, "POST", path, until); status != http.StatusOK || body != until {
						t.Errorf("Bob cancels: %d %s, want %s", status, body, until)
					}
				}
				if is := pretend.Held(customer)[0]; !is.AtPeriodEnd || is.Status != "trialing" {
					t.Errorf("%+v", is)
				}
			})
		})
	}
}
