// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq-pro/stripe/internal/stripetest"
)

// theLaw is from when on it holds. The tests have an earlier day, as theirs is
// before it.
var theLaw = contractsFrom

func init() { contractsFrom = now.Add(-30 * day) }

const bought = "7: Your subscription has begun: what you agreed to"

// renewed is Ada's subscription as Stripe has it from now on, read once, long
// after she was told that it began.
func (w *world) renewed(t *testing.T, change func(*stripetest.Subscription)) {
	t.Helper()
	w.hold(t, func(s *stripetest.Subscription) {
		if s.Began < contractsFrom.Unix() {
			s.Began = now.Add(-7 * day).Unix()
		}
		change(s)
	})
	_, err := w.Refresh(ctx, 1)
	must(t, err, w.db.Exec("INSERT INTO addon_stripe_notices (organization_id, kind, about, claimed_until, sent_at) SELECT organization_id, ?, began_at, 0, began_at FROM addon_stripe_subscriptions WHERE began_at IS NOT NULL AND organization_id = 1 ON CONFLICT DO NOTHING", model.NoticeBegun).Error)
}

func (w *world) says(t *testing.T, name string, parts ...string) {
	t.Helper()
	if len(w.bodies) != 1 {
		t.Fatalf("%s: %d emails: %q", name, len(w.bodies), w.mails)
	}
	for _, part := range parts {
		if !strings.Contains(w.bodies[0], part) {
			t.Errorf("%s does not say %q: %s", name, part, w.bodies[0])
		}
	}
}

// A reminder says to a buyer in the United Kingdom what the law there has it
// say: Schedule 23, Part 3. To nobody else.
func TestRemindersAsTheLawHasThem(t *testing.T) {
	paid := now.Add(100 * day)
	next := paid.AddDate(0, 1, 0)
	for name, tc := range map[string]struct {
		period entity.Period
		status string
		ahead  time.Duration
		change func(*stripetest.Subscription)
		says   []string
	}{
		"a trial": {entity.PeriodMonth, "trialing", 3 * day, func(s *stripetest.Subscription) { s.Paid = []stripetest.Invoice{{At: now.Unix(), PaidAt: now.Unix()}} }, []string{
			"You then pay $20.00 + tax for the first time.",
		}},
		"dearer": {entity.PeriodYear, "active", 35 * day, func(s *stripetest.Subscription) {
			// Then a seat more, and before it a payment by the month.
			s.Paid = []stripetest.Invoice{{Total: 99, At: now.Unix() + 90000, PaidAt: now.Unix() + 90000}, {Total: 20175, Credit: 5175, At: now.Unix(), PaidAt: now.Unix()}, {Total: 1, At: now.Unix() - 90000, PaidAt: now.Unix() - 90000}}
		}, []string{
			"that is $51.75 more than your payment on " + whole(now) + ", which was $150.00",
		}},
		"free so far": {entity.PeriodYear, "active", 35 * day, func(s *stripetest.Subscription) { s.Paid = []stripetest.Invoice{{At: now.Unix(), PaidAt: now.Unix()}} }, []string{
			"that is $201.75 more than your payment on " + whole(now) + ", which was $0.00",
		}},
		"as before": {entity.PeriodYear, "active", 35 * day, func(s *stripetest.Subscription) {
			s.Paid = []stripetest.Invoice{{Total: 20175, At: now.Unix(), PaidAt: now.Unix()}}
		}, []string{
			"your payment on " + whole(now) + " was $201.75",
		}},
		"one more": {entity.PeriodYear, "active", 35 * day, func(s *stripetest.Subscription) { s.CancelAt = next.Add(100 * day).Unix() }, nil},
		"the last one": {entity.PeriodYear, "active", 35 * day, func(s *stripetest.Subscription) { s.CancelAt = next.Unix() }, []string{
			"nothing is due after that, as the subscription ends on " + date(next),
		}},
	} {
		for _, country := range []string{"GB", "US"} {
			w := subscribed(t, tc.period)
			w.stripe.Tax(175)
			w.renewed(t, func(s *stripetest.Subscription) {
				s.Status, s.PaidFrom, s.PaidUntil, s.PaysUntil, s.Country = tc.status, now.Unix(), paid.Unix(), next.Unix(), country
				tc.change(s)
			})
			w.reminded(t, paid.Add(-tc.ahead-day)) // that it is cancelled, if it is
			w.reminded(t, paid.Add(-tc.ahead))
			// Where they live is kept for the page, by what the email went by.
			if b, err := w.Billing(ctx, ada); err != nil || b.British == nil || *b.British != (country == "GB") {
				t.Errorf("%s in %s: kept %v, %v", name, country, b.British, err)
			}
			total := map[entity.Period]string{entity.PeriodMonth: "$21.75", entity.PeriodYear: "$201.75"}[tc.period]
			if country == "US" {
				if w.says(t, name, "+ tax"); strings.Contains(w.bodies[0], total) || strings.Contains(w.bodies[0], "in total") {
					t.Errorf("%s, elsewhere: %s", name, w.bodies[0])
				}
				continue
			}
			if tc.status == "trialing" && strings.Contains(w.bodies[0], "your payment on") {
				t.Errorf("%s, which nothing was paid for: %s", name, w.bodies[0])
			}
			if after := "the payment after it is due on " + date(next); (name == "the last one") == strings.Contains(w.bodies[0], after) {
				t.Errorf("%s, of the one after it: %s", name, w.bodies[0])
			}
			w.says(t, name, append(tc.says, total+" on "+date(paid)+", tax included", "in total from now on is "+total, `choose "Manage subscription"`)...)
		}
	}
}

// Of whoever Stripe knows no country nothing is kept, and an email goes all the
// same when the country cannot be kept.
func TestWhereABuyerLivesIsKept(t *testing.T) {
	paid := now.Add(100 * day)
	for name, tc := range map[string]struct {
		country, fails string
	}{
		"nowhere":     {"", ""},
		"not written": {"GB", "SaveBritish"},
	} {
		log := logged(t)
		w := subscribed(t, entity.PeriodYear)
		w.renewed(t, func(s *stripetest.Subscription) { s.Status, s.PaidUntil, s.Country = "active", paid.Unix(), tc.country })
		w.repo.fails = tc.fails
		mails := w.reminded(t, paid.Add(-35*day))
		w.repo.fails = ""
		if b, err := w.Billing(ctx, ada); err != nil || b.British != nil || len(mails) != 1 {
			t.Errorf("%s: kept %v, %v, and sent %q", name, b.British, err, mails)
		}
		if said := strings.Contains(log.String(), "where a buyer lives could not be kept"); said != (tc.fails != "") {
			t.Errorf("%s: the log %s", name, log)
		}
	}
}

// Whoever lives in the United Kingdom is reminded again a week before a year
// begins, and of a payment by the month about every six months.
func TestRemindedAgain(t *testing.T) {
	w := subscribed(t, entity.PeriodYear)
	paid := now.Add(100 * day)
	w.renewed(t, func(s *stripetest.Subscription) { s.Status, s.PaidUntil, s.Country = "active", paid.Unix(), "GB" })
	want := []string{"7: Your subscription renews on " + whole(paid)}
	for _, ahead := range []time.Duration{35 * day, 7 * day} {
		if got := w.reminded(t, paid.Add(-ahead)); !slices.Equal(got, want) {
			t.Errorf("%v before: %q", ahead, got)
		}
		if got := w.reminded(t, paid.Add(-ahead+time.Hour)); got != nil {
			t.Errorf("%v before, again: %q", ahead, got)
		}
	}

	// The first payment is month 0. Without a trial it is no reminder's.
	for _, tc := range []struct {
		country, first string
		months         []int
	}{{"GB", "trialing", []int{0, 6, 12}}, {"FR", "trialing", []int{0}}, {"GB", "active", []int{6, 12}}} {
		country, months := tc.country, tc.months
		w := subscribed(t, entity.PeriodMonth)
		trial := time.Date(2030, time.January, 31, 9, 0, 0, 0, time.UTC)
		var told []int
		for month := range 14 {
			// As Stripe has it: the last day of a month that is shorter.
			at := time.Date(2030, time.January+time.Month(month)+1, 0, 9, 0, 0, 0, time.UTC)
			w.at = at.Add(-20 * day)
			w.renewed(t, func(s *stripetest.Subscription) {
				s.PaidUntil, s.Country, s.Status, s.Began = at.Unix(), country, "active", trial.Unix()
				if at.Equal(trial) {
					s.Status = tc.first
				}
			})
			for ahead := 8 * day; ahead > 0; ahead -= day / 2 {
				for _, mail := range w.reminded(t, at.Add(-ahead)) {
					if told = append(told, month); !strings.HasSuffix(mail, whole(at)) {
						t.Errorf("%s: %q, want the one on %v", country, mail, at)
					}
				}
			}
		}
		if !slices.Equal(told, months) {
			t.Errorf("%s, %s: told of the payments %v, want %v", country, tc.first, told, months)
		}
	}
}

// A year has two reminders, also the first after a trial, and never two on one
// day that say the same.
func TestTwoRemindersOfAYear(t *testing.T) {
	paid := now.Add(100 * day)
	for name, tc := range map[string]struct {
		status string
		from   time.Duration // before the payment, as email was off until then
		want   []time.Duration
	}{
		"a trial":            {"trialing", 10 * day, []time.Duration{7 * day, 3 * day}},
		"a short trial":      {"trialing", 3 * day, []time.Duration{3 * day}},
		"a trial of a week":  {"trialing", 7 * day, []time.Duration{6 * day, 3 * day}}, // the day before they are told what they agreed to
		"another year":       {"active", 40 * day, []time.Duration{35 * day, 7 * day}},
		"another, told late": {"active", 5 * day, []time.Duration{5 * day, 4 * day}},
		"a trial, moved":     {"trialing", 10 * day, []time.Duration{7 * day, 3 * day}},
		"changed to it":      {"active", 20 * day, []time.Duration{20 * day, 7 * day}},
	} {
		w := subscribed(t, entity.PeriodYear)
		if name == "changed to it" {
			w = subscribed(t, entity.PeriodMonth)
			var year model.Price
			must(t, w.db.Where("plan_id = ? AND item = ? AND period = ?", entity.PlanPro, model.ItemSeat, model.PeriodYear).Take(&year).Error)
			w.hold(t, func(s *stripetest.Subscription) {
				s.Schedule, s.Next = "sub_sched_9", &stripetest.Subscription{Seats: 1, Price: year.ID}
			})
		}
		if name == "a trial, moved" {
			w.renewed(t, func(s *stripetest.Subscription) {
				s.Status, s.PaidUntil, s.Country = tc.status, paid.Add(-30*day).Unix(), "GB"
			})
			for _, ahead := range tc.want {
				w.reminded(t, paid.Add(-30*day-ahead))
			}
		}
		w.at = paid.Add(-tc.from)
		w.renewed(t, func(s *stripetest.Subscription) {
			s.Status, s.PaidUntil, s.Country = tc.status, paid.Unix(), "GB"
			if name == "a trial of a week" {
				s.Began = paid.Add(-7 * day).Unix()
			}
		})
		var got []time.Duration
		for ahead := tc.from; ahead > 0; ahead -= day / 4 {
			for _, mail := range w.reminded(t, paid.Add(-ahead)) {
				if got = append(got, ahead); strings.Contains(mail, "Your trial ends on") != (tc.status == "trialing") {
					t.Errorf("%s, %v before: %q", name, ahead, mail)
				}
			}
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: told %v before, want %v", name, got, tc.want)
		}
	}
}

// Whoever lives in the United Kingdom is told, on the day of the first payment
// after a trial and of each for another year, that they can take it back.
func TestToldThatAPaymentCanBeTakenBack(t *testing.T) {
	began, from := now.Add(-7*day), now
	for name, tc := range map[string]struct {
		period entity.Period
		change func(*stripetest.Subscription)
		told   bool
	}{
		"after a trial":        {entity.PeriodMonth, func(*stripetest.Subscription) {}, true},
		"a trial ended early":  {entity.PeriodMonth, func(s *stripetest.Subscription) { s.TrialEnd-- }, true},
		"not paid yet":         {entity.PeriodMonth, func(s *stripetest.Subscription) { s.Status = "past_due" }, true},
		"another year":         {entity.PeriodYear, func(s *stripetest.Subscription) { s.Trial, s.TrialEnd = false, 0 }, true},
		"changed to the year":  {entity.PeriodYear, func(s *stripetest.Subscription) { s.Trial, s.TrialEnd, s.PaidFrom = false, 0, s.PaidFrom-3600 }, false},
		"known by the card":    {entity.PeriodMonth, func(s *stripetest.Subscription) { s.Paid, s.Country, s.Card = nil, "", "GB" }, true},
		"known by the address": {entity.PeriodMonth, func(s *stripetest.Subscription) { s.Paid = nil }, true},
		"moved there":          {entity.PeriodMonth, func(s *stripetest.Subscription) { s.Paid[0].Country = "US" }, true},
		"moved away":           {entity.PeriodMonth, func(s *stripetest.Subscription) { s.Country, s.Paid[0].Country = "US", "GB" }, true},
		"before the law":       {entity.PeriodMonth, func(s *stripetest.Subscription) { s.Began = contractsFrom.Unix() - 1 }, false},
		"read months later": {entity.PeriodMonth, func(s *stripetest.Subscription) {
			s.PaidFrom, s.PaidUntil = s.PaidFrom+int64(90*day/time.Second), s.PaidUntil+int64(90*day/time.Second)
		}, true},
		"another month": {entity.PeriodMonth, func(s *stripetest.Subscription) { s.Trial, s.TrialEnd = false, 0 }, false},
		"the first of a year": {entity.PeriodYear, func(s *stripetest.Subscription) {
			s.ID, s.Trial, s.TrialEnd, s.Began = "sub_new", false, 0, from.Unix()
		}, false},
		"in the trial":          {entity.PeriodYear, func(s *stripetest.Subscription) { s.Status, s.PaidFrom = "trialing", began.Unix() }, false},
		"elsewhere":             {entity.PeriodYear, func(s *stripetest.Subscription) { s.Country, s.Card = "US", "GB" }, false},
		"nobody knows where":    {entity.PeriodYear, func(s *stripetest.Subscription) { s.Country = "" }, true},
		"cancelled for the end": {entity.PeriodYear, func(s *stripetest.Subscription) { s.AtPeriodEnd = true }, true},
	} {
		w := subscribed(t, tc.period)
		w.renewed(t, func(s *stripetest.Subscription) { s.PaidFrom, s.PaidUntil = began.Unix(), from.Unix() })
		w.renewed(t, func(s *stripetest.Subscription) {
			s.Status, s.Trial, s.Began, s.TrialEnd, s.PaidFrom, s.PaidUntil = "active", true, began.Unix(), from.Unix(), from.Unix(), from.Add(100*day).Unix()
			s.Country, s.Paid = "GB", []stripetest.Invoice{{Total: 2000, At: from.Unix(), PaidAt: from.Unix()}}
			tc.change(s)
		})
		var got []string
		for _, mail := range w.reminded(t, from.Add(time.Hour)) {
			if mail != "7: Your subscription is cancelled" {
				got = append(got, mail)
			}
		}
		if want := "7: You can cancel and get money back until " + whole(from.Add(14*day)); tc.told != slices.Equal(got, []string{want}) || !tc.told && got != nil {
			t.Errorf("%s: %q", name, got)
		}
		if again := w.reminded(t, from.Add(2*time.Hour)); again != nil {
			t.Errorf("%s, again: %q", name, again)
		}
	}
}

// A change to the year that was taken back meanwhile is not told of.
func TestNoYearAnyMore(t *testing.T) {
	w := subscribed(t, entity.PeriodMonth)
	paid := now.Add(20 * day)
	var year model.Price
	must(t, w.db.Where("plan_id = ? AND item = ? AND period = ?", entity.PlanPro, model.ItemSeat, model.PeriodYear).Take(&year).Error)
	w.renewed(t, func(s *stripetest.Subscription) {
		s.PaidUntil, s.Schedule, s.Next = paid.Unix(), "sub_sched_9", &stripetest.Subscription{Seats: 1, Price: year.ID}
	})
	w.hold(t, func(s *stripetest.Subscription) { s.Schedule, s.Next = "", nil })
	if got := w.reminded(t, now.Add(time.Hour)); got != nil {
		t.Errorf("told %q", got)
	}
}

// The law is for contracts from 2027 on.
func TestWhenTheLawHolds(t *testing.T) {
	if want := time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC); !theLaw.Equal(want) {
		t.Errorf("from %v on, want %v", theLaw, want)
	}
	// Before that they are reminded as well, as the page says it, and can take
	// nothing back.
	w := subscribed(t, entity.PeriodYear)
	w.stripe.Tax(175)
	paid := now.Add(100 * day)
	w.renewed(t, func(s *stripetest.Subscription) {
		s.Status, s.PaidUntil, s.Country, s.Began = "active", paid.Unix(), "GB", contractsFrom.Unix()-1
	})
	w.reminded(t, paid.Add(-35*day))
	w.says(t, "before the law", "in total")
	if got := w.reminded(t, paid.Add(-7*day)); len(got) != 1 {
		t.Errorf("before the law, again: %q", got)
	}
	must(t, w.db.Exec("DELETE FROM addon_stripe_notices").Error)
	w.hold(t, func(s *stripetest.Subscription) { s.PaidFrom, s.PaidUntil = paid.Unix(), paid.Add(365*day).Unix() })
	_, err := w.Refresh(ctx, 1)
	must(t, err)
	if got := w.reminded(t, paid.Add(time.Hour)); got != nil {
		t.Errorf("before the law, of money back: %q", got)
	}
}

// Whoever runs the server is told if the emails can name nobody to write to.
func TestNobodyToWriteTo(t *testing.T) {
	log := logged(t)
	for want, set := range map[bool]func(w *world){
		true:  func(w *world) { w.Managed, w.Support = false, "" },
		false: func(w *world) { w.Managed, w.Support = false, "help@example.com" },
	} {
		log.Reset()
		w := selling(t)
		set(w)
		run, stop := context.WithCancel(ctx)
		must(t, w.Start(run))
		stop()
		must(t, w.Stop(ctx))
		if got := strings.Contains(log.String(), "supportEmail is not set"); got != want {
			t.Errorf("warned: %v, want %v", got, want)
		}
	}
}

func TestHowAPaymentIsTakenBack(t *testing.T) {
	from := time.Date(2030, time.June, 1, 23, 30, 0, 0, time.UTC)
	l := letter{Organization: "Acme", Origin: "https://app.example", Billing: "https://app.example/billing", EndsAt: from}
	for name, tc := range map[string]struct {
		now     time.Time
		support string
		managed bool
		until   string
		says    []string
	}{
		// It is June 2 there already.
		"to us":        {from.Add(time.Hour), "help@example.com", true, "June 16, 2030", []string{"write to help@example.com before then", "less the share for the days until you cancel", "from June 1, 2030 until the end of June 16, 2030"}},
		"to Link":      {from.Add(day), "", true, "June 16, 2030", []string{"ask Link, which takes the payment for us", linkSupport}},
		"to nobody":    {from, "", false, "June 16, 2030", []string{"write to the people who run https://app.example before then"}},
		"told a month": {from.Add(30 * day), "help@example.com", true, "July 16, 2030", []string{"We should have told you earlier", "You get back what you paid on June 1, 2030 and since, in full, as we told you late."}},
	} {
		l.Support, l.Managed = tc.support, tc.managed
		subject, body := canTakeBack(takesBack(l, tc.now))
		if subject != "You can cancel and get money back until "+tc.until {
			t.Errorf("%s: %q", name, subject)
		}
		for _, part := range append(tc.says, "within 14 days", "ends at once", "only stops the next payment", l.Billing) {
			if !strings.Contains(body, part) {
				t.Errorf("%s does not say %q: %s", name, part, body)
			}
		}
	}
}

// Whom Stripe says nothing of is asked about again, and nobody is told.
func TestNobodyIsToldWithoutAnAnswer(t *testing.T) {
	for name, path := range map[string]string{"the invoices": "/v1/invoices", "the subscription": "/v1/subscriptions/sub"} {
		w := subscribed(t, entity.PeriodMonth)
		w.renewed(t, func(s *stripetest.Subscription) {
			s.Status, s.Trial, s.TrialEnd, s.PaidFrom, s.PaidUntil, s.Country = "active", true, now.Unix(), now.Unix(), now.Add(90*day).Unix(), "GB"
		})
		w.stripe.BreakRead(path, http.StatusInternalServerError)
		if got := w.reminded(t, now.Add(time.Hour)); got != nil {
			t.Errorf("without %s: %q", name, got)
		}
		if got := w.reminded(t, now.Add(3*time.Hour)); len(got) != 1 {
			t.Errorf("without %s, later: %q", name, got)
		}
		var kept model.Notice
		if must(t, w.db.Where("kind = ?", model.NoticeCoolingOff).Take(&kept).Error); kept.SentAt == nil {
			t.Errorf("without %s: %+v", name, kept)
		}
	}
}

// The payment that can be taken back stays known while others by the month
// follow, for an email that could not go, and is forgotten with the
// subscription.
func TestRenewedAtStays(t *testing.T) {
	prices := map[string]entity.Price{"seat": {ID: "seat", PlanID: entity.PlanPro, Item: entity.ItemSeat, Period: entity.PeriodMonth}}
	of := func(id string, from time.Time) []entity.Bought {
		return []entity.Bought{{ID: id, Status: entity.StatusActive, Trial: true, BeganAt: now.Add(-7 * day), TrialEnded: now, PaidFrom: from, Items: []entity.Paid{{PriceID: "seat", Quantity: 1}}}}
	}
	none := of("sub_2", now.Add(60*day)) // without a trial
	none[0].Trial, none[0].TrialEnded = false, time.Time{}
	later, trying := of("sub_4", now.Add(60*day)), of("sub_5", now)
	later[0].TrialEnded = now.Add(day)
	again := of("sub_4", now.Add(40*day)) // a second trial, by hand in Stripe
	again[0].TrialEnded = now.Add(40 * day)
	second := of("sub_4", now.Add(40*day))
	second[0].TrialEnded = now.Add(40*day + time.Second)
	before := of("sub_6", now.Add(40*day)) // whose trial ended before the other renewed
	before[0].TrialEnded = now.Add(35 * day)
	trying[0].Status, trying[0].TrialEnded = entity.StatusTrial, now.Add(70*day) // it can still be moved
	s := entity.Subscription{}
	for i, tc := range []struct {
		bought []entity.Bought
		want   time.Time
	}{{of("sub_1", now), now}, {of("sub_1", now.Add(30*day)), now}, {none, time.Time{}}, {of("sub_3", now.Add(60*day)), now}, {later, now.Add(day)}, {again, now.Add(40 * day)}, {second, now.Add(40 * day)}, {before, now.Add(35 * day)}, {trying, time.Time{}}} {
		var err error
		if s, _, err = apply(s, tc.bought, prices, now); err != nil || !s.RenewedAt.Equal(tc.want) {
			t.Errorf("%d: %v, %v, want %v", i, s.RenewedAt, err, tc.want)
		}
	}
}

// A renewal for a year counts also if nobody read it for more than a year; one of
// what is paid by the month does not, nor does what begins a trial by hand.
func TestRenewedWhileNobodyRead(t *testing.T) {
	prices := map[string]entity.Price{
		"year": {ID: "year", PlanID: entity.PlanPro, Item: entity.ItemSeat, Period: entity.PeriodYear}, "month": {ID: "month", PlanID: entity.PlanPro, Item: entity.ItemSeat, Period: entity.PeriodMonth},
	}
	for name, tc := range map[string]struct {
		was, is string
		status  entity.Status
		from    time.Time
		counts  bool
	}{
		"the last one":           {"year", "year", entity.StatusActive, now, true},
		"another year later":     {"year", "year", entity.StatusActive, now.AddDate(1, 0, 0), true},
		"three, and not paid":    {"year", "year", entity.StatusPastDue, now.AddDate(3, 0, 0), true},
		"a day less, as in 2029": {"year", "year", entity.StatusActive, now.AddDate(1, 0, -1), true},
		"begun again since":      {"year", "year", entity.StatusActive, now.Add(40 * day), false},
		"a year and a week":      {"year", "year", entity.StatusActive, now.AddDate(1, 0, 7), false},
		"the same period":        {"year", "year", entity.StatusActive, now.AddDate(-1, 0, 0), false},
		"changed to it since":    {"month", "year", entity.StatusActive, now.Add(40 * day), false},
		"by the month":           {"month", "month", entity.StatusActive, now.Add(60 * day), false},
		"not by the year now":    {"year", "month", entity.StatusActive, now.Add(60 * day), false},
		"on a trial by hand now": {"year", "year", entity.StatusTrial, now.Add(60 * day), false},
	} {
		s := entity.Subscription{SubscriptionID: "sub_1", PlanID: entity.PlanPro, PriceID: tc.was, Status: entity.StatusActive, Seats: 1, PaidUntil: now}
		want := time.Time{}
		if tc.counts {
			want = tc.from
		}
		got, _, err := apply(s, []entity.Bought{{ID: "sub_1", Status: tc.status, PaidFrom: tc.from, Items: []entity.Paid{{PriceID: tc.is, Quantity: 1}}}}, prices, now)
		if err != nil || !got.RenewedAt.Equal(want) {
			t.Errorf("%s: %v, %v, want %v", name, got.RenewedAt, err, want)
		}
	}
	// The price that is stored is looked up too, though Stripe has another now.
	w := subscribed(t, entity.PeriodYear)
	w.renewed(t, func(s *stripetest.Subscription) { s.PaidUntil = now.Unix() })
	var other model.Price
	must(t, w.db.Where("plan_id = ? AND item = ? AND period = ?", studio, model.ItemSeat, model.PeriodYear).Take(&other).Error)
	w.renewed(t, func(s *stripetest.Subscription) {
		s.Price, s.PaidFrom, s.PaidUntil = other.ID, now.AddDate(1, 0, 0).Unix(), now.AddDate(2, 0, 0).Unix()
	})
	if s, err := w.Refresh(ctx, 1); err != nil || !s.RenewedAt.Equal(now.AddDate(1, 0, 0)) {
		t.Errorf("%v, %v", s.RenewedAt, err)
	}
}

// Whoever could not be told of a payment before the next one came is named in the
// log, for a person to write to.
func TestNeverTold(t *testing.T) {
	log := logged(t)
	for name, tc := range map[string]struct {
		down, off, before, fails bool
		misses                   int // years that nobody read of
		want                     []int
	}{
		"told": {}, "nobody could be told": {down: true, want: []int{0}}, "without email": {off: true, want: []int{0}}, "not known": {fails: true},
		"begun before the law": {off: true, before: true}, "a year that nobody read of": {misses: 1, want: []int{1}}, "too long ago": {down: true, misses: 2, want: []int{2}},
	} {
		w := subscribed(t, entity.PeriodYear)
		year := func(n int) time.Time { return now.AddDate(n, 0, 0) }
		w.renewed(t, func(s *stripetest.Subscription) { s.PaidUntil, s.Country = year(0).Unix(), "GB" })
		w.renewed(t, func(s *stripetest.Subscription) {
			if s.PaidFrom, s.PaidUntil = year(0).Unix(), year(1).Unix(); tc.before {
				s.Began = contractsFrom.Unix() - 1
			}
		})
		w.unreachable, w.noMail = map[int64]bool{ada.UserID: tc.down}, tc.off
		w.reminded(t, now.Add(time.Hour))
		was, last := len(log.String()), year(1+tc.misses)
		if _, err := w.Refresh(ctx, 1); err != nil || strings.Contains(log.String()[was:], "never told") {
			t.Errorf("%s, while it is the newest: %v, %s", name, err, log.String()[was:])
		}
		w.at = last.Add(time.Hour)
		if tc.fails {
			w.repo.fails = "IsNoticeOver"
		}
		w.hold(t, func(s *stripetest.Subscription) { s.PaidFrom, s.PaidUntil = last.Unix(), last.AddDate(1, 0, 0).Unix() })
		_, err := w.Refresh(ctx, 1)
		must(t, err)
		got := log.String()[was:]
		for n := range 4 {
			line := `"paid":"` + year(n).Format(time.RFC3339) + `"`
			if strings.Contains(got, line) != slices.Contains(tc.want, n) {
				t.Errorf("%s, year %d: %s", name, n, got)
			}
		}
		if strings.Contains(got, "could not be looked up") != tc.fails {
			t.Errorf("%s: %s", name, got)
		}
	}
	// Once they subscribed anew nobody is told of the one before, whether they
	// paid for this one or not; and between the two nothing was paid.
	w := subscribed(t, entity.PeriodYear)
	old := entity.Subscription{OrganizationID: 1, SubscriptionID: "sub_1", BeganAt: contractsFrom, RenewedAt: now, PaidUntil: now.AddDate(1, 0, 0)}
	before := old
	before.BeganAt = contractsFrom.Add(-time.Second)
	was := len(log.String())
	w.warnOfUntold(ctx, before, entity.Subscription{OrganizationID: 1, SubscriptionID: "sub_2", BeganAt: now}, entity.PeriodYear)
	if got := log.String()[was:]; got != "" {
		t.Errorf("one from before the law: %s", got)
	}
	for _, renewed := range []time.Time{{}, now.AddDate(3, 0, 0)} {
		was := len(log.String())
		w.warnOfUntold(ctx, old, entity.Subscription{OrganizationID: 1, SubscriptionID: "sub_2", BeganAt: now.AddDate(0, 2, 0), RenewedAt: renewed}, entity.PeriodYear)
		if got := log.String()[was:]; strings.Count(got, "never told") != 1 || !strings.Contains(got, `"paid":"`+now.Format(time.RFC3339)+`"`) {
			t.Errorf("anew, paid %v: %s", renewed, got)
		}
	}
}

func TestYearsLater(t *testing.T) {
	on := func(s string) time.Time {
		at, err := time.Parse(time.DateOnly, s)
		must(t, err)
		return at
	}
	for _, tc := range []struct {
		from, at string
		want     bool
	}{
		{"2028-01-01", "2028-12-31", true}, {"2028-02-29", "2029-02-28", true}, {"2027-02-28", "2028-02-29", true}, {"2027-12-31", "2030-12-31", true},
		{"2028-01-01", "2028-01-01", false}, {"2028-01-01", "2028-12-29", false}, {"2028-12-31", "2029-01-01", false}, {"2028-01-01", "2029-01-04", false}, {"2029-01-01", "2028-01-01", false},
	} {
		if got := yearsLater(on(tc.from), on(tc.at)); got != tc.want {
			t.Errorf("%s to %s: %v", tc.from, tc.at, got)
		}
	}
}

// Whose subscription was changed to the year in Stripe, with nobody told yet here,
// gets the two emails about that payment a day apart, as anybody else.
func TestChangedToTheYearInStripe(t *testing.T) {
	w := subscribed(t, entity.PeriodMonth)
	paid := now.Add(200 * day)
	w.renewed(t, func(s *stripetest.Subscription) { s.PaidUntil, s.Country = paid.Unix(), "GB" })
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET began_at = ?", now.Add(-300*day)).Error)
	var year model.Price
	must(t, w.db.Where("plan_id = ? AND item = ? AND period = ?", entity.PlanPro, model.ItemSeat, model.PeriodYear).Take(&year).Error)
	w.hold(t, func(s *stripetest.Subscription) { s.Price = year.ID })
	at, got := paid.Add(-6*day), []time.Time{}
	for ; at.Before(paid); at = at.Add(time.Hour) {
		for range w.reminded(t, at) {
			got = append(got, at)
		}
	}
	if len(got) != 2 || got[1].Sub(got[0]) < day {
		t.Errorf("told at %v", got)
	}
	// Read only shortly before the payment, one email is better than none.
	w = subscribed(t, entity.PeriodMonth)
	w.renewed(t, func(s *stripetest.Subscription) { s.PaidUntil, s.Country = paid.Unix(), "GB" })
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET began_at = ?", now.Add(-300*day)).Error)
	w.hold(t, func(s *stripetest.Subscription) { s.Price = year.ID })
	if got := w.reminded(t, paid.Add(-30*time.Minute)); len(got) != 1 {
		t.Errorf("half an hour before: %q", got)
	}
}

// A change to the year that somebody took back in Stripe after the first email
// about it: the second one, which only a year has, does not go.
func TestAPlannedYearIsTakenBackInStripe(t *testing.T) {
	w := subscribed(t, entity.PeriodMonth)
	paid := now.Add(100 * day)
	var year model.Price
	must(t, w.db.Where("plan_id = ? AND item = ? AND period = ?", entity.PlanPro, model.ItemSeat, model.PeriodYear).Take(&year).Error)
	w.renewed(t, func(s *stripetest.Subscription) {
		s.PaidUntil, s.Country = paid.Unix(), "GB"
		s.Schedule, s.Next = "sub_sched_9", &stripetest.Subscription{Seats: 1, Price: year.ID}
	})
	if got := w.reminded(t, paid.Add(-35*day)); len(got) != 1 {
		t.Fatalf("of the year: %q", got)
	}
	w.hold(t, func(s *stripetest.Subscription) { s.Schedule, s.Next = "", nil })
	for at := paid.Add(-7 * day); at.Before(paid); at = at.Add(6 * time.Hour) {
		if got := w.reminded(t, at); got != nil {
			t.Errorf("%v before: %q", paid.Sub(at), got)
		}
	}
}

// Whose subscription ended meanwhile is told of its end, and of nothing else.
func TestNothingToTakeBackOnceItEnded(t *testing.T) {
	w := subscribed(t, entity.PeriodMonth)
	w.renewed(t, func(s *stripetest.Subscription) {
		s.Status, s.Trial, s.Began, s.TrialEnd, s.PaidFrom, s.PaidUntil, s.Country = "active", true, now.Add(-day).Unix(), now.Unix(), now.Unix(), now.Add(90*day).Unix(), "GB"
	})
	w.hold(t, func(s *stripetest.Subscription) { s.Status, s.Ended = "canceled", now.Unix() })
	if got := w.reminded(t, now.Add(time.Hour)); got != nil {
		t.Errorf("told %q", got)
	}
}

// An email that went a year late offers what the law still gives, and one after
// that nothing, as when email was off for years.
func TestTooLateToTakeBack(t *testing.T) {
	for days, told := range map[int]bool{365 + 13: true, 365 + 15: false} {
		w := subscribed(t, entity.PeriodMonth)
		w.renewed(t, func(s *stripetest.Subscription) {
			s.Status, s.Trial, s.TrialEnd, s.PaidFrom, s.PaidUntil, s.Country = "active", true, now.Unix(), now.Unix(), now.Add(900*day).Unix(), "GB"
		})
		got := w.reminded(t, now.Add(time.Duration(days)*day))
		if want := []string{"7: You can cancel and get money back until " + whole(now.Add(time.Duration(days+14)*day))}; told != slices.Equal(got, want) || !told && got != nil {
			t.Errorf("after %d days: %q", days, got)
		}
	}
}

// A year that was first read while it was not paid is told of once it is.
func TestPaidLater(t *testing.T) {
	w := subscribed(t, entity.PeriodYear)
	w.renewed(t, func(s *stripetest.Subscription) {
		s.PaidFrom, s.PaidUntil, s.Country = now.Add(-365*day).Unix(), now.Unix(), "GB"
	})
	w.renewed(t, func(s *stripetest.Subscription) {
		s.Status, s.PaidFrom, s.PaidUntil = "unpaid", now.Unix(), now.Add(365*day).Unix()
	})
	if got := w.reminded(t, now.Add(time.Hour)); got != nil {
		t.Errorf("not paid: %q", got)
	}
	w.renewed(t, func(s *stripetest.Subscription) { s.Status = "active" })
	if got := w.reminded(t, now.Add(2*time.Hour)); len(got) != 1 || !strings.Contains(got[0], "You can cancel and get money back until ") {
		t.Errorf("paid: %q", got)
	}
}

// Whoever bought from Stripe is sent to Link, whatever the setting is by now, and
// whoever bought from us is not.
func TestMoneyBackFromWhoeverSold(t *testing.T) {
	for managed, says := range map[bool]string{true: linkSupport, false: "write to the people who run "} {
		w := subscribed(t, entity.PeriodMonth)
		w.Managed, w.Support = !managed, ""
		w.renewed(t, func(s *stripetest.Subscription) {
			s.Status, s.Trial, s.TrialEnd, s.PaidFrom, s.PaidUntil, s.Country, s.Managed = "active", true, now.Unix(), now.Unix(), now.Add(90*day).Unix(), "GB", managed
		})
		w.reminded(t, now.Add(time.Hour))
		w.says(t, "money back", says)
	}
}

// Stripe is read right after each payment, as who can take it back is told on
// that day, and soon again while it still has the period before.
func TestReadAfterAPayment(t *testing.T) {
	until := now.Add(time.Hour)
	for name, tc := range map[string]struct {
		s    entity.Subscription
		at   time.Time
		want time.Time
	}{
		"it comes":     {entity.Subscription{Status: entity.StatusTrial, PaidUntil: until}, now, until.Add(time.Minute)},
		"not there":    {entity.Subscription{Status: entity.StatusActive, PaidUntil: until}, until.Add(time.Minute), until.Add(time.Minute + soon)},
		"in a month":   {entity.Subscription{Status: entity.StatusActive, PaidUntil: now.Add(30 * day)}, now, now.Add(nightly)},
		"a day late":   {entity.Subscription{Status: entity.StatusActive, PaidUntil: until}, until.Add(day), until.Add(day + nightly)},
		"other price":  {entity.Subscription{Status: entity.StatusActive, PaidUntil: until, UnknownPrice: true}, until.Add(time.Minute), until.Add(time.Minute + nightly)},
		"it is over":   {entity.Subscription{Status: entity.StatusEnded, PaidUntil: until}, now, now.Add(nightly)},
		"nothing paid": {entity.Subscription{Status: entity.StatusActive}, now, now.Add(nightly)},
	} {
		if got := nextReading(tc.s, tc.at); !got.Equal(tc.want) {
			t.Errorf("%s: after %v, want %v", name, got.Sub(tc.at), tc.want.Sub(tc.at))
		}
	}
}

// A restricted key that may not read what somebody pays with keeps no reminder
// from them, and the log says what is missing.
func TestRemindedWithARestrictedKey(t *testing.T) {
	paid := now.Add(100 * day)
	// Of the part that could be read only that they may live there is kept.
	for country, kept := range map[string]bool{"US": false, "GB": true} {
		w := subscribed(t, entity.PeriodMonth)
		w.renewed(t, func(s *stripetest.Subscription) {
			s.Status, s.PaidUntil, s.Card, s.Paid = "trialing", paid.Unix(), "US", []stripetest.Invoice{{At: now.Unix(), PaidAt: now.Unix(), Country: country}}
		})
		log := logged(t)
		w.stripe.BreakRead("/v1/subscriptions/sub", http.StatusForbidden)
		if got := w.reminded(t, paid.Add(-3*day)); len(got) != 1 {
			t.Fatalf("%s: told %q", country, got)
		}
		if !strings.Contains(log.String(), "may not read payment methods") {
			t.Errorf("logged %s", log)
		}
		if b, err := w.Billing(ctx, ada); err != nil || (b.British != nil) != kept || kept && !*b.British {
			t.Errorf("%s: kept %v, %v", country, b.British, err)
		}
	}
}

// What was agreed to goes to the person who did, until it went, and to the other
// admins only once that person is none.
func TestWhoAgreedIsTold(t *testing.T) {
	w := subscribed(t, entity.PeriodMonth)
	other := func(id int64) {
		must(t, w.db.Exec("INSERT INTO addon_authn_members (id, created_at, organization_id, user_id, role) SELECT ?, created_at, organization_id, ?, role FROM addon_authn_members WHERE user_id = ?", 80+id, id, ada.UserID).Error)
	}
	other(8)
	other(6) // listed before her
	w.hold(t, func(s *stripetest.Subscription) {
		s.Began, s.PaidUntil, s.Country = now.Unix(), now.Add(14*day).Unix(), "GB"
	})
	_, err := w.Refresh(ctx, 1)
	must(t, err)
	w.unreachable = map[int64]bool{ada.UserID: true}
	if got := w.reminded(t, now); got != nil {
		t.Errorf("while her address fails: %q", got)
	}
	w.unreachable = nil
	if got := w.reminded(t, now.Add(soon)); !slices.Equal(got, []string{bought}) {
		t.Errorf("then %q", got)
	}
	must(t, w.db.Exec("DELETE FROM addon_authn_members WHERE user_id = 6").Error, w.db.Exec("DELETE FROM addon_stripe_notices").Error)
	w.homeless = map[int64]bool{ada.UserID: true}
	if got := w.reminded(t, now.Add(90*time.Minute)); !slices.Equal(got, []string{strings.Replace(bought, "7", "8", 1)}) {
		t.Errorf("without an address: %q", got)
	}
	must(t, w.db.Exec("DELETE FROM addon_authn_members WHERE user_id = ?", ada.UserID).Error, w.db.Exec("DELETE FROM addon_stripe_notices").Error)
	if got := w.reminded(t, now.Add(2*time.Hour)); !slices.Equal(got, []string{strings.Replace(bought, "7", "8", 1)}) {
		t.Errorf("once she is no admin: %q", got)
	}
}

// begins has the subscription begin at now, with a trial of days, paid from the
// United Kingdom.
func (w *world) begins(t *testing.T, days int) {
	t.Helper()
	w.hold(t, func(s *stripetest.Subscription) {
		s.Status, s.Trial, s.Began, s.PaidUntil, s.Country = "trialing", true, now.Unix(), now.AddDate(0, 0, days).Unix(), "GB"
	})
	_, err := w.Refresh(ctx, 1)
	must(t, err)
}

// notice is what became of the one that a subscription has begun.
func (w *world) notice(t *testing.T) string {
	t.Helper()
	var n model.Notice
	must(t, w.db.Where("kind = ?", model.NoticeBegun).Find(&n).Error)
	switch {
	case n.SentAt != nil:
		return "sent"
	case n.SkippedAt != nil:
		return "skipped"
	}
	return "open"
}

// Stripe can say of a subscription before it says on which page it was bought.
// That is asked every few minutes at first, then each hour, and each day after the
// first one: an order that is late gets its email all the same.
func TestPageComesLater(t *testing.T) {
	for name, tc := range map[string]struct{ after, asked time.Duration }{
		"minutes": {soon, soon}, "hours": {5 * time.Hour, time.Hour}, "a day and more": {52 * time.Hour, day},
	} {
		w := subscribed(t, entity.PeriodMonth)
		id := ""
		w.hold(t, func(s *stripetest.Subscription) { id, s.ID = s.ID, "sub_without_its_page" })
		w.begins(t, 14)
		at := now
		for ; at.Before(now.Add(tc.after)); at = at.Add(soon) {
			if got := w.reminded(t, at); got != nil || w.notice(t) != "open" {
				t.Fatalf("%s, without its page: %q, %s", name, got, w.notice(t))
			}
		}
		w.hold(t, func(s *stripetest.Subscription) { s.ID = id })
		_, err := w.Refresh(ctx, 1)
		must(t, err)
		until := at.Add(tc.asked)
		var got []string
		for ; !at.After(until); at = at.Add(soon) {
			got = append(got, w.reminded(t, at)...)
		}
		if !slices.Equal(got, []string{bought}) || w.notice(t) != "sent" {
			t.Errorf("%s, once it is there: %q, %s", name, got, w.notice(t))
		}
	}
}

// After the first day Stripe is asked once a day, and not at each round.
func TestALatePageIsAskedForOnceADay(t *testing.T) {
	w := subscribed(t, entity.PeriodMonth)
	w.hold(t, func(s *stripetest.Subscription) { s.ID = "sub_without_its_page" })
	w.begins(t, 90)
	w.reminded(t, now.Add(2*day))
	before := w.stripe.Asked()
	for at := now.Add(2*day + soon); at.Before(now.Add(3 * day)); at = at.Add(time.Hour) {
		w.reminded(t, at)
	}
	if n := w.stripe.Asked() - before; n != 0 {
		t.Errorf("Stripe was asked %d times more on that day", n)
	}
	w.reminded(t, now.Add(3*day))
	if w.stripe.Asked() == before {
		t.Error("nobody asks again")
	}
}

// A payment that is still on its way is no order yet, and may never be one.
func TestToldOnceItIsPaid(t *testing.T) {
	w := subscribed(t, entity.PeriodMonth)
	w.begins(t, 14)
	w.stripe.PaymentIs("unpaid")
	if got := w.reminded(t, now); got != nil || w.notice(t) != "open" {
		t.Errorf("while the payment is on its way: %q, %s", got, w.notice(t))
	}
	w.stripe.PaymentIs("no_payment_required")
	if got := w.reminded(t, now.Add(soon)); !slices.Equal(got, []string{bought}) {
		t.Errorf("once it is through: %q", got)
	}
	// Later payments change nothing about the order.
	must(t, w.db.Exec("DELETE FROM addon_stripe_notices").Error)
	w.hold(t, func(s *stripetest.Subscription) { s.Status = "past_due" })
	_, err := w.Refresh(ctx, 1)
	must(t, err)
	if got := w.reminded(t, now.Add(20*day)); !slices.Contains(got, bought) {
		t.Errorf("while a later payment is open: %q", got)
	}
}

// Whom nobody has to tell is not taken for somebody who was told.
func TestNobodyIsToBeTold(t *testing.T) {
	for name, tc := range map[string]struct {
		so   func(w *world)
		want string
	}{
		"no proof at all": {func(w *world) {
			must(t, w.db.Exec("DELETE FROM addon_stripe_consents").Error)
			w.hold(t, func(s *stripetest.Subscription) { s.ID = "sub_by_hand" })
		}, "skipped"},
		"a page that is not ours": {func(w *world) { must(t, w.db.Exec("UPDATE addon_stripe_consents SET checkout_id = 'cs_other'").Error) }, "skipped"},
		"in France":               {func(w *world) { w.hold(t, func(s *stripetest.Subscription) { s.Country = "FR" }) }, "skipped"},
		"no address":              {func(w *world) { w.homeless = map[int64]bool{ada.UserID: true} }, "open"},
		"no answer": {func(w *world) {
			w.repo.fails = "HasConsent"
			w.hold(t, func(s *stripetest.Subscription) { s.ID = "sub_by_hand" })
		}, "open"},
	} {
		w := subscribed(t, entity.PeriodMonth)
		w.begins(t, 14)
		tc.so(w)
		_, err := w.Refresh(ctx, 1)
		must(t, err)
		if got := w.reminded(t, now); got != nil || w.notice(t) != tc.want {
			t.Errorf("%s: %q, %s, want %s", name, got, w.notice(t), tc.want)
		}
		if name == "no address" {
			w.homeless = nil
			if got := w.reminded(t, now.Add(30*day)); !slices.Contains(got, bought) {
				t.Errorf("once she has one: %q", got)
			}
		}
	}
}

// What the page promises is what is sent, and the email after the order says it
// in the same words: for trials of each length, by the month and by the year.
func TestTheRemindersThatWerePromised(t *testing.T) {
	for _, period := range []entity.Period{entity.PeriodMonth, entity.PeriodYear} {
		for _, days := range []int{1, 3, 4, 5, 6, 7, 8, 14, 30} {
			for _, country := range []string{"GB", "US"} {
				w := subscribed(t, period)
				promised := entity.PromisesOf(period, days, true).Reminders
				must(t, w.db.Exec("UPDATE addon_stripe_consents SET trial_days = ?, reminders = ?", days, promised).Error)
				w.hold(t, func(s *stripetest.Subscription) { s.Country = country })
				w.begins(t, days)
				w.hold(t, func(s *stripetest.Subscription) { s.Country = country })
				ends := now.AddDate(0, 0, days)
				var got, want []time.Duration
				begun := 0
				for at := now; at.Before(ends); at = at.Add(6 * time.Hour) {
					for i, mail := range w.reminded(t, at) {
						switch {
						case mail == bought:
							if begun++; !strings.Contains(w.bodies[i], "- Reminders: "+promised+"\n") {
								t.Errorf("%d days: not as promised: %s", days, w.bodies[i])
							}
						case !strings.Contains(mail, "Your trial ends on"):
							t.Errorf("%d days: %q", days, mail)
						default:
							got = append(got, ends.Sub(at))
						}
					}
				}
				all, byLaw := entity.RemindsBeforeFirst(period, days)
				if byLaw > 0 && country == "GB" {
					want = append(want, time.Duration(byLaw)*day)
				}
				if want = append(want, time.Duration(all)*day); !slices.Equal(got, want) || begun != len(country)/2*map[string]int{"GB": 1}[country] {
					t.Errorf("%v, %d days, %s: told %v before, want %v; %d emails after the order", period, days, country, got, want, begun)
				}
			}
		}
	}
}

// Whoever subscribes in the United Kingdom gets all that they agreed to, to keep,
// at once and once.
func TestToldWhatTheyAgreedTo(t *testing.T) {
	paid := now.Add(14 * day)
	const again = "You can do it again for 14 days from the day of "
	atOnce := func(w *world) { w.db.Exec("UPDATE addon_stripe_consents SET trial_days = 0") }
	for name, tc := range map[string]struct {
		period entity.Period
		change func(*stripetest.Subscription)
		since  func(*world) // what else is so by the time that they are told
		at     time.Time
		says   []string
		not    string
	}{
		"discount paid": {entity.PeriodMonth, func(s *stripetest.Subscription) {
			s.Discount = "di_active"
			s.Status, s.Trial, s.Paid = "active", false, []stripetest.Invoice{{Total: 555, At: now.Unix(), PaidAt: now.Unix()}}
		}, atOnce, now, []string{
			"- Pro with 1 seat, for $20.00 a month each\n", "- $20.00 + tax where it applies every month before any discount, until you cancel\n- a discount was given on these prices. It can be for one payment, for some time or for all of them. Once it ends, you pay the prices above\n",
			"You paid $5.55", "$21.75, tax included",
		}, "estimate"},
		"in a trial": {entity.PeriodMonth, func(*stripetest.Subscription) {}, nil, now, []string{
			"began on " + whole(now), "- Pro with 1 seat, for $20.00 a month each\n- no additional agent connections; one that you add costs $1.00 a month\n", "- nothing to pay for the first 14 days, and nothing at all if you cancel before they are over\n",
			"- then $20.00 + tax where it applies every month, until you cancel\n", "- New price: You are told 30 days before it changes.\n- Reminders: By email 3 days before the first payment. In the United Kingdom also about every six months, 7 days before a payment.\n",
			"The sentence about renewing that you ticked:\n- \"" + entity.Renewal(entity.PeriodMonth) + "\"\n",
			"You have paid nothing yet. The next payment is on " + date(paid) + ": $21.75, tax included.\n\nIf you do not want that, cancel before then. Open this page and choose \"Manage subscription\":\nhttps://",
			"from " + whole(now) + " until the end of " + whole(paid) + ".\n", again + "the first payment. You get an email", "less the share for the days until you cancel, within 14 days",
			"To do it, write to help@example.com,", "- The whole text about this right: https://agentrq.example/terms\n", "the terms that you accepted (January 2027):\nhttps://agentrq.example/terms\n",
		}, "about $"},
		"a trial of a year": {entity.PeriodYear, func(*stripetest.Subscription) {}, nil, now, []string{
			"- Pro with 1 seat, for $200.00 a year each\n- no additional agent connections; one that you add costs $10.00 a year\n", "- then $200.00 + tax where it applies every year, until you cancel; that is about $16.67 a month, before tax\n", again + "the first payment, and of each for another year.",
		}, "nothing to pay for the first 1 "},
		"a year at once": {entity.PeriodYear, func(s *stripetest.Subscription) {
			s.Status, s.Trial, s.Paid = "active", false, []stripetest.Invoice{{Total: 20175, Tax: 175, At: now.Unix(), PaidAt: now.Unix()}}
		}, atOnce, now, []string{
			"- $200.00 + tax where it applies every year", "You paid $201.75 on " + whole(now) + ", tax included. The next payment is on " + date(paid), again + "each payment for another year.",
		}, "nothing to pay"},
		"shown as to somebody elsewhere": {entity.PeriodMonth, func(*stripetest.Subscription) {}, func(w *world) {
			w.db.Exec("UPDATE addon_stripe_consents SET reminders_shown = ?", entity.RemindersOf(entity.PeriodMonth, 14, true).Elsewhere)
		}, now, []string{"- Reminders: " + entity.PromisesOf(entity.PeriodMonth, 14, true).Reminders + "\n"}, "about $"},
		"a month at once": {entity.PeriodMonth, func(s *stripetest.Subscription) { s.Status, s.Trial = "active", false }, atOnce, now, []string{"- $20.00 + tax where it applies every month"}, again},
		"without tax": {entity.PeriodMonth, func(s *stripetest.Subscription) {
			s.Status, s.Trial, s.Paid = "active", false, []stripetest.Invoice{{Total: 2000, At: now.Unix(), PaidAt: now.Unix()}}
		}, func(w *world) {
			atOnce(w)
			w.stripe.Tax(0)
			w.db.Exec("UPDATE addon_stripe_consents SET adds_tax = ?, agent_amount = 0, new_price = '', reminders = ''", false)
		}, now, []string{
			"- Pro with 1 seat, for $20.00 a month each\n- $20.00 every month, until you cancel\n\nThe sentence about renewing", "You paid $20.00 on " + whole(now) + ". The next payment is on " + date(paid) + ": $20.00.\n",
		}, "tax"},
		"cancelled at once": {entity.PeriodMonth, func(s *stripetest.Subscription) { s.CancelAt = now.Add(5 * day).Unix() }, func(w *world) {
			w.stripe.Break("/v1/invoices/create_preview", http.StatusBadRequest, false) // Stripe has none to come
		}, now, []string{
			"You have paid nothing yet. It is cancelled already, and ends on " + date(now.Add(5*day)) + ".\n",
		}, "again"},
		"cancelled once it was paid in pounds": {entity.PeriodMonth, func(s *stripetest.Subscription) {
			s.Status, s.Trial, s.Pays, s.CancelAt = "active", false, "gbp", now.Add(5*day).Unix()
			s.Paid = []stripetest.Invoice{{Total: 2175, Tax: 175, At: now.Unix(), PaidAt: now.Unix()}}
		}, func(w *world) {
			atOnce(w)
			w.stripe.Break("/v1/invoices/create_preview", http.StatusBadRequest, false)
		}, now, []string{
			"You paid $21.75 on " + whole(now) + ", tax included. It is cancelled already, and ends on " + date(now.Add(5*day)) + ".\n\nYou pay in GBP. ",
		}, "again"},
		"after the trial": {entity.PeriodMonth, func(s *stripetest.Subscription) {
			s.Status, s.PaidFrom, s.PaidUntil = "active", paid.Unix(), paid.Add(30*day).Unix()
		}, nil, paid.Add(day), []string{
			"- nothing to pay for the first 14 days", "The next payment is on " + date(paid.Add(30*day)),
		}, "less the share"},
		"for one more month": {entity.PeriodMonth, func(s *stripetest.Subscription) { s.CancelAt = paid.Add(30 * day).Unix() }, nil, now, []string{"The next payment is on " + date(paid)}, "It is cancelled"},
		"told late, of other terms and more seats": {entity.PeriodMonth, func(s *stripetest.Subscription) { s.Seats, s.Agents = 3, 1 }, func(w *world) {
			w.Terms = entity.Terms{URL: "https://agentrq.example/new", Version: "March 2027"}
		}, now.Add(3 * day), []string{
			"- Pro with 1 seat, for $20.00 a month each\n", "$62.75, tax included", "you accepted (January 2027):\nhttps://agentrq.example/terms\n",
			"until the end of " + whole(now.Add(17*day)) + ". We should have told you earlier", "You get back what you paid, in full, as we told you late, within 14 days",
		}, "less the share"},
		"without terms": {entity.PeriodMonth, func(*stripetest.Subscription) {}, func(w *world) { w.db.Exec("UPDATE addon_stripe_consents SET terms_url = '', terms_version = ''") }, now, []string{
			"The subscription ends at once.\n",
		}, "whole text"},
		"with a change that waits": {entity.PeriodMonth, func(s *stripetest.Subscription) {
			s.Schedule, s.Next = "sub_sched_9", &stripetest.Subscription{Seats: 1, Price: "price_foreign"}
		}, nil, now, []string{", with the change that is planned.\n\nIf you do not want that, ask the people who run https://app.example before then"}, "is cancelled"},
		"made in Stripe": {entity.PeriodMonth, func(s *stripetest.Subscription) { s.ID = "sub_by_hand" }, nil, now, nil, ""},
		"elsewhere":      {entity.PeriodMonth, func(s *stripetest.Subscription) { s.Country = "FR" }, nil, now, nil, ""},
	} {
		w := subscribed(t, tc.period)
		w.stripe.Tax(175)
		w.Support = "help@example.com"
		for len(w.notices) > 0 {
			<-w.notices
		}
		w.hold(t, func(s *stripetest.Subscription) {
			s.Status, s.Trial, s.Began, s.TrialEnd, s.PaidFrom, s.PaidUntil, s.Country = "trialing", true, now.Unix(), paid.Unix(), now.Unix(), paid.Unix(), "GB"
			tc.change(s)
		})
		_, err := w.Refresh(ctx, 1)
		must(t, err)
		if len(w.notices) != 1 {
			t.Errorf("%s: nobody looks at once whom to tell", name)
		}
		if tc.since != nil {
			tc.since(w)
		}
		if name == "in a trial" {
			w.repo.fails = "GetConsent"
			if got := w.reminded(t, tc.at); got != nil {
				t.Errorf("without what they agreed to: %q", got)
			}
			w.repo.fails = ""
			w.stripe.BreakRead("/v1/checkout/sessions", http.StatusInternalServerError)
			if got := w.reminded(t, tc.at.Add(2*time.Hour)); got != nil {
				t.Errorf("without its page: %q", got)
			}
			tc.at = tc.at.Add(4 * time.Hour)
		}
		var body string
		for i, mail := range w.reminded(t, tc.at) {
			if mail == bought {
				body += w.bodies[i]
			}
		}
		// Kept with the consent, and not said again here.
		if strings.Contains(body, entity.Refunds) {
			t.Errorf("%s: %s", name, body)
		}
		if strings.Count(body, "Please keep this email.") != min(len(tc.says), 1) || tc.not != "" && strings.Contains(body, tc.not) {
			t.Errorf("%s: %s", name, body)
		}
		for _, part := range tc.says {
			if !strings.Contains(body, part) {
				t.Errorf("%s does not say %q: %s", name, part, body)
			}
		}
		if got := w.reminded(t, tc.at.Add(time.Minute)); got != nil {
			t.Errorf("%s, again: %q", name, got)
		}
	}
}

// With a discount the amount to pay is Stripe's alone, and what is paid without
// one stays in the proof. While Stripe does not say it, nothing is sent: it goes
// whole an hour later.
func TestABeginningWithADiscountWaitsForStripe(t *testing.T) {
	for period, says := range map[entity.Period]string{
		entity.PeriodMonth: "- then $20.00 every month before any discount, until you cancel\n- a discount was given on these prices.",
		entity.PeriodYear:  "- then $200.00 every year before any discount, until you cancel; that is about $16.67 a month\n- a discount was given on these prices.",
	} {
		w := subscribed(t, period)
		w.hold(t, func(s *stripetest.Subscription) { s.Discount = "di_checkout" })
		w.begins(t, 14)
		w.db.Exec("UPDATE addon_stripe_consents SET adds_tax = ?", false)
		w.stripe.Break("/v1/invoices/create_preview", http.StatusInternalServerError, false)
		if got := w.reminded(t, now); got != nil {
			t.Fatalf("Stripe did not say what is paid: %q", w.bodies)
		}
		w.reminded(t, now.Add(2*time.Hour))
		if len(w.bodies) != 1 || !strings.Contains(w.bodies[0], says) || !strings.Contains(w.bodies[0], "The next payment is on "+date(now.AddDate(0, 0, 14))+": $0.00.") || strings.Contains(w.bodies[0], "estimate") {
			t.Fatalf("%q", w.bodies)
		}
	}
}
