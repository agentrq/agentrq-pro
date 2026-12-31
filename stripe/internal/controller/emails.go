// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
)

type (
	// letter is what an email tells of.
	letter struct {
		Organization string
		// EndsAt is when the plan ends, or ended.
		EndsAt time.Time
		// DeletesAt is when the data is deleted, zero for never, and Kept that they
		// were told of a date for that which does not count any more. Free is that
		// it is of the plan an admin gives, and of no subscription.
		DeletesAt  time.Time
		Kept, Free bool
		// Plan is what that plan is called now. Again is that they had an email of
		// this end before, the first at ToldAt, zero for a time that is not known,
		// and Renamed that the plan may have had another name in it.
		Plan           string
		Again, Renamed bool
		ToldAt         time.Time
		// Amount is what is paid at EndsAt, and Period how often from then on.
		// Currency is what Stripe turns it into, "" for nothing else.
		Amount   entity.Amount
		Period   entity.Period
		Currency string
		// Waits is that a change is still to come, and Changes that it counts
		// from EndsAt on. Foreign is that somebody set up in Stripe what comes:
		// nobody can cancel, or take that back, on the page.
		Waits, Changes, Foreign bool
		// Trial is that it has not been paid for yet, and Last when it ends if
		// nothing is paid after EndsAt; zero otherwise.
		Trial bool
		Last  time.Time
		// Discounted is that there is a discount on it, which can end. Seats at
		// Price, and Extra agents, are what is paid for without one.
		Discounted   bool
		Seats, Extra int64
		Price        entity.Price
		// British is that the buyer may live in the United Kingdom, and Before
		// what they paid at PaidAt for the period that runs, with the tax if there
		// was any; PaidAt is zero for nothing yet.
		British     bool
		Before      int64
		BeforeTaxed bool
		PaidAt      time.Time
		// Until is the last day on which a payment can be taken back, and Late
		// that they have longer, as they are told late. Support is the address
		// to write to, "" for none, and Managed that Stripe is the seller.
		Until         time.Time
		Late, Managed bool
		Support       string
		// Consent is what they agreed to when they subscribed, PaysAt when they
		// pay next, and EndsOn when it ends if they do not pay again. An email
		// with it is for that person, while they are an admin.
		entity.Consent
		PaysAt, EndsOn time.Time
		// Origin is the server's address, and Billing the page to subscribe on.
		Origin, Billing string
	}

	// email is what an admin of an organization is written.
	email func(letter) (subject, body string)
)

// date is a time as an email has it, which knows no clock of its reader.
func date(t time.Time) string { return t.UTC().Format("January 2, 2006, 15:04 UTC") }

// afterwards is what comes after the end of Free: without a date for the data it
// stays.
func afterwards(l letter) string {
	out := "\nAfter that, your organization can't be used until it has a plan. Choose one here:\n" + l.Billing + "\n\n"
	if l.DeletesAt.IsZero() {
		if l.Kept {
			out += "We wrote that your data is deleted if you choose no plan. That does not happen.\n\n"
		}
		return out + "Your data stays for as long as you have no plan. Each person in it can export their own data in the settings of their account, and the person who created the organization can delete it there. A plan can keep finished tasks for a limited time; the page says so before you choose.\n"
	}
	return out + fmt.Sprintf(`If it has no plan by %s, its data is deleted from then on: the workspaces, tasks, files and everything else in it. This cannot be undone. Until then your data stays, and if you choose a plan before, everything is there as it was. A plan can keep finished tasks for a limited time; the page says so before you choose.

%s`, date(l.DeletesAt), takeAlong)
}

// takeAlong is how people keep a copy of their data. Whether there are teams is
// not known here.
const takeAlong = `Each person in it can also export their own data before then, in the settings of their account. If you have teams, you can export each of them with its projects too: in the team's settings, or on the Billing page once your organization has no plan.
`

// dataToo is what the subject of an email says of the data, "" where it stays.
func dataToo(l letter) string {
	if l.DeletesAt.IsZero() {
		return ""
	}
	return ", your data is deleted from " + whole(l.DeletesAt) + " on"
}

// planCalled is a plan by its name, as it stands after "your" and "the": the
// Beta plan. One that makes no sentence so, such as "Free for now", "The Basics"
// or "Plan B", stands in quotes instead: the plan "Free for now".
func planCalled(name string) string {
	words := strings.Fields(name)
	name = strings.Join(words, " ")
	isPlan := func(word string) bool { return strings.EqualFold(word, "plan") }
	called := strings.TrimSpace(name + " plan")
	if n := len(words); n > 0 && isPlan(words[n-1]) {
		words, called = words[:n-1], name
	}
	if len(words) > 2 || slices.ContainsFunc(words, isPlan) || len(words) > 0 && slices.Contains(determiners, strings.ToLower(words[0])) {
		return `plan "` + name + `"`
	}
	return called
}

var determiners = []string{"a", "an", "the", "my", "our", "your"}

// renamed is for whoever may know the plan by another name.
func renamed(l letter) string {
	if !l.Renamed {
		return ""
	}
	return " If an earlier email has another name for this plan, it is the same one."
}

func endsFirst(l letter) (string, string) {
	plan := planCalled(l.Plan)
	return "Your " + plan + " ends on " + whole(l.EndsAt) + dataToo(l),
		fmt.Sprintf("The %s of your organization \"%s\" on %s ends on %s.%s\n\nUntil then everything works as before.\n", plan, l.Organization, l.Origin, date(l.EndsAt), renamed(l)) + afterwards(l)
}

func endsSoon(l letter) (string, string) {
	plan := planCalled(l.Plan)
	return "Reminder: your " + plan + " ends on " + whole(l.EndsAt) + dataToo(l),
		fmt.Sprintf("The %s of your organization \"%s\" on %s ends on %s.%s\n", plan, l.Organization, l.Origin, date(l.EndsAt), renamed(l)) + afterwards(l)
}

// howToCancel is it for the subscription of l. Stripe allows no cancelling
// while a change waits.
func howToCancel(l letter) string {
	law := ""
	if l.British {
		law = asTheLawHasIt(l)
	}
	return law + "\n\nIf you do not want that, " + cancelBefore(l)
}

// cancelBefore is it alone, before a day that was named.
func cancelBefore(l letter) string {
	does := `cancel before then. Open this page and choose "Manage subscription"`
	if l.Waits {
		does = `cancel before then. Open this page, take the planned change back, and then choose "Manage subscription"`
	}
	return orAsk(l, does)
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
		fmt.Sprintf("The trial of your organization \"%s\" on %s ends on %s. You then pay %s for the first time. It renews by itself%s until you cancel.", l.Organization, l.Origin, date(l.EndsAt), dollars(l.Amount), every) + withoutDiscount(l) + inTheirs(l) + howToCancel(l)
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
		fmt.Sprintf("The subscription of your organization \"%s\" on %s renews by itself on %s%s. You then pay %s%s, and need not do anything for it.", l.Organization, l.Origin, date(l.EndsAt), with, dollars(l.Amount), next) + withoutDiscount(l) + inTheirs(l) + howToCancel(l)
}

// withoutDiscount is what whoever has a discount has to know of an amount that it
// is taken off: that it ends, and the prices then. They are not added up: what is
// charged is Stripe's to say.
func withoutDiscount(l letter) string {
	if !l.Discounted || !l.Last.IsZero() {
		return ""
	}
	says := "\n\nThere is a discount on your subscription, and the amount above is with whatever is left of it by then. It can end with that payment."
	if every := periodNames[l.Price.Period]; every != "" {
		says += fmt.Sprintf(" Without it you pay the standard prices: %s for %s a %s each", many(l.Seats, "seat"), usd(l.Price.Amount), every)
		if l.Extra > 0 {
			says += fmt.Sprintf(" and %s for %s a %s each", many(l.Extra, "additional agent connection"), usd(l.Price.AgentAmount), every)
		}
		if l.Managed {
			says += ", + tax where it applies"
		}
		says += "."
	}
	return says
}

// inTheirs is what whoever pays in a currency of their own has to know of an
// amount in dollars: Stripe has the rate of that day, and nobody knows it before.
func inTheirs(l letter) string {
	if l.Currency == "" {
		return ""
	}
	return fmt.Sprintf("\n\nYou pay in %s. The prices are in US dollars, and each payment is turned into %s at the exchange rate of its day.", l.Currency, l.Currency)
}

// reminds is the reminder that only the law has: the one more for a year, and the
// one of a payment by the month.
func reminds(l letter) (string, string) {
	if l.Trial {
		return trialEnds(l)
	}
	return renews(l)
}

func cancelled(l letter) (string, string) {
	return "Your subscription is cancelled",
		fmt.Sprintf("The subscription of your organization \"%s\" on %s is cancelled. Everything works until %s, and it does not renew after that.\n\nIf you want to keep it after all, ", l.Organization, l.Origin, date(l.EndsAt)) +
			orAsk(l, `open this page before then and choose "Manage subscription"`)
}

// linkSupport is where whoever bought from Stripe asks for their money back.
const linkSupport = "https://support.link.com/topics/sold-through-link"

// takesBack is l for a payment that can be taken back, told now. Within a day is
// as soon as it can be done. For whoever is told later the days begin now, as the
// law has it.
func takesBack(l letter, now time.Time) letter {
	at := l.EndsAt
	if l.Late = now.Sub(at) > day; l.Late {
		at = now
	}
	// Their clock is up to an hour ahead of ours.
	l.Until = at.Add(time.Hour).AddDate(0, 0, coolingOff)
	return l
}

const toldLate = " We should have told you earlier, so you have more time than the usual 14 days."

// whomToAsk is how somebody takes a payment back.
func whomToAsk(l letter) string {
	switch {
	case l.Support != "":
		return "write to " + l.Support
	case l.Managed:
		return "ask Link, which takes the payment for us, and give the cooling-off period as the reason (" + linkSupport + ")"
	}
	return "write to the people who run " + l.Origin
}

// begun is all that somebody agreed to when they subscribed, for them to keep. It
// is what stood above the button then, whatever changed since.
func begun(l letter) (string, string) {
	o := l.Order
	every, tax := periodNames[o.Period], ""
	if o.AddsTax {
		tax = " + tax where it applies"
	}
	cents := o.Seats * o.SeatAmount
	facts := []string{fmt.Sprintf("%s with %s, for %s a %s each", o.PlanName, many(o.Seats, "seat"), usd(o.SeatAmount), every)}
	if o.AgentAmount > 0 {
		facts = append(facts, fmt.Sprintf("no additional agent connections; one that you add costs %s a %s", usd(o.AgentAmount), every))
	}
	before := ""
	if l.Discounted {
		before = " before any discount"
	}
	pay, again := fmt.Sprintf("%s%s every %s%s, until you cancel", usd(cents), tax, every, before), ""
	if o.Period == entity.PeriodYear {
		pay += "; that is about " + usd((cents+6)/12) + " a month"
		if tax != "" {
			pay += ", before tax"
		}
		again = "each payment for another year"
	}
	if o.TrialDays > 0 {
		facts = append(facts, fmt.Sprintf("nothing to pay for the first %s, and nothing at all if you cancel before they are over", many(int64(o.TrialDays), "day")))
		pay, again = "then "+pay, "the first payment"
		if o.Period == entity.PeriodYear {
			again += ", and of each for another year"
		}
	}
	facts = append(facts, pay)
	if l.Discounted {
		// Nothing of how much or how long: Stripe's own amount is below.
		facts = append(facts, "a discount was given on these prices. It can be for one payment, for some time or for all of them. Once it ends, you pay the prices above")
	}
	// The server's words, as they were when the page asked; nothing of an order
	// from before they were kept. They name every reminder, also where the page
	// took them to live outside the United Kingdom and showed fewer: whoever
	// gets this may live there.
	for _, promise := range []struct{ of, says string }{{"New price", o.NewPrice}, {"Reminders", o.Reminders}} {
		if promise.says != "" {
			facts = append(facts, promise.of+": "+promise.says)
		}
	}

	ticked := ""
	// Not what stood beside the terms of getting money back: the consent keeps
	// that, and the law's own words on it are below.
	if o.Renewal != "" {
		ticked = "The sentence about renewing that you ticked:\n- \"" + o.Renewal + "\"\n\n"
	}

	paid, theirs := "You have paid nothing yet. ", ""
	switch {
	case !l.PaidAt.IsZero():
		paid = fmt.Sprintf("You paid %s on %s%s. ", usd(l.Before), whole(l.PaidAt), included(l.BeforeTaxed))
		theirs = inTheirs(l)
	case !l.Trial:
		paid = ""
	}
	next := fmt.Sprintf("%sIt is cancelled already, and ends on %s.%s\n", paid, date(l.EndsOn), theirs)
	if !l.EndsOn.IsZero() {
		again = "" // No other payment comes.
	} else {
		with := ""
		if l.Changes {
			with = ", with the change that is planned"
		}
		next = fmt.Sprintf("%sThe next payment is on %s: %s%s%s.%s\n\nIf you do not want that, %s", paid, date(l.PaysAt), usd(l.Amount.Total), included(l.Amount.Taxed), with, inTheirs(l), cancelBefore(l))
	}

	rights := []string{"You can do that from " + whole(l.EndsAt) + " until the end of " + whole(l.Until) + "."}
	back := "less the share for the days until you cancel,"
	if l.Late {
		rights[0] += toldLate
		back = "in full, as we told you late,"
	}
	if again != "" {
		rights = append(rights, "You can do it again for 14 days from the day of "+again+". You get an email on that day.")
	}
	rights = append(rights, "To do it, "+whomToAsk(l)+", and say that you cancel the subscription of this organization.",
		"You get back what you paid, "+back+" within 14 days and the way you paid. The subscription ends at once.")
	terms := ""
	if o.Terms != (entity.Terms{}) {
		rights = append(rights, "The whole text about this right: "+o.Terms.Rights())
		terms = fmt.Sprintf("\nEverything else is in the terms that you accepted (%s):\n%s\n", o.Terms.Version, o.Terms.URL)
	}
	return "Your subscription has begun: what you agreed to",
		fmt.Sprintf(`The subscription of your organization "%s" on %s began on %s. Please keep this email.

What you agreed to:
- %s

%s%s
If you live in the United Kingdom and bought it as a private person, you can also cancel it and get money back. You need no reason, and no fee is charged.
- %s
%s`, l.Organization, l.Origin, whole(l.EndsAt), strings.Join(facts, "\n- "), ticked, next, strings.Join(rights, "\n- "), terms)
}

func many(n int64, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

func canTakeBack(l letter) (string, string) {
	from, back := whole(l.EndsAt), "less the share for the days until you cancel"
	late := ""
	if l.Late {
		late, back = toldLate, "in full, as we told you late"
	}
	return "You can cancel and get money back until " + whole(l.Until),
		fmt.Sprintf(`The subscription of your organization "%s" on %s goes on. On %s a payment for it was due.

If you live in the United Kingdom and bought it as a private person, you have the right to cancel it from %s until the end of %s. You need no reason, and no fee is charged.%s

To cancel, %s before then, and say that you cancel the subscription of this organization. "Manage subscription" on the Billing page is something else: it only stops the next payment, and pays nothing back.

You get back what you paid on %s and since, %s. It is paid back within 14 days, the way you paid. The subscription ends at once, and your organization can't be used until it has a plan again:
%s
`, l.Organization, l.Origin, from, from, whole(l.Until), late, whomToAsk(l), from, back, l.Billing)
}

// asTheLawHasIt is what a reminder says to whoever lives in the United Kingdom,
// all in one place.
func asTheLawHasIt(l letter) string {
	total := usd(l.Amount.Total)
	out := fmt.Sprintf("\n\nWhat you pay if you do not cancel before then:\n- %s on %s%s\n", total, date(l.EndsAt), included(l.Amount.Taxed))
	switch more := l.Amount.Total - l.Before; {
	case l.PaidAt.IsZero():
	case more > 0:
		out += fmt.Sprintf("- that is %s more than your payment on %s, which was %s\n", usd(more), whole(l.PaidAt), usd(l.Before))
	default:
		out += fmt.Sprintf("- your payment on %s was %s\n", whole(l.PaidAt), usd(l.Before))
	}
	switch {
	case !l.Last.IsZero():
		out += fmt.Sprintf("- nothing is due after that, as the subscription ends on %s\n", date(l.Last))
	case !l.Amount.Until.IsZero():
		out += fmt.Sprintf("- the payment after it is due on %s, and you can cancel before that one too\n", date(l.Amount.Until))
	}
	return out + "- so the least that you pay in total from now on is " + total + ", and nothing if you cancel in time"
}

var periodNames = map[entity.Period]string{entity.PeriodMonth: "month", entity.PeriodYear: "year"}

// dollars is an amount as the Billing page has it.
func dollars(a entity.Amount) string {
	if a.Taxed {
		return usd(a.Cents) + " + tax"
	}
	return usd(a.Cents)
}

// included is what stands after an amount that has a tax in it.
func included(taxed bool) string {
	if taxed {
		return ", tax included"
	}
	return ""
}

func usd(cents int64) string { return fmt.Sprintf("$%d.%02d", cents/100, cents%100) }

func staysFree(l letter) (string, string) {
	data := ""
	if l.Kept {
		data = " Your data is not deleted."
	}
	plan := planCalled(l.Plan)
	return "Your " + plan + " goes on",
		fmt.Sprintf("The %s of your organization \"%s\" on %s goes on after all.%s You need not do anything.%s\n", plan, l.Organization, l.Origin, data, renamed(l))
}

// whole is a date without its time, as a subject has it.
func whole(t time.Time) string { return t.UTC().Format("January 2, 2006") }

func ended(l letter) (string, string) {
	what := fmt.Sprintf("To go on working in it, choose a plan:\n%s\n\nYour data is still there. Each person in it can export their own data in the settings of their account, and the person who created the organization can delete it there.\n", l.Billing)
	if !l.DeletesAt.IsZero() {
		what = deleted(l)
	}
	which := over(l)
	return "Your " + which + " has ended",
		fmt.Sprintf("The %s of your organization \"%s\" on %s ended on %s.%s\n\n%s", which, l.Organization, l.Origin, date(l.EndsAt), renamed(l), what)
}

// over is what ended.
func over(l letter) string {
	if l.Free {
		return planCalled(l.Plan)
	}
	return "subscription"
}

func deletesSoon(l letter) (string, string) {
	return "Your data is deleted from " + whole(l.DeletesAt) + " on",
		fmt.Sprintf("The %s of your organization \"%s\" on %s has ended.%s\n\n%s", over(l), l.Organization, l.Origin, renamed(l), deleted(l))
}

func deleted(l letter) string {
	return fmt.Sprintf(`Its data is deleted from %s on: the workspaces, tasks, files and everything else in it. This cannot be undone.

To keep it, choose a plan before then. Everything is there again as it was:
%s

%s`, date(l.DeletesAt), l.Billing, takeAlong)
}

func keptAfterAll(l letter) (string, string) {
	return "Your data is not deleted",
		fmt.Sprintf("We wrote that the data of your organization \"%s\" on %s is deleted. That does not happen: it stays.\n\nTo go on working in it, choose a plan:\n%s\n", l.Organization, l.Origin, l.Billing)
}
