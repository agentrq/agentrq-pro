// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"

	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/mapper"
	"github.com/agentrq/agentrq-pro/stripe/internal/repository"
)

// PlanOf is the plan that the limits of account's organization are of, as r
// sees it. One that no admin has decided on has none, and the system defaults
// count. One that has no plan any more, or whose subscription is of no plan
// here, keeps its data whatever its age: what becomes of it is decided
// elsewhere, or not known.
func PlanOf(ctx context.Context, r repository.Repository, account int64) (limit.Plan, error) {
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
	people := s.Seats
	if s.Status == entity.StatusFree {
		// Nobody is paid for: it is for everybody there is.
		if people, err = r.CountPeople(ctx, organization); err != nil {
			return limit.Plan{}, err
		}
	}
	return mapper.PlanToLimit(mapper.PlanToEntity(plan), s, people), nil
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
		undecided, err := c.Undecided(ctx)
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
