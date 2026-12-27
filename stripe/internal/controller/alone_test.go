// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/stripetest"
)

// during runs f after each of the requests of do, once for each, in a world of
// its own.
func during(t *testing.T, world func() (*world, func() error), f func(w *world), then func(w *world, at int, err error)) {
	t.Helper()
	w, do := world()
	asked := w.stripe.Asked()
	must(t, do())
	requests := w.stripe.Asked() - asked
	if requests < 3 {
		t.Fatalf("%d requests", requests)
	}
	for at := range requests {
		w, do := world()
		var step func(left int) func()
		step = func(left int) func() {
			return func() {
				if left > 0 {
					w.stripe.BeforeAnswer(step(left - 1))
					return
				}
				f(w)
			}
		}
		w.stripe.BeforeAnswer(step(at))
		then(w, at, do())
	}
}

// changing is a world in which ch was shown and is about to be made.
func changing(t *testing.T, ch entity.Change) func() (*world, func() error) {
	return func() (*world, func() error) {
		w := subscribed(t, entity.PeriodMonth)
		w.make(t, pro(5))
		q, err := w.Quote(ctx, ada, ch)
		must(t, err)
		return w, func() error { _, err := w.Change(ctx, ada, ch, q); return err }
	}
}

// Of two changes at once the second is refused, whenever it comes: each sends
// all that the subscription is to have, and would undo the other.
func TestTwoChangesAtOnce(t *testing.T) {
	for _, mine := range []entity.Change{pro(6), pro(1), {PlanID: studio, Period: entity.PeriodMonth, ExtraAgents: 5}} {
		during(t, changing(t, mine), func(w *world) {
			q, err := w.Quote(ctx, ada, pro(9))
			if err != nil {
				return // it is told of the one that waits already
			}
			if _, err := w.Change(ctx, ada, pro(9), q); !errors.Is(err, entity.ErrChanging) {
				t.Errorf("a second change: %v", err)
			}
			if err := w.takesBack(ada); !errors.Is(err, entity.ErrChanging) {
				t.Errorf("taken back meanwhile: %v", err)
			}
		}, func(w *world, at int, err error) {
			if err != nil || w.held().Agents == 9 {
				t.Errorf("%+v at request %d: %v, %+v", mine, at, err, w.held())
			}
		})
	}
	// Afterwards the next one can be made. One whose server died is held for a
	// few minutes only.
	w := subscribed(t, entity.PeriodMonth)
	w.make(t, pro(5))
	w.make(t, pro(6))
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET changing_until = ?", now.Add(held).Unix()).Error)
	q, err := w.Quote(ctx, ada, pro(7))
	must(t, err)
	if _, err := w.Change(ctx, ada, pro(7), q); !errors.Is(err, entity.ErrChanging) {
		t.Errorf("held: %v", err)
	}
	w.Now = func() time.Time { return now.Add(held) }
	if _, err := w.Change(ctx, ada, pro(7), q); err != nil || w.held().Agents != 7 {
		t.Errorf("no longer held: %v, %+v", err, w.held())
	}
}

func TestHoldBreaksOff(t *testing.T) {
	log := logged(t)
	w := subscribed(t, entity.PeriodMonth)
	w.make(t, pro(5))
	w.make(t, pro(1))
	w.repo.fails = "HoldChange"
	if err := w.takesBack(ada); !errors.Is(err, down) || w.held().Next == nil {
		t.Errorf("%v", err)
	}
	// What was done is done, also when the hold stays.
	w.repo.fails = "EndHold"
	if err := w.takesBack(ada); err != nil || w.held().Next != nil || !strings.Contains(log.String(), "stays held") {
		t.Errorf("%v", err)
	}
}

// Nobody is charged for an account that was deleted while the change was
// worked out.
func TestDeletedDuringAChange(t *testing.T) {
	for _, mine := range []entity.Change{pro(6), pro(1)} {
		during(t, changing(t, mine), func(w *world) { w.delete(t) }, func(w *world, at int, err error) {
			made := w.held().Agents == 6 || w.held().Next != nil
			if made && at < 2 || made == (err != nil) {
				t.Errorf("%+v at request %d: %v, %+v", mine, at, err, w.held())
			}
		})
	}
}

// The page to pay a declined change on works without the subscription: it goes
// with the account.
func TestDeletedWithADeclinedChange(t *testing.T) {
	declined := func() *world {
		w := subscribed(t, entity.PeriodMonth)
		q, err := w.Quote(ctx, ada, pro(5))
		must(t, err)
		w.stripe.Decline(true)
		_, err = w.Change(ctx, ada, pro(5), q)
		must(t, err)
		w.delete(t)
		return w
	}
	w := declined()
	w.stripe.Break("/v1/invoices/", http.StatusInternalServerError, false)
	if err := w.endGone(ctx); err == nil || w.held().Status != "active" || len(w.rows(t)) != 1 {
		t.Errorf("the invoice stays: %v, %+v", err, w.held())
	}
	must(t, w.endGone(ctx))
	if is := w.held(); is.Pending != 0 || is.Status != "canceled" || len(w.rows(t)) != 0 {
		t.Errorf("%+v", is)
	}
	// One that never began ends with its invoice.
	w = selling(t)
	c := w.buy(t, monthly)
	w.stripe.Hold(c.Customer, stripetest.Subscription{ID: "sub_1", Status: "incomplete", Seats: 1, Price: c.Price})
	w.delete(t)
	must(t, w.endGone(ctx))
	if is := w.held(); is.Status != "incomplete_expired" || len(w.rows(t)) != 0 {
		t.Errorf("%+v", is)
	}
}

// What a plan brings is a part of what was shown.
func TestLessForTheSameMoney(t *testing.T) {
	w := subscribed(t, entity.PeriodMonth)
	ch := entity.Change{PlanID: studio, Period: entity.PeriodMonth}
	q, err := w.Quote(ctx, ada, ch)
	must(t, err)
	must(t, w.change(t, studio, func(p *entity.Plan) { p.AgentsIncluded = 20 }))
	if _, err := w.Change(ctx, ada, ch, q); !errors.Is(err, entity.ErrAmount) || w.held().Price == "" {
		t.Errorf("%v, %+v", err, w.held())
	}
	if _, b := w.make(t, ch); b.Plan.AgentsIncluded != 20 {
		t.Errorf("%+v", b)
	}
}

// Renewed or cancelled just before the change for later is planned: it would
// come a period late, or undo the end.
func TestMovedBeforeAChangeForLater(t *testing.T) {
	// The first two requests are the reading and the price; the third makes the
	// schedule, and what comes after it is Stripe's to refuse.
	const planned = 2
	for want, change := range map[error]func(*stripetest.Subscription){
		entity.ErrAmount: func(s *stripetest.Subscription) { s.PaidUntil += 31 * 24 * 3600 },
		entity.ErrEnding: func(s *stripetest.Subscription) { s.AtPeriodEnd = true },
	} {
		during(t, changing(t, pro(1)), func(w *world) { w.hold(t, change) }, func(w *world, at int, err error) {
			if at >= planned && (w.held().Next != nil || errors.Is(err, entity.ErrNotTaken) && w.held().Schedule == "") {
				return
			}
			if !errors.Is(err, want) || w.held().Schedule != "" {
				t.Errorf("at request %d: %v, want %v, %+v", at, err, want, w.held())
			}
		})
	}
	// An end that Stripe has in the schedule itself.
	w, do := changing(t, pro(1))()
	w.hold(t, func(s *stripetest.Subscription) { s.Ends = "cancel" })
	if err := do(); !errors.Is(err, entity.ErrEnding) || w.held().Next != nil {
		t.Errorf("%v, %+v", err, w.held())
	}
}

// "Nothing was charged" is said for Stripe's own refusal alone.
func TestWhatIsSaidOfAFailedChange(t *testing.T) {
	for status, want := range map[int]error{
		http.StatusBadRequest: entity.ErrNotTaken, http.StatusPaymentRequired: entity.ErrNotTaken,
		http.StatusConflict: entity.ErrUnclear, http.StatusBadGateway: entity.ErrUnclear,
	} {
		w, do := changing(t, pro(6))()
		w.stripe.Break("/v1/subscriptions/", status, false)
		if err := do(); !errors.Is(err, want) || w.held().Agents != 5 {
			t.Errorf("%d: %v", status, err)
		}
	}
	w, do := changing(t, pro(6))()
	w.stripe.Break("/v1/subscriptions/", http.StatusForbidden, false)
	if err := do(); !errors.Is(err, entity.ErrNoAnswer) || errors.Is(err, entity.ErrUnclear) || errors.Is(err, entity.ErrNotTaken) {
		t.Errorf("a key that may not: %v", err)
	}
}

// Taking back a change, with the answer lost.
func TestTakenBackWithoutAnAnswer(t *testing.T) {
	const schedules = "/v1/subscription_schedules/"
	waiting := func() *world {
		w := subscribed(t, entity.PeriodMonth)
		w.make(t, pro(5))
		w.make(t, pro(1))
		return w
	}
	w := waiting()
	w.stripe.Break(schedules, http.StatusInternalServerError, true)
	if err := w.takesBack(ada); err != nil || w.held().Next != nil {
		t.Errorf("done: %v", err)
	}
	w = waiting()
	w.stripe.Break(schedules, http.StatusInternalServerError, false)
	if err := w.takesBack(ada); !errors.Is(err, entity.ErrUnclear) || w.held().Next == nil {
		t.Errorf("perhaps: %v", err)
	}
	// Whoever looks meanwhile is told, in any window.
	changing := func(want bool) {
		t.Helper()
		if b, err := w.RefreshBilling(ctx, ada); err != nil || b.Changing != want {
			t.Errorf("shown as changing: %v, %v", b.Changing, err)
		}
	}
	changing(true)
	w.runOut(t)
	changing(false)
	w.stripe.Break(schedules, http.StatusBadRequest, false)
	if err := w.takesBack(ada); !errors.Is(err, entity.ErrNoAnswer) || errors.Is(err, entity.ErrUnclear) {
		t.Errorf("refused: %v", err)
	}
	// It was made just before.
	w.stripe.Break(schedules, http.StatusNotFound, false)
	w.stripe.BeforeAnswer(func() {
		w.hold(t, func(s *stripetest.Subscription) { s.Agents, s.Next, s.Schedule, s.Marked = 1, nil, "", false })
	})
	if err := w.takesBack(ada); !errors.Is(err, entity.ErrNothingWaits) {
		t.Errorf("made instead: %v", err)
	}
}
