// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"fmt"
	"time"
)

type (
	// letter is what an email tells of.
	letter struct {
		Organization string
		EndsAt       time.Time
		// Origin is the server's address, and Billing the page to subscribe on.
		Origin, Billing string
	}

	// email is what an admin of an organization is written.
	email func(letter) (subject, body string)
)

// date is a time as an email has it, which knows no clock of its reader.
func date(t time.Time) string { return t.UTC().Format("January 2, 2006, 15:04 UTC") }

const afterwards = `
After that, your organization can't be used until it has a plan. Choose one here:
%s

Your data stays for as long as you have no plan. You can export it, or delete it yourself, in the settings of your account. A plan can keep finished tasks for a limited time; the page says so before you choose.
`

func endsFirst(l letter) (string, string) {
	return "Your Free plan ends on " + l.EndsAt.UTC().Format("January 2, 2006"),
		fmt.Sprintf("The Free plan of your organization %q on %s ends on %s.\n\nUntil then everything works as before.\n"+afterwards, l.Organization, l.Origin, date(l.EndsAt), l.Billing)
}

func endsSoon(l letter) (string, string) {
	return "Reminder: your Free plan ends on " + l.EndsAt.UTC().Format("January 2, 2006"),
		fmt.Sprintf("The Free plan of your organization %q on %s ends on %s.\n"+afterwards, l.Organization, l.Origin, date(l.EndsAt), l.Billing)
}

func staysFree(l letter) (string, string) {
	return "Your Free plan goes on",
		fmt.Sprintf("The Free plan of your organization %q on %s does not end after all. You need not do anything.\n", l.Organization, l.Origin)
}
