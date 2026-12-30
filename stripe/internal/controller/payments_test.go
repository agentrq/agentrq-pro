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

// A subscription that an older release stored has no beginning and no consent. It
// is read as any other, and nobody gets an email because the server is newer.
func TestBoughtBeforeAnUpdate(t *testing.T) {
	was := contractsFrom
	contractsFrom = theLaw
	defer func() { contractsFrom = was }()
	w := subscribed(t, entity.PeriodMonth)
	began, ends := now, now.Add(14*day)
	w.hold(t, func(s *stripetest.Subscription) {
		s.Status, s.Seats, s.Began, s.TrialEnd, s.PaidUntil, s.Country = "trialing", 2, began.Unix(), ends.Unix(), ends.Unix(), "GB"
	})
	_, err := w.Refresh(ctx, 1)
	must(t, err, w.db.Exec("UPDATE addon_stripe_subscriptions SET began_at = NULL").Error, w.db.Exec("DELETE FROM addon_stripe_consents").Error)
	if b, err := w.Billing(ctx, ada); err != nil || b.Status != entity.StatusTrial || b.Seats != 2 || !b.PaidUntil.Equal(ends) || b.Plan.ID != entity.PlanPro {
		t.Errorf("stored: %+v, %v", b, err)
	}
	var got []string
	for at := began.Add(10 * time.Hour); at.Before(began.Add(40 * day)); at = at.Add(6 * time.Hour) {
		if at.After(ends) && w.held().Status == "trialing" {
			w.hold(t, func(s *stripetest.Subscription) {
				s.Status, s.PaidFrom, s.PaidUntil = "active", ends.Unix(), ends.AddDate(0, 1, 0).Unix()
			})
		}
		w.at = at
		must(t, w.readDue(ctx))
		got = append(got, w.reminded(t, at)...)
	}
	if len(got) != 1 || !strings.Contains(got[0], "Your trial ends on ") {
		t.Errorf("emails %q", got)
	}
}

// Whoever pays in a currency of their own is told that the rate changes, before
// any payment that an email names in dollars.
func TestToldOfTheirOwnCurrency(t *testing.T) {
	for period, status := range map[entity.Period]string{entity.PeriodMonth: "trialing", entity.PeriodYear: "active"} {
		for pays, says := range map[string]bool{"eur": true, "usd": false, "": false} {
			w := subscribed(t, period)
			w.renewed(t, func(s *stripetest.Subscription) { s.Status, s.PaidUntil, s.Pays = status, now.Add(20*day).Unix(), pays })
			if got := w.reminded(t, now.Add(18*day)); len(got) != 1 || strings.Contains(w.bodies[0], "\n\nYou pay in EUR. The prices are in US dollars, and each payment is turned into EUR at the exchange rate of its day.\n\n") != says || strings.Contains(w.bodies[0], "exchange rate") != says {
				t.Errorf("%s, in %q: %q %q", status, pays, got, w.bodies)
			}
		}
	}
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
		"a trial":   {entity.PeriodMonth, "trialing", 3 * day, "Your trial ends on ", []string{"You then pay $20.00 + tax for the first time. It renews by itself every month until you cancel."}},
		"by a year": {entity.PeriodYear, "active", 35 * day, "Your subscription renews on ", []string{"You then pay $200.00 + tax for the next year, and need not do anything for it."}},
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
		for _, says := range append(tc.says, date(paid), `"Person 7’s organization"`, "cancel before then", "https://app.example/settings?tab=addon-stripe-billing&organization=00000000001\n", "Manage subscription") {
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

// A reminder with a discount names Stripe's amount, that it can end with it, and
// the prices without it. Without a discount, or a payment after it, nothing of that.
func TestRemindedOfADiscount(t *testing.T) {
	const has = " There is a discount on your subscription, and the amount above is with whatever is left of it by then. It can end with that payment."
	paid := now.Add(100 * day)
	for name, tc := range map[string]struct {
		period entity.Period
		change func(*stripetest.Subscription)
		says   string
		not    string
	}{
		"a trial": {entity.PeriodMonth, func(s *stripetest.Subscription) { s.Status = "trialing" },
			"You then pay $0.00 for the first time. It renews by itself every month until you cancel.\n\n" + has[1:] + " Without it you pay the standard prices: 1 seat for $20.00 a month each.\n\nIf you do not want that,", "tax"},
		"a trial in the United Kingdom": {entity.PeriodMonth, func(s *stripetest.Subscription) { s.Status, s.Country = "trialing", "GB" },
			has[1:] + " Without it you pay the standard prices: 1 seat for $20.00 a month each.\n\nWhat you pay if you do not cancel before then:\n- $0.00 on ", "tax"},
		"a year, with agents, of Stripe's own": {entity.PeriodYear, func(s *stripetest.Subscription) { s.Seats, s.Agents, s.Managed = 3, 2, true },
			has[1:] + " Without it you pay the standard prices: 3 seats for $200.00 a year each and 2 additional agent connections for $10.00 a year each, + tax where it applies.", "month"},
		"a change that waits": {entity.PeriodYear, func(s *stripetest.Subscription) {
			s.Schedule, s.Next = "sub_sched_9", &stripetest.Subscription{Seats: 2, Price: s.Price}
		}, "Without it you pay the standard prices: 2 seats for $200.00 a year each.", "1 seat"},
		"a change to a price of Stripe's": {entity.PeriodYear, func(s *stripetest.Subscription) {
			s.Schedule, s.Next = "sub_sched_9", &stripetest.Subscription{Seats: 1, Price: "price_foreign"}
		}, "It can end with that payment.\n\nIf you do not want that,", "standard prices"},
		"none after it": {entity.PeriodYear, func(s *stripetest.Subscription) {
			s.Country, s.PaysUntil, s.CancelAt = "GB", paid.AddDate(1, 0, 0).Unix(), paid.AddDate(1, 0, 0).Unix()
		}, "nothing is due after that", "discount"},
		"no discount": {entity.PeriodYear, func(s *stripetest.Subscription) { s.Discount = "" }, "You then pay $200.00 for the next year", "discount"},
	} {
		w := subscribed(t, tc.period)
		w.hold(t, func(s *stripetest.Subscription) {
			s.PaidUntil, s.Discount, s.Managed = paid.Unix(), "di_checkout", false
			tc.change(s)
		})
		_, err := w.Refresh(ctx, 1)
		must(t, err)
		w.reminded(t, paid.Add(-2*day))
		var body string
		for _, b := range w.bodies {
			if strings.Contains(b, "You then pay ") {
				body = b
			}
		}
		if !strings.Contains(body, tc.says) || strings.Contains(body, tc.not) {
			t.Errorf("%s: want %q and not %q: %q", name, tc.says, tc.not, w.bodies)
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
	// Taken back and cancelled anew, for the same day.
	w.at = now.Add(2 * day)
	cancels(time.Time{})
	if got := w.reminded(t, now.Add(2*day)); got != nil {
		t.Errorf("taken back: %q", got)
	}
	cancels(ends.Add(day))
	if got := w.reminded(t, now.Add(2*day)); !slices.Equal(got, want) {
		t.Errorf("cancelled anew: %q", got)
	}
	w.repo.fails = "DeleteNoticesOf"
	w.hold(t, func(s *stripetest.Subscription) { s.CancelAt = 0 })
	if _, err := w.Refresh(ctx, 1); !errors.Is(err, down) || w.row(t, 1).EndsAt == nil {
		t.Errorf("taken back, and not forgotten: %v", err)
	}
	w.repo.fails = ""
	if got := w.reminded(t, ends.Add(2*day)); got != nil {
		t.Errorf("when it is over: %q", got)
	}
}

// A change that waits for the payment has to be taken back before cancelling,
// and what comes is paid at its price.
func TestToldOfAPlannedChange(t *testing.T) {
	w := subscribed(t, entity.PeriodYear)
	_, err := w.Refresh(ctx, 1)
	must(t, err)
	w.make(t, entity.Change{PlanID: entity.PlanPro, Period: entity.PeriodMonth, Seats: 1})
	paid := w.row(t, 1).PaidUntil.UTC()
	w.reminded(t, paid.Add(-day))
	for _, says := range []string{"renews by itself on " + date(paid) + ", with the change that is planned. You then pay $20.00 for the next month,", `take the planned change back, and then choose "Manage subscription"`} {
		if len(w.bodies) != 1 || !strings.Contains(w.bodies[0], says) {
			t.Errorf("a change planned here does not say %q: %q", says, w.bodies)
		}
	}

	// What somebody set up in Stripe itself: nobody can cancel here, or take it
	// back, also when it is at a price of ours. One that comes later than the
	// next payment does not change that one.
	const asks = "ask the people who run https://app.example before then"
	for name, tc := range map[string]struct {
		period entity.Period
		change func(s *stripetest.Subscription)
		says   []string
		not    string
	}{
		"at another price": {entity.PeriodYear, func(s *stripetest.Subscription) { s.Next = &stripetest.Subscription{Seats: 1, Price: "price_foreign"} },
			[]string{"with the change that is planned. You then pay $", asks}, " for the next "},
		"in a trial": {entity.PeriodMonth, func(s *stripetest.Subscription) {
			s.Status, s.Next = "trialing", &stripetest.Subscription{Seats: 1, Price: "price_foreign"}
		}, []string{"renews by itself until you cancel.", asks}, " every "},
		"at our price": {entity.PeriodYear, func(s *stripetest.Subscription) { s.Next = &stripetest.Subscription{Seats: 2, Price: s.Price} },
			[]string{"with the change that is planned.", asks}, "take the planned change back"},
		"a year later": {entity.PeriodYear, func(s *stripetest.Subscription) {
			s.Next, s.NextAt = &stripetest.Subscription{Seats: 1, Price: "price_foreign"}, paid.AddDate(1, 0, 0).Unix()
		}, []string{"for the next year", asks}, "with the change"},
		"only its end": {entity.PeriodYear, func(s *stripetest.Subscription) { s.CancelAt, s.Ends = paid.AddDate(2, 0, 0).Unix(), "cancel" },
			[]string{"for the next year", asks}, "Manage subscription"},
	} {
		w = subscribed(t, tc.period)
		w.hold(t, func(s *stripetest.Subscription) {
			s.PaidUntil, s.Schedule = paid.Unix(), "sub_sched_9"
			tc.change(s)
		})
		_, err := w.Refresh(ctx, 1)
		must(t, err)
		w.reminded(t, paid.Add(-day))
		var body string
		for _, b := range w.bodies {
			if strings.Contains(b, "You") && !strings.Contains(b, "is cancelled") {
				body = b
			}
		}
		for _, says := range tc.says {
			if !strings.Contains(body, says) {
				t.Errorf("%s: does not say %q: %q", name, says, w.bodies)
			}
		}
		if strings.Contains(body, tc.not) || strings.Contains(body, "Manage subscription") {
			t.Errorf("%s: says too much: %q", name, body)
		}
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
	if must(t, w.db.Take(&sent).Error); sent.SkippedAt == nil || sent.SentAt != nil {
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
	if err := w.tellOfPayment(ctx, notices[1], entity.Subscription{}, claim, &round{hung: 2}); !errors.Is(err, errSilent) || w.mails != nil {
		t.Errorf("while the mail server hangs: %v", err)
	}
	for _, fails := range []string{"AccountOf", "ListAccountsOf"} {
		w.repo.fails = fails
		if err := w.tellOfPayment(ctx, notices[1], entity.Subscription{}, claim, &round{}); !errors.Is(err, down) || w.mails != nil {
			t.Errorf("without the account for the link and the name: %v", err)
		}
	}
	w.repo.fails, w.repo.spares = "ListPrices", new(int)
	*w.repo.spares = 1 // the reading
	if err := w.tellOfPayment(ctx, notices[1], entity.Subscription{}, claim, &round{}); !errors.Is(err, down) || w.mails != nil {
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
	for fails, says := range map[string]string{"ListNoticesDue": "not everybody could be told of their next payment", "ListConsentsOfNoAdmin": "a former admin opened could not be closed"} {
		w.repo.fails, w.Every = fails, time.Millisecond
		running, stop := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() { defer close(done); w.runNotices(running) }()
		w.repo.twice(t)
		stop()
		<-done
		if n := strings.Count(log.String(), says); n < 2 {
			t.Errorf("tried %d times: %s", n, log)
		}
	}
}
