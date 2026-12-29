// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package stripe

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq-pro/internal/accountid/accountidtest"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq-pro/stripe/internal/stripetest"
	"github.com/agentrq/agentrq/backend/addon/servertest"
)

// offer is what GET /organizations says of making one more.
type offer struct {
	CanCreate    bool `json:"canCreate"`
	Unsubscribed *struct {
		AccountID string `json:"accountId"`
		Name      string `json:"name"`
		URL       string `json:"url"`
	} `json:"unsubscribed"`
}

func offered(t *testing.T, s *servertest.Server, person int64) (o offer) {
	t.Helper()
	status, body := s.Call(person, http.MethodGet, "/organizations", "")
	if status != http.StatusOK {
		t.Fatalf("%d %s", status, body)
	}
	must(t, json.Unmarshal([]byte(body), &o))
	return o
}

// While plans are on sale, a person has one organization of their own without
// a subscription at most. Those they were invited to are not theirs.
func TestOneOrganizationWithoutASubscription(t *testing.T) {
	pretend := stripetest.New(t)
	stripeURL = pretend.URL
	t.Cleanup(func() { stripeURL = "" })
	accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		config["authn"] = "{enabled: true, invitePeople: true}"
		s := start(t, config, true, stripetest.Key, pretend)
		comes(t, s, ada, "Ada")
		comes(t, s, bob, "Bob")
		onSale := func(state int) {
			t.Helper()
			must(t, s.DB().Exec("UPDATE addon_stripe_plans SET state = ? WHERE id = 2", state).Error)
		}
		organizationOf := func(account int64) (id int64) {
			t.Helper()
			must(t, s.DB().Table("addon_authn_members").Where("id = ?", account).Select("organization_id").Scan(&id).Error)
			return id
		}
		stands := func(account int64, status model.Status) {
			t.Helper()
			must(t, s.DB().Table("addon_stripe_subscriptions").Where("organization_id = ?", organizationOf(account)).
				Updates(map[string]any{"status": status, "plan_id": 2, "seats": 1, "synced_at": time.Now().UTC(), "stripe_account": stripetest.Account + " sandbox", "unknown_price": false}).Error)
		}
		create := func(name string) (int, string) {
			return s.Call(ada, http.MethodPost, "/organization", `{"name":"`+name+`"}`)
		}
		made := func(name string) (account int64) {
			t.Helper()
			status, body := create(name)
			var out struct {
				AccountID string `json:"accountId"`
			}
			if status != http.StatusOK {
				t.Fatalf("%s: %d %s", name, status, body)
			}
			must(t, json.Unmarshal([]byte(body), &out))
			return monoflake.IDFromBase62(out.AccountID).Int64()
		}
		owned := func() (n int64) {
			t.Helper()
			must(t, s.DB().Table("addon_authn_members").Where("user_id = ? AND (id = user_id OR founded)", ada).Count(&n).Error)
			return n
		}
		may := func(what string) {
			t.Helper()
			if o := offered(t, s, ada); !o.CanCreate || o.Unsubscribed != nil {
				t.Errorf("%s: %+v", what, o)
			}
		}
		mayNot := func(what, name string, account int64) {
			t.Helper()
			o := offered(t, s, ada)
			if o.CanCreate || o.Unsubscribed == nil || o.Unsubscribed.Name != name || o.Unsubscribed.AccountID != monoflake.ID(account).String() || o.Unsubscribed.URL != "/settings?tab=addon-stripe-billing" {
				t.Errorf("%s: %+v, %+v", what, o, o.Unsubscribed)
			}
			status, body := create("More")
			want := `{"error":{"message":"your organization \"` + name + `\" has no subscription: subscribe for it, or delete it, before you create another","code":409,"reason":"unsubscribed","url":"/settings?tab=addon-stripe-billing"}}`
			if status != http.StatusConflict || body != want {
				t.Errorf("%s: %d %s", what, status, body)
			}
		}

		// Nothing is for sale: as before.
		may("Personal, never subscribed, with nothing for sale")
		acme := made("Acme")
		may("two without one, with nothing for sale")

		// Those there are stay; only the next is refused.
		onSale(2)
		mayNot("never subscribed", "Personal", ada)
		if n := owned(); n != 2 {
			t.Errorf("%d of their own", n)
		}

		stands(acme, model.StatusActive)
		for what, c := range map[string]struct {
			status model.Status
			has    bool
		}{
			"never subscribed": {model.StatusNone, false}, "on trial": {model.StatusTrial, true}, "active": {model.StatusActive, true},
			"late, still tried": {model.StatusPastDue, true}, "given": {model.StatusFree, true}, "unpaid": {model.StatusUnpaid, false},
			"ended": {model.StatusEnded, false}, "given no more": {model.StatusFreeEnded, false},
		} {
			stands(ada, c.status)
			if c.has {
				may(what)
			} else {
				mayNot(what, "Personal", ada)
			}
		}
		// One no admin has decided on can't subscribe: it is not asked to.
		stands(ada, model.StatusActive)
		must(t, s.DB().Exec("DELETE FROM addon_stripe_subscriptions WHERE organization_id = ?", organizationOf(acme)).Error)
		may("no admin has decided on it")
		must(t, organizationMade(s.DB(), organizationOf(acme)))
		mayNot("made anew", "Acme", acme)

		// Bob is in Ada's, which has none: it is not his.
		must(t, s.DB().Exec("INSERT INTO addon_authn_members (id, created_at, organization_id, user_id, role) VALUES (3, ?, ?, ?, 2)", time.Now().UTC(), organizationOf(acme), bob).Error)
		stands(bob, model.StatusActive)
		if o := offered(t, s, bob); !o.CanCreate || o.Unsubscribed != nil {
			t.Errorf("invited to one without: %+v", o)
		}
		must(t, s.DB().Exec("DELETE FROM addon_authn_members WHERE id = 3").Error)

		// Deleting it is the other way out, from its closed account too.
		if status, body := callOn(t, s, ada, acme, http.MethodDelete, "/organization", `{"name":"Acme"}`); status != http.StatusNoContent {
			t.Fatalf("delete: %d %s", status, body)
		}
		may("the one without is deleted")

		// Of two at once one is made: the other sees it, without a
		// subscription. Both wait for Ada at the same moment.
		before := owned()
		tx := s.DB().Begin()
		must(t, tx.Error, tx.Exec("UPDATE addon_authn_organizations SET plan = plan WHERE id = ?", organizationOf(ada)).Error)
		said := make(chan int, 2)
		for _, name := range []string{"One", "Two"} {
			go func() {
				status, _ := create(name)
				said <- status
			}()
		}
		time.Sleep(300 * time.Millisecond)
		must(t, tx.Commit().Error)
		got := []int{<-said, <-said}
		slices.Sort(got)
		if !slices.Equal(got, []int{http.StatusOK, http.StatusConflict}) || owned() != before+1 {
			t.Errorf("two at once: %v, and %d more", got, owned()-before)
		}

		onSale(1)
		may("nothing is for sale any more")
	})
}

// One made while plans are on sale is without a subscription from the first
// moment, also beside a Personal one no admin has decided on: it never needs
// "no plan yet", so only one can be made.
func TestANewOrganizationBesideAnUndecidedOne(t *testing.T) {
	pretend := stripetest.New(t)
	stripeURL = pretend.URL
	t.Cleanup(func() { stripeURL = "" })
	accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		config["authn"] = "{enabled: true, invitePeople: true}"
		s := start(t, config, true, stripetest.Key, pretend)
		comes(t, s, ada, "Ada")
		must(t, s.DB().Exec("UPDATE addon_stripe_plans SET state = 2 WHERE id = 2").Error)
		// As one that was there before plans were.
		must(t, s.DB().Exec("DELETE FROM addon_stripe_subscriptions").Error)
		billing := func(account int64, status string, canSubscribe bool) {
			t.Helper()
			code, body := callOn(t, s, ada, account, http.MethodGet, "/billing", "")
			var out struct {
				Status       string `json:"status"`
				CanSubscribe bool   `json:"canSubscribe"`
			}
			must(t, json.Unmarshal([]byte(body), &out))
			if code != http.StatusOK || out.Status != status || out.CanSubscribe != canSubscribe {
				t.Errorf("billing of %d: %d %s", account, code, body)
			}
		}
		billing(ada, "undecided", false)
		if o := offered(t, s, ada); !o.CanCreate || o.Unsubscribed != nil {
			t.Fatalf("with an undecided one: %+v", o)
		}

		status, body := s.Call(ada, http.MethodPost, "/organization", `{"name":"Acme"}`)
		var made struct {
			AccountID string `json:"accountId"`
		}
		if status != http.StatusOK {
			t.Fatalf("%d %s", status, body)
		}
		must(t, json.Unmarshal([]byte(body), &made))
		acme := monoflake.IDFromBase62(made.AccountID).Int64()
		billing(acme, "none", true)

		if o := offered(t, s, ada); o.CanCreate || o.Unsubscribed == nil || o.Unsubscribed.AccountID != made.AccountID {
			t.Errorf("after one: %+v, %+v", o, o.Unsubscribed)
		}
		if status, body := s.Call(ada, http.MethodPost, "/organization", `{"name":"More"}`); status != http.StatusConflict || !strings.Contains(body, `\"Acme\" has no subscription`) {
			t.Errorf("the next: %d %s", status, body)
		}
	})
}
