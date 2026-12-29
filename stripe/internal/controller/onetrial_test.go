// Copyright 2026 Contextual, Inc.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
// Required Notice: Copyright 2026 Contextual, Inc. (https://agentrq.com)

package controller

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/agentrq/agentrq-pro/internal/columns/columnstest"
	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq/backend/addon/addontest"
)

// twoOfAda are a world with two organizations that ada is an admin of, on
// SQLite and on Postgres where AGENTRQ_TEST_POSTGRES_DSN names one, and who
// she is in the second.
func twoOfAda(t *testing.T, name string, run func(t *testing.T, w *world, second entity.Buyer)) {
	two := func(t *testing.T, w *world) {
		must(t, w.firstPlans(ctx))
		w.organizations(t, 1, 2)
		w.member(t, 1, ada.UserID, 1)
		w.member(t, 2, ada.UserID, 1)
		must(t, OrganizationMade(ctx, w.repo, 1, now), OrganizationMade(ctx, w.repo, 2, now), w.change(t, entity.PlanPro, onSale))
		run(t, w, entity.Buyer{UserID: ada.UserID, AccountID: 2*100 + ada.UserID, Email: ada.Email})
	}
	t.Run(name+" on sqlite", func(t *testing.T) { two(t, start(t)) })
	t.Run(name+" on postgres", func(t *testing.T) {
		dsn := os.Getenv("AGENTRQ_TEST_POSTGRES_DSN")
		if dsn == "" {
			t.Skip("AGENTRQ_TEST_POSTGRES_DSN is not set")
		}
		admin, err := columnstest.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Discard})
		must(t, err)
		database := fmt.Sprintf("stripe_trial_%d", time.Now().UnixNano())
		must(t, admin.Exec("CREATE DATABASE "+database).Error)
		t.Cleanup(func() {
			admin.Exec("DROP DATABASE " + database + " WITH (FORCE)")
			conns, _ := admin.DB()
			_ = conns.Close()
		})
		server, err := columnstest.Open(postgres.Open(dsn+" dbname="+database), &gorm.Config{Logger: logger.Discard})
		must(t, err)
		must(t, addontest.Migrate(server))
		conns, err := server.DB()
		must(t, err)
		must(t, conns.Close())
		two(t, startOn(t, postgres.Open(dsn+" dbname="+database)))
	})
}

// orderFrom is what who sends from the page as it shows their organization.
func (w *world) orderFrom(t *testing.T, who entity.Buyer) entity.Order {
	t.Helper()
	b, err := w.Billing(ctx, who)
	must(t, err)
	o := monthly
	for _, p := range b.Offers {
		if p.ID == o.PlanID {
			o.PlanName, o.SeatAmount, o.AgentAmount, o.TrialDays = p.Name, p.Price(entity.ItemSeat, o.Period), p.Price(entity.ItemAgent, o.Period), b.Trial(p)
		}
	}
	o.Promises = entity.PromisesOf(o.Period, o.TrialDays, b.Reminds)
	o.Seats, o.AddsTax, o.Terms, o.Refunds, o.AgreesToRenew, o.Renewal = max(o.Seats, b.People), b.AddsTax, b.Terms, entity.ToldWith(b.Terms), true, entity.Renewal(o.Period)
	return o
}

// paid pays the newest page.
func (w *world) paid(t *testing.T) {
	t.Helper()
	pages := w.stripe.Checkouts()
	if c := pages[len(pages)-1]; !w.stripe.Pay(c.ID) {
		t.Fatalf("%+v cannot be paid", c)
	}
}

// offered is whether who is offered a trial, and checks that the page says why
// not.
func (w *world) offered(t *testing.T, who entity.Buyer) bool {
	t.Helper()
	b, err := w.Billing(ctx, who)
	must(t, err)
	if b.TrialElsewhere != b.TrialUsed || !b.CanSubscribe() {
		t.Errorf("used %v, elsewhere %v, can subscribe %v", b.TrialUsed, b.TrialElsewhere, b.CanSubscribe())
	}
	return !b.TrialUsed
}

func TestOneTrialAtATime(t *testing.T) {
	// One after the other: while the first page is open, and once it is paid.
	twoOfAda(t, "one after the other", func(t *testing.T, w *world, second entity.Buyer) {
		stale := w.orderFrom(t, second)
		_, err := w.Checkout(ctx, ada, w.orderFrom(t, ada))
		must(t, err)
		// Their own open page takes nothing from the organization it is for.
		if b, err := w.Billing(ctx, ada); err != nil || b.TrialUsed {
			t.Errorf("the first: %+v, %v", b, err)
		}
		if w.offered(t, second) {
			t.Error("a trial is offered beside an open page")
		}
		if _, err := w.Checkout(ctx, second, stale); !errors.Is(err, entity.ErrAmount) {
			t.Errorf("from the page as it was: %v", err)
		}
		w.paid(t)
		// Whether they had one cannot be told, as it is read or as it is
		// stored, or they cannot be held: nothing is stored.
		for _, at := range []struct {
			fails  string
			spares int
		}{{"HasTrial", 0}, {"HasTrial", 1}, {"HoldPerson", 0}} {
			w.repo.fails, w.repo.spares = at.fails, &at.spares
			if _, err := w.RefreshBilling(ctx, ada); !errors.Is(err, down) || w.status(t, 1) == entity.StatusTrial {
				t.Errorf("%+v: %v", at, err)
			}
		}
		w.repo.fails, w.repo.spares = "", nil
		_, err = w.RefreshBilling(ctx, ada)
		must(t, err)
		w.at = now.Add(open + time.Second)
		if w.offered(t, second) {
			t.Error("a second trial is offered")
		}
		without := w.orderFrom(t, second)
		if url, err := w.Checkout(ctx, second, without); err != nil || url == "" || without.TrialDays != 0 {
			t.Errorf("without one: %q, %v", url, err)
		}
	})
	// A page that was left open and expired gives the trial free again.
	twoOfAda(t, "an expired page", func(t *testing.T, w *world, second entity.Buyer) {
		_, err := w.Checkout(ctx, ada, w.orderFrom(t, ada))
		must(t, err)
		w.at = now.Add(open + time.Second)
		if !w.offered(t, second) {
			t.Fatal("no trial after the page is over")
		}
		if url, err := w.Checkout(ctx, second, w.orderFrom(t, second)); err != nil || url == "" {
			t.Errorf("%q, %v", url, err)
		}
		if w.offered(t, ada) {
			t.Error("a trial beside the page of the second")
		}
	})
	// Both begun at once: the one that is written down second gets no page.
	twoOfAda(t, "at once", func(t *testing.T, w *world, second entity.Buyer) {
		first, other := w.orderFrom(t, ada), w.orderFrom(t, second)
		var won string
		w.stripe.BeforeAnswer(func() {
			url, err := w.Checkout(ctx, second, other)
			won = url
			must(t, err)
		})
		if url, err := w.Checkout(ctx, ada, first); !errors.Is(err, entity.ErrAmount) || url != "" {
			t.Errorf("the second to be written: %q, %v", url, err)
		}
		var rows []model.Subscription
		must(t, w.db.Order("organization_id").Find(&rows).Error)
		if won == "" || rows[0].CheckoutUserID != 0 || rows[1].CheckoutUserID != ada.UserID {
			t.Errorf("%q, pages of %d and %d", won, rows[0].CheckoutUserID, rows[1].CheckoutUserID)
		}
	})
	// Stripe tells of one payment twice at once: the trial the other reading
	// stored is this one, and is not cancelled as a second.
	twoOfAda(t, "told twice at once", func(t *testing.T, w *world, _ entity.Buyer) {
		_, err := w.Checkout(ctx, ada, w.orderFrom(t, ada))
		must(t, err)
		w.paid(t)
		w.repo.asking = func() {
			_, err := w.RefreshBilling(ctx, ada)
			must(t, err)
		}
		_, err = w.RefreshBilling(ctx, ada)
		must(t, err)
		if got := w.stripe.Canceled(); len(got) != 0 || w.status(t, 1) != entity.StatusTrial {
			t.Errorf("cancelled %v", got)
		}
	})
	// Two that got through: the first was paid and not heard of while its page
	// could be. Whichever is heard of second is cancelled, with nothing paid.
	twoOfAda(t, "two got through", func(t *testing.T, w *world, second entity.Buyer) {
		log := logged(t)
		_, err := w.Checkout(ctx, ada, w.orderFrom(t, ada))
		must(t, err)
		w.paid(t)
		w.at = now.Add(open + time.Second)
		_, err = w.Checkout(ctx, second, w.orderFrom(t, second))
		must(t, err)
		w.paid(t)
		b, err := w.RefreshBilling(ctx, second)
		must(t, err)
		if b.Status != entity.StatusTrial {
			t.Fatalf("the one that is heard of first: %+v", b)
		}
		// It cannot be told whose it is: nothing is cancelled.
		once := 1
		w.repo.fails, w.repo.spares = "GetByOrganization", &once
		if _, err := w.Refresh(ctx, 1); !errors.Is(err, down) || len(w.stripe.Canceled()) != 0 {
			t.Errorf("not read again: %v", err)
		}
		w.repo.fails, w.repo.spares = "", nil
		// Stripe cannot be asked to cancel it: nothing is stored.
		w.stripe.Break("/v1/subscriptions/", 500, false)
		if _, err := w.RefreshBilling(ctx, ada); !errors.Is(err, entity.ErrNoAnswer) {
			t.Errorf("not cancelled: %v", err)
		}
		if w.status(t, 1) == entity.StatusTrial {
			t.Error("a second trial is stored")
		}
		for range 2 {
			b, err = w.RefreshBilling(ctx, ada)
			must(t, err)
			if b.Status != entity.StatusNone || !b.TrialUsed || !b.TrialElsewhere || !b.CanSubscribe() || !b.BeganAt.IsZero() {
				t.Errorf("the second: %+v", b)
			}
		}
		if held := w.stripe.Held(b.CustomerID); len(held) != 1 || held[0].Status != "canceled" || held[0].Why == "" {
			t.Errorf("in Stripe: %+v", held)
		}
		if _, trials := w.records(t); !slices.Equal(trials, []int64{ada.UserID}) {
			t.Errorf("trials of %v", trials)
		}
		if !strings.Contains(log.String(), "a second free trial of one person was cancelled") {
			t.Errorf("nothing is said of it: %s", log)
		}
		if b, err := w.RefreshBilling(ctx, second); err != nil || b.Status != entity.StatusTrial || b.TrialElsewhere {
			t.Errorf("the first runs on: %+v, %v", b, err)
		}
	})
}
