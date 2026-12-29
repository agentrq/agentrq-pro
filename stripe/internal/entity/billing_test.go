// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package entity

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestCanSubscribe(t *testing.T) {
	can := map[Status]bool{StatusNone: true, StatusFree: true, StatusFreeEnded: true, StatusEnded: true}
	for s := StatusUnknown; s <= StatusFreeEnded; s++ {
		if got := (Subscription{Status: s}).CanSubscribe(); got != can[s] {
			t.Errorf("at %d: %v", s, got)
		}
		if (Subscription{Status: s, UnknownPrice: true}).CanSubscribe() {
			t.Errorf("at %d beside a subscription at another price", s)
		}
	}
}

func TestTrial(t *testing.T) {
	p := Plan{TrialDays: 7}
	if n := (Subscription{}).Trial(p); n != 7 {
		t.Errorf("the first: %d days", n)
	}
	if n := (Subscription{TrialUsed: true}).Trial(p); n != 0 {
		t.Errorf("the second: %d days", n)
	}
}

func TestPaysAgain(t *testing.T) {
	paid := time.Unix(1_800_000_000, 0)
	for ends, want := range map[time.Time]bool{{}: true, paid: false, paid.Add(-time.Hour): false, paid.Add(time.Hour): true} {
		if got := (Subscription{PaidUntil: paid, EndsAt: ends}).PaysAgain(); got != want {
			t.Errorf("paid until %v, ending %v: %v", paid, ends, got)
		}
	}
}

func TestSeatsToFill(t *testing.T) {
	for next, want := range map[int64]int64{0: 5, 3: 3, 9: 5} {
		if got := (Subscription{Seats: 5, Next: Next{Seats: next}}).SeatsToFill(); got != want {
			t.Errorf("5 seats and then %d: %d can be filled, want %d", next, got, want)
		}
	}
}

func TestNotAdminError(t *testing.T) {
	for want, e := range map[string]NotAdminError{
		"Only an admin of the organization can see and change its plan. Ask an admin of your organization.": {},
		"Your organization has no active plan. An admin can change that.":                                   {Closed: true},
	} {
		if e.Error() != want || !errors.Is(e, ErrNotAdmin) || errors.Is(e, ErrUndecided) {
			t.Errorf("%+v says %q, want %q", e, e, want)
		}
	}
}

func TestPromises(t *testing.T) {
	const later = "35 days before each later payment. In the United Kingdom also "
	for _, tc := range []struct {
		period Period
		days   int
		want   string
	}{
		{PeriodMonth, 0, "In the United Kingdom by email about every six months, 7 days before a payment."},
		{PeriodMonth, 3, "By email as soon as the trial begins. In the United Kingdom also about every six months, 7 days before a payment."},
		{PeriodMonth, 14, "By email 3 days before the first payment. In the United Kingdom also about every six months, 7 days before a payment."},
		{PeriodYear, 0, "By email " + later + "7 days before each later one."},
		{PeriodYear, 3, "By email as soon as the trial begins, and " + later + "7 days before each later one."},
		{PeriodYear, 5, "By email 3 days before the first payment, and " + later + "7 days before each later one."},
		{PeriodYear, 6, "By email 3 days before the first payment, and " + later + "5 days before the first, and 7 days before each later one."},
		{PeriodYear, 7, "By email 3 days before the first payment, and " + later + "6 days before the first, and 7 days before each later one."},
		{PeriodYear, 8, "By email 3 days before the first payment, and " + later + "7 days before each."},
		{PeriodYear, 14, "By email 3 days before the first payment, and " + later + "7 days before each."},
	} {
		if got := PromisesOf(tc.period, tc.days, true); got != (Promises{newPrice, tc.want}) {
			t.Errorf("%v after %d days: %q", tc.period, tc.days, got)
		}
	}
	for _, none := range []Promises{PromisesOf(PeriodYear, 14, false), PromisesOf(0, 14, true)} {
		if none != (Promises{NewPrice: newPrice}) {
			t.Errorf("reminders of nobody: %q", none)
		}
	}
}

// The page says the reminders by where it takes the buyer to live.
func TestRemindersByWhereTheyLive(t *testing.T) {
	const first, every = "By email 3 days before the first payment.", "about every six months, 7 days before a payment."
	const year = "35 days before each later payment."
	for name, tc := range map[string]struct {
		period Period
		days   int
		want   Reminders
	}{
		"by the month at once": {PeriodMonth, 0, Reminders{"In the United Kingdom by email " + every, "By email " + every, ""}},
		"by the month":         {PeriodMonth, 14, Reminders{first + " In the United Kingdom also " + every, first + " Also " + every, first}},
		"by the year at once":  {PeriodYear, 0, Reminders{"By email " + year + " In the United Kingdom also 7 days before each later one.", "By email " + year + " Also 7 days before each later one.", "By email " + year}},
		"by the year": {PeriodYear, 14, Reminders{
			"By email 3 days before the first payment, and " + year + " In the United Kingdom also 7 days before each.",
			"By email 3 days before the first payment, and " + year + " Also 7 days before each.",
			"By email 3 days before the first payment, and " + year,
		}},
		"by no period": {0, 14, Reminders{}},
	} {
		if got := RemindersOf(tc.period, tc.days, true); got != tc.want {
			t.Errorf("%s: %q", name, got)
		}
		if got := RemindersOf(tc.period, tc.days, false); got != (Reminders{}) {
			t.Errorf("%s, without email: %q", name, got)
		}
	}
}

func TestSupport(t *testing.T) {
	for address, good := range map[string]bool{"": true, "help@example.com": true, "help": false, "Help <help@example.com>": false, "https://example.com": false} {
		if err := CheckSupport(address); (err == nil) != good {
			t.Errorf("%q: %v", address, err)
		}
	}
}

func TestTerms(t *testing.T) {
	if ToldWith(Terms{}) != "" || ToldWith(Terms{Version: "v2"}) != Refunds {
		t.Error("refunds are spoken of without terms, or not with them")
	}
	if got := Renewal(0) + Renewal(PeriodYear); got != "I agree that the subscription starts at once and renews by itself every year, and that I pay for it each time, until I cancel." {
		t.Errorf("by the year: %q", got)
	}
	for at, want := range map[string]string{
		"": "", "https://a.example/terms": "https://a.example/terms", "https://agentrq.com.example/tos": "https://agentrq.com.example/tos",
		"https://agentrq.com/tos": "https://agentrq.com/tos#consumer-withdrawal-rights", "https://agentrq.com/tos#top": "https://agentrq.com/tos#consumer-withdrawal-rights",
		"https://a.example/%zz": "https://a.example/%zz",
	} {
		if got := (Terms{URL: at}).Rights(); got != want {
			t.Errorf("rights of %q: %q, want %q", at, got, want)
		}
	}
	const at = "https://a.example/terms"
	for terms, want := range map[Terms]string{
		{}: "", {URL: at, Version: "v2"}: "", {URL: at}: "stripe.termsVersion does not say", {Version: "v2"}: "app.termsUrl does not say",
		{URL: at + strings.Repeat("v", 255), Version: "v2"}: "longer than 255",
	} {
		if got := terms.Lacks(); (got == "") != (want == "") || !strings.Contains(got, want) {
			t.Errorf("%+v lacks %q", terms, got)
		}
	}
	if CheckVersion("") != nil || CheckVersion(strings.Repeat("v", 64)) != nil || CheckVersion(strings.Repeat("v", 65)) == nil {
		t.Error("which versions there can be")
	}
}
