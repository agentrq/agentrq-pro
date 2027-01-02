// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package entity

// PlanKind is how an organization comes to a plan.
type PlanKind uint8

const (
	// PlanGiven is Free: an admin gives it, and nobody can buy it.
	PlanGiven PlanKind = iota + 1
	// PlanSold is one that is paid for.
	PlanSold
)

// PlanState is whether a plan can be bought.
type PlanState uint8

const (
	// PlanDraft is one that nobody but an admin sees yet.
	PlanDraft PlanState = iota + 1
	PlanOnSale
	// PlanOffSale is one that nobody new gets, and who has it keeps.
	PlanOffSale
	// PlanDeleted is one that an admin deleted. It stays, so that its id is
	// never given to another and who bought it a moment before keeps it.
	PlanDeleted
)

// String is s in words, for the log.
func (s PlanState) String() string {
	switch s {
	case PlanDraft:
		return "draft"
	case PlanOnSale:
		return "on sale"
	case PlanOffSale:
		return "not on sale"
	case PlanDeleted:
		return "deleted"
	}
	return "unknown"
}

const (
	// PlanNone is no plan. The Limits add-on has the system's default there.
	PlanNone int16 = 0
	// PlanFree and PlanPro are the plans a server starts with.
	PlanFree int16 = 1
	PlanPro  int16 = 2
)

// Plan is what an organization can have. Its limits are the Limits add-on's,
// under the plan's id.
type Plan struct {
	// ID never changes, and is never given to another plan.
	ID                int16
	Name, Description string
	Kind              PlanKind
	State             PlanState
	// Position is its place among the plans, from the first on.
	Position int
	// TrialDays is how long it can be tried; 0 for no trial.
	TrialDays int
	// AgentsIncluded are the agents each person paid for brings, and
	// AgentsMost how many each may have with those bought on top.
	AgentsIncluded, AgentsMost int64
	// What a person and an extra agent cost for a month and for a year, in
	// cents of a US dollar; 0 for one that is not offered.
	SeatMonth, SeatYear, AgentMonth, AgentYear int64
	// Revision counts what was saved: a change is made to the one it was
	// read at.
	Revision int64
	// Warned is how many organizations stop working with it as the admin who
	// puts it on sale was told. It is not stored.
	Warned int64
}

// Decision is what the organizations get that no admin has decided on: Free, or
// no plan. Selling is whether the admin was told that a plan is on sale, with
// which those without one stop working at once.
type Decision struct{ Free, Selling bool }

// Price is what item costs for period, in cents; 0 for not offered.
func (p Plan) Price(item Item, period Period) int64 {
	switch {
	case item == ItemSeat && period == PeriodMonth:
		return p.SeatMonth
	case item == ItemSeat:
		return p.SeatYear
	case period == PeriodMonth:
		return p.AgentMonth
	}
	return p.AgentYear
}

// BoughtAt is p as who pays seat for a person has it: with extra agents at the
// price that they had then, if there was one.
func (p Plan) BoughtAt(seat Price) Plan {
	switch {
	case seat.AgentAmount == 0:
	case seat.Period == PeriodMonth:
		p.AgentMonth = seat.AgentAmount
	default:
		p.AgentYear = seat.AgentAmount
	}
	return p
}

// Plans are what an admin sees of them.
type Plans struct {
	Plans []PlanInUse
	// Lacks is why nobody can subscribe to those on sale; "" where they can.
	Lacks string
	// Undecided is how many organizations no admin has decided on, and Reopened
	// how many of them worked without a plan while the add-on was off.
	Undecided, Reopened int64
	// Waiting is how many have no plan and can work only as none is on sale.
	Waiting int64
	// UnknownPrice is how many pay a price that is not known here.
	UnknownPrice int64
	// Canceled is how many have a subscription that ended.
	Canceled int64
	// Deletes is whether the data of those is deleted some time after.
	Deletes bool
	// FreeEnds is the first date on which the Free plan of organizations ends;
	// zero for none.
	FreeEnds FreeEnding
	// FreeEndsForAll is whether that is the date of all that have it, as both
	// were counted at once.
	FreeEndsForAll bool
	// FollowUp is whether the admins follow up on those without a subscription.
	FollowUp bool
}

// PlanInUse is a plan with how many organizations are on it.
type PlanInUse struct {
	Plan
	Organizations int64
	// Missing is one on sale that cannot be bought: the account in Stripe that
	// is asked now lacks a product or a price of it, as after a change of the
	// account. Saving the plan makes them.
	Missing bool
}

// Item is what a price is paid for.
type Item uint8

const (
	ItemSeat Item = iota + 1
	ItemAgent
)

// Period is how often a price is paid.
type Period uint8

const (
	PeriodMonth Period = iota + 1
	PeriodYear
)

// Product is what Stripe calls that which a price is for: a plan has one for
// its people and one for its extra agents.
type Product struct {
	// ID is made here, not by Stripe, and stored before Stripe is asked: a
	// save that broke off finds what it made.
	ID     string
	PlanID int16
	Item   Item
}

// Price is a price that was made in Stripe for a plan.
type Price struct {
	// ID is Stripe's.
	ID     string
	PlanID int16
	Item   Item
	Period Period
	// Amount is in cents.
	Amount int64
	// AgentAmount is, for a person's price, what an extra agent cost with it;
	// 0 for none.
	AgentAmount int64
}

// WrongError is a field of a plan that cannot be saved so.
type WrongError struct{ Field, Text string }

func (e WrongError) Error() string { return e.Text }

// StaysError is the plan that an admin gives, by its name: it cannot be deleted.
type StaysError struct{ Plan string }

func (e StaysError) Error() string { return e.Plan + " cannot be deleted." }
