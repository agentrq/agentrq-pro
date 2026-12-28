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
		// EndsAt is when the plan ends, or ended.
		EndsAt time.Time
		// DeletesAt is when the data is deleted, zero for never, and Was the
		// date that they were told before.
		DeletesAt, Was time.Time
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
	return "Your Free plan ends on " + whole(l.EndsAt),
		fmt.Sprintf("The Free plan of your organization \"%s\" on %s ends on %s.\n\nUntil then everything works as before.\n"+afterwards, l.Organization, l.Origin, date(l.EndsAt), l.Billing)
}

func endsSoon(l letter) (string, string) {
	return "Reminder: your Free plan ends on " + whole(l.EndsAt),
		fmt.Sprintf("The Free plan of your organization \"%s\" on %s ends on %s.\n"+afterwards, l.Organization, l.Origin, date(l.EndsAt), l.Billing)
}

func staysFree(l letter) (string, string) {
	return "Your Free plan goes on",
		fmt.Sprintf("The Free plan of your organization \"%s\" on %s does not end after all. You need not do anything.\n", l.Organization, l.Origin)
}

// whole is a date without its time, as a subject has it.
func whole(t time.Time) string { return t.UTC().Format("January 2, 2006") }

func ended(l letter) (string, string) {
	what := fmt.Sprintf("To go on working in it, choose a plan:\n%s\n\nYour data is still there. You can export it, or delete it yourself, in the settings of your account.\n", l.Billing)
	if !l.DeletesAt.IsZero() {
		what = deleted(l)
	}
	return "Your subscription has ended",
		fmt.Sprintf("The subscription of your organization \"%s\" on %s ended on %s.\n\n%s", l.Organization, l.Origin, date(l.EndsAt), what)
}

func deletesSoon(l letter) (string, string) {
	return "Your data is deleted on " + whole(l.DeletesAt),
		fmt.Sprintf("The subscription of your organization \"%s\" on %s has ended.\n\n%s", l.Organization, l.Origin, deleted(l))
}

func deleted(l letter) string {
	return fmt.Sprintf(`Its data is deleted on %s: the workspaces, tasks, files and everything else in it. This cannot be undone.

To keep it, choose a plan before then. Everything is there again as it was:
%s

You can also export it before then, in the settings of your account.
`, date(l.DeletesAt), l.Billing)
}

func keptAfterAll(l letter) (string, string) {
	return "Your data is not deleted",
		fmt.Sprintf("We wrote that the data of your organization \"%s\" on %s is deleted on %s. That does not happen: it stays.\n\nTo go on working in it, choose a plan:\n%s\n", l.Organization, l.Origin, date(l.Was), l.Billing)
}
