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

// allowed is how many of kind an organization with plan can have, by rows, or
// how many days are kept: what the plan brings, else its own limit, else the
// system's. set is when that was set last.
func allowed(rows []model.Limit, plan limit.Plan, kind string) (v entity.Value, set time.Time) {
	if kind == limit.Agents && plan.Agents > 0 {
		return entity.Value(plan.Agents*plan.People + plan.Extra), set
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
	if kind == limit.Agents && v >= 0 {
		v += entity.Value(plan.Extra)
	}
	return max(v, entity.Unlimited), set
}

// Place is how many places of kind there are, and by how many the
// organization of account, which has plan, is over them with what was made
// last: r is on the
// transaction that made it, and count how many there are in it. Who takes a
// place in the same organization, or in that of one of others, meanwhile waits
// until that transaction ends, on every server on the database, and then
// counts what it made too.
func Place(ctx context.Context, r repository.Repository, account int64, others []int64, plan limit.Plan, kind string, count func() (int64, error)) (places, over int64, err error) {
	// Read at each time, so an admin's change counts at once and everywhere.
	rows, err := r.ListLimitsOf(ctx, kind, []int16{model.SystemDefault, plan.ID})
	if err != nil {
		return 0, 0, err
	}
	most, _ := allowed(rows, plan, kind)
	if most == entity.Unlimited {
		return 0, 0, nil
	}
	// A limit is an organization's. Everyone gets theirs before their first
	// request is answered, so only an account being deleted has none. Always
	// held in the order of the accounts, or two people who share a team would
	// each wait for the other.
	asked := false
	for _, a := range slices.Compact(slices.Sorted(slices.Values(append([]int64{account}, others...)))) {
		held, err := r.HoldOrganization(ctx, a)
		// The transaction is the server's, so it cannot be started over here.
		if repository.WrittenMeanwhile(err) {
			return 0, 0, fmt.Errorf("%w: %w", limit.ErrMeanwhile, err)
		}
		if err != nil {
			return 0, 0, err
		}
		asked = asked || held && a == account
	}
	if !asked {
		return 0, 0, nil
	}
	n, err := count()
	return int64(most), max(n-int64(most), 0), err
}
