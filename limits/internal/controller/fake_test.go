// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/agentrq/agentrq-pro/limits/internal/model"
	"github.com/agentrq/agentrq-pro/limits/internal/repository"
)

// fake stands in for the repository, without a database: the limits in
// memory, and what was done with them.
type fake struct {
	rows []model.Limit
	// away is whether nobody can be asked for the plans.
	away bool
	// written are the rows stored or changed, deleted the kinds removed and
	// held what was held, in turn.
	written []model.Limit
	deleted []string
	held    []string
	// organizations are the accounts that have one, of those of them that are
	// in another than one of their own id, and each the sessions of the
	// accounts of one that have some.
	organizations []int64
	of            map[int64]int64
	each          map[int64][]int64
	// frozen are accounts of people who are out of their organization.
	frozen []int64
	// taken is a kind another admin stores just before this one, with that
	// value.
	taken map[string]int64
	// err fails every list of the limits, and fail the step of that name.
	err  error
	fail map[string]error
}

func (f *fake) row(plan int16, kind string) int {
	return slices.IndexFunc(f.rows, func(r model.Limit) bool { return r.Plan == plan && r.Kind == kind })
}

func (f *fake) Transaction(_ context.Context, steps func(repository.Repository) error) error {
	before := slices.Clone(f.rows)
	err := steps(f)
	if err != nil {
		f.rows = before
	}
	return err
}

func (f *fake) ListLimits(context.Context) ([]model.Limit, error) { return slices.Clone(f.rows), f.err }

func (f *fake) ListLimitsOf(_ context.Context, kind string, plans []int16) ([]model.Limit, error) {
	return slices.DeleteFunc(slices.Clone(f.rows), func(r model.Limit) bool { return r.Kind != kind || !slices.Contains(plans, r.Plan) }), f.fail["get"]
}

func (f *fake) HoldLimit(_ context.Context, plan int16, kind string) (model.Limit, error) {
	f.held = append(f.held, kind)
	if err := cmp.Or(f.fail["hold"], f.fail["get"]); err != nil {
		return model.Limit{}, err
	}
	i := f.row(plan, kind)
	if i < 0 {
		return model.Limit{}, repository.ErrNotFound
	}
	return f.rows[i], nil
}

func (f *fake) CreateLimit(_ context.Context, l model.Limit) (bool, error) {
	if v, ok := f.taken[l.Kind]; ok {
		delete(f.taken, l.Kind)
		f.rows = append(f.rows, model.Limit{Plan: l.Plan, Kind: l.Kind, Value: v})
		return false, nil
	}
	if err := f.fail["create"]; err != nil {
		return false, err
	}
	f.rows, f.written = append(f.rows, l), append(f.written, l)
	return true, nil
}

func (f *fake) SaveLimit(_ context.Context, l model.Limit) error {
	row := &f.rows[f.row(l.Plan, l.Kind)]
	row.Value, row.UpdatedAt, f.written = l.Value, l.UpdatedAt, append(f.written, l)
	return f.fail["save"]
}

func (f *fake) SaveLimitTimes(_ context.Context, kind string, least int64, at time.Time) (moved bool, _ error) {
	for i := range f.rows {
		if f.rows[i].Kind == kind && f.rows[i].Value >= least {
			f.rows[i].UpdatedAt, moved = at, true
		}
	}
	return moved, f.fail["time"]
}

func (f *fake) DeleteLimit(_ context.Context, plan int16, kind string) error {
	i := f.row(plan, kind)
	f.rows, f.deleted = slices.Delete(f.rows, i, i+1), append(f.deleted, kind)
	return f.fail["delete"]
}

func (f *fake) ListMemberships(_ context.Context, accounts []int64) (out []model.Membership, _ error) {
	for _, a := range slices.Compact(slices.Sorted(slices.Values(accounts))) {
		if slices.Contains(f.organizations, a) {
			out = append(out, model.Membership{ID: a, OrganizationID: cmp.Or(f.of[a], a)})
		}
	}
	slices.SortStableFunc(out, func(a, b model.Membership) int { return cmp.Compare(a.OrganizationID, b.OrganizationID) })
	return out, f.fail["memberships"]
}

func (f *fake) CountSessionsOfEach(_ context.Context, organization int64, statuses []string, except string) ([]int64, error) {
	if !slices.Equal(statuses, []string{"starting", "running"}) || except != "acp-login" {
		return nil, f.fail["count"]
	}
	return f.each[organization], f.fail["each"]
}

func (f *fake) HoldOrganization(_ context.Context, account int64) (bool, error) {
	f.held = append(f.held, "organization of "+time.Duration(account).String())
	return slices.Contains(f.organizations, account), f.fail["organization"]
}

func (f *fake) CountSessions(_ context.Context, account int64, statuses []string, except string) (int64, error) {
	if !slices.Equal(statuses, []string{"starting", "running"}) || except != "acp-login" {
		return 0, f.fail["count"]
	}
	return account, nil
}

func (f *fake) CountSessionsBy(ctx context.Context, accounts []int64, statuses []string, except string) (map[int64]int64, error) {
	return each(accounts, func(a int64) (int64, error) { return f.CountSessions(ctx, a, statuses, except) })
}

func (f *fake) CountMachinesBy(ctx context.Context, accounts []int64) (map[int64]int64, error) {
	return each(accounts, func(a int64) (int64, error) { return f.CountMachines(ctx, a) })
}

// each is what of says of each of accounts.
func each[T any](accounts []int64, of func(int64) (T, error)) (map[int64]T, error) {
	out := map[int64]T{}
	for _, a := range accounts {
		v, err := of(a)
		if err != nil {
			return nil, err
		}
		out[a] = v
	}
	return out, nil
}

func (f *fake) CountMachines(_ context.Context, account int64) (int64, error) {
	return 2 * account, f.fail["machines"]
}

func (f *fake) ListAccounts(_ context.Context, after int64, _ int) ([]int64, error) {
	all := slices.Sorted(slices.Values(append(slices.Clone(f.organizations), f.frozen...)))
	return slices.DeleteFunc(all, func(id int64) bool { return id <= after }), f.fail["accounts"]
}

func (f *fake) CreateJob(context.Context, string, time.Time) error { return f.fail["job"] }

func (f *fake) SaveJobSeen(context.Context, string, time.Time) error { return f.fail["seen"] }

func (f *fake) SaveStaleJobSeen(context.Context, string, time.Time, time.Time) (bool, error) {
	return f.fail["unseen"] == errUnseen, unless(f.fail["unseen"], errUnseen)
}

func (f *fake) HoldDueJob(context.Context, string, int64, time.Time, time.Time) (bool, error) {
	return true, f.fail["due"]
}

func (f *fake) HoldJob(context.Context, string, int64, time.Time, time.Time) (bool, error) {
	return false, nil
}

func (f *fake) SaveJobEnd(context.Context, string, int64, time.Time) error { return nil }
