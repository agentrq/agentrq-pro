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
	rows    []model.Limit
	saved   []model.Limit
	deleted []string
	there   bool
	before  int64
	err     error
}

func (f *fake) Defaults(context.Context) ([]model.Limit, error) { return f.rows, f.err }

func (f *fake) SaveDefault(_ context.Context, l model.Limit) (int64, error) {
	f.saved = append(f.saved, l)
	return f.before, f.err
}

func (f *fake) DeleteDefault(_ context.Context, kind string) (int64, bool, error) {
	f.deleted = append(f.deleted, kind)
	return f.before, f.there, f.err
}

func (f *fake) Accounts(context.Context, int64, int) ([]int64, error) { return nil, nil }

func (f *fake) StartJob(context.Context, string, int64, time.Time, time.Time) (bool, error) {
	return false, nil
}

func (f *fake) HoldJob(context.Context, string, int64, time.Time) (bool, error) { return false, nil }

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
	for _, c := range []struct {
		kind   string
		value  entity.Value
		stored int64
		err    error
	}{
		{"agents", 0, 0, nil}, {"agents", entity.MaxValue, 1_000_000, nil}, {"machines", entity.Unlimited, -1, nil},
		{"agents", entity.MaxValue + 1, 0, ErrValue}, {"agents", entity.Unknown, 0, ErrValue}, {"agents", entity.Default, 0, ErrDefault},
		{"nothing", 3, 0, ErrNoKind}, {"agents", 3, 3, down}, {"data", 0, 0, ErrLeast}, {"data", 1, 1, nil}, {"data", entity.Unlimited, -1, nil},
	} {
		f := &fake{before: model.Unlimited}
		if c.err == down {
			f.err = down
		}
		var err error
		line := logged(t, func() { err = newOn(f).Save(ctx, c.kind, c.value) })
		if !errors.Is(err, c.err) || err == nil != (c.err == nil) {
			t.Errorf("%s to %d: %v, want %v", c.kind, c.value, err, c.err)
		}
		if tried := c.err == nil || c.err == down; tried != (len(f.saved) == 1) {
			t.Errorf("%s to %d saved %+v", c.kind, c.value, f.saved)
		} else if want := (model.Limit{ID: 5, CreatedAt: at, UpdatedAt: at, Kind: c.kind, Value: c.stored}); tried && f.saved[0] != want {
			t.Errorf("saved %+v, want %+v", f.saved[0], want)
		}
		if strings.Contains(line, `"action":"admin.limit.save"`) != (c.err == nil) || c.err == nil && !strings.Contains(line, `"limit":"`+c.kind+`","before":"unlimited","after":"`+mapper.ValueToView(c.value)+`"`) {
			t.Errorf("%s to %d is logged as %q", c.kind, c.value, line)
		}
	}
}

func TestDelete(t *testing.T) {
	for _, c := range []struct {
		kind  string
		there bool
		err   error
	}{{"agents", true, nil}, {"agents", false, nil}, {"agents", false, down}, {"nothing", true, ErrNoKind}} {
		f := &fake{there: c.there, before: 4}
		if c.err == down {
			f.err = down
		}
		var err error
		line := logged(t, func() { err = newOn(f).Delete(ctx, c.kind) })
		if !errors.Is(err, c.err) || err == nil != (c.err == nil) || (len(f.deleted) == 1) == (c.err == ErrNoKind) {
			t.Errorf("%+v: %v, asked for %q", c, err, f.deleted)
		}
		logs := c.there && c.err == nil
		if strings.Contains(line, `"action":"admin.limit.delete"`) != logs || logs && !strings.Contains(line, `"before":"4","after":"unlimited"`) {
			t.Errorf("%+v is logged as %q", c, line)
		}
	}
}

func TestErrorsReadAsTheirText(t *testing.T) {
	if ErrNoKind.Error() != "There is no such limit." {
		t.Error(ErrNoKind.Error())
	}
}
