// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/limits/internal/entity"
	"github.com/agentrq/agentrq-pro/limits/internal/model"
)

// old are old finished tasks by their owner, each a number, and what was done
// about them.
type old struct {
	*fake
	tasks   map[int64][]int64
	now     time.Time
	ops     []string
	next    time.Time // when the job is due again
	taken   bool      // by another server
	fail    map[string]error
	at      map[string]func() // done as the operation begins
	counted time.Duration     // how long one count takes
}

func newOld() *old {
	return &old{fake: &fake{rows: []model.Limit{{Kind: "agents", Value: 1}, {Kind: "data", Value: 30, UpdatedAt: at.Add(-day)}}},
		now: at, tasks: map[int64][]int64{7: {1, 2, 3}, 9: {4}}, fail: map[string]error{}, at: map[string]func(){}}
}

func (o *old) did(op string) error {
	o.ops = append(o.ops, op)
	if do := o.at[op]; do != nil {
		do()
	}
	return o.fail[op]
}

func (o *old) Accounts(_ context.Context, after int64, most int) ([]int64, error) {
	all := []int64{7, 8, 9}
	i, _ := slices.BinarySearch(all, after+1)
	return all[i:min(len(all), i+most)], o.fail["accounts"]
}

func (o *old) StartJob(_ context.Context, name string, by int64, now, until time.Time) (bool, error) {
	if until.Sub(now) != held || name != "data" {
		return false, errors.New("held for another time")
	}
	return !o.taken && !now.Before(o.next), o.did("start")
}

func (o *old) HoldJob(_ context.Context, _ string, by int64, until time.Time) (bool, error) {
	return !o.taken, o.did("hold")
}

func (o *old) EndJob(_ context.Context, _ string, by int64, next time.Time) error {
	o.next = next
	return o.did("end")
}

func (o *old) data() *Data {
	return NewData(DataParams{Repository: o, NextID: func() int64 { return 5 }, Now: func() time.Time { return o.now }, Every: time.Millisecond, Patience: 5 * time.Second,
		Count: func(_ context.Context, user int64, before time.Time) (int64, error) {
			o.now = o.now.Add(o.counted)
			return int64(len(o.tasks[user])), o.did(fmt.Sprintf("count %d", user))
		},
		Delete: func(_ context.Context, user int64, before time.Time, after int64, most int) (int, int64, error) {
			if want := at.Add(-30 * day); !before.Equal(want) || most != step {
				return 0, 0, fmt.Errorf("asked for %s, %d", before, most)
			}
			// Two at a time.
			err := o.did(fmt.Sprintf("delete %d after %d", user, after))
			n := min(2, len(o.tasks[user]))
			gone := o.tasks[user][:n]
			o.tasks[user] = o.tasks[user][n:]
			if n < 2 {
				return n, 0, err
			}
			return n, gone[n-1], err
		}})
}

// It counts everything first, then deletes step by step, and is done until
// the next day.
func TestOldTasksAreDeletedOnceADay(t *testing.T) {
	o := newOld()
	line := logged(t, func() {
		if err := o.data().once(ctx); err != nil {
			t.Error(err)
		}
	})
	want := []string{"start", "count 7", "count 8", "count 9", "delete 7 after 0", "delete 7 after 2", "delete 9 after 0", "end"}
	if !slices.Equal(o.ops, want) || !o.next.Equal(at.Add(day)) {
		t.Errorf("did %q, due again %s", o.ops, o.next)
	}
	if !strings.Contains(line, `"tasks":4,"organizations":2,"days":30`) || strings.Index(line, "deleting the finished") > strings.Index(line, "deleted old") {
		t.Errorf("logged %s", line)
	}
	for _, c := range []struct {
		later time.Duration
		ops   int
	}{{day - time.Second, 1}, {day, 5}} {
		o.ops, o.now = nil, at.Add(c.later)
		if line := logged(t, func() { _ = o.data().once(ctx) }); len(o.ops) != c.ops || line != "" {
			t.Errorf("%s later: %q, logged %s", c.later, o.ops, line)
		}
	}
}

// Nothing is asked, counted or deleted while no number is set, or before it
// is a day old.
func TestNothingIsDeletedWithoutANumber(t *testing.T) {
	for name, rows := range map[string][]model.Limit{
		"not set": nil, "unlimited": {{Kind: "data", Value: model.Unlimited}}, "a later release's": {{Kind: "data", Value: -7}}, "0": {{Kind: "data", Value: 0}},
		"another's": {{Kind: "agents", Value: 3}}, "not a day old": {{Kind: "data", Value: 30, UpdatedAt: at.Add(time.Second - day)}},
	} {
		o := newOld()
		o.rows = rows
		if err := o.data().once(ctx); err != nil || len(o.ops) > 0 {
			t.Errorf("%s: %v, did %q", name, err, o.ops)
		}
	}
}

// Another server has the job, before it begins or while this one is slow.
func TestOneServerAtATime(t *testing.T) {
	o := newOld()
	o.taken = true
	if err := o.data().once(ctx); err != nil || len(o.ops) != 1 {
		t.Errorf("%v, did %q", err, o.ops)
	}
	for _, slow := range []string{"count 7", "count 9", "delete 7 after 0"} {
		o := newOld()
		o.at[slow] = func() { o.taken, o.now = true, o.now.Add(hold) }
		if err := o.data().once(ctx); err != nil || o.ops[len(o.ops)-1] != "hold" {
			t.Errorf("slow at %s: %v, did %q", slow, err, o.ops)
		}
	}
	// One that is slow and still has it says so, and goes on.
	o = newOld()
	o.at["count 8"] = func() { o.now = o.now.Add(hold) }
	if err := o.data().once(ctx); err != nil || !slices.Contains(o.ops, "hold") || len(o.tasks[7])+len(o.tasks[9]) > 0 {
		t.Errorf("%v, did %q", err, o.ops)
	}
}

// A number changed or removed meanwhile ends the job at once.
func TestAnAdminStopsIt(t *testing.T) {
	for name, rows := range map[string][]model.Limit{
		"removed": nil, "changed": {{Kind: "data", Value: 60, UpdatedAt: at}}, "changed long ago, on another clock": {{Kind: "data", Value: 60, UpdatedAt: at.Add(-2 * day)}},
	} {
		o := newOld()
		o.at["delete 7 after 0"] = func() { o.rows = rows }
		if err := o.data().once(ctx); err != nil || o.ops[len(o.ops)-1] != "end" || !o.next.Equal(at) || len(o.tasks[7]) != 1 || len(o.tasks[9]) != 1 {
			t.Errorf("%s: %v, did %q, due %s, left %v", name, err, o.ops, o.next, o.tasks)
		}
	}
}

func TestWhatFails(t *testing.T) {
	for _, op := range []string{"start", "accounts", "count 8", "end"} {
		o := newOld()
		o.fail[op] = down
		if err := o.data().once(ctx); !errors.Is(err, down) {
			t.Errorf("%s: %v", op, err)
		}
	}
	o := newOld()
	o.err = down
	if err := o.data().once(ctx); !errors.Is(err, down) {
		t.Errorf("the limits are not read: %v", err)
	}
	o = newOld()
	o.at["delete 7 after 0"] = func() { o.err = down }
	if err := o.data().once(ctx); !errors.Is(err, down) || len(o.tasks[9]) != 1 {
		t.Errorf("not read again: %v, did %q", err, o.ops)
	}
	// Tasks that cannot be deleted are said and passed over.
	o = newOld()
	o.fail["delete 7 after 0"] = down
	line := logged(t, func() {
		if err := o.data().once(ctx); err != nil || len(o.tasks[9]) != 0 {
			t.Errorf("%v, left %v", err, o.tasks)
		}
	})
	if !strings.Contains(line, `"user_id":7`) {
		t.Errorf("logged %s", line)
	}
}

// Run does it at once and again whenever it is due, says what failed, and
// ends with its context, between two steps too.
func TestRun(t *testing.T) {
	o := newOld()
	o.fail["start"] = down
	until, stop := context.WithCancel(ctx)
	starts := 0
	o.at["start"] = func() {
		if starts++; starts == 2 {
			stop()
		}
	}
	if line := logged(t, func() { o.data().Run(until) }); strings.Count(line, "trying again later") != 1 {
		t.Errorf("logged %s", line)
	}
	for _, fails := range []error{nil, context.Canceled} {
		o = newOld()
		until, stop = context.WithCancel(ctx)
		o.at["delete 7 after 0"], o.fail["delete 7 after 0"] = stop, fails
		d := o.data()
		d.Pause = time.Hour
		if err := d.once(until); !errors.Is(err, context.Canceled) || len(o.tasks[9]) != 1 {
			t.Errorf("%v, did %q", err, o.ops)
		}
	}
}

func TestPreview(t *testing.T) {
	for _, c := range []struct {
		kind  string
		value entity.Value
		slow  time.Duration
		fail  error
		want  entity.Preview
		err   error
	}{
		{"data", 90, 0, nil, entity.Preview{Tasks: 4, All: true}, nil}, {"data", entity.MaxValue, 0, nil, entity.Preview{Tasks: 4, All: true}, nil},
		{"data", 90, 5 * time.Second, nil, entity.Preview{Tasks: 3}, nil}, {"data", 90, 0, context.DeadlineExceeded, entity.Preview{Tasks: 3}, nil},
		{"data", 90, 0, down, entity.Preview{Tasks: 3}, down}, {"data", entity.Unlimited, 0, nil, entity.Preview{}, nil},
		{"data", 0, 0, nil, entity.Preview{}, ErrLeast}, {"data", entity.Unknown, 0, nil, entity.Preview{}, ErrValue}, {"agents", 3, 0, nil, entity.Preview{}, ErrNoKind},
	} {
		o := newOld()
		o.counted, o.fail["count 8"] = c.slow, c.fail
		got, err := o.data().Preview(ctx, c.kind, c.value)
		if got != c.want || !errors.Is(err, c.err) || err == nil != (c.err == nil) {
			t.Errorf("%s of %d: %+v, %v", c.kind, c.value, got, err)
		}
		if slices.ContainsFunc(o.ops, func(op string) bool { return !strings.HasPrefix(op, "count") }) {
			t.Errorf("a preview did %q", o.ops)
		}
	}
}
