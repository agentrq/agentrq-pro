// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"strings"
	"testing"
	"time"
)

// An export takes the account of whoever is signed in, and each person has one
// of their own: every admin is told that each person exports their own data.
func TestEmailsSayWhoCanExport(t *testing.T) {
	l := letter{Organization: "Team"}
	dated := l
	dated.DeletesAt = time.Date(2027, 2, 10, 12, 0, 0, 0, time.UTC)
	for name, body := range map[string]string{
		"ends first": second(endsFirst(l)), "ends soon": second(endsSoon(l)), "ended": second(ended(l)),
		"ended, with a date": second(ended(dated)), "deletes soon": second(deletesSoon(dated)),
	} {
		if !strings.Contains(body, "Each person in it can") || strings.Contains(body, "your account") {
			t.Errorf("%s: %s", name, body)
		}
	}
}

func second(_, body string) string { return body }

// A name is written as it was chosen: a mark in it gets no backslash.
func TestEmailsWriteTheNameAsChosen(t *testing.T) {
	l := letter{Organization: `The "A" Team`}
	for name, write := range map[string]email{
		"ends first": endsFirst, "ends soon": endsSoon, "trial": trialEnds, "renews": renews, "cancelled": cancelled, "can take back": canTakeBack, "begun": begun,
		"stays free": staysFree, "ended": ended, "deletes soon": deletesSoon, "kept": keptAfterAll,
	} {
		if _, body := write(l); !strings.Contains(body, `organization "The "A" Team"`) {
			t.Errorf("%s: %s", name, body)
		}
	}
}

// A plan is named so that the sentence stays one, whatever an admin called it.
func TestEmailsNameThePlan(t *testing.T) {
	for name, want := range map[string]string{
		"Free": "Free plan", "Beta": "Beta plan", "Early access": "Early access plan", "  Early\n access ": "Early access plan",
		"Beta plan": "Beta plan", "Beta Plan": "Beta Plan", "Plan": "Plan", "": "plan",
		"Free for now": `plan "Free for now"`, "The Basics": `plan "The Basics"`, "Our plan": `plan "Our plan"`, "Plan B": `plan "Plan B"`, "The plan": `plan "The plan"`,
	} {
		if got := planCalled(name); got != want {
			t.Errorf("%q: %q", name, got)
		}
	}
	l := letter{Plan: "Free for now", Free: true, Organization: "Team", Origin: "https://app.example"}
	for name, write := range map[string]email{"ends first": endsFirst, "ends soon": endsSoon, "stays": staysFree, "ended": ended, "deletes soon": deletesSoon} {
		subject, body := write(l)
		if !strings.HasPrefix(body, `The plan "Free for now" of your organization "Team" on https://app.example `) || name != "deletes soon" && !strings.Contains(strings.ToLower(subject), `your plan "free for now" `) {
			t.Errorf("%s: %s: %s", name, subject, body)
		}
	}
}
