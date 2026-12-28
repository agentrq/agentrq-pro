// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"fmt"
	"time"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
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
		// Amount is what is paid at EndsAt, and Period how often from then on.
		Amount entity.Amount
		Period entity.Period
		// Waits is that a change is still to come, and Changes that it counts
		// from EndsAt on. Foreign is that somebody set up in Stripe what comes:
		// nobody can cancel, or take that back, on the page.
		Waits, Changes, Foreign bool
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

// howToCancel is it for the subscription of l. Stripe allows no cancelling
// while a change waits.
func howToCancel(l letter) string {
	does := `cancel before then. Open this page and choose "Manage subscription"`
	if l.Waits {
		does = `cancel before then. Open this page, take the planned change back, and then choose "Manage subscription"`
	}
	return "\n\nIf you do not want that, " + orAsk(l, does)
}

// orAsk is does, on the Billing page, or whom to ask for what cannot be done
// there.
func orAsk(l letter, does string) string {
	if l.Foreign {
		does = "ask the people who run " + l.Origin + " before then, as it was set up in Stripe itself. This page shows it"
	}
	return does + ":\n" + l.Billing + "\n"
}

func trialEnds(l letter) (string, string) {
	every := ""
	if p := periodNames[l.Period]; p != "" {
		every = " every " + p
	}
	return "Your trial ends on " + whole(l.EndsAt),
		fmt.Sprintf("The trial of your organization \"%s\" on %s ends on %s. Your subscription then begins, and you pay %s. It renews by itself%s until you cancel.", l.Organization, l.Origin, date(l.EndsAt), dollars(l.Amount), every) + howToCancel(l)
}

func renews(l letter) (string, string) {
	with, next := "", ""
	if l.Changes {
		with = ", with the change that is planned"
	}
	if p := periodNames[l.Period]; p != "" {
		next = " for the next " + p
	}
	return "Your subscription renews on " + whole(l.EndsAt),
		fmt.Sprintf("The subscription of your organization \"%s\" on %s renews by itself on %s%s. You then pay %s%s, and need not do anything for it.", l.Organization, l.Origin, date(l.EndsAt), with, dollars(l.Amount), next) + howToCancel(l)
}

func cancelled(l letter) (string, string) {
	return "Your subscription is cancelled",
		fmt.Sprintf("The subscription of your organization \"%s\" on %s is cancelled. Everything works until %s, and it does not renew after that.\n\nIf you want to keep it after all, ", l.Organization, l.Origin, date(l.EndsAt)) +
			orAsk(l, `open this page before then and choose "Manage subscription"`)
}

var periodNames = map[entity.Period]string{entity.PeriodMonth: "month", entity.PeriodYear: "year"}

// dollars is an amount as the Billing page has it.
func dollars(a entity.Amount) string {
	tax := ""
	if a.Taxed {
		tax = " + tax"
	}
	return fmt.Sprintf("$%d.%02d%s", a.Cents/100, a.Cents%100, tax)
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
	return "Your data is deleted from " + whole(l.DeletesAt) + " on",
		fmt.Sprintf("The subscription of your organization \"%s\" on %s has ended.\n\n%s", l.Organization, l.Origin, deleted(l))
}

func deleted(l letter) string {
	return fmt.Sprintf(`Its data is deleted from %s on: the workspaces, tasks, files and everything else in it. This cannot be undone.

To keep it, choose a plan before then. Everything is there again as it was:
%s

You can also export it before then, in the settings of your account.
`, date(l.DeletesAt), l.Billing)
}

func keptAfterAll(l letter) (string, string) {
	return "Your data is not deleted",
		fmt.Sprintf("We wrote that the data of your organization \"%s\" on %s is deleted from %s on. That does not happen: it stays.\n\nTo go on working in it, choose a plan:\n%s\n", l.Organization, l.Origin, date(l.Was), l.Billing)
}
