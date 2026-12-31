// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq-pro/stripe/internal/stripetest"
	"github.com/agentrq/agentrq/backend/addon"
)

func (b *broken) HoldDeletions(ctx context.Context, plan int16) error {
	if err := b.fail("HoldDeletions"); err != nil {
		return err
	}
	return b.Repository.HoldDeletions(ctx, plan)
}

func (b *broken) CountDeletions(ctx context.Context, organizationID int64, since, sinceFree, now time.Time) (model.Deletions, error) {
	if err := b.fail("CountDeletions"); err != nil {
		return model.Deletions{}, err
	}
	return b.Repository.CountDeletions(ctx, organizationID, since, sinceFree, now)
}

func (b *broken) SaveCanceledUndated(ctx context.Context, now time.Time) error {
	if err := b.fail("SaveCanceledUndated"); err != nil {
		return err
	}
	return b.Repository.SaveCanceledUndated(ctx, now)
}

func (b *broken) SaveCanceledAnew(ctx context.Context, now time.Time) error {
	if err := b.fail("SaveCanceledAnew"); err != nil {
		return err
	}
	return b.Repository.SaveCanceledAnew(ctx, now)
}

func (b *broken) SaveSeenAgain(ctx context.Context, plan int16, now, before time.Time) (bool, error) {
	if err := b.fail("SaveSeenAgain"); err != nil {
		return false, err
	}
	return b.Repository.SaveSeenAgain(ctx, plan, now, before)
}

func (b *broken) SaveAway(ctx context.Context, plan int16, now, last time.Time) error {
	if err := b.fail("SaveAway"); err != nil {
		return err
	}
	return b.Repository.SaveAway(ctx, plan, now, last)
}

func (b *broken) GetAway(ctx context.Context, plan int16) (model.Away, error) {
	if err := b.fail("GetAway"); err != nil {
		return model.Away{}, err
	}
	return b.Repository.GetAway(ctx, plan)
}

func (b *broken) SaveAnswered(ctx context.Context, plan int16) error {
	if err := b.fail("SaveAnswered"); err != nil {
		return err
	}
	return b.Repository.SaveAnswered(ctx, plan)
}

func (b *broken) SaveCanceledMissed(ctx context.Context, now time.Time, waiting bool) error {
	if err := b.fail("SaveCanceledMissed"); err != nil {
		return err
	}
	return b.Repository.SaveCanceledMissed(ctx, now, waiting)
}

func (b *broken) SaveDeletedAgain(ctx context.Context, now time.Time) error {
	if err := b.fail("SaveDeletedAgain"); err != nil {
		return err
	}
	return b.Repository.SaveDeletedAgain(ctx, now)
}

func (b *broken) ForgetCanceled(ctx context.Context, organizationID int64, now time.Time) error {
	if err := b.fail("ForgetCanceled"); err != nil {
		return err
	}
	return b.Repository.ForgetCanceled(ctx, organizationID, now)
}

func (b *broken) SaveDeleted(ctx context.Context, is, claim model.Subscription, readings int64) (bool, error) {
	if err := b.fail("SaveDeleted"); err != nil {
		return false, err
	}
	return b.Repository.SaveDeleted(ctx, is, claim, readings)
}

// ten is the admin of canceled.
var ten = entity.Buyer{UserID: 10, AccountID: 10, Email: "ten@example.com"}

// theDay is when the data of canceled is deleted, a time after now.
var theDay = inFull(keeps).Sub(now)

// dying is canceled, whose admins were told twice, right before the day.
func dying(t *testing.T) *world {
	t.Helper()
	w := canceled(t, true)
	w.tells(t, 0, isEnded)
	w.tells(t, theDay-warnsAhead, warned(now.Add(theDay)))
	return w
}

// deletedAt is when the data of organization 1 was, zero for not.
func (w *world) deletedAt(t *testing.T) time.Time {
	t.Helper()
	row, err := w.repo.Repository.GetByOrganization(ctx, 1)
	must(t, err)
	if at := row.CanceledDeletedAt; at != nil {
		return *at
	}
	if row.CanceledDeletingAt != nil && (row.CanceledNoticeAt == 0 || row.CanceledNoticeAt > w.at.Add(later).Unix()) {
		t.Error("it is about to be deleted for longer than a claim, and holds up the others")
	}
	return time.Time{}
}

// seeToAt sees to it, d after now.
func (w *world) seeToAt(d time.Duration) error {
	w.at = now.Add(d)
	return w.seeToCanceled(ctx)
}

// spared sees to it, d after now, and has nothing deleted.
func (w *world) spared(t *testing.T, why string, d time.Duration) {
	t.Helper()
	w.told(t, d)
	if len(w.emptied) != 0 || !w.deletedAt(t).IsZero() {
		t.Errorf("%s: deleted %v at %v", why, w.emptied, w.deletedAt(t))
	}
}

func (w *world) dies(t *testing.T, why string, d time.Duration) {
	t.Helper()
	w.told(t, d)
	if !slices.Equal(w.emptied, []int64{10}) || !w.deletedAt(t).Equal(now.Add(d)) {
		t.Errorf("%s: deleted %v at %v", why, w.emptied, w.deletedAt(t))
	}
}

func TestDataIsDeletedOnTheDay(t *testing.T) {
	// Something has a server look long before the date: nobody hears of it.
	w := canceled(t, true)
	w.tells(t, 0, isEnded)
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET canceled_notice_at = 1").Error)
	w.tells(t, 5*day)
	w.deletes(t, now.Add(theDay))

	w = dying(t)
	w.spared(t, "a second before", theDay-time.Second)
	w.dies(t, "on the day", theDay)
	// Once, and nobody writes to them any more, also with the switch off.
	for _, w.Deletes = range []bool{true, false} {
		w.canceledAnew(ctx)
		w.tells(t, theDay+30*day)
	}
	if len(w.emptied) != 1 {
		t.Errorf("deleted %v", w.emptied)
	}
	// Nor if something had a server look again.
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET canceled_notice_at = 1").Error)
	w.tells(t, theDay+31*day)
	if len(w.emptied) != 1 {
		t.Errorf("deleted %v", w.emptied)
	}
	b, err := w.Billing(ctx, ten)
	must(t, err)
	if !b.DeletesAt().IsZero() || !b.DataDeletedAt().Equal(now.Add(theDay)) {
		t.Errorf("their page says %v, %v", b.DeletesAt(), b.DataDeletedAt())
	}
	plan, err := w.Canceled(ctx)
	must(t, err)
	if o := plan.Organizations[0]; !o.DeletedAt.Equal(now.Add(theDay)) || !o.DeletesAt.IsZero() {
		t.Errorf("listed as %+v", o)
	}
	// Whoever comes back and cancels again has the full time again.
	again := now.Add(theDay + 40*day)
	w.stripe.Hold("cus_1", sub("active"))
	_, err = w.Refresh(ctx, 1)
	must(t, err)
	w.at, w.Deletes = again, true
	w.endsAt(again)
	s, err := w.Refresh(ctx, 1)
	must(t, err)
	if !s.DataDeletedAt().IsZero() {
		t.Errorf("deleted at %v, before this end", s.DataDeletedAt())
	}
	plan, err = w.Canceled(ctx)
	must(t, err)
	if o := plan.Organizations[0]; !o.DeletedAt.IsZero() {
		t.Errorf("listed as %+v", o)
	}
	w.emptied = nil
	w.tells(t, theDay+40*day, isEnded)
	w.told(t, theDay+41*day)
	if len(w.emptied) != 0 {
		t.Errorf("after the next end: deleted %v", w.emptied)
	}
}

// Nothing is deleted unless Stripe names this very end again, right before.
func TestDataStaysWithoutAClearAnswer(t *testing.T) {
	ended := func() (s stripetest.Subscription) {
		s = sub("canceled")
		s.ID, s.Ended = "sub_"+now.Format("150405.0102"), now.Unix()
		return s
	}
	for why, change := range map[string]func(w *world){
		"it knows of none":     func(w *world) { w.stripe.Hold("cus_1") },
		"the customer is gone": func(w *world) { w.stripe.Delete("cus_1") },
		"it names another one": func(w *world) { s := ended(); s.ID, s.Price = "sub_other", "price_other"; w.stripe.Hold("cus_1", s) },
		"one is unfinished":    func(w *world) { s := sub("incomplete"); s.ID = "sub_new"; w.stripe.Hold("cus_1", ended(), s) },
		"one made by hand is": func(w *world) {
			s := sub("incomplete")
			s.ID, s.Price = "sub_new", "price_other"
			w.stripe.Hold("cus_1", s, ended())
		},
	} {
		w := dying(t)
		change(w)
		w.spared(t, why, theDay)
		w.spared(t, why+", an hour later", theDay+time.Hour)
		w.stripe.Fail(0)
		w.stripe.Hold("cus_1", ended())
		if why == "the customer is gone" {
			continue
		}
		w.dies(t, "once clear after "+why, theDay+2*time.Hour)
	}
	// A server that stops while it asks has no answer either. That is not
	// Stripe being away, however often it happens: nobody hears of it.
	w := dying(t)
	stops, stop := context.WithCancel(ctx)
	w.at = now.Add(theDay)
	w.stripe.BeforeAnswer(stop)
	w.Pause = time.Hour
	if err := w.seeToCanceled(stops); !errors.Is(err, context.Canceled) {
		t.Errorf("stopped: %v", err)
	}
	stops, stop = context.WithCancel(ctx)
	w.at, w.mails = now.Add(theDay+time.Hour), nil
	w.stripe.BeforeAnswer(stop)
	if err := w.seeToCanceled(stops); !errors.Is(err, context.Canceled) || len(w.mails) != 0 {
		t.Errorf("stopped again: %v, told %v", err, w.mails)
	}
	w.Pause = 0
	w.dies(t, "once it runs", theDay+2*time.Hour)
	if len(w.mails) != 0 {
		t.Errorf("told %v", w.mails)
	}
	// It runs again, though nobody read it.
	w = dying(t)
	w.stripe.Hold("cus_1", sub("active"))
	w.spared(t, "it runs", theDay)
	w.spared(t, "it runs", theDay+day)
	// It ran again, and ended a day before.
	w = dying(t)
	w.endsAt(now.Add(theDay - day))
	w.spared(t, "another end", theDay)
	w.spared(t, "another end", theDay+warnsAhead)
}

// isAway sees to it, d after now, while Stripe is away.
func (w *world) isAway(t *testing.T, d time.Duration) {
	t.Helper()
	w.mails, w.bodies = nil, nil
	w.stripe.Fail(500)
	_ = w.seeToAt(d) // is an error once two in a row fail
	w.stripe.Fail(0)
	if len(w.mails) != 0 {
		t.Errorf("told %v", w.mails)
	}
}

// Nobody could subscribe to keep their data while Stripe was away: whoever's
// day came meanwhile is warned again. A request that failed is not that.
func TestStripeIsAwayOnTheDay(t *testing.T) {
	w := dying(t)
	w.isAway(t, theDay)
	w.dies(t, "an hour after one request failed", theDay+time.Hour)
	if len(w.mails) != 0 {
		t.Errorf("one request failed: told %v", w.mails)
	}

	// Two that failed, and it answered somebody else in between.
	w = dying(t)
	w.isAway(t, theDay)
	w.at = now.Add(theDay + 30*time.Minute)
	_, err := w.Refresh(ctx, 1)
	must(t, err)
	w.isAway(t, theDay+time.Hour)
	w.dies(t, "after two that failed", theDay+2*time.Hour)
	if len(w.mails) != 0 {
		t.Errorf("two requests failed: told %v", w.mails)
	}

	// For an hour, whoever it was that found out first.
	for why, first := range map[string]func(w *world){
		"it was away on the day": func(w *world) { w.isAway(t, theDay) },
		"it was before": func(w *world) {
			w.at = now.Add(theDay - time.Hour)
			w.stripe.Fail(500)
			if _, err := w.Refresh(ctx, 1); err == nil {
				t.Error("it answers")
			}
			w.stripe.Fail(0)
			w.isAway(t, theDay)
		},
	} {
		w := dying(t)
		first(w)
		w.isAway(t, theDay+time.Hour)
		if len(w.emptied) != 0 {
			t.Errorf("%s: deleted %v", why, w.emptied)
		}
		w.tells(t, theDay+2*time.Hour, warned(now.Add(theDay+2*time.Hour+warnsAhead)))
		w.spared(t, why, theDay+warnsAhead)
		w.dies(t, "three days after "+why, theDay+2*time.Hour+warnsAhead)
	}

	// asks has somebody else's page ask, d after now.
	asks := func(w *world, d time.Duration, status int) {
		w.at = now.Add(d)
		w.stripe.Fail(status)
		if _, err := w.Refresh(ctx, 1); (err == nil) != (status == 0) {
			t.Errorf("after %v: %v", d, err)
		}
		w.stripe.Fail(0)
	}
	// The day came after the last request that failed, and somebody else had the
	// answer that ended it.
	w = dying(t)
	asks(w, theDay-2*time.Hour, 500)
	asks(w, theDay-time.Hour, 500)
	asks(w, theDay+3*time.Minute, 0)
	w.tells(t, theDay+4*time.Minute, warned(inFull(theDay+4*time.Minute+warnsAhead)))
	w.spared(t, "it was away when the day came", theDay+warnsAhead)

	// Two requests that failed, and nobody knows what was in between.
	w = dying(t)
	asks(w, theDay-10*time.Hour, 500)
	w.isAway(t, theDay)
	w.dies(t, "after two breaks", theDay+time.Hour)
	if len(w.mails) != 0 {
		t.Errorf("two breaks: told %v", w.mails)
	}

	// So it is for all others whose day it was, of whom nobody asked once two
	// had no answer, and for those that wait for their turn already.
	for _, waits := range []any{nil, now.Add(theDay - time.Hour)} {
		w = crowd(t)
		must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET canceled_due_at = ?", waits).Error)
		w.stripe.Fail(500)
		for _, d := range []time.Duration{theDay, theDay + time.Hour} {
			if err := w.seeToAt(d); err == nil {
				t.Error("Stripe is away, and nobody says so")
			}
		}
		w.stripe.Fail(0)
		if got := w.told(t, theDay+2*time.Hour); len(got) != 12 || len(w.emptied) != 0 {
			t.Errorf("told %v, deleted %v", got, w.emptied)
		}
	}
	// After a request that failed they keep their turn, and hear nothing.
	for away, tells := range map[time.Duration]int{time.Hour: 0, 2 * time.Hour: 2} {
		w = crowd(t)
		w.told(t, theDay)
		for h := time.Hour; h <= day+time.Hour; h += time.Hour {
			if h <= away {
				w.isAway(t, theDay+h)
				continue
			}
			if n := len(w.told(t, theDay+h)); n != 0 && (n != tells || h != away+time.Hour) {
				t.Errorf("away for %v: %d were told after %v", away, n, h)
			}
		}
		if want := 12 - tells; len(w.emptied) != want {
			t.Errorf("away for %v: deleted %d, want %d", away, len(w.emptied), want)
		}
	}
}

// Without knowing since when Stripe is away nothing is deleted.
func TestThatStripeIsAwayIsNotWrittenDown(t *testing.T) {
	for call, status := range map[string]int{"SaveAway": 500, "GetAway": 500, "SaveCanceledMissed": 500, "SaveAnswered": 0} {
		w := dying(t)
		w.isAway(t, theDay)
		w.repo.fails = call
		w.at = now.Add(theDay + time.Hour)
		w.stripe.Fail(status)
		if _, err := w.Refresh(ctx, 1); !errors.Is(err, down) {
			t.Errorf("%s: %v", call, err)
		}
		if err := w.seeToAt(theDay + time.Hour); err != nil || len(w.emptied) != 0 {
			t.Errorf("%s: %v, deleted %v", call, err, w.emptied)
		}
		if call != "SaveCanceledMissed" {
			continue
		}
		// The answer that ends it makes up for it.
		w.repo.fails = ""
		w.stripe.Fail(0)
		w.tells(t, theDay+2*time.Hour, warned(now.Add(theDay+2*time.Hour+warnsAhead)))
		w.spared(t, "it was away for an hour", theDay+warnsAhead)
	}
}

// Somebody pays, or reads it, at the very moment.
func TestDataStaysForWhoeverIsFaster(t *testing.T) {
	w := dying(t)
	w.at = now.Add(theDay - time.Minute)
	if _, err := w.Checkout(ctx, ten, w.order(t)); err != nil {
		t.Fatal(err)
	}
	w.spared(t, "a page is open", theDay)
	w.spared(t, "by another clock it still is", theDay+time.Hour)
	w.dies(t, "the page is over", theDay+open+clocks)

	w = dying(t)
	w.emptying = func() {
		w.emptying = nil
		w.stripe.Hold("cus_1", sub("active"))
		if _, err := w.Refresh(ctx, 1); err != nil {
			t.Error(err)
		}
	}
	w.spared(t, "paid while it begins", theDay)
	w.spared(t, "and from then on", theDay+2*time.Hour)

	w = dying(t)
	w.unemptied = addon.ErrNotFound
	w.spared(t, "the account is gone", theDay)
}

// order is what organization 1 can buy once its trial is used.
func (w *world) order(t *testing.T) entity.Order {
	t.Helper()
	b, err := w.Billing(ctx, ten)
	must(t, err)
	o := monthly
	o.Seats = max(o.Seats, b.People)
	if b.TrialUsed {
		o.TrialDays = 0
	}
	return o
}

// Whoever was not shown that the data is gone buys nothing.
func TestCheckoutAfterTheDeletion(t *testing.T) {
	w := dying(t)
	o := w.order(t)
	w.dies(t, "on the day", theDay)
	if _, err := w.Checkout(ctx, ten, o); !errors.Is(err, entity.ErrDeleted) {
		t.Errorf("unaware: %v", err)
	}
	o.KnowsDeleted = true
	if url, err := w.Checkout(ctx, ten, o); err != nil || url == "" {
		t.Errorf("aware: %q, %v", url, err)
	}
	// It is deleted at any moment after they were let in: before the page is
	// stored nobody gets its address, and after that nothing is deleted.
	// The deletion has Stripe's answer at the first moment, and ends at the
	// second.
	both := map[bool]int{}
	for begins := range 7 {
		for ends := begins; ends < 7; ends++ {
			w := dying(t)
			o := w.order(t)
			w.at = now.Add(theDay)
			ready, goes, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
			w.emptying = func() { close(ready); <-goes }
			var at func(moment int) func()
			at = func(moment int) func() {
				return func() {
					if moment == begins {
						go func() { done <- w.seeToCanceled(ctx) }()
						select {
						case <-ready:
						case err := <-done: // nothing is due
							done <- err
						}
					}
					if moment == ends {
						close(goes)
						must(t, <-done)
						return
					}
					w.stripe.BeforeAnswer(at(moment + 1))
				}
			}
			w.afterPage(1, at(0))
			url, err := w.Checkout(ctx, ten, o)
			if len(w.emptied) == 0 {
				// The checkout was through before the last moment came.
				select {
				case <-goes:
				default:
					select {
					case <-ready:
						close(goes)
						must(t, <-done)
					default:
					}
				}
			}
			if gone := len(w.emptied) == 1; gone && url != "" || errors.Is(err, entity.ErrDeleted) != gone {
				t.Errorf("from %d to %d answers after the page: deleted %v, %q, %v", begins, ends, w.emptied, url, err)
			} else {
				both[gone]++
			}
		}
	}
	if both[true] < 2 || both[false] == 0 {
		t.Errorf("not each case was there: %v", both)
	}
}

func TestDeletionBreaksOff(t *testing.T) {
	for _, call := range []string{"AccountOf", "Transaction", "HoldDeletions", "CountDeletions", "SaveDeleted"} {
		w := dying(t)
		w.repo.fails = call
		w.told(t, theDay)
		w.repo.fails = ""
		if len(w.emptied) != 0 || !w.deletedAt(t).IsZero() {
			t.Errorf("%s: deleted %v", call, w.emptied)
		}
		w.dies(t, "after "+call, theDay+time.Hour)
	}
	w := dying(t)
	w.unemptied = down
	w.spared(t, "it fails", theDay)
	w.unemptied = nil
	w.dies(t, "it works again", theDay+time.Hour)
	// A server that is killed leaves that it was about to. Nobody else begins
	// for an hour, and then goes on.
	w = dying(t)
	w.emptying = func() { w.emptying = nil; panic("killed") }
	w.spared(t, "killed", theDay)
	w.spared(t, "right after", theDay+time.Minute)
	w.dies(t, "an hour later", theDay+time.Hour)
	// Nobody comes back for days: they are warned anew, and hold up nobody.
	w = dying(t)
	w.emptying = func() { w.emptying = nil; panic("killed") }
	w.spared(t, "killed", theDay)
	w.spared(t, "days later", theDay+3*day)
	if !slices.Equal(w.mails, []string{warned(now.Add(theDay + 3*day + warnsAhead))}) {
		t.Errorf("told %v", w.mails)
	}
}

// A plan that was on sale at the last warning and on the day may not have been
// in between: nobody could keep their data, and all worked on. They have the
// full time anew, whatever they were told.
func TestNothingWasOnSaleInBetween(t *testing.T) {
	for why, tells := range map[string]bool{"a date": false, "a warning": true} {
		w := canceled(t, true)
		w.tells(t, 0, isEnded)
		if tells {
			w.tells(t, theDay-warnsAhead, warned(now.Add(theDay)))
		}
		w.at = now.Add(theDay - 2*day)
		must(t, w.change(t, entity.PlanPro, func(p *entity.Plan) { p.State = entity.PlanOffSale }))
		w.at = now.Add(theDay + 100*day)
		for _, call := range []string{"SaveCanceledAnew", "SaveDeletedAgain"} {
			w.repo.fails = call
			if err := w.change(t, entity.PlanPro, onSale); !errors.Is(err, down) {
				t.Errorf("without %s: %v", call, err)
			}
			w.repo.fails = ""
		}
		must(t, w.change(t, entity.PlanPro, onSale))
		w.tells(t, theDay+100*day, isEnded)
		w.deletes(t, inFull(theDay+100*day+keeps))
		w.spared(t, why, theDay+100*day+keeps-warnsAhead)
		w.spared(t, why, theDay+100*day+keeps-time.Hour)
		w.dies(t, "on the new day after "+why, theDay+100*day+keeps)
	}
}

// Nor could they while the terms lacked something. A server that has yet to
// restart with these terms may tell them a date meanwhile, and that is not taken
// back again and again.
func TestTheTermsLackedSomethingInBetween(t *testing.T) {
	w := dying(t)
	w.at, w.Terms = now.Add(theDay-2*day), entity.Terms{URL: accepted.URL}
	w.repo.fails = "SaveCanceledAnew"
	if err := w.dropDates(ctx); !errors.Is(err, down) {
		t.Errorf("not written down: %v", err)
	}
	// Each round does it first, and nobody is seen to before it is done.
	w.repo.fails, w.Every = "SaveCanceledAnew", time.Millisecond
	running, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); w.runNotices(running) }()
	w.repo.twice(t)
	stop()
	<-done
	w.repo.fails = ""
	must(t, w.dropDates(ctx))
	w.tells(t, theDay-2*day)
	w.canceledAnew(ctx)
	w.Terms = accepted // the other server, which restarts soon
	w.tells(t, theDay-2*day+time.Minute)
	w.tells(t, theDay-2*day+time.Hour, isEnded)
	w.Terms = entity.Terms{URL: accepted.URL}
	must(t, w.dropDates(ctx))
	w.Terms = accepted
	w.tells(t, theDay-2*day+2*time.Hour)
	w.spared(t, "on the old day", theDay)
	w.spared(t, "until the new one", theDay-2*day+time.Hour+keeps-warnsAhead)
	w.dies(t, "on the new one", theDay-2*day+time.Hour+keeps)
}

// Whose account it is hears of it, or nothing of it is deleted: that another
// admin was told is not enough.
func TestTheOwnerIsToldFirst(t *testing.T) {
	w := canceled(t, true)
	w.member(t, 1, 5, 1) // comes before 10 in the list
	w.unreachable = map[int64]bool{10: true}
	w.tells(t, 0)
	w.tells(t, later)
	w.deletes(t, time.Time{})
	w.unreachable = map[int64]bool{5: true}
	w.tells(t, 2*later, isEnded)
	w.deletes(t, inFull(2*later+keeps))
	w.unreachable = map[int64]bool{10: true}
	w.spared(t, "the owner is not warned", theDay+3*later)
	if len(w.mails) != 0 {
		t.Errorf("told %v", w.mails)
	}
	// Without an address there is no way, and the others are told.
	w.unreachable, w.homeless = nil, map[int64]bool{10: true}
	w.tells(t, theDay+4*later, strings.Replace(warned(inFull(theDay+4*later+warnsAhead)), "10:", "5:", 1))
}

// No date outlives the setting, also when nobody can be told that it does not
// come: turned on again it deletes nothing for the full time.
func TestDeletingIsTurnedOffAndOn(t *testing.T) {
	w := dying(t)
	w.Deletes, w.noMail = false, true
	w.canceledAnew(ctx)
	w.spared(t, "off, and no mail goes", theDay-time.Hour)
	w.Deletes, w.noMail = true, false
	w.canceledAnew(ctx)
	w.spared(t, "on again", theDay)
	if !slices.Equal(w.mails, []string{isEnded}) {
		t.Errorf("told %v", w.mails)
	}
	w.spared(t, "until the new day", theDay+keeps-time.Hour)

	w = dying(t)
	w.noMail = true
	w.spared(t, "the server sends no mail", theDay)

	w = dying(t)
	w.Deletes, w.repo.fails = false, "SaveCanceledUndated"
	log := logged(t)
	w.canceledAnew(ctx)
	if !strings.Contains(log.String(), "could not be looked up") {
		t.Errorf("%s", log)
	}
}

// Only the organization's own account is emptied, and never root's.
func TestDeletionOfNoAccount(t *testing.T) {
	w := dying(t)
	must(t, w.db.Exec("UPDATE addon_authn_members SET id = 77").Error)
	w.spared(t, "of nobody's", theDay)
	w = dying(t)
	must(t, w.db.Exec("UPDATE addon_authn_members SET id = ?, user_id = ?", addon.RootAccountID, addon.RootAccountID).Error)
	w.spared(t, "root's", theDay)
}

// crowd is dying, with 12 organizations in all.
func crowd(t *testing.T) *world {
	t.Helper()
	w := canceled(t, true)
	for id := int64(2); id <= 12; id++ {
		w.organizations(t, id)
		w.member(t, id, 10*id, 1)
		customer := fmt.Sprintf("cus_%d", id)
		w.customer(t, id, customer, model.StatusActive)
		s := sub("canceled")
		s.ID, s.Ended = "sub_"+customer, now.Unix()
		w.stripe.Hold(customer, s)
		_, err := w.Refresh(ctx, id)
		must(t, err)
	}
	if n := len(w.told(t, 0)); n != 12 {
		t.Fatalf("%d were told", n)
	}
	if n := len(w.told(t, theDay-warnsAhead)); n != 12 {
		t.Fatalf("%d were warned", n)
	}
	return w
}

func TestTenADay(t *testing.T) {
	w := crowd(t)
	log := logged(t)
	w.told(t, theDay)
	if len(w.emptied) != mostDeleted || !strings.Contains(log.String(), `"organizations":2,"most_a_day":10`) {
		t.Errorf("deleted %d: %s", len(w.emptied), log)
	}
	// They wait for their turn, seen each hour, and hear nothing more.
	for h := time.Hour; h < day; h += time.Hour {
		w.tells(t, theDay+h)
	}
	if len(w.emptied) != mostDeleted {
		t.Errorf("deleted %d within a day", len(w.emptied))
	}
	w.tells(t, theDay+day+time.Hour)
	if slices.Sort(w.emptied); len(w.emptied) != 12 || len(slices.Compact(w.emptied)) != 12 {
		t.Errorf("deleted %v", w.emptied)
	}
}

// What waits for its turn is warned anew if nobody saw to it for a day, and
// told that it stays once deleting is off.
func TestWhoWaitsForTheirTurn(t *testing.T) {
	w := crowd(t)
	w.told(t, theDay)
	if n := len(w.told(t, theDay+3*day)); n != 2 || !strings.Contains(w.mails[0], "Your data is deleted from") || len(w.emptied) != mostDeleted {
		t.Errorf("%d were warned: %v; deleted %d", n, w.mails, len(w.emptied))
	}

	w = crowd(t)
	w.told(t, theDay)
	w.Deletes = false
	w.canceledAnew(ctx)
	if n := len(w.told(t, theDay+time.Hour)); n != 2 || !strings.Contains(w.mails[0], "Your data is not deleted") {
		t.Errorf("%d hear that it stays: %v", n, w.mails)
	}

	// While nothing is on sale nobody could keep it: they are warned anew.
	w = crowd(t)
	w.told(t, theDay)
	must(t, w.db.Exec("UPDATE addon_stripe_plans SET state = ? WHERE id = ?", model.PlanDraft, entity.PlanPro).Error)
	for d := theDay + time.Hour; d < theDay+3*day; d += 6 * time.Hour {
		w.tells(t, d)
	}
	must(t, w.db.Exec("UPDATE addon_stripe_plans SET state = ? WHERE id = ?", model.PlanOnSale, entity.PlanPro).Error)
	if n := len(w.told(t, theDay+4*day)); n != 2 || len(w.emptied) != mostDeleted {
		t.Errorf("%d were warned, deleted %d", n, len(w.emptied))
	}
}

// Of two servers one deletes, one at a time.
func TestOneServerDeletes(t *testing.T) {
	w := crowd(t)
	at := 0
	w.emptying = func() {
		at++
		if at > 1 {
			return
		}
		// The other one looks while the first is at it.
		before := len(w.emptied)
		must(t, w.seeToCanceled(context.WithoutCancel(ctx)))
		if len(w.emptied) != before {
			t.Errorf("another one deleted %v meanwhile", w.emptied)
		}
	}
	w.told(t, theDay)
	if len(w.emptied) != 1 {
		t.Errorf("deleted %v", w.emptied)
	}
	w.told(t, theDay+time.Hour)
	if len(w.emptied) != mostDeleted {
		t.Errorf("then %d", len(w.emptied))
	}
}

// They went on with a subscription that was made in Stripe by hand. After it
// the end of ours counts again, and nothing that was told of it does.
func TestAHandMadeSubscriptionEndsTheWarnings(t *testing.T) {
	w := dying(t)
	ours := w.stripe.Held("cus_1")[0]
	theirs := sub("active")
	theirs.ID, theirs.Price = "sub_hand", "price_hand"
	w.stripe.Hold("cus_1", ours, theirs)
	w.at, w.repo.fails = now.Add(theDay-2*day), "ForgetCanceled"
	if _, err := w.Refresh(ctx, 1); !errors.Is(err, down) {
		t.Fatalf("not forgotten: %v", err)
	}
	w.repo.fails = ""
	s, err := w.Refresh(ctx, 1)
	must(t, err)
	if !s.UnknownPrice {
		t.Fatalf("read as %+v", s)
	}
	w.stripe.Hold("cus_1", ours)
	w.at = now.Add(theDay - day)
	s, err = w.Refresh(ctx, 1)
	must(t, err)
	if !s.IsCanceled() || !s.EndedAt.Equal(now) {
		t.Fatalf("then as %+v", s)
	}
	w.tells(t, theDay-day, isEnded)
	w.spared(t, "on the old day", theDay)
	w.deletes(t, now.Add(theDay-day+keeps))
}

// Whoever could not choose a plan before the day, as no server ran, is warned
// again.
func TestNoServerRanOnTheDay(t *testing.T) {
	for off, warns := range map[time.Duration]bool{later: false, later + time.Second: true, 20 * time.Hour: true} {
		w := dying(t)
		w.at = now.Add(theDay - time.Minute)
		must(t, w.seen(ctx))
		w.at = w.at.Add(off)
		w.repo.fails = "SaveSeenAgain"
		if err := w.seen(ctx); !errors.Is(err, down) {
			t.Errorf("not written down: %v", err)
		}
		w.repo.fails = ""
		must(t, w.seen(ctx))
		must(t, w.seen(ctx))
		d := w.at.Sub(now)
		if !warns {
			w.dies(t, "after a restart", d)
			continue
		}
		w.spared(t, "after "+off.String(), d)
		if day := inFull(d + warnsAhead); !slices.Equal(w.mails, []string{warned(day)}) {
			t.Errorf("after %v: told %v, want %v", off, w.mails, day)
		}
	}
}

// A server that is off each night warns nobody again and again, and those that
// wait for their turn keep it.
func TestTheServerIsOffEachNight(t *testing.T) {
	w := dying(t)
	night := func(d time.Duration) {
		w.at = now.Add(d - 8*time.Hour)
		must(t, w.seen(ctx))
		w.at = now.Add(d)
		must(t, w.seen(ctx))
	}
	for _, before := range []time.Duration{2 * day, day, time.Minute} {
		night(theDay - before)
		w.tells(t, theDay-before)
	}
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET canceled_due_at = ?", now.Add(theDay)).Error)
	night(theDay + 10*time.Hour)
	w.dies(t, "it had its turn", theDay+10*time.Hour)
}

// What the emails say of the organization must be true until the end: the plan
// goes off sale, or root becomes an admin, while Stripe is asked.
func TestItChangesWhileItBegins(t *testing.T) {
	for why, change := range map[string]func(t *testing.T, w *world){
		"no plan is on sale": func(t *testing.T, w *world) {
			must(t, w.change(t, entity.PlanPro, func(p *entity.Plan) { p.State = entity.PlanOffSale }))
		},
		"root is an admin": func(t *testing.T, w *world) { w.member(t, 1, addon.RootAccountID, 1) },
		"it is not known":  func(_ *testing.T, w *world) { w.repo.fails = "ListPlans" },
	} {
		w := dying(t)
		w.emptying = func() { w.emptying = nil; change(t, w) }
		w.spared(t, why, theDay)
		w.repo.fails = ""
	}
}

// Whoever could work again after the deletion has data again, or has not.
func TestDataAfterTheDeletion(t *testing.T) {
	for why, again := range map[string]func(t *testing.T, w *world){
		"the add-on was off": func(t *testing.T, w *world) {
			must(t, w.repo.SaveSeen(ctx, entity.PlanFree, w.at))
			w.at = w.at.Add(3 * day)
			must(t, w.reopen(ctx))
			b, err := w.Billing(ctx, ten)
			must(t, err)
			if !b.Reopened || b.DataDeletedAt().IsZero() {
				t.Errorf("their page says %+v", b.Subscription)
			}
			_, err = w.Decide(ctx, entity.Decision{Selling: true})
			must(t, err)
		},
		"the add-on was off for some hours": func(t *testing.T, w *world) {
			must(t, w.seen(ctx))
			w.at = w.at.Add(5 * time.Hour)
			must(t, w.reopen(ctx))
			must(t, w.seen(ctx))
		},
		"no plan was on sale": func(t *testing.T, w *world) {
			must(t, w.change(t, entity.PlanPro, func(p *entity.Plan) { p.State = entity.PlanOffSale }))
			w.at = w.at.Add(3 * day)
			must(t, w.change(t, entity.PlanPro, onSale))
		},
		"the terms lacked something": func(t *testing.T, w *world) {
			w.Terms = entity.Terms{URL: accepted.URL}
			must(t, w.dropDates(ctx))
			w.nothing = true // so far, but they work
			w.tells(t, w.at.Sub(now)+later)
			w.at = w.at.Add(3 * day)
			must(t, w.repo.SaveSeen(ctx, entity.PlanFree, w.at)) // a server ran all the time
			w.Terms = accepted
			must(t, w.seen(ctx))
		},
	} {
		for _, has := range []bool{true, false} {
			w := dying(t)
			w.dies(t, why, theDay)
			again(t, w)
			d := w.at.Sub(now)
			w.uncounted = down
			w.tells(t, d)
			w.uncounted, w.nothing = nil, !has
			if !has && why == "the add-on was off" {
				w.uncounted = addon.ErrNotFound // the account went just now
			}
			if !has {
				w.tells(t, d+later)
				if !w.deletedAt(t).Equal(now.Add(theDay)) {
					t.Errorf("%s: deleted at %v", why, w.deletedAt(t))
				}
				w.tells(t, d+30*day)
				continue
			}
			w.tells(t, d+later, isEnded)
			w.deletes(t, inFull(d+later+keeps))
			if !w.deletedAt(t).IsZero() {
				t.Errorf("%s: there is data, and the page says it was deleted", why)
			}
		}
	}
}

// However they could work again, no email says that data is there which was
// deleted before.
func TestTheDeletionStaysKnown(t *testing.T) {
	for why, again := range map[string]func(t *testing.T, w *world){
		"the terms lacked something, and the add-on was off for days": func(t *testing.T, w *world) {
			w.Terms = entity.Terms{URL: accepted.URL}
			must(t, w.dropDates(ctx))
			must(t, w.repo.SaveSeen(ctx, entity.PlanFree, w.at))
			w.at, w.Terms = w.at.Add(3*day), accepted
			must(t, w.reopen(ctx))
			_, err := w.Decide(ctx, entity.Decision{Selling: true})
			must(t, err)
		},
		"they had a subscription made by hand": func(t *testing.T, w *world) {
			ours, theirs := w.stripe.Held("cus_1")[0], sub("active")
			theirs.ID, theirs.Price = "sub_hand", "price_hand"
			w.stripe.Hold("cus_1", ours, theirs)
			for range 2 { // each day it is read
				w.at = w.at.Add(day)
				_, err := w.Refresh(ctx, 1)
				must(t, err)
				w.tells(t, w.at.Sub(now))
			}
			w.stripe.Hold("cus_1", ours)
			w.at = w.at.Add(day)
			_, err := w.Refresh(ctx, 1)
			must(t, err)
		},
	} {
		for _, has := range []bool{true, false} {
			w := dying(t)
			w.dies(t, why, theDay)
			w.nothing = !has
			again(t, w)
			d := w.at.Sub(now)
			if !has {
				w.tells(t, d)
				if !w.deletedAt(t).Equal(now.Add(theDay)) {
					t.Errorf("%s: deleted at %v", why, w.deletedAt(t))
				}
				w.tells(t, d+30*day)
				continue
			}
			w.tells(t, d, isEnded)
			w.deletes(t, inFull(d+keeps))
			if !w.deletedAt(t).IsZero() {
				t.Errorf("%s: there is data, and the page says it was deleted", why)
			}
		}
	}
}

// A date that does not count now is on nobody's page.
func TestNoDateWithoutAPlanOnSale(t *testing.T) {
	w := dying(t)
	for _, state := range []entity.PlanState{entity.PlanOffSale, entity.PlanOnSale} {
		must(t, w.change(t, entity.PlanPro, func(p *entity.Plan) { onSale(p); p.State = state }))
		w.told(t, theDay-day) // once it is on sale again they are told a new one
		b, err := w.Billing(ctx, ten)
		must(t, err)
		if b.DeletesAt().IsZero() != (state == entity.PlanOffSale) {
			t.Errorf("%v: their page says %v", state, b.DeletesAt())
		}
	}
}

// Servers that restart one after the other with the switch off write nobody a
// new date.
func TestTheSwitchGoesOffServerByServer(t *testing.T) {
	w := dying(t)
	w.at = now.Add(theDay - day)
	w.Deletes = false
	w.canceledAnew(ctx)
	w.canceledAnew(ctx)
	w.Deletes = true // of the server that has yet to restart
	w.tells(t, theDay-day+later-time.Second)
	w.Deletes = false
	w.tells(t, theDay-day+later, isStayed)
}
