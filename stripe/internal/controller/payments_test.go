// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq-pro/stripe/internal/stripetest"
)

// reminded sees to the payments at the time at, and is the emails that went.
func (w *world) reminded(t *testing.T, at time.Time) []string {
	t.Helper()
	w.at, w.mails, w.bodies = at, nil, nil
	must(t, w.seeToPayments(ctx))
	return w.mails
}

// Whoever has a trial is told three days before they pay, whoever pays by the
// year five weeks before, and both once.
func TestToldBeforeAPayment(t *testing.T) {
	for name, tc := range map[string]struct {
		period  entity.Period
		status  string
		ahead   time.Duration
		subject string
		says    []string
	}{
		"a trial":   {entity.PeriodMonth, "trialing", 3 * day, "Your trial ends on ", []string{"you pay $20.00 + tax. It renews by itself every month until you cancel."}},
		"by a year": {entity.PeriodYear, "active", 35 * day, "Your subscription renews on ", []string{"you then pay $200.00 + tax."}},
	} {
		w := subscribed(t, tc.period)
		w.stripe.Tax(175)
		paid := now.Add(100 * day)
		w.hold(t, func(s *stripetest.Subscription) { s.Status, s.PaidUntil = tc.status, paid.Unix() })
		_, err := w.Refresh(ctx, 1)
		must(t, err)
		want := []string{"7: " + tc.subject + whole(paid)}
		if got := w.reminded(t, paid.Add(-tc.ahead-time.Minute)); got != nil {
			t.Errorf("%s, too early: %q", name, got)
		}
		if got := w.reminded(t, paid.Add(-tc.ahead)); !slices.Equal(got, want) {
			t.Fatalf("%s: %q, want %q", name, got, want)
		}
		for _, says := range append(tc.says, date(paid), `"Personal"`, "cancel before then", "https://app.example/", "Manage subscription") {
			if !strings.Contains(w.bodies[0], says) {
				t.Errorf("%s does not say %q: %s", name, says, w.bodies[0])
			}
		}
		if got := w.reminded(t, paid.Add(-day)); got != nil {
			t.Errorf("%s, again: %q", name, got)
		}
		// Another date is another payment.
		later := paid.Add(10 * day)
		w.hold(t, func(s *stripetest.Subscription) { s.PaidUntil = later.Unix() })
		_, err = w.Refresh(ctx, 1)
		must(t, err)
		if got := w.reminded(t, later.Add(-day)); !slices.Equal(got, []string{"7: " + tc.subject + whole(later)}) {
			t.Errorf("%s, of another date: %q", name, got)
		}
	}
}

// Nobody is told of a payment that does not come, or by the month.
func TestNotToldOfAPayment(t *testing.T) {
	for name, change := range map[string]func(*stripetest.Subscription){
		"by the month": func(*stripetest.Subscription) {}, "cancelled": func(s *stripetest.Subscription) { s.Status, s.AtPeriodEnd = "trialing", true },
		"past due": func(s *stripetest.Subscription) { s.Status = "past_due" },
	} {
		w := subscribed(t, entity.PeriodMonth)
		paid := now.Add(2 * day)
		w.hold(t, func(s *stripetest.Subscription) { s.Status, s.PaidUntil = "active", paid.Unix(); change(s) })
		_, err := w.Refresh(ctx, 1)
		must(t, err)
		for _, mail := range w.reminded(t, now) {
			if mail != "7: Your subscription is cancelled" {
				t.Errorf("%s: %q", name, mail)
			}
		}
	}
}

// Who cancelled is told until when it works, and again if they do so anew.
func TestToldOfACancel(t *testing.T) {
	w := subscribed(t, entity.PeriodMonth)
	ends := now.Add(20 * day)
	cancels := func(at time.Time) {
		t.Helper()
		w.hold(t, func(s *stripetest.Subscription) {
			s.Status, s.PaidUntil, s.CancelAt = "active", ends.Unix(), max(at.Unix(), 0)
		})
		_, err := w.Refresh(ctx, 1)
		must(t, err)
	}
	want := []string{"7: Your subscription is cancelled"}
	cancels(ends)
	if got := w.reminded(t, now); !slices.Equal(got, want) || !strings.Contains(w.bodies[0], "Everything works until "+date(ends)) {
		t.Errorf("cancelled: %q, %q", got, w.bodies)
	}
	if got := w.reminded(t, now.Add(day)); got != nil {
		t.Errorf("again: %q", got)
	}
	cancels(ends.Add(day))
	if got := w.reminded(t, now.Add(2*day)); !slices.Equal(got, want) {
		t.Errorf("for another day: %q", got)
	}
	if got := w.reminded(t, ends.Add(2*day)); got != nil {
		t.Errorf("when it is over: %q", got)
	}
}

// What cannot be sent is tried again an hour later, and never while Stripe says
// something else or nothing.
func TestAPaymentIsToldLater(t *testing.T) {
	paid := now.Add(2 * day)
	trial := func(t *testing.T) *world {
		t.Helper()
		w := subscribed(t, entity.PeriodMonth)
		w.hold(t, func(s *stripetest.Subscription) { s.Status, s.PaidUntil = "trialing", paid.Unix() })
		_, err := w.Refresh(ctx, 1)
		must(t, err)
		return w
	}
	want := []string{"7: Your trial ends on " + whole(paid)}
	for name, tc := range map[string]struct{ breaks, mends func(*world) }{
		"Stripe is away":     {func(w *world) { w.stripe.Fail(http.StatusInternalServerError) }, func(w *world) { w.stripe.Fail(0) }},
		"no amount":          {func(w *world) { w.stripe.Break("/v1/invoices", http.StatusInternalServerError, false) }, func(*world) {}},
		"no address answers": {func(w *world) { w.unreachable = map[int64]bool{ada.UserID: true} }, func(w *world) { w.unreachable = nil }},
	} {
		w := trial(t)
		tc.breaks(w)
		if got := w.reminded(t, now); got != nil {
			t.Errorf("%s: %q", name, got)
		}
		tc.mends(w)
		if got := w.reminded(t, now.Add(time.Minute)); got != nil {
			t.Errorf("%s, while it is claimed: %q", name, got)
		}
		if got := w.reminded(t, now.Add(later)); !slices.Equal(got, want) {
			t.Errorf("%s, an hour later: %q", name, got)
		}
	}

	// Stripe says another date, which is not told of yet.
	w := trial(t)
	w.hold(t, func(s *stripetest.Subscription) { s.PaidUntil = now.Add(9 * day).Unix() })
	if got := w.reminded(t, now); got != nil {
		t.Errorf("of a date that is another now: %q", got)
	}

	// Nobody has an address: that is not tried for ever.
	w = trial(t)
	w.homeless = map[int64]bool{ada.UserID: true}
	if got := w.reminded(t, now); got != nil {
		t.Errorf("without an address: %q", got)
	}
	var sent model.Notice
	if must(t, w.db.Take(&sent).Error); sent.SentAt == nil {
		t.Errorf("tried again: %+v", sent)
	}

	// Without email nothing is claimed.
	w = trial(t)
	w.noMail = true
	if got := w.reminded(t, now); got != nil || w.db.Take(&model.Notice{}).Error == nil {
		t.Errorf("without email: %q", got)
	}
	w.noMail = false
	for _, fails := range []string{"ListNoticesDue", "ClaimNotice"} {
		w.repo.fails = fails
		if err := w.seeToPayments(ctx); !errors.Is(err, down) || w.mails != nil {
			t.Errorf("without %s: %v, %q", fails, err, w.mails)
		}
	}
	w.repo.fails = ""
	claim := model.Notice{OrganizationID: 1, Kind: model.NoticeTrialEnds, About: paid}
	if err := w.tellOfPayment(ctx, notices[0], claim, &round{hung: 2}); !errors.Is(err, errSilent) || w.mails != nil {
		t.Errorf("while the mail server hangs: %v", err)
	}
	w.repo.fails, w.repo.spares = "ListPrices", new(int)
	*w.repo.spares = 1 // the reading
	if err := w.tellOfPayment(ctx, notices[0], claim, &round{}); !errors.Is(err, down) || w.mails != nil {
		t.Errorf("without its price: %v", err)
	}
	w.repo.fails, w.repo.spares = "", nil
}

// While Stripe is away the others wait for the next round, and the server goes
// on trying.
func TestPaymentsWhileStripeIsAway(t *testing.T) {
	log := logged(t)
	w := start(t)
	paid := now.Add(day)
	for id := range int64(3) {
		w.organizations(t, id+1)
		w.customer(t, id+1, []string{"cus_1", "cus_2", "cus_3"}[id], model.StatusTrial)
	}
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET paid_until = ?", paid).Error)
	w.stripe.Fail(http.StatusInternalServerError)
	if err := w.seeToPayments(ctx); err == nil {
		t.Error("Stripe is away, and it goes on")
	}
	var claimed int64
	if must(t, w.db.Model(&model.Notice{}).Count(&claimed).Error); claimed != 2 {
		t.Errorf("%d were tried, want 2", claimed)
	}
	w.repo.fails, w.Every = "ListNoticesDue", time.Millisecond
	running, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); w.runNotices(running) }()
	time.Sleep(50 * time.Millisecond)
	stop()
	<-done
	if n := strings.Count(log.String(), "not everybody could be told of their next payment"); n < 2 {
		t.Errorf("tried %d times: %s", n, log)
	}
}
