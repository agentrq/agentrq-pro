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
	const open, closed = string(ErrNotAdmin), "Nothing runs until this organization has a plan, which only an admin can choose."
	for want, e := range map[string]NotAdminError{
		open: {}, closed: {Closed: true}, open + " Ask Ada.": {Admins: []string{"Ada"}}, closed + " Ask Ada or Bob.": {Admins: []string{"Ada", "Bob"}, Closed: true},
		open + " Ask Ada, Bob or Cy.": {Admins: []string{"Ada", "Bob", "Cy"}},
	} {
		if e.Error() != want || !errors.Is(e, ErrNotAdmin) || errors.Is(e, ErrUndecided) {
			t.Errorf("%+v says %q, want %q", e, e, want)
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
	good := Terms{URL: "https://a.example/terms", Version: "v2"}
	for _, terms := range []Terms{{}, good} {
		if err := terms.Check(); err != nil {
			t.Errorf("%+v: %v", terms, err)
		}
	}
	for _, terms := range []Terms{
		{URL: good.URL}, {Version: "v2"}, {URL: "http://a.example", Version: "v2"}, {URL: "https://", Version: "v2"}, {URL: "://", Version: "v2"},
		{URL: good.URL, Version: strings.Repeat("v", 65)}, {URL: "https://a.example/" + strings.Repeat("v", 255), Version: "v2"},
	} {
		if terms.Check() == nil {
			t.Errorf("%+v can be accepted", terms)
		}
	}
}
