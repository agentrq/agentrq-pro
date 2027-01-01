// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq-pro/stripe/internal/repository"
)

// PlansOf is PlanOf of each of accounts, in a few queries for all of them. It
// is PlanOf that decides, on rows that were read before, so the two never
// differ.
func PlansOf(ctx context.Context, r repository.Repository, terms entity.Terms, accounts []int64, now time.Time) (map[int64]limit.Plan, error) {
	known, err := readAhead(ctx, r, accounts)
	if err != nil {
		return nil, err
	}
	out := make(map[int64]limit.Plan, len(accounts))
	for _, account := range accounts {
		if out[account], err = PlanOf(ctx, known, terms, account, now); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ahead is a Repository that has read what PlanOf asks for. Anything else it
// asks goes to the database, for each account by itself.
type ahead struct {
	repository.Repository
	places           map[int64]model.Place
	rows             map[int64]model.Subscription
	founders, people map[int64]int64
	plans            []model.Plan
}

func readAhead(ctx context.Context, r repository.Repository, accounts []int64) (*ahead, error) {
	a := &ahead{Repository: r}
	var err error
	if a.places, err = r.ListPlaces(ctx, accounts); err != nil {
		return nil, err
	}
	in := map[int64]bool{}
	for _, p := range a.places {
		in[p.OrganizationID] = true
	}
	organizations := slices.Sorted(maps.Keys(in))
	if a.rows, err = r.ListByOrganizations(ctx, organizations); err != nil {
		return nil, err
	}
	if a.founders, err = r.ListFounders(ctx, organizations); err != nil {
		return nil, err
	}
	if a.people, err = r.CountPeopleIn(ctx, organizations); err != nil {
		return nil, err
	}
	a.plans, err = r.ListPlans(ctx)
	return a, err
}

func (a *ahead) OrganizationOf(_ context.Context, account int64) (organization, person int64, err error) {
	p := a.places[account]
	return p.OrganizationID, p.UserID, nil
}

func (a *ahead) GetByOrganization(_ context.Context, id int64) (model.Subscription, error) {
	s, ok := a.rows[id]
	if !ok {
		return s, repository.ErrNotFound
	}
	return s, nil
}

func (a *ahead) AccountOf(_ context.Context, organizationID int64) (int64, error) {
	return a.founders[organizationID], nil
}

func (a *ahead) CountPeople(_ context.Context, organizationID int64) (int64, error) {
	return a.people[organizationID], nil
}

func (a *ahead) ListPlans(context.Context) ([]model.Plan, error) { return a.plans, nil }

func (a *ahead) GetPlan(_ context.Context, id int16) (model.Plan, error) {
	i := slices.IndexFunc(a.plans, func(p model.Plan) bool { return p.ID == id })
	if i < 0 {
		return model.Plan{}, repository.ErrNotFound
	}
	return a.plans[i], nil
}
