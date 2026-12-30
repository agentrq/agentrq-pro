// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package entity

import (
	"errors"
	"fmt"
	"net/mail"
	"net/url"
	"time"
)

// SeatsMost are as many seats as an organization can buy.
const SeatsMost int64 = 1000

// Buyer is a signed-in person and the account they work on, which another
// person may have founded: the plan is the account's.
type Buyer struct {
	UserID, AccountID int64
	// OrganizationID is the account's, which the controller looks up.
	OrganizationID int64
	// Email is where Stripe sends the receipts.
	Email string
}

// NotAdminError is ErrNotAdmin for a member of an organization. It names nobody:
// a name can be an address, which is not for every member to see. Closed is
// whether the organization cannot work until it has a plan.
type NotAdminError struct{ Closed bool }

func (e NotAdminError) Error() string {
	if e.Closed {
		return "Your organization has no active plan. An admin can change that."
	}
	return string(ErrNotAdmin) + " Ask an admin of your organization."
}

func (NotAdminError) Is(target error) bool { return target == ErrNotAdmin }

// Order is what they want to subscribe to.
type Order struct {
	PlanID int16
	Period Period
	// Seats are the people to pay for, never fewer than are in the
	// organization. SeatAmount is what they were shown for each of them, in
	// cents, and TrialDays for how long they were told that nothing is paid.
	Seats, SeatAmount int64
	// AgentAmount is what they were shown for an extra agent, which they can buy
	// at that price from then on.
	AgentAmount int64
	TrialDays   int
	// PlanName is what the plan was called, and AddsTax whether they were told
	// that tax comes on top.
	PlanName string
	AddsTax  bool
	// Terms are those they accepted, none if none were shown, Refunds what they
	// were told with them of getting money back, and AgreesToRenew whether they
	// agreed that it renews by itself, in the words of Renewal.
	Terms         Terms
	Refunds       string
	AgreesToRenew bool
	Renewal       string
	// KnowsDeleted is whether they were shown that their data was deleted.
	KnowsDeleted bool
	// Promises are what they were told that they are told before they pay.
	Promises
	// RemindersShown is how the page said Reminders, by where it took them to
	// live; nil from a page that says them as they are.
	RemindersShown *string
}

// Promises are what whoever subscribes is told of what the server tells them
// later: of another price, and of payments, "" for a server without email. They
// are kept as they were shown, and the email after the order has those.
type Promises struct{ NewPrice, Reminders string }

// newPrice is kept by whoever runs the server: a new price here is for new
// customers only, so another one for somebody who pays already is made in Stripe.
const newPrice = "You are told 30 days before it changes."

// How many days before a payment the emails about it go: the one after a trial,
// the one of a renewal by the year, and the one more that the law of the United
// Kingdom asks for. Two about the same payment are RemindsApart at least.
const (
	RemindsFirst   = 3
	RemindsRenewal = 35
	RemindsByLaw   = 7
	RemindsApart   = 1
)

// RemindsBeforeFirst are how many days before the first payment, after a trial of
// days, the emails about it go: to everybody, and by the law, 0 for none. That
// one goes a day after they subscribed at the earliest.
func RemindsBeforeFirst(p Period, days int) (all, byLaw int) {
	all = min(RemindsFirst, days)
	if early := min(RemindsByLaw, days-RemindsApart); p == PeriodYear && early > RemindsFirst+RemindsApart {
		byLaw = early
	}
	return all, byLaw
}

// PromisesOf are those to whoever subscribes for p with a trial of days, from a
// server that sends email or not.
func PromisesOf(p Period, days int, mail bool) Promises {
	return Promises{NewPrice: newPrice, Reminders: RemindersOf(p, days, mail).All}
}

// Reminders are the promise of emails about payments, as the page says it by
// where the buyer may live, "" for none: All where nobody knows, British in the
// United Kingdom, whose law asks for more of them, and Elsewhere outside it.
type Reminders struct{ All, British, Elsewhere string }

// RemindersOf are those of a subscription for p with a trial of days, from a
// server that sends email or not.
func RemindersOf(p Period, days int, mail bool) Reminders {
	if !mail || p != PeriodMonth && p != PeriodYear {
		return Reminders{}
	}
	all, byLaw := RemindsBeforeFirst(p, days)
	first := fmt.Sprintf("%d days before the first payment", all)
	if days <= RemindsFirst {
		first = "as soon as the trial begins"
	}
	to, law := "By email ", ""
	if p == PeriodMonth {
		law = fmt.Sprintf("about every six months, %d days before a payment.", RemindsByLaw)
		if days == 0 {
			return Reminders{All: "In the United Kingdom by email " + law, British: to + law}
		}
		to += first + "."
	} else {
		if days > 0 {
			to += first + ", and "
		}
		to += fmt.Sprintf("%d days before each later payment.", RemindsRenewal)
		switch byLaw {
		case RemindsByLaw:
			law = fmt.Sprintf("%d days before each.", RemindsByLaw)
		case 0:
			law = fmt.Sprintf("%d days before each later one.", RemindsByLaw)
		default:
			law = fmt.Sprintf("%d days before the first, and %d days before each later one.", byLaw, RemindsByLaw)
		}
	}
	return Reminders{All: to + " In the United Kingdom also " + law, British: to + " Also " + law, Elsewhere: to}
}

// Refunds is what whoever accepts terms is told of getting money back. It is
// kept with what they agreed to, so other words need nothing else changed.
const Refunds = "Payments are not refunded, except where the law gives you that right."

// ToldWith is what is said with t of getting money back: nothing without terms.
func ToldWith(t Terms) string {
	if t == (Terms{}) {
		return ""
	}
	return Refunds
}

// Renewal is what whoever subscribes for p agrees to beside the terms: "" for no
// period. That it starts at once is part of it, as the law of the United Kingdom
// has whoever takes a subscription back pay for the days used only then.
func Renewal(p Period) string {
	name := map[Period]string{PeriodMonth: "month", PeriodYear: "year"}[p]
	if name == "" {
		return ""
	}
	return "I agree that the subscription starts at once and renews by itself every " + name + ", and that I pay for it each time, until I cancel."
}

// Terms are what whoever subscribes has to accept: where they are, and which
// version. Both are empty for none.
type Terms struct{ URL, Version string }

// Rights is where they say who gets money back; "" for no terms. Our own have a
// section for it, those of another operator are opened from the top.
func (t Terms) Rights() string {
	if u, err := url.Parse(t.URL); err == nil && u.Hostname() == "agentrq.com" {
		u.Fragment = "consumer-withdrawal-rights"
		return u.String()
	}
	return t.URL
}

// Lacks is what these terms lack to be shown and proved, "" for nothing. Nobody
// can subscribe while they lack something: nobody could tell what was accepted.
func (t Terms) Lacks() string {
	switch {
	case t.URL != "" && t.Version == "":
		return "app.termsUrl has the address of your terms, but stripe.termsVersion does not say which version of them is there, such as their date."
	case t.URL == "" && t.Version != "":
		return "stripe.termsVersion names a version of your terms, but app.termsUrl does not say where they are."
	case len(t.URL) > 255:
		return "app.termsUrl is longer than 255 characters."
	}
	return ""
}

// CheckVersion is why version cannot name terms; "" is none.
func CheckVersion(version string) error {
	if len(version) > 64 {
		return errors.New("stripe: termsVersion has at most 64 characters")
	}
	return nil
}

// CheckSupport is why address is none that customers can write to; "" is none.
func CheckSupport(address string) error {
	if address == "" {
		return nil
	}
	if a, err := mail.ParseAddress(address); err != nil || a.Address != address {
		return errors.New("stripe: supportEmail has to be an email address alone, such as help@example.com; leave it empty for none")
	}
	return nil
}

// Consent is the proof of what somebody was shown and agreed to before they were sent to the
// page CheckoutID of Stripe's to pay.
type Consent struct {
	CheckoutID string
	Buyer
	Order
}

// Billing is what an organization has and can buy.
type Billing struct {
	OrganizationID int64
	// TrialElsewhere is that there is no trial for this one because of who
	// asks: theirs went to another organization, or a page for one is open
	// there.
	TrialElsewhere bool
	// Its Seats are all the people of one that is on Free.
	Subscription
	// Plan is the plan they have, or had, and Period how often it is paid;
	// both zero for none.
	Plan   Plan
	Period Period
	// SeatAmount is what they pay for a person each period, in cents. It may be
	// an older price than the plan's.
	SeatAmount int64
	// AgentAmount is the same for an extra agent, whether they have one or
	// not.
	AgentAmount int64
	// AddsTax is whether tax may come on top of what is bought now: Stripe is
	// the seller.
	AddsTax bool
	// PromotionCodes is whether Stripe's page takes a code.
	PromotionCodes bool
	// Terms are those to accept before anything is bought.
	Terms Terms
	// Reminds is whether the server sends email, and so tells them of payments
	// to come.
	Reminds bool
	// NextPlan and NextPeriod are what Next is of.
	NextPlan   Plan
	NextPeriod Period
	// Changing is whether a change is being made at this moment, or may be: no
	// other can be made until it is over.
	Changing bool
	// Closed is whether the organization cannot work until this is seen to.
	Closed bool
	// People are in the organization, and paid for with each of Offers.
	People int64
	// Invited are the open invitations, each of which holds a seat.
	Invited int64
	// SeatsUnknown is that nobody can say how many seats there are now, and
	// that nobody who is invited joins until then.
	SeatsUnknown bool
	// Ordered are the seats of an order that may be paid any moment, 0 for
	// none: nobody who is invited joins beyond them.
	Ordered int64
	// Offers are the plans they can subscribe to.
	Offers []Plan
	// Allowed is what each of these plans allows of each kind of limit, by the
	// plan's id and the kind's key: -1 for all there are. A plan is missing
	// while nothing is limited.
	Allowed map[int16]map[string]int64
	// ActiveAgents is how many of theirs run or start; -1 for not known.
	ActiveAgents int64
}

// Trial is for how many days the organization pays nothing if it subscribes to
// p: it has one trial for all time.
func (s Subscription) Trial(p Plan) int {
	if s.TrialUsed {
		return 0
	}
	return p.TrialDays
}

// SeatsToFill are how many people may be in the organization: once seats are to
// go with the next payment, nobody new gets one of those.
func (s Subscription) SeatsToFill() int64 {
	if s.Next.Seats > 0 {
		return min(s.Seats, s.Next.Seats)
	}
	return s.Seats
}

// CanSubscribe is whether an organization that stands so can buy a plan: it
// has none that runs, or that waits for a payment.
func (s Subscription) CanSubscribe() bool {
	switch s.Status {
	case StatusNone, StatusFree, StatusFreeEnded, StatusEnded:
		return !s.UnknownPrice
	}
	return false
}

// PaysAgain is whether a payment comes when the paid period is over. Whoever
// has it end later still, as can be set in Stripe, pays until then.
func (s Subscription) PaysAgain() bool {
	return s.EndsAt.IsZero() || s.EndsAt.After(s.PaidUntil)
}

// Waiting is a change that is still to come, as it was shown: the one that waits
// for its payment until PendingUntil, or else what the subscription becomes,
// with no PlanID: its PriceID tells that, the period and every amount.
type Waiting struct {
	PendingUntil time.Time
	Next         Next
}

// Change is what an organization wants its subscription to be.
type Change struct {
	PlanID int16
	Period Period
	// Seats are the people to pay for, never fewer than are in the
	// organization; 0 is as many as now, and one for each of those. ExtraAgents are
	// those on top of what the plan brings.
	Seats, ExtraAgents int64
}

// Amount is what is paid, in cents of a US dollar, without the tax, and whether
// Stripe adds one to it. How much that is, Stripe's page and the invoice say.
type Amount struct {
	Cents int64
	Taxed bool
	// Total is what is charged, with the tax: to tell one amount from another,
	// and shown only where the law asks for it.
	Total int64
	// Until is when the time ends that a next payment is for; zero for any
	// other amount.
	Until time.Time
}

// Payment is what is paid next, and Currency what Stripe turns it into, "" for
// dollars. OnItsWay is whether the one before it has not arrived yet, and
// Discounted whether there is a discount on the subscription.
type Payment struct {
	Amount
	Currency   string
	OnItsWay   bool
	Discounted bool
}

// Quote is what a change costs, as Stripe reckons it.
type Quote struct {
	// AtOnce is whether it counts at once, and Due is what is charged for it
	// then. Any other counts from From on, and nothing is charged before.
	AtOnce bool
	Due    Amount
	// At is when it was reckoned.
	At time.Time
	// Recurring is what each payment is from From on.
	Recurring Amount
	From      time.Time
	// Seats are the people it pays for: everybody there is by now.
	Seats int64
	// People and Invited are how many there were as it was reckoned.
	People, Invited int64
	// AgentAmount is what an extra agent costs from then on, also where none is
	// bought yet; 0 for a plan that sells none.
	AgentAmount int64
	// Revision is of the plan that is bought: what it brings may change, and
	// not only its price.
	Revision int64
	// Discounted is whether there is a discount on the subscription, which can
	// end: Recurring is then an estimate.
	Discounted bool
}
