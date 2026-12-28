// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mapper

import (
	"encoding/json"
	"strconv"
	"time"

	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq-pro/stripe/internal/service"
	"github.com/agentrq/agentrq-pro/stripe/internal/view"
)

// The pairs of each kind of value, as worked on and as stored or shown.
var (
	planKinds  = map[entity.PlanKind]model.PlanKind{entity.PlanGiven: model.PlanGiven, entity.PlanSold: model.PlanSold}
	planStates = map[entity.PlanState]model.PlanState{
		entity.PlanDraft: model.PlanDraft, entity.PlanOnSale: model.PlanOnSale, entity.PlanOffSale: model.PlanOffSale, entity.PlanDeleted: model.PlanDeleted,
	}
	items      = map[entity.Item]model.Item{entity.ItemSeat: model.ItemSeat, entity.ItemAgent: model.ItemAgent}
	periods    = map[entity.Period]model.Period{entity.PeriodMonth: model.PeriodMonth, entity.PeriodYear: model.PeriodYear}
	stateNames = map[entity.PlanState]string{entity.PlanDraft: "draft", entity.PlanOnSale: "onSale", entity.PlanOffSale: "offSale"}
)

// given is how the state of a plan that nobody can buy is shown.
const given = "given"

// keyOf is the key of value in pairs, and the zero value for one not there.
func keyOf[K, V comparable](pairs map[K]V, value V) (key K) {
	for k, v := range pairs {
		if v == value {
			key = k
		}
	}
	return key
}

// PlanToModel is a plan as stored, made or changed at the time at.
func PlanToModel(p entity.Plan, at time.Time) model.Plan {
	return model.Plan{
		ID: p.ID, CreatedAt: at, UpdatedAt: at, Name: p.Name, Description: p.Description, Kind: planKinds[p.Kind], State: planStates[p.State],
		Position: p.Position, TrialDays: p.TrialDays, AgentsIncluded: p.AgentsIncluded, AgentsMost: p.AgentsMost,
		SeatMonth: p.SeatMonth, SeatYear: p.SeatYear, AgentMonth: p.AgentMonth, AgentYear: p.AgentYear, Revision: p.Revision,
	}
}

// PlanToEntity is a stored plan.
func PlanToEntity(m model.Plan) entity.Plan {
	return entity.Plan{
		ID: m.ID, Name: m.Name, Description: m.Description, Kind: keyOf(planKinds, m.Kind), State: keyOf(planStates, m.State),
		Position: m.Position, TrialDays: m.TrialDays, AgentsIncluded: m.AgentsIncluded, AgentsMost: m.AgentsMost,
		SeatMonth: m.SeatMonth, SeatYear: m.SeatYear, AgentMonth: m.AgentMonth, AgentYear: m.AgentYear, Revision: m.Revision,
	}
}

// PlanToLimit is p as the limits see it, for people of an organization that
// stands as s says.
func PlanToLimit(p entity.Plan, s entity.Subscription, people, seats int64) limit.Plan {
	return limit.Plan{ID: p.ID, Agents: p.AgentsIncluded, People: people, Seats: seats, Extra: s.ExtraAgents, Since: s.PlanSince, KeepsData: s.UnknownPrice}
}

// PlanToNamed is p as the limits list it.
func PlanToNamed(p entity.Plan) limit.NamedPlan {
	return limit.NamedPlan{ID: p.ID, Name: p.Name, Agents: p.AgentsIncluded}
}

// PlanCountsToEntity are how many organizations are on each plan, by its id.
func PlanCountsToEntity(counts []model.PlanCount) map[int16]int64 {
	out := make(map[int16]int64, len(counts))
	for _, c := range counts {
		out[c.PlanID] = c.Organizations
	}
	return out
}

// StatusesToModel are statuses as stored.
func StatusesToModel(statuses ...entity.Status) []model.Status {
	out := make([]model.Status, len(statuses))
	for i, s := range statuses {
		out[i] = StatusToModel(s)
	}
	return out
}

// ProductsToModel are new products in account, made at the time at.
func ProductsToModel(products []entity.Product, account string, at time.Time) []model.Product {
	out := make([]model.Product, len(products))
	for i, p := range products {
		out[i] = model.Product{ID: p.ID, StripeAccount: account, PlanID: p.PlanID, Item: items[p.Item], CreatedAt: at}
	}
	return out
}

// ProductsToEntity are stored products.
func ProductsToEntity(products []model.Product) []entity.Product {
	out := make([]entity.Product, len(products))
	for i, p := range products {
		out[i] = entity.Product{ID: p.ID, PlanID: p.PlanID, Item: keyOf(items, p.Item)}
	}
	return out
}

// ProductToService is a product as Stripe is to hold it.
func ProductToService(p entity.Product, name, description, unit string) service.Product {
	return service.Product{ID: p.ID, Name: name, Description: description, Unit: unit}
}

// PriceToService is a price as Stripe is to have it for a product.
func PriceToService(p entity.Price, productID string) service.Price {
	return service.Price{ProductID: productID, Yearly: p.Period == entity.PeriodYear, Amount: p.Amount, AgentAmount: p.AgentAmount}
}

// PriceToModel is a price in account that a plan is saved with at the time at.
func PriceToModel(p entity.Price, account string, at time.Time) model.Price {
	return model.Price{
		ID: p.ID, StripeAccount: account, CreatedAt: at, OfferedAt: at, PlanID: p.PlanID, Item: items[p.Item], Period: periods[p.Period],
		Amount: p.Amount, AgentAmount: p.AgentAmount,
	}
}

// PriceToEntity is a stored price.
func PriceToEntity(p model.Price) entity.Price {
	return entity.Price{ID: p.ID, PlanID: p.PlanID, Item: keyOf(items, p.Item), Period: keyOf(periods, p.Period), Amount: p.Amount, AgentAmount: p.AgentAmount}
}

// PlanRequestToEntity is the plan in a request, and whether it was JSON. A
// state that does not exist is 0. Its kind is not a request's to say.
func PlanRequestToEntity(body []byte) (entity.Plan, bool) {
	var v view.Plan
	if json.Unmarshal(body, &v) != nil {
		return entity.Plan{}, false
	}
	return entity.Plan{
		Name: v.Name, Description: v.Description, State: keyOf(stateNames, v.State), Position: v.Position, TrialDays: v.TrialDays,
		AgentsIncluded: v.AgentsIncluded, AgentsMost: v.AgentsMost,
		SeatMonth: v.SeatMonth, SeatYear: v.SeatYear, AgentMonth: v.AgentMonth, AgentYear: v.AgentYear, Revision: v.Revision, Warned: v.Warned,
	}, true
}

// RevisionToEntity is the revision of a plan that a request names, and whether
// it names one.
func RevisionToEntity(s string) (int64, bool) {
	n, err := strconv.ParseInt(s, 10, 64)
	return n, err == nil
}

// DecideRequestToEntity is what those get that no admin has decided on, or the
// field that the request has to say and does not.
func DecideRequestToEntity(body []byte) (_ entity.Decision, missing string) {
	var v view.DecideRequest
	switch {
	case json.Unmarshal(body, &v) != nil || v.Free == nil:
		return entity.Decision{}, "free"
	case *v.Free:
		return entity.Decision{Free: true}, ""
	case v.Selling == nil:
		return entity.Decision{}, "selling"
	}
	return entity.Decision{Selling: *v.Selling}, ""
}

// DecidedToView are the plans after a decision on so many organizations.
func DecidedToView(p entity.Plans, decided int) view.DecideResponse {
	return view.DecideResponse{PlansResponse: PlansToView(p), Decided: decided}
}

// PlansToView are the plans as an admin sees them.
func PlansToView(p entity.Plans) view.PlansResponse {
	out := view.PlansResponse{
		Plans: make([]view.Plan, len(p.Plans)), Lacks: p.Lacks, Undecided: p.Undecided, Reopened: p.Reopened, Waiting: p.Waiting, UnknownPrice: p.UnknownPrice, Canceled: p.Canceled, Deletes: p.Deletes,
		FreeEndsAt: timeToModel(p.FreeEnds.EndsAt), FreeEnding: p.FreeEnds.Organizations, FreeEndsForAll: p.FreeEndsForAll,
	}
	for i, plan := range p.Plans {
		state := stateNames[plan.State]
		if plan.Kind == entity.PlanGiven {
			state = given
		}
		out.Plans[i] = view.Plan{
			ID: plan.ID, Name: plan.Name, Description: plan.Description, State: state, Position: plan.Position, TrialDays: plan.TrialDays,
			AgentsIncluded: plan.AgentsIncluded, AgentsMost: plan.AgentsMost,
			SeatMonth: plan.SeatMonth, SeatYear: plan.SeatYear, AgentMonth: plan.AgentMonth, AgentYear: plan.AgentYear,
			Revision: plan.Revision, Organizations: plan.Organizations, Missing: plan.Missing,
		}
	}
	return out
}
