// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq-pro/stripe/internal/stripetest"
)

// keeps is whether the data of the organization is kept whatever its age. What
// an account makes belongs to the membership with its own id.
func (w *world) keeps(t *testing.T) bool { t.Helper(); return w.keepsAt(t, now) }

func (w *world) keepsAt(t *testing.T, at time.Time) bool {
	t.Helper()
	got, err := PlanOf(ctx, w.repo, w.Terms, ada.AccountID, at)
	must(t, err)
	return got.KeepsData
}

// Who may have paid for more, and was not read since, keeps what they have:
// the plan that is stored may keep it for less long than the one paid for.
func TestNothingGoesWhileAPaymentIsNotRead(t *testing.T) {
	t.Run("a page to pay on", func(t *testing.T) {
		w := selling(t)
		must(t, w.db.Model(&model.Subscription{}).Where("organization_id = 1").UpdateColumns(map[string]any{"status": model.StatusFree, "plan_id": entity.PlanFree}).Error)
		if w.keeps(t) {
			t.Fatal("Free alone keeps everything")
		}
		page := w.buy(t, entity.Order{PlanID: entity.PlanPro, Period: entity.PeriodMonth})
		// Paid, and neither the webhook nor the reading comes.
		if !w.stripe.Pay(page.ID) || !w.keeps(t) {
			t.Error("Free's number of days counts for who may have paid")
		}
		if b, err := w.RefreshBilling(ctx, ada); err != nil || b.Plan.ID != entity.PlanPro || w.keeps(t) {
			t.Errorf("once read: %+v, %v", b, err)
		}
	})
	t.Run("a change with no answer", func(t *testing.T) {
		w := subscribed(t, entity.PeriodMonth)
		more := entity.Change{PlanID: studio, Period: entity.PeriodMonth}
		q, err := w.Quote(ctx, ada, more)
		must(t, err)
		if w.keeps(t) {
			t.Fatal("a plan that runs keeps everything")
		}
		// Made, the answer lost, and it cannot be read either.
		w.stripe.Break("/v1/subscriptions/", http.StatusInternalServerError, true)
		w.repo.fails, w.repo.spares = "SaveReading", new(int)
		*w.repo.spares = 1 // the reading before the change
		if _, err := w.Change(ctx, ada, more, q); !errors.Is(err, entity.ErrUnclear) {
			t.Fatalf("%v", err)
		}
		w.repo.fails, w.repo.spares = "", nil
		if !w.keeps(t) {
			t.Error("the old plan's number of days counts for who may have another")
		}
	})
	t.Run("a payment that waits", func(t *testing.T) {
		w := subscribed(t, entity.PeriodMonth)
		more := entity.Change{PlanID: studio, Period: entity.PeriodMonth}
		q, err := w.Quote(ctx, ada, more)
		must(t, err)
		w.stripe.Decline(true)
		if url, err := w.Change(ctx, ada, more, q); err != nil || url == "" {
			t.Fatalf("%q, %v", url, err)
		}
		// They pay on Stripe's page, and nothing tells of it.
		if !w.keeps(t) {
			t.Error("the old plan's number of days counts while a payment for another waits")
		}
	})
}

// nextRead is when Stripe is asked about Ada's organization again.
func (w *world) nextRead(t *testing.T) time.Duration {
	t.Helper()
	var row model.Subscription
	must(t, w.db.Take(&row, 1).Error)
	return time.Unix(row.NextSyncAt, 0).Sub(now)
}

// What was to come by itself has come, and nobody read it yet: they may have
// nothing any more, or another plan.
func TestNothingGoesOnceWhatWasToComeHasCome(t *testing.T) {
	inAnHour := func(s *stripetest.Subscription) { s.PaidUntil = now.Add(time.Hour).Unix() }
	for name, tc := range map[string]struct {
		do   func(w *world)
		come func(s *stripetest.Subscription)
	}{
		"an end": {func(w *world) {
			w.hold(t, func(s *stripetest.Subscription) { s.AtPeriodEnd = true })
			_, err := w.RefreshBilling(ctx, ada)
			must(t, err)
		}, func(s *stripetest.Subscription) {
			s.Status, s.Ended, s.AtPeriodEnd = "canceled", now.Add(time.Hour).Unix(), false
		}},
		"a planned change": {func(w *world) {
			w.make(t, pro(5))
			w.make(t, pro(1))
			must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET changing_until = 0").Error)
			_, err := w.RefreshBilling(ctx, ada)
			must(t, err)
		}, func(s *stripetest.Subscription) {
			s.Agents, s.Next, s.PaidUntil = 1, nil, now.Add(30*24*time.Hour).Unix()
		}},
	} {
		w := subscribed(t, entity.PeriodMonth)
		w.hold(t, inAnHour)
		tc.do(w)
		if w.keepsAt(t, now.Add(time.Hour-time.Second)) || !w.keepsAt(t, now.Add(time.Hour)) || !w.keepsAt(t, now.Add(23*time.Hour)) {
			t.Errorf("%s: the plan's number of days counts until a reading, or not until it comes", name)
		}
		if got := w.nextRead(t); got != time.Hour+time.Minute {
			t.Errorf("%s: read again after %v", name, got)
		}
		// Stripe is late with it.
		late := now.Add(time.Hour + time.Minute)
		w.Now = func() time.Time { return late }
		must(t, w.readDue(ctx))
		if got := w.nextRead(t); got != time.Hour+time.Minute+soon || !w.keepsAt(t, late) {
			t.Errorf("%s: Stripe is late, and it is read again after %v", name, got)
		}
		w.hold(t, tc.come)
		late = late.Add(soon)
		must(t, w.readDue(ctx))
		if got := w.nextRead(t); got != time.Hour+time.Minute+soon+nightly {
			t.Errorf("%s: once read, again after %v", name, got)
		}
		if runs(w.status(t, 1)) == w.keepsAt(t, late) {
			t.Errorf("%s: once read, status %d, and all is kept: %v", name, w.status(t, 1), w.keepsAt(t, late))
		}
	}
}

// Stripe did it and said so, and only the reading after it failed.
func TestNothingGoesWhileAChangeThatWasMadeIsNotRead(t *testing.T) {
	more := entity.Change{PlanID: studio, Period: entity.PeriodMonth}
	for name, do := range map[string]func(w *world) error{
		"a change": func(w *world) error {
			q, err := w.Quote(ctx, ada, more)
			must(t, err)
			w.unread(1)
			_, err = w.Change(ctx, ada, more, q)
			return err
		},
		"taken back": func(w *world) error { w.make(t, pro(5)); w.make(t, pro(1)); w.unread(1); return w.takesBack(ada) },
	} {
		w := subscribed(t, entity.PeriodMonth)
		if err := do(w); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		w.repo.fails, w.repo.spares = "", nil
		if !w.keeps(t) || w.nextRead(t) != held+time.Minute {
			t.Errorf("%s: what is stored counts, or it is read only after %v", name, w.nextRead(t))
		}
		over := now.Add(held + time.Minute)
		w.Now = func() time.Time { return over }
		must(t, w.readDue(ctx))
		b, err := w.Billing(ctx, ada)
		if err != nil || b.Next != (entity.Next{}) || name == "a change" && b.Plan.ID != studio || w.keepsAt(t, over) {
			t.Errorf("%s: once read: %+v, %v", name, b, err)
		}
	}
}

// unread has no reading be saved, but for the next spares.
func (w *world) unread(spares int) { w.repo.fails, w.repo.spares = "SaveReading", &spares }

// seatsKnown is whether the seats of Ada's organization count at the time at for
// who joins, which Billing says too.
func (w *world) seatsKnown(t *testing.T, at time.Time) bool {
	t.Helper()
	plan, err := PlanOf(ctx, w.repo, w.Terms, ada.AccountID, at)
	must(t, err)
	before := w.Now
	defer func() { w.Now = before }()
	w.Now = func() time.Time { return at }
	b, err := w.Billing(ctx, ada)
	must(t, err)
	if b.SeatsUnknown != plan.SeatsUnknown {
		t.Errorf("at %v joining counts them as unknown: %v, and the page: %v", at, plan.SeatsUnknown, b.SeatsUnknown)
	}
	return !plan.SeatsUnknown
}

// Fewer seats were bought and nobody could read it. Another try, once the hold
// is over, that cannot read it either does not make the old number count again.
func TestARetryDoesNotMakeAnUnreadChangeKnown(t *testing.T) {
	seats := func(n int64) entity.Change {
		return entity.Change{PlanID: entity.PlanPro, Period: entity.PeriodMonth, Seats: n}
	}
	for name, again := range map[string]func(w *world, shown entity.Quote) error{
		"another change": func(w *world, shown entity.Quote) error {
			shown.At = w.Now()
			_, err := w.Change(ctx, ada, seats(4), shown)
			return err
		},
		"taking it back": func(w *world, _ entity.Quote) error { return w.TakeBack(ctx, ada, entity.Waiting{}) },
	} {
		w := subscribed(t, entity.PeriodMonth)
		w.make(t, seats(5))
		q, err := w.Quote(ctx, ada, seats(2))
		must(t, err)
		w.unread(1)
		if _, err := w.Change(ctx, ada, seats(2), q); err != nil || w.seatsKnown(t, now) {
			t.Fatalf("%s: the change: %v", name, err)
		}
		over := now.Add(held)
		w.Now = func() time.Time { return over }
		w.unread(0)
		for range 2 { // the first keeps nobody from the second
			if err := again(w, q); !errors.Is(err, down) {
				t.Errorf("%s: %v", name, err)
			}
			if w.seatsKnown(t, over) || w.seatsKnown(t, over.Add(23*time.Hour)) {
				t.Errorf("%s: five seats count again, and there are two to come", name)
			}
		}
		if got := w.nextRead(t); got > 2*held {
			t.Errorf("%s: read again only after %v", name, got)
		}
		w.repo.fails, w.repo.spares = "", nil
		over = over.Add(held + time.Minute)
		must(t, w.readDue(ctx))
		if !w.seatsKnown(t, over) {
			t.Errorf("%s: read, and still not known", name)
		}
	}
}

// The server died as soon as it had the hold: Stripe is read right after it,
// and the admins see until then why nobody joins.
func TestAHoldNobodyEndsIsReadAfterIt(t *testing.T) {
	w := subscribed(t, entity.PeriodMonth)
	// As after a day on which nothing was due.
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET next_sync_at = ?", now.Add(nightly).Unix()).Error)
	if _, is, err := w.repo.HoldChange(ctx, 1, w.Now, held); !is || err != nil {
		t.Fatalf("%v, %v", is, err)
	}
	if got := w.nextRead(t); got != held+time.Minute {
		t.Errorf("read again after %v", got)
	}
	over := now.Add(held + time.Minute)
	if w.seatsKnown(t, now) || w.seatsKnown(t, over) {
		t.Error("nobody has read it, and it counts")
	}
	w.Now = func() time.Time { return over }
	if b, err := w.Billing(ctx, ada); err != nil || b.Changing {
		t.Errorf("held for ever: %v, %v", b.Changing, err)
	}
	must(t, w.readDue(ctx))
	if !w.seatsKnown(t, over) {
		t.Error("read, and still not known")
	}
	// Where nobody can be invited nobody waits either.
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET unknown_price = ?", true).Error)
	w.Inviting = false
	if b, err := w.Billing(ctx, ada); err != nil || b.SeatsUnknown {
		t.Errorf("inviting is off: %v, %v", b.SeatsUnknown, err)
	}
}
