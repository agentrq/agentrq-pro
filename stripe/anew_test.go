// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package stripe

import (
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/internal/accountid/accountidtest"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq-pro/stripe/internal/stripetest"
	"github.com/agentrq/agentrq/backend/addon/servertest"
)

// anew is Ada, who had a trial, deleted her organization while Stripe did not
// take the cancellation, and made a new one.
type anew struct {
	pretend *stripetest.Stripe
	// old and its subscription were hers, and organization is what it was for.
	old, subscription string
	organization      int64
}

// everyRound has the add-on look for what waits for Stripe every d.
func everyRound(t *testing.T, d time.Duration) {
	was := every
	every = d
	t.Cleanup(func() { every = was })
}

func eventually(t *testing.T, what string, is func() bool) {
	t.Helper()
	for until := time.Now().Add(time.Minute); !is(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(until) {
			t.Fatalf("never: %s", what)
		}
	}
}

// startsAndLooks starts a server on the database of before, and waits until its
// starting round has looked for deleted organizations. One deleted earlier
// would be looked for twice at once, by that round and as its deletion wakes
// the add-on, and the second time cancels what the first could not.
func startsAndLooks(t *testing.T, before *servertest.Server, config map[string]string, pretend *stripetest.Stripe) *servertest.Server {
	t.Helper()
	// A round looks for them, and right after deletes the records this old.
	old := model.Record{SubscriptionID: "sub_old", CreatedAt: time.Now().UTC(), EndedAt: time.Now().UTC().AddDate(-10, 0, 0)}
	must(t, before.DB().Create(&old).Error)
	s := start(t, config, true, stripetest.Key, pretend)
	eventually(t, "the starting round looks", func() bool {
		var n int64
		must(t, s.DB().Model(&old).Where("subscription_id = ?", old.SubscriptionID).Count(&n).Error)
		return n == 0
	})
	return s
}

// organizationOf is the id of the account's own organization.
func organizationOf(t *testing.T, s *servertest.Server, account int64) (id int64) {
	t.Helper()
	must(t, s.DB().Raw("SELECT organization_id FROM addon_authn_members WHERE id = ?", account).Scan(&id).Error)
	return id
}

// deletesAndMakes has Ada get there. fails has Stripe fail from then on, and
// answers what is true once it did.
func deletesAndMakes(t *testing.T, s *servertest.Server, pretend *stripetest.Stripe, fails func(a anew) (failed func() bool)) anew {
	t.Helper()
	comes(t, s, ada, "Ada")
	comes(t, s, bob, "Bob")
	must(t, s.DB().Exec("UPDATE addon_stripe_plans SET state = 2 WHERE id = 2").Error)
	worksIn(t, s, ada, bob)
	a := anew{pretend: pretend, organization: organizationOf(t, s, ada)}
	a.old = subscribes(t, s, pretend, ada, 1, trialOnSale(t, s))
	a.subscription = pretend.Held(a.old)[0].ID
	failed := fails(a)
	if status, body := s.Call(ada, http.MethodDelete, "/organization", `{"name":"Personal"}`); status != http.StatusNoContent {
		t.Fatalf("%d %s", status, body)
	}
	eventually(t, "Stripe fails to cancel", failed)
	// Every server has heard that the old one is closed.
	must(t, s.DB().Exec("UPDATE addon_authn_organizations SET deleted_at = ? WHERE deleted_at IS NOT NULL", time.Now().UTC().Add(-time.Hour)).Error)
	if status, body := s.Call(ada, http.MethodPost, "/organization", ""); status != http.StatusOK {
		t.Fatalf("%d %s", status, body)
	}
	if now := organizationOf(t, s, ada); now == a.organization || now == 0 {
		t.Fatalf("her new organization is %d, the old one %d", now, a.organization)
	}
	if n := a.rows(t, s, "addon_stripe_subscriptions"); n != 1 {
		t.Fatalf("%d rows of the old organization, before Stripe confirmed", n)
	}
	return a
}

// rows is how many rows of table the old organization has.
func (a anew) rows(t *testing.T, s *servertest.Server, table string) (n int64) {
	t.Helper()
	must(t, s.DB().Table(table).Where("organization_id = ?", a.organization).Count(&n).Error)
	return n
}

// ended waits until the old organization is forgotten, and holds it to have
// been cancelled once, with one record of it, and Ada to have had her trial.
func (a anew) ended(t *testing.T, s *servertest.Server) {
	t.Helper()
	eventually(t, "the old organization is forgotten", func() bool { return a.rows(t, s, "addon_stripe_subscriptions") == 0 })
	if got := a.pretend.Canceled(); !slices.Equal(got, []string{a.subscription}) {
		t.Errorf("cancelled %v, want %s alone, once", got, a.subscription)
	}
	if n := a.rows(t, s, "addon_stripe_records"); n != 1 {
		t.Errorf("%d records of the old subscription", n)
	}
}

// buys has Ada subscribe for her new organization, which gets no second trial,
// and answers what has to stay as it is from then on.
func (a anew) buys(t *testing.T, s *servertest.Server) (stays func(t *testing.T, s *servertest.Server)) {
	t.Helper()
	if status, body := s.Call(ada, http.MethodPost, "/billing/checkout", order(1, trialOnSale(t, s))); status == http.StatusOK {
		t.Errorf("a second trial: %d %s", status, body)
	}
	customer := subscribes(t, s, a.pretend, ada, 1, 0)
	if customer == a.old {
		t.Fatalf("both organizations are the customer %s", customer)
	}
	row := func(t *testing.T, s *servertest.Server) string {
		t.Helper()
		var r struct {
			OrganizationID             int64
			CustomerID, SubscriptionID string
			Status, PlanID             int16
		}
		must(t, s.DB().Table("addon_stripe_subscriptions").Where("organization_id = ?", organizationOf(t, s, ada)).Scan(&r).Error)
		return fmt.Sprintf("%+v", r)
	}
	held, was := a.pretend.Held(customer), row(t, s)
	if len(held) != 1 || held[0].Status != "active" || held[0].Trial || !strings.Contains(was, held[0].ID) {
		t.Fatalf("the new subscription is %+v, stored as %s", held, was)
	}
	return func(t *testing.T, s *servertest.Server) {
		t.Helper()
		if now := a.pretend.Held(customer); !reflect.DeepEqual(now, held) {
			t.Errorf("the new subscription is %+v, want %+v", now, held)
		}
		if now := row(t, s); now != was {
			t.Errorf("the new organization's row is %s, want %s", now, was)
		}
		if status, body := s.Call(ada, http.MethodGet, "/workspaces", ""); status != http.StatusOK {
			t.Errorf("in the new organization: %d %s", status, body)
		}
	}
}

// onEach runs the test on each database, against a Stripe of its own.
func onEach(t *testing.T, run func(t *testing.T, config map[string]string, pretend *stripetest.Stripe)) {
	accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		pretend := stripetest.New(t)
		stripeURL = pretend.URL
		t.Cleanup(func() { stripeURL = "" })
		run(t, config, pretend)
	})
}

// failsOnce has the first cancellation of the old subscription fail, before
// Stripe did it or, with done, after. None asks again before the next round,
// once startsAndLooks is through.
func failsOnce(done bool) func(a anew) (failed func() bool) {
	return func(a anew) func() bool {
		path := "/v1/subscriptions/" + a.subscription
		a.pretend.Break(path, http.StatusInternalServerError, done)
		return func() bool { return !a.pretend.Breaks(path) }
	}
}

// While Stripe answers nothing at all, a new organization is made. As soon as
// it does again the old subscription is cancelled, by itself.
func TestStripeIsAwayWhileANewOrganizationIsMade(t *testing.T) {
	everyRound(t, 200*time.Millisecond)
	onEach(t, func(t *testing.T, config map[string]string, pretend *stripetest.Stripe) {
		s := start(t, config, true, stripetest.Key, pretend)
		a := deletesAndMakes(t, s, pretend, func(anew) func() bool {
			pretend.Fail(http.StatusInternalServerError)
			before := pretend.Asked()
			return func() bool { return pretend.Asked() > before }
		})
		pretend.Fail(0)
		a.ended(t, s)
		stays := a.buys(t, s)
		// Some more rounds, which find nothing left to end.
		for range 3 {
			before := pretend.Asked()
			eventually(t, "the next round", func() bool {
				must(t, s.DB().Exec("UPDATE addon_stripe_subscriptions SET next_sync_at = 0").Error)
				return pretend.Asked() > before
			})
		}
		stays(t, s)
		a.ended(t, s)
	})
}

// The server stops before Stripe confirmed, and Ada pays for the new
// organization already: the next start ends the old subscription alone, also
// when it was cancelled and only the answer was lost.
func TestAStopBeforeStripeConfirmed(t *testing.T) {
	everyRound(t, time.Hour)
	for name, done := range map[string]bool{"not done": false, "the answer lost": true} {
		t.Run(name, func(t *testing.T) {
			onEach(t, func(t *testing.T, config map[string]string, pretend *stripetest.Stripe) {
				var a anew
				var stays func(t *testing.T, s *servertest.Server)
				t.Run("deleted", func(t *testing.T) {
					s := startsAndLooks(t, start(t, config, false, stripetest.Key), config, pretend)
					a = deletesAndMakes(t, s, pretend, failsOnce(done))
					stays = a.buys(t, s)
					if n := len(pretend.Canceled()); n > 0 != done || a.rows(t, s, "addon_stripe_subscriptions") != 1 {
						t.Fatalf("cancelled before the stop: %v", pretend.Canceled())
					}
				})
				t.Run("started again", func(t *testing.T) {
					s := start(t, config, true, stripetest.Key, pretend)
					a.ended(t, s)
					stays(t, s)
				})
			})
		})
	}
}

// Two servers end the old subscription at the same moment: the second one goes
// by an answer of Stripe's from before the first one did.
func TestTwoServersCancelBesideANewOrganization(t *testing.T) {
	everyRound(t, time.Hour)
	onEach(t, func(t *testing.T, config map[string]string, pretend *stripetest.Stripe) {
		s := startsAndLooks(t, start(t, config, false, stripetest.Key), config, pretend)
		startsAndLooks(t, s, config, pretend)
		a := deletesAndMakes(t, s, pretend, failsOnce(false))
		stays := a.buys(t, s)
		// No round beside this one asks Stripe anything meanwhile: that for the
		// pages of former admins would find the old one of hers.
		must(t, s.DB().Exec("DELETE FROM addon_stripe_consents").Error)
		for asked := -1; asked != pretend.Asked(); time.Sleep(500 * time.Millisecond) {
			asked = pretend.Asked()
		}
		// Whichever is woken first asks for the open pages, then for the
		// subscriptions. Before it has that answer the other one is woken, and
		// does it all.
		pretend.BeforeAnswer(func() {
			pretend.BeforeAnswer(func() {
				deleted <- struct{}{}
				for until := time.Now().Add(5 * time.Second); a.rows(t, s, "addon_stripe_subscriptions") != 0; time.Sleep(10 * time.Millisecond) {
					if time.Now().After(until) {
						t.Error("the other server did not end it")
						return
					}
				}
			})
		})
		before := pretend.Asked()
		deleted <- struct{}{}
		a.ended(t, s)
		// The first one is through too, having asked to cancel and looked again.
		eventually(t, "both are through", func() bool { return pretend.Asked() >= before+8 })
		stays(t, s)
		a.ended(t, s)
	})
}
