// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq-pro/stripe/internal/stripetest"
)

// unwelcomed has Ada subscribed, and the email of what she agreed to due.
func unwelcomed(t *testing.T) *world {
	t.Helper()
	w := subscribed(t, entity.PeriodMonth)
	w.begins(t, 14)
	must(t, w.db.Where("1 = 1").Delete(&model.Notice{}).Error)
	return w
}

// A server that was frozen since it claimed an email sends nothing: the claim
// is over, and another one has sent it.
func TestAServerThatWasFrozenTellsNobody(t *testing.T) {
	w := canceled(t, true)
	w.repo.telling = func() { w.at = w.at.Add(later) }
	w.tells(t, 0)
	w.tells(t, later, isEnded)

	w = onFree(t, 1)
	w.end(t, entity.EndFree{EndsAt: now.Add(30 * day)})
	w.repo.telling = func() { w.at = w.at.Add(later) }
	if got := w.after(t, 0); got != nil {
		t.Errorf("of the Free plan: %q", got)
	}
	if got := w.after(t, later); len(got) != 1 {
		t.Errorf("of the Free plan, then: %q", got)
	}

	w = unwelcomed(t)
	w.repo.telling = func() { w.at = w.at.Add(soon) }
	if got := w.reminded(t, now); got != nil {
		t.Errorf("of the subscription: %q", got)
	}
	if got := w.reminded(t, now.Add(2*soon)); len(got) != 1 {
		t.Errorf("of the subscription, then: %q", got)
	}
}

// An email that the mail server took without an answer may have gone, and does
// not go again each hour.
func TestWhatMayHaveGoneWaitsADay(t *testing.T) {
	for name, c := range map[string]struct {
		start func(t *testing.T) *world
		tell  func(w *world, t *testing.T, d time.Duration) []string
	}{
		"of a payment": {unwelcomed, func(w *world, t *testing.T, d time.Duration) []string { return w.reminded(t, now.Add(d)) }},
		"of Free, unheard so far": {func(t *testing.T) *world {
			w := onFree(t, 1)
			w.end(t, entity.EndFree{EndsAt: now.Add(30 * day)})
			return w
		}, (*world).after},
		"of Free, told before": {func(t *testing.T) *world {
			w := onFree(t, 1)
			w.end(t, entity.EndFree{EndsAt: now.Add(20 * day)})
			w.after(t, -10*day)
			return w
		}, func(w *world, t *testing.T, d time.Duration) []string { return w.after(t, 13*day+d) }},
	} {
		w := c.start(t)
		works, limit := w.Email, w.mailTime
		hangs := make(chan struct{})
		w.mailTime = 20 * time.Millisecond
		w.Email = func(context.Context, int64, string, string) error { <-hangs; return nil }
		c.tell(w, t, 0)
		close(hangs)
		w.Email, w.mailTime = works, limit
		if got := c.tell(w, t, 2*later); got != nil {
			t.Errorf("%s: two hours later %q", name, got)
		}
		if got := c.tell(w, t, day+later); len(got) != 1 {
			t.Errorf("%s: a day later %q", name, got)
		}
	}
}

// A claim made by a server whose clock is a little ahead stands when another
// one starts, and so does the wait for what may have gone of the end of Free.
func TestAClaimOfAClockThatIsAhead(t *testing.T) {
	ahead := now.Add(later + time.Minute).Unix()
	w := canceled(t, true)
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET canceled_ended_at = ended_at, canceled_notice_at = ?", ahead).Error)
	w.canceledAnew(ctx)
	if got := w.row(t, 1).CanceledNoticeAt; got != ahead {
		t.Errorf("the claim is moved to %d", got)
	}

	w = onFree(t, 1)
	running, stop := context.WithCancel(ctx)
	stop()
	w.runNotices(running)
	if w.repo.anew.Before(now.Add(day + time.Minute)) {
		t.Errorf("what may have gone goes again from %v on", w.repo.anew)
	}
}

// Once an account is emptied nobody is told that all is there until a later
// date, nor is a plan sold, however long no server ran or Stripe was away.
func TestADeletionThatStopsForLong(t *testing.T) {
	w := shared(t)
	n := 0
	w.emptying = func() {
		if n++; n == 2 {
			w.repo.fails = "SaveEmptying"
		}
	}
	w.told(t, theDay)
	w.repo.fails, w.emptying = "", nil
	if len(w.emptied) != 1 {
		t.Fatalf("emptied %v", w.emptied)
	}
	w.at = now.Add(theDay + 3*day)
	must(t, w.repo.SaveCanceledMissed(ctx, w.at, true))
	if _, err := w.canSubscribe(ctx, 1, checkout{}); !errors.Is(err, entity.ErrDeleting) {
		t.Errorf("a plan in between: %v", err)
	}
	w.tells(t, theDay+3*day)
	if w.deletedAt(t).IsZero() {
		t.Error("it is not finished")
	}
}

// What panics ends itself, not the server, and holds up nothing after it.
func TestAPanicInTheBackground(t *testing.T) {
	log := logged(t)
	if err := guard("a step", func() error { panic("broken") }); !errors.Is(err, errPanicked) {
		t.Errorf("a step that panics: %v", err)
	}
	if err := guard("a step", func() error { return down }); !errors.Is(err, down) {
		t.Errorf("one that fails: %v", err)
	}
	w := onFree(t, 1, 2)
	w.end(t, entity.EndFree{EndsAt: now.Add(30 * day)})
	works := w.Email
	w.Email = func(ctx context.Context, id int64, subject, body string) error {
		if id == 10 {
			panic("broken")
		}
		return works(ctx, id, subject, body)
	}
	if got := w.after(t, 0); len(got) != 1 || !strings.HasPrefix(got[0], "20") {
		t.Errorf("told %q", got)
	}
	if n := strings.Count(log.String(), "recovered from a panic"); n != 2 {
		t.Errorf("%d panics in the log: %s", n, log)
	}

	w = canceled(t, true)
	w.organizations(t, 2)
	w.customer(t, 2, "cus_2", model.StatusActive)
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET next_sync_at = ?", now.Add(-day).Unix()).Error)
	read := 0
	w.repo.reading = func() {
		if read++; read == 1 {
			panic("broken")
		}
	}
	must(t, w.readDue(ctx))
	if read != 2 {
		t.Errorf("read %d", read)
	}
}

// What may have gone is sent again before the time that it tells of, however
// near that is.
func TestAfterSilence(t *testing.T) {
	claimed := now.Add(later)
	for name, c := range map[string]struct{ before, want time.Time }{
		"of no time":       {time.Time{}, now.Add(day)},
		"of the past":      {now.Add(-day), now.Add(day)},
		"of a later week":  {now.Add(week), now.Add(day)},
		"of tomorrow":      {now.Add(day), now.Add(day / 2)},
		"of the next hour": {now.Add(later), claimed},
	} {
		if got := afterSilence(now, c.before, claimed); !got.Equal(c.want) {
			t.Errorf("%s: %v, not %v", name, got, c.want)
		}
	}
}

// The last email before an end goes before it, also where the mail server gave
// no answer the first time.
func TestTheLastEmailBeforeAnEnd(t *testing.T) {
	silent := func(w *world, tell func()) {
		works, limit := w.Email, w.mailTime
		hangs := make(chan struct{})
		w.mailTime = 20 * time.Millisecond
		w.Email = func(context.Context, int64, string, string) error { <-hangs; return nil }
		tell()
		close(hangs)
		w.Email, w.mailTime = works, limit
	}
	w := onFree(t, 1)
	w.end(t, entity.EndFree{EndsAt: now.Add(8 * day)})
	w.after(t, 0)
	silent(w, func() { w.after(t, 7*day) })
	if got := w.after(t, 7*day+day/2); len(got) != 1 {
		t.Errorf("of Free, half a day before: %q", got)
	}

	w = subscribed(t, entity.PeriodMonth)
	w.begins(t, 14)
	w.reminded(t, now)
	w.hold(t, func(s *stripetest.Subscription) { s.CancelAt = now.Add(day).Unix() })
	_, err := w.Refresh(ctx, 1)
	must(t, err)
	silent(w, func() { w.reminded(t, now) })
	if got := w.reminded(t, now.Add(day/2+time.Minute)); len(got) != 1 {
		t.Errorf("of a subscription, half a day before: %q", got)
	}
}

// A claim is by the clock on the wall: Go's other one stands still while the
// machine is suspended.
func TestAClaimIsByTheClockOnTheWall(t *testing.T) {
	w := onFree(t, 1)
	w.Now = time.Now
	seen := 0
	due := func(context.Context, time.Time, int) ([]model.Subscription, error) {
		return make([]model.Subscription, 1-seen), nil
	}
	must(t, w.seeToDue(ctx, due, func(_ model.Subscription, claimed time.Time, _ *round) error {
		seen++
		if strings.Contains(claimed.String(), "m=") {
			t.Errorf("claimed until %v", claimed)
		}
		return nil
	}))
	if seen != 1 {
		t.Errorf("saw to %d", seen)
	}
}
