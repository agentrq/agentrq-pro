// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"time"

	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/mapper"
	"github.com/agentrq/agentrq-pro/stripe/internal/repository"
)

// unheard is how long a plan that runs may go unread and still say which of its
// data may go: Stripe is asked about it every day.
const unheard = 2 * nightly

// unsure is whether what s says may be behind what is paid, at the time now:
// somebody may have paid on a page of Stripe's, a change may have been made
// that nobody could read, what was to come has come, or Stripe could not be read
// for days. What is stored may keep data for less long than what they have.
func unsure(s entity.Subscription, now time.Time) bool {
	// Once a plan runs there is no other page to pay on.
	return s.CheckoutPlanID != entity.PlanNone && !runs(s.Status) || !s.PendingUntil.IsZero() ||
		s.ChangingUntil.After(s.SyncedAt) || runs(s.Status) && now.Sub(s.SyncedAt) > unheard || cameSince(s, now)
}

// cameSince is whether s, which runs, was to end or to become another by now,
// and Stripe was not read since, or did not have it so yet.
func cameSince(s entity.Subscription, now time.Time) bool {
	came := func(at time.Time) bool { return !at.IsZero() && !at.After(now) }
	return runs(s.Status) && (came(s.EndsAt) || came(s.Next.From))
}

// PlanOf is the plan that the limits of account's organization are of, as r
// sees it at the time now. One that no admin has decided on has none, and the system defaults
// count. One that has no plan any more, or whose subscription is of no plan
// here, keeps its data whatever its age: what becomes of it is decided
// elsewhere, or not known. So does one that may have another plan by now.
func PlanOf(ctx context.Context, r repository.Repository, account int64, now time.Time) (limit.Plan, error) {
	organization, err := r.PersonalOrganization(ctx, account)
	if err != nil || organization == 0 {
		return limit.Plan{}, err
	}
	row, err := r.GetByOrganization(ctx, organization)
	if errors.Is(err, repository.ErrNotFound) {
		return limit.Plan{}, nil
	}
	if err != nil {
		return limit.Plan{}, err
	}
	s := mapper.SubscriptionToEntity(row)
	if s.Status != entity.StatusFree && !runs(s.Status) {
		return limit.Plan{KeepsData: true}, nil
	}
	plan, err := r.GetPlan(ctx, s.PlanID)
	if err != nil {
		return limit.Plan{}, err
	}
	people, seats := s.Seats, s.SeatsToFill()
	if s.Status == entity.StatusFree {
		// Nobody is paid for: it is for everybody there is.
		seats = 0
		if people, err = r.CountPeople(ctx, organization); err != nil {
			return limit.Plan{}, err
		}
	}
	out := mapper.PlanToLimit(mapper.PlanToEntity(plan), s, people, seats)
	out.KeepsData = out.KeepsData || unsure(s, now)
	// Also once the hold ran out, until somebody read what came of the change.
	out.SeatsChange = s.ChangingUntil.After(s.SyncedAt)
	if s.UnknownPrice {
		// What was set up in Stripe says nothing here of seats.
		out.Seats = 0
	}
	return out, nil
}

func (c *controller) LimitedPlans(ctx context.Context) ([]limit.NamedPlan, error) {
	rows, err := c.Repository.ListPlans(ctx)
	if err != nil {
		return nil, err
	}
	free, err := c.Repository.ListPlanCounts(ctx, mapper.StatusesToModel(entity.StatusFree))
	if err != nil {
		return nil, err
	}
	over := false
	if len(free) == 0 {
		// An admin gives it only to those that were there before.
		undecided, _, err := c.Undecided(ctx)
		if err != nil {
			return nil, err
		}
		over = undecided == 0
	}
	var out []limit.NamedPlan
	for _, row := range rows {
		if p := mapper.PlanToEntity(row); p.State != entity.PlanDeleted && (p.ID != entity.PlanFree || !over) {
			out = append(out, mapper.PlanToNamed(p))
		}
	}
	return out, nil
}
