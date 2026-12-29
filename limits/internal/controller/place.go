// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/limits/internal/entity"
	"github.com/agentrq/agentrq-pro/limits/internal/mapper"
	"github.com/agentrq/agentrq-pro/limits/internal/model"
	"github.com/agentrq/agentrq-pro/limits/internal/repository"
)

// allowed is how many of kind each account of an organization with plan can
// have, by rows, or how many days are kept: what the plan brings, else its own
// limit, else the system's. set is when that was set last. The agents bought on
// top, plan.Extra, are not among them: the organization's accounts share those.
func allowed(rows []model.Limit, plan limit.Plan, kind string) (v entity.Value, set time.Time) {
	if kind == limit.Agents && plan.Agents > 0 {
		return entity.Value(plan.Agents), set
	}
	at := func(plan int16) (entity.Value, time.Time) {
		i := slices.IndexFunc(rows, func(r model.Limit) bool { return r.Plan == plan && r.Kind == kind })
		if i < 0 {
			return entity.Default, time.Time{}
		}
		return mapper.ValueToEntityFromModel(rows[i]), rows[i].UpdatedAt
	}
	if plan.ID != model.SystemDefault {
		if v, set = at(plan.ID); v != entity.Default {
			return v, set
		}
	}
	v, of := at(model.SystemDefault)
	if of.After(set) {
		set = of
	}
	return max(v, entity.Unlimited), set
}

// Place is how many places of kind account has, whose organization has the plan of planOf,
// and by how many it is over them with what was made last: r is on the
// transaction that made it, and count how many there are in it. Who takes a
// place in the same organization, or in that of one of others, meanwhile waits
// until that transaction ends, on every server on the database, and then
// counts what it made too.
func Place(ctx context.Context, r repository.Repository, account int64, others []int64, planOf func() (limit.Plan, error), kind string, count func() (int64, error)) (places, over int64, err error) {
	// Read at each time, so an admin's change counts at once and everywhere.
	read := func() (plan limit.Plan, most entity.Value, _ error) {
		plan, err := planOf()
		if err != nil {
			return plan, most, err
		}
		rows, err := r.ListLimitsOf(ctx, kind, []int16{model.SystemDefault, plan.ID})
		if err != nil {
			return plan, most, err
		}
		most, _ = allowed(rows, plan, kind)
		return plan, most, nil
	}
	// Where nothing is limited nobody has to wait.
	if _, most, err := read(); err != nil || most == entity.Unlimited {
		return 0, 0, err
	}
	// Everyone gets an organization before their first request is answered, so
	// only an account being deleted has none. Always held in the order of the
	// organizations, or two people who share a team would each wait for the
	// other.
	rowsOf, err := r.ListMemberships(ctx, append([]int64{account}, others...))
	of := mapper.MembershipsToEntity(rowsOf)
	if err != nil {
		return 0, 0, err
	}
	var organization int64
	for _, m := range of {
		held, err := r.HoldOrganization(ctx, m.ID)
		// The transaction is the server's, so it cannot be started over here.
		if repository.WrittenMeanwhile(err) {
			return 0, 0, fmt.Errorf("%w: %w", limit.ErrMeanwhile, err)
		}
		if err != nil {
			return 0, 0, err
		}
		if held && m.ID == account {
			organization = m.OrganizationID
		}
	}
	if organization == 0 {
		return 0, 0, nil
	}
	// Again, as whoever held it may have changed the plan or how many are in it.
	plan, most, err := read()
	if err != nil || most == entity.Unlimited {
		return 0, 0, err
	}
	n, err := count()
	if err != nil {
		return 0, 0, err
	}
	places = int64(most)
	// What is beyond a person's own comes out of the agents bought on top,
	// which whoever in the organization takes one first has. Nobody takes one
	// meanwhile: the organization is held.
	if kind == limit.Agents && plan.Extra > 0 && n > places {
		each, err := r.CountSessionsOfEach(ctx, organization, model.ActiveStatuses, model.SignInKind)
		if err != nil {
			return 0, 0, err
		}
		taken := places - n // This account's own are not the others'.
		for _, running := range each {
			taken += max(running-int64(most), 0)
		}
		places += max(plan.Extra-taken, 0)
	}
	return places, max(n-places, 0), nil
}
