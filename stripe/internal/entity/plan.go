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
)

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
}

// FirstPlans are the plans a server starts with. Pro waits for an admin to
// put it on sale. From then on the plans are what the admins make of them.
func FirstPlans() []Plan {
	return []Plan{
		{ID: PlanFree, Name: "Free", Kind: PlanGiven, State: PlanOffSale, Position: 1},
		{
			ID: PlanPro, Name: "Pro", Kind: PlanSold, State: PlanDraft, Position: 2, TrialDays: 7, AgentsIncluded: 10, AgentsMost: 500,
			SeatMonth: 2000, SeatYear: 20000, AgentMonth: 100, AgentYear: 1000,
		},
	}
}
