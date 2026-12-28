// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package stripe

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/internal/accountid/accountidtest"
	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq-pro/stripe/internal/stripetest"
	"github.com/mustafaturan/monoflake"
)

// What counts for who joins is the plan once nobody else can change who is in,
// here with both add-ons: it runs out, or gets fewer seats, while the yes waits
// for that. Before the wait there was a seat, and a plan that runs.
func TestAPlanThatChangesWhileSomebodyJoins(t *testing.T) {
	pretend := stripetest.New(t)
	stripeURL = pretend.URL
	t.Cleanup(func() { stripeURL = "" })
	accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		config["authn"] = "{enabled: true, invitePeople: true}"
		s := start(t, config, true, stripetest.Key, pretend)
		comes(t, s, ada, "Ada")
		comes(t, s, bob, "Bob")
		var hers int64
		must(t, s.DB().Table("addon_authn_members").Where("id = ?", ada).Select("organization_id").Scan(&hers).Error,
			// Both pay, Ada for two, before a plan is sold and who has none is closed.
			s.DB().Exec("UPDATE addon_stripe_subscriptions SET status = ?, plan_id = 2, seats = 2, synced_at = ?", model.StatusActive, time.Now().UTC()).Error,
			s.DB().Exec("UPDATE addon_stripe_plans SET state = 2 WHERE id = 2").Error,
			s.DB().Exec("INSERT INTO addon_authn_invitations (id, created_at, expires_at, invited_by, organization_id, email, role, token_hash) SELECT 5, ?, ?, ?, ?, email, 2, 'h' FROM addon_authn_users WHERE id = ?",
				time.Now().UTC(), time.Now().UTC().Add(time.Hour), ada, hers, bob).Error)
		yes := func() (int, string) {
			return s.Call(bob, http.MethodPost, "/organization-invitations/"+monoflake.ID(5).String()+"/accept", "")
		}
		people := func() (n int64) {
			must(t, s.DB().Table("addon_authn_members").Where("organization_id = ?", hers).Count(&n).Error)
			return n
		}
		for name, set := range map[string]map[string]any{
			"it ended":                     {"status": model.StatusEnded, "seats": 0},
			"it is unpaid":                 {"status": model.StatusUnpaid},
			"Free ended":                   {"status": model.StatusFreeEnded, "plan_id": 1, "seats": 0},
			"one seat is left":             {"seats": 1},
			"a change begins":              {"changing_until": time.Now().Add(time.Minute).Unix()},
			"its price is of no plan here": {"unknown_price": true},
			"one seat is ordered":          {"status": model.StatusFree, "plan_id": 1, "seats": 0, "checkout_plan_id": 2, "checkout_seats": 1, "payable_until": time.Now().UTC().Add(time.Hour)},
		} {
			tx := s.DB().Begin()
			must(t, tx.Error, tx.Exec("UPDATE addon_authn_organizations SET plan = plan WHERE id = ?", hers).Error)
			type answer struct {
				status int
				body   string
			}
			said := make(chan answer, 1)
			go func() {
				status, body := yes()
				said <- answer{status, body}
			}()
			time.Sleep(100 * time.Millisecond) // it is at the wait by then
			must(t, tx.Table("addon_stripe_subscriptions").Where("organization_id = ?", hers).Updates(set).Error, tx.Commit().Error)
			if got := <-said; got.status != http.StatusConflict || !strings.Contains(got.body, `"reason":"notNow"`) || people() != 1 {
				t.Errorf("%s: %+v, and %d are in", name, got, people())
			}
			must(t, s.DB().Table("addon_stripe_subscriptions").Where("organization_id = ?", hers).
				Updates(map[string]any{"status": model.StatusActive, "plan_id": 2, "seats": 2, "changing_until": 0, "unknown_price": false, "checkout_plan_id": 0, "checkout_seats": 0, "payable_until": nil}).Error)
		}
		if status, body := yes(); status != http.StatusOK || people() != 2 {
			t.Errorf("a free seat: %d %s, and %d are in", status, body, people())
		}
	})
}

// While nobody can subscribe, for the terms lack their version, nobody has to:
// who has no plan is not closed, for the limits and who joins as for the server.
func TestWhereNobodyCanSubscribeNobodyIsClosed(t *testing.T) {
	pretend := stripetest.New(t)
	stripeURL = pretend.URL
	t.Cleanup(func() { stripeURL = "" })
	for name, c := range map[string]struct {
		app    string
		closed bool
	}{
		"terms of no version": {`{termsUrl: "https://agentrq.example/terms"}`, false},
		"no terms":            {"{}", true},
	} {
		t.Run(name, func(t *testing.T) {
			accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
				config["app"] = c.app
				s := start(t, config, true, stripetest.Key, pretend)
				must(t, s.DB().Exec("UPDATE addon_stripe_plans SET state = 2 WHERE id = 2").Error)
				comes(t, s, ada, "Ada")
				must(t, s.DB().Exec("UPDATE addon_stripe_subscriptions SET status = ?", model.StatusNone).Error)
				if p, err := limit.PlanOf(s.DB(), ada); err != nil || p.Closed != c.closed || !p.KeepsData {
					t.Errorf("%+v, %v", p, err)
				}
			})
		})
	}
}
