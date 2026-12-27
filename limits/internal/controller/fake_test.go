// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"slices"
	"time"

	"github.com/agentrq/agentrq-pro/limits/internal/model"
	"github.com/agentrq/agentrq-pro/limits/internal/repository"
)

// fake stands in for the repository, without a database: the system defaults
// in memory, and what was done with them.
type fake struct {
	rows []model.Limit
	// written are the rows stored or changed, deleted the kinds removed and
	// held what was held, in turn.
	written []model.Limit
	deleted []string
	held    []string
	// organizations are the accounts that have one.
	organizations []int64
	// taken is a kind another admin stores just before this one, with that
	// value.
	taken map[string]int64
	// err fails every list of the defaults, and fail the step of that name.
	err  error
	fail map[string]error
}

func (f *fake) row(kind string) int {
	return slices.IndexFunc(f.rows, func(r model.Limit) bool { return r.Kind == kind })
}

func (f *fake) Transaction(_ context.Context, steps func(repository.Repository) error) error {
	before := slices.Clone(f.rows)
	err := steps(f)
	if err != nil {
		f.rows = before
	}
	return err
}

func (f *fake) ListDefaults(context.Context) ([]model.Limit, error) { return f.rows, f.err }

func (f *fake) GetDefault(_ context.Context, kind string) (model.Limit, error) {
	if err := f.fail["get"]; err != nil {
		return model.Limit{}, err
	}
	i := f.row(kind)
	if i < 0 {
		return model.Limit{}, repository.ErrNotFound
	}
	return f.rows[i], nil
}

func (f *fake) HoldDefault(ctx context.Context, kind string) (model.Limit, error) {
	f.held = append(f.held, kind)
	if err := f.fail["hold"]; err != nil {
		return model.Limit{}, err
	}
	return f.GetDefault(ctx, kind)
}

func (f *fake) CreateDefault(_ context.Context, l model.Limit) (bool, error) {
	if v, ok := f.taken[l.Kind]; ok {
		delete(f.taken, l.Kind)
		f.rows = append(f.rows, model.Limit{Kind: l.Kind, Value: v})
		return false, nil
	}
	if err := f.fail["create"]; err != nil {
		return false, err
	}
	f.rows, f.written = append(f.rows, l), append(f.written, l)
	return true, nil
}

func (f *fake) SaveDefault(_ context.Context, l model.Limit) error {
	f.rows[f.row(l.Kind)].Value, f.written = l.Value, append(f.written, l)
	return f.fail["save"]
}

func (f *fake) SaveDefaultTime(_ context.Context, kind string, least int64, at time.Time) (bool, error) {
	i := f.row(kind)
	if i < 0 || f.rows[i].Value < least {
		return false, f.fail["time"]
	}
	f.rows[i].UpdatedAt = at
	return true, f.fail["time"]
}

func (f *fake) DeleteDefault(_ context.Context, kind string) error {
	f.rows, f.deleted = slices.Delete(f.rows, f.row(kind), f.row(kind)+1), append(f.deleted, kind)
	return f.fail["delete"]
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

func (f *fake) CountMachines(_ context.Context, account int64) (int64, error) {
	return 2 * account, nil
}

func (f *fake) ListAccounts(context.Context, int64, int) ([]int64, error) { return nil, nil }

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
