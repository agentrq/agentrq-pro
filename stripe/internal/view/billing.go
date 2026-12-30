// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package view

import "time"

// Order is the request for a checkout. Period is "month" or "year". SeatAmount,
// in cents of a US dollar for a person, AgentAmount, for an extra agent, and all
// that follows are as they were shown: nothing is sold for anything else.
type Order struct {
	PlanID      int16  `json:"planId"`
	Period      string `json:"period"`
	Seats       int64  `json:"seats"`
	SeatAmount  int64  `json:"seatAmount"`
	AgentAmount int64  `json:"agentAmount"`
	TrialDays   int    `json:"trialDays"`
	PlanName    string `json:"planName"`
	AddsTax     bool   `json:"addsTax"`
	// Terms are those they accepted, missing for none, Refunds is what was said
	// with them of getting money back, and AgreesToRenew is whether they agreed
	// that it renews by itself, in the words of Renewal.
	Terms         *Terms `json:"terms"`
	Refunds       string `json:"refunds"`
	AgreesToRenew bool   `json:"agreesToRenew"`
	Renewal       string `json:"renewal"`
	// KnowsDeleted is whether they were shown that their data was deleted.
	KnowsDeleted bool `json:"knowsDeleted"`
	Promises
	// RemindersShown is how the page said the reminders of Promises; missing
	// from a page that says them as they are.
	RemindersShown *string `json:"remindersShown"`
}

// Promises are what whoever subscribes is told of what they are told later: that
// the price changes, and that a payment comes, "" while the server sends no email.
type Promises struct {
	NewPrice  string `json:"newPrice"`
	Reminders string `json:"reminders"`
}

// OfferPromises are Promises with the reminders said also for whoever lives in
// the United Kingdom, and for whoever does not: Reminders is for where nobody
// knows.
type OfferPromises struct {
	Promises
	RemindersBritish   string `json:"remindersBritish"`
	RemindersElsewhere string `json:"remindersElsewhere"`
}

// Terms are those to accept before anything is bought.
type Terms struct {
	URL     string `json:"url"`
	Version string `json:"version"`
}

// Page is the address of a page of Stripe's.
type Page struct {
	URL string `json:"url"`
}

// Billing is what an organization has and can buy. Status is "undecided",
// "none", "free", "freeEnded", "trial", "active", "pastDue", "unpaid" or
// "ended". Amounts are in cents of a US dollar.
type Billing struct {
	Status         string `json:"status"`
	OrganizationID string `json:"organizationId"`
	Plan           *Offer `json:"plan"`
	Period         string `json:"period,omitempty"`
	Seats          int64  `json:"seats"`
	ExtraAgents    int64  `json:"extraAgents"`
	People         int64  `json:"people"`
	Invited        int64  `json:"invited"`
	SeatsMost      int64  `json:"seatsMost"`
	TrialUsed      bool   `json:"trialUsed"`
	// TrialElsewhere is why, when it is the person's and not the
	// organization's.
	TrialElsewhere bool `json:"trialElsewhere,omitempty"`
	CanSubscribe   bool `json:"canSubscribe"`
	HasCustomer    bool `json:"hasCustomer"`
	// Billed is whether a subscription ever ran, whatever they are on now: there
	// are invoices of it.
	Billed       bool       `json:"billed"`
	PaidUntil    *time.Time `json:"paidUntil,omitempty"`
	EndsAt       *time.Time `json:"endsAt,omitempty"`
	EndedAt      *time.Time `json:"endedAt,omitempty"`
	DeletesAt    *time.Time `json:"deletesAt,omitempty"`
	DeletedAt    *time.Time `json:"deletedAt,omitempty"`
	FreeEndsAt   *time.Time `json:"freeEndsAt,omitempty"`
	PendingUntil *time.Time `json:"pendingUntil,omitempty"`
	// Changing is whether a change is being made, or may be: until it is over
	// there is no other.
	Changing bool `json:"changing"`
	// SeatsUnknown is that nobody can say how many seats there are now, and
	// that nobody who is invited joins until then.
	SeatsUnknown bool `json:"seatsUnknown,omitempty"`
	// Ordered are the seats of an order that may be paid any moment.
	Ordered int64 `json:"ordered,omitempty"`
	// Closed is whether nothing works until there is a plan.
	Closed bool `json:"closed"`
	// UnknownPrice is a subscription in Stripe that is of no plan here.
	UnknownPrice bool  `json:"unknownPrice"`
	SeatAmount   int64 `json:"seatAmount"`
	AgentAmount  int64 `json:"agentAmount"`
	// AddsTax is whether tax may come on top of what is bought now.
	AddsTax bool `json:"addsTax"`
	// PromotionCodes is whether Stripe's page takes a code, missing if not.
	PromotionCodes bool `json:"promotionCodes,omitempty"`
	// Terms is missing where there are none to accept, and Refunds is to be
	// said with them, of getting money back.
	Terms   *Terms `json:"terms,omitempty"`
	Refunds string `json:"refunds,omitempty"`
	// Renewals is what is to be agreed to beside them, by the period.
	Renewals map[string]string `json:"renewals"`
	Next     *Next             `json:"next,omitempty"`
	Offers   []Offer           `json:"offers"`
	// British is whether whoever paid before lives in the United Kingdom, missing
	// while nobody knows.
	British *bool `json:"british,omitempty"`
	// ActiveAgents is how many of theirs run or start, if that is known.
	ActiveAgents *int64 `json:"activeAgents,omitempty"`
}

// Offer is a plan as whoever buys it sees it.
type Offer struct {
	ID             int16  `json:"id"`
	Name           string `json:"name"`
	Description    string `json:"description"`
	TrialDays      int    `json:"trialDays"`
	AgentsIncluded int64  `json:"agentsIncluded"`
	AgentsMost     int64  `json:"agentsMost"`
	SeatMonth      int64  `json:"seatMonth"`
	SeatYear       int64  `json:"seatYear"`
	AgentMonth     int64  `json:"agentMonth"`
	AgentYear      int64  `json:"agentYear"`
	// Limits are what it allows of each kind, a number or "unlimited", while
	// anything is limited.
	Limits map[string]string `json:"limits,omitempty"`
	// Promises are by the period, of an offer that can be subscribed to.
	Promises map[string]OfferPromises `json:"promises,omitempty"`
}

// Next is what a subscription becomes at From. Plan is null for a change that
// was not made here.
type Next struct {
	From        time.Time `json:"from"`
	PriceID     string    `json:"priceId"`
	Plan        *Offer    `json:"plan"`
	Period      string    `json:"period,omitempty"`
	Seats       int64     `json:"seats"`
	ExtraAgents int64     `json:"extraAgents"`
}

// Change is the request to change a subscription, and for what it costs. Seats
// is 0 for as many as now, and one for each person there is. Quote is the answer it was shown with.
type Change struct {
	PlanID      int16  `json:"planId"`
	Period      string `json:"period"`
	Seats       int64  `json:"seats"`
	ExtraAgents int64  `json:"extraAgents"`
	Quote       Quote  `json:"quote"`
}

// Waiting is the request to take back the change that was shown: PendingUntil
// of one that waits for its payment, and all else of one that is to come, whose
// PriceID tells the plan, the period and what it costs.
type Waiting struct {
	PendingUntil time.Time `json:"pendingUntil"`
	From         time.Time `json:"from"`
	PriceID      string    `json:"priceId"`
	Seats        int64     `json:"seats"`
	ExtraAgents  int64     `json:"extraAgents"`
}

// Quote is what a change costs, in cents of a US dollar, without the tax, and
// whether tax comes on top. The totals are with the tax: they come back with the
// change, which is not made if Stripe charges another one, and are never shown.
type Quote struct {
	AtOnce         bool      `json:"atOnce"`
	Due            int64     `json:"due"`
	DueTaxed       bool      `json:"dueTaxed"`
	DueTotal       int64     `json:"dueTotal"`
	At             time.Time `json:"at"`
	Recurring      int64     `json:"recurring"`
	RecurringTaxed bool      `json:"recurringTaxed"`
	RecurringTotal int64     `json:"recurringTotal"`
	From           time.Time `json:"from"`
	Seats          int64     `json:"seats"`
	// People are in the organization now, and Invited hold a seat beside them.
	People  int64 `json:"people"`
	Invited int64 `json:"invited"`
	// AgentAmount is what an extra agent costs from then on, 0 for none sold.
	AgentAmount int64 `json:"agentAmount"`
	Revision    int64 `json:"revision"`
	// Discounted is that there is a discount on the subscription, which can end:
	// Recurring is then an estimate. Missing for none.
	Discounted bool `json:"discounted,omitempty"`
}

// Changed is a change that was made, or that waits for a payment on Stripe's
// page.
type Changed struct {
	PayURL string `json:"payUrl,omitempty"`
}

// Payment is what is paid next, in cents of a US dollar, without the tax, and
// whether tax comes on top. Currency is what Stripe turns it into, missing for
// dollars. OnItsWay is whether the one before it has not arrived yet, and
// Discounted that there is a discount on the subscription, missing for none.
type Payment struct {
	Amount     int64  `json:"amount"`
	Taxed      bool   `json:"taxed"`
	Currency   string `json:"currency,omitempty"`
	OnItsWay   bool   `json:"onItsWay,omitempty"`
	Discounted bool   `json:"discounted,omitempty"`
}

// Founded are the subscriptions that end with what a person founded.
type Founded struct {
	Subscriptions []FoundedSubscription `json:"subscriptions"`
}

// FoundedSubscription is one of them. Standing is "runs", "canceled", "late",
// "byHand" or "elsewhere", and DataDays is missing where the data stays.
type FoundedSubscription struct {
	OrganizationID string     `json:"organizationId"`
	Name           string     `json:"name"`
	Standing       string     `json:"standing"`
	Trial          bool       `json:"trial,omitempty"`
	Until          *time.Time `json:"until,omitempty"`
	Waits          bool       `json:"waits,omitempty"`
	DataDays       int        `json:"dataDays,omitempty"`
}

// CancelFounded asks to have one end at Until, the end that was shown.
type CancelFounded struct {
	Until time.Time `json:"until"`
}

// CanceledFounded is when it ends.
type CanceledFounded struct {
	Until *time.Time `json:"until"`
}
