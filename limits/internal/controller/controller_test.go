// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/limits/internal/entity"
	"github.com/agentrq/agentrq-pro/limits/internal/mapper"
	"github.com/agentrq/agentrq-pro/limits/internal/model"
)

var (
	ctx  = context.Background()
	down = errors.New("down")
	at   = time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)
)

type fake struct {
	rows  []model.Limit
	saved []model.Change
	done  []model.Outcome
	stale []string
	err   error
}

func (f *fake) Defaults(context.Context) ([]model.Limit, error) { return f.rows, f.err }

func (f *fake) SaveDefaults(_ context.Context, changes []model.Change) ([]model.Outcome, []string, error) {
	f.saved = append(f.saved, changes...)
	return f.done, f.stale, f.err
}

func (f *fake) Accounts(context.Context, int64, int) ([]int64, error) { return nil, nil }

func (f *fake) StartJob(context.Context, string, int64, time.Time, time.Time) (bool, error) {
	return false, nil
}

func (f *fake) WatchJob(context.Context, string, string, time.Time, time.Duration) (bool, error) {
	return false, nil
}

func (f *fake) HoldJob(context.Context, string, int64, time.Time, time.Time) (bool, error) {
	return false, nil
}

func (f *fake) EndJob(context.Context, string, int64, time.Time) error { return nil }

func newOn(f *fake) Controller {
	return New(Params{Repository: f, NextID: func() int64 { return 5 }, Now: func() time.Time { return at },
		Kinds: func() []limit.Kind {
			return []limit.Kind{{Key: "agents", Label: "Active agents"}, {Key: "machines", Label: "Machines"}, {Key: "data", Least: 1, Deletes: true}}
		}})
}

// logged is what do logs.
func logged(t *testing.T, do func()) string {
	t.Helper()
	var out bytes.Buffer
	before := zlog.Logger
	zlog.Logger = zerolog.New(&out)
	defer func() { zlog.Logger = before }()
	do()
	return out.String()
}

// The kinds in the order they were registered, and of those that are set none
// whose add-on is gone.
func TestLimits(t *testing.T) {
	f := &fake{rows: []model.Limit{{Kind: "gone", Value: 1}, {Kind: "machines", Value: model.Unlimited}, {Kind: "agents", Value: 3}}}
	agents, machines := entity.Kind{Key: "agents", Label: "Active agents"}, entity.Kind{Key: "machines", Label: "Machines"}
	want := entity.Limits{Set: []entity.Limit{{Kind: agents, Value: 3}, {Kind: machines, Value: entity.Unlimited}}, Kinds: []entity.Kind{agents, machines, {Key: "data", Least: 1, Deletes: true}}}
	if got, err := newOn(f).Limits(ctx); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("the limits are %+v, %v", got, err)
	}
	f.err = down
	if _, err := newOn(f).Limits(ctx); !errors.Is(err, down) {
		t.Errorf("not read: %v", err)
	}
}

// Until a number deletes, the admin is told from when.
func TestDeletesFrom(t *testing.T) {
	for _, c := range []struct {
		kind  string
		value int64
		age   time.Duration
		want  time.Time
	}{{"data", 30, day - time.Second, at.Add(time.Second)}, {"data", 30, day, time.Time{}}, {"data", model.Unlimited, 0, time.Time{}}, {"agents", 30, 0, time.Time{}}} {
		got, err := newOn(&fake{rows: []model.Limit{{Kind: c.kind, Value: c.value, UpdatedAt: at.Add(-c.age)}}}).Limits(ctx)
		if err != nil || len(got.Set) != 1 || !got.Set[0].DeletesFrom.Equal(c.want) {
			t.Errorf("%s of %d, %s old: %+v, %v", c.kind, c.value, c.age, got.Set, err)
		}
	}
}

func TestSave(t *testing.T) {
	ptr := func(v entity.Value) *entity.Value { return &v }
	row := func(kind string, value int64) model.Limit {
		return model.Limit{ID: 5, CreatedAt: at, UpdatedAt: at, Kind: kind, Value: value}
	}
	for _, c := range []struct {
		change entity.Change
		stored model.Change
		err    error
	}{
		{change: entity.Change{Kind: "agents"}, stored: model.Change{Limit: row("agents", 0)}},
		{change: entity.Change{Kind: "agents", Value: entity.MaxValue, Was: ptr(entity.Unlimited)}, stored: model.Change{Limit: row("agents", 1_000_000), Was: new(int64)}},
		{change: entity.Change{Kind: "machines", Value: entity.Unlimited}, stored: model.Change{Limit: row("machines", -1)}},
		{change: entity.Change{Kind: "agents", Value: entity.MaxValue + 1}, err: ErrValue},
		{change: entity.Change{Kind: "agents", Value: entity.Unknown}, err: ErrValue},
		{change: entity.Change{Kind: "agents", Value: 1, Was: ptr(entity.Unknown)}, err: ErrValue},
		{change: entity.Change{Kind: "agents", Value: entity.Default}, err: ErrDefault},
		{change: entity.Change{Kind: "nothing", Value: 3}, err: ErrNoKind},
		{change: entity.Change{Kind: "data"}, err: ErrLeast},
		{change: entity.Change{Kind: "data", Value: 1}, stored: model.Change{Limit: row("data", 1)}},
		{change: entity.Change{Kind: "data", Value: entity.Unlimited}, stored: model.Change{Limit: row("data", -1)}},
	} {
		if c.stored.Was != nil {
			*c.stored.Was = -1
		}
		f := &fake{done: []model.Outcome{{Before: model.Unlimited, Written: true}}}
		var err error
		line := logged(t, func() { err = newOn(f).Save(ctx, c.change) })
		if !errors.Is(err, c.err) {
			t.Errorf("%+v: %v, want %v", c.change, err, c.err)
		}
		if c.err != nil {
			if len(f.saved) != 0 || line != "" {
				t.Errorf("%+v saved %+v and logged %q", c.change, f.saved, line)
			}
			continue
		}
		if !reflect.DeepEqual(f.saved, []model.Change{c.stored}) {
			t.Errorf("saved %+v, want %+v", f.saved, c.stored)
		}
		action, after := "admin.limit.save", mapper.ValueToView(c.change.Value)
		if c.change.Value == entity.Unlimited {
			action = "admin.limit.delete"
		}
		if !strings.Contains(line, `"action":"`+action+`"`) || !strings.Contains(line, `"limit":"`+c.change.Kind+`","before":"unlimited","after":"`+after+`"`) {
			t.Errorf("%+v is logged as %q", c.change, line)
		}
	}
}

// Several are saved as one, and only what was written is in the audit trail.
func TestSaveSeveral(t *testing.T) {
	both := []entity.Change{{Kind: "agents", Value: 2}, {Kind: "machines", Value: 3}}
	one := []model.Outcome{{}, {Before: 4, Written: true}}
	for name, c := range map[string]struct {
		changes []entity.Change
		f       fake
		err     error
		lines   int
	}{
		"one written":           {both, fake{done: one}, nil, 1},
		"a change since":        {both, fake{stale: []string{"agents"}}, ChangedError{Kinds: []string{"agents"}}, 0},
		"not saved":             {both, fake{err: down}, down, 0},
		"one of them cannot be": {[]entity.Change{both[0], {Kind: "nothing"}}, fake{done: one}, ErrNoKind, 0},
		"the same limit twice":  {[]entity.Change{both[0], both[0]}, fake{done: one}, ErrTwice, 0},
	} {
		var err error
		line := logged(t, func() { err = newOn(&c.f).Save(ctx, c.changes...) })
		if !reflect.DeepEqual(err, c.err) || strings.Count(line, `"audit":1`) != c.lines {
			t.Errorf("%s: %v, logged %q", name, err, line)
		}
		if c.lines == 1 && !strings.Contains(line, `"limit":"machines","before":"4","after":"3"`) {
			t.Errorf("%s is logged as %q", name, line)
		}
	}
}

func TestErrorsReadAsTheirText(t *testing.T) {
	if ErrNoKind.Error() != "There is no such limit." {
		t.Error(ErrNoKind.Error())
	}
	if (ChangedError{}).Error() != "Changed by someone else: reload to see it. Nothing was saved." {
		t.Error((ChangedError{}).Error())
	}
}
