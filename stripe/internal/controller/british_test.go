// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq-pro/stripe/internal/stripetest"
)

// renewed is Ada's subscription as Stripe has it from now on, read once.
func (w *world) renewed(t *testing.T, change func(*stripetest.Subscription)) {
	t.Helper()
	w.hold(t, change)
	_, err := w.Refresh(ctx, 1)
	must(t, err)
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
		"a trial": {entity.PeriodMonth, "trialing", 3 * day, func(s *stripetest.Subscription) { s.Paid = []stripetest.Invoice{{At: now.Unix()}} }, []string{
			"you pay $20.00 + tax.",
		}},
		"dearer": {entity.PeriodYear, "active", 35 * day, func(s *stripetest.Subscription) {
			// Then a seat more, and before it a payment by the month.
			s.Paid = []stripetest.Invoice{{Total: 99, At: now.Unix() + 90000}, {Total: 20175, Credit: 5175, At: now.Unix()}, {Total: 1, At: now.Unix() - 90000}}
		}, []string{
			"that is $51.75 more than your payment on " + whole(now) + ", which was $150.00",
		}},
		"free so far": {entity.PeriodYear, "active", 35 * day, func(s *stripetest.Subscription) { s.Paid = []stripetest.Invoice{{At: now.Unix()}} }, []string{
			"that is $201.75 more than your payment on " + whole(now) + ", which was $0.00",
		}},
		"as before": {entity.PeriodYear, "active", 35 * day, func(s *stripetest.Subscription) { s.Paid = []stripetest.Invoice{{Total: 20175, At: now.Unix()}} }, []string{
			"your payment on " + whole(now) + " was $201.75",
		}},
	} {
		for _, country := range []string{"GB", "US"} {
			w := subscribed(t, tc.period)
			w.stripe.Tax(175)
			w.renewed(t, func(s *stripetest.Subscription) {
				s.Status, s.PaidFrom, s.PaidUntil, s.PaysUntil, s.Country = tc.status, now.Unix(), paid.Unix(), next.Unix(), country
				tc.change(s)
			})
			w.reminded(t, paid.Add(-tc.ahead))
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
			w.says(t, name, append(tc.says, total+" on "+date(paid)+", tax included", "the payment after it is due on "+date(next), "in total from now on is "+total, `choose "Manage subscription"`)...)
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

	for country, months := range map[string][]int{"GB": {0, 6, 12}, "FR": {0}} {
		w := subscribed(t, entity.PeriodMonth)
		trial := time.Date(2030, time.January, 31, 9, 0, 0, 0, time.UTC)
		var told []int
		for month := range 14 {
			// As Stripe has it: the last day of a month that is shorter.
			at := time.Date(2030, time.January+time.Month(month)+1, 0, 9, 0, 0, 0, time.UTC)
			w.at = at.Add(-20 * day)
			w.renewed(t, func(s *stripetest.Subscription) {
				s.PaidUntil, s.Country, s.Status = at.Unix(), country, "active"
				if at.Equal(trial) {
					s.Status = "trialing"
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
			t.Errorf("%s: told of the payments %v, want %v", country, told, months)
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
		"changed to the year":  {entity.PeriodYear, func(s *stripetest.Subscription) { s.TrialEnd, s.PaidFrom = s.TrialEnd-9000, s.PaidFrom-3600 }, false},
		"known by the card":    {entity.PeriodMonth, func(s *stripetest.Subscription) { s.Paid, s.Country, s.Card = nil, "", "GB" }, true},
		"known by the address": {entity.PeriodMonth, func(s *stripetest.Subscription) { s.Paid = nil }, true},
		"another month":        {entity.PeriodMonth, func(s *stripetest.Subscription) { s.Trial, s.TrialEnd = false, 0 }, false},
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
			s.Country, s.Paid = "GB", []stripetest.Invoice{{Total: 2000, At: from.Unix()}}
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
			s.Status, s.Trial, s.Began, s.TrialEnd, s.PaidFrom, s.PaidUntil, s.Country = "active", true, now.Add(-day).Unix(), now.Unix(), now.Unix(), now.Add(90*day).Unix(), "GB"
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
	s := entity.Subscription{}
	for i, tc := range []struct {
		bought []entity.Bought
		want   time.Time
	}{{of("sub_1", now), now}, {of("sub_1", now.Add(30*day)), now}, {of("sub_2", now.Add(60*day)), time.Time{}}} {
		var err error
		if s, _, err = apply(s, tc.bought, prices, now); err != nil || !s.RenewedAt.Equal(tc.want) {
			t.Errorf("%d: %v, %v, want %v", i, s.RenewedAt, err, tc.want)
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
	w := subscribed(t, entity.PeriodMonth)
	paid := now.Add(100 * day)
	w.renewed(t, func(s *stripetest.Subscription) { s.Status, s.PaidUntil, s.Card = "trialing", paid.Unix(), "US" })
	log := logged(t)
	w.stripe.BreakRead("/v1/subscriptions/sub", http.StatusForbidden)
	if got := w.reminded(t, paid.Add(-3*day)); len(got) != 1 {
		t.Fatalf("told %q", got)
	}
	if !strings.Contains(log.String(), "may not read payment methods") {
		t.Errorf("logged %s", log)
	}
}
