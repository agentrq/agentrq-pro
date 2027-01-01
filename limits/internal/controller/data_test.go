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

	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/limits/internal/entity"
	"github.com/agentrq/agentrq-pro/limits/internal/model"
	"github.com/agentrq/agentrq-pro/limits/internal/repository"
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
	unseen  bool      // no server looked at the job for too long
	fail    map[string]error
	at      map[string]func() // done as the operation begins
	counted time.Duration     // how long one count takes
	// plans are the organizations' by their accounts, and noPlans whether the
	// add-on with them does not run.
	plans   map[int64]limit.Plan
	noPlans bool
	asked   []string // whose tasks were deleted, and how old
	why     error    // what stopped a slow count
}

// errSlow makes a count last until its context ends, and errList a step fail
// before it knows any task.
var errSlow, errList = errors.New("slow"), errors.New("not listed")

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

// Transaction keeps the steps on o, whose job and accounts these are.
func (o *old) Transaction(_ context.Context, steps func(repository.Repository) error) error {
	return steps(o)
}

func (o *old) ListAccounts(_ context.Context, after int64, most int) ([]int64, error) {
	all := []int64{7, 8, 9}
	i, _ := slices.BinarySearch(all, after+1)
	return all[i:min(len(all), i+most)], o.fail["accounts"]
}

func (o *old) CreateJob(context.Context, string, time.Time) error { return o.fail["watch"] }

func (o *old) SaveStaleJobSeen(_ context.Context, name string, before, now time.Time) (bool, error) {
	if name != "data" || now.Sub(before) != away {
		return false, errors.New("watched as another")
	}
	return o.unseen, nil
}

func (o *old) SaveLimitTimes(ctx context.Context, kind string, least int64, now time.Time) (bool, error) {
	if kind != "data" || least != 0 {
		return false, errors.New("watched as another")
	}
	o.unseen = false
	return o.fake.SaveLimitTimes(ctx, kind, least, now)
}

func (o *old) HoldDueJob(_ context.Context, name string, by int64, now, until time.Time) (bool, error) {
	if until.Sub(now) != held || name != "data" {
		return false, errors.New("held for another time")
	}
	return !o.taken && !now.Before(o.next), o.did("start")
}

func (o *old) HoldJob(_ context.Context, _ string, by int64, now, until time.Time) (bool, error) {
	if until.Sub(now) != held {
		return false, errors.New("held for another time")
	}
	return !o.taken, o.did("hold")
}

func (o *old) SaveJobEnd(_ context.Context, _ string, by int64, next time.Time) error {
	o.next = next
	return o.did("end")
}

func (o *old) data() *Data {
	return NewData(DataParams{Repository: o, NextID: func() int64 { return 5 }, Now: func() time.Time { return o.now }, Every: time.Millisecond, Patience: 50 * time.Millisecond,
		PlanOf: func(_ context.Context, id int64) (limit.Plan, error) {
			return o.plans[id], o.fail[fmt.Sprintf("plan of %d", id)]
		},
		PlansAway: func(context.Context) (bool, error) { return o.noPlans, o.fail["plans"] },
		Count: func(ctx context.Context, user int64, before time.Time) (int64, error) {
			err := o.did(fmt.Sprintf("count %d", user))
			if err == errSlow {
				<-ctx.Done()
				o.why = context.Cause(ctx)
				return 0, errors.New("canceling statement due to user request")
			}
			if err != nil {
				return 0, err
			}
			return int64(len(o.tasks[user])), nil
		},
		Delete: func(ctx context.Context, user int64, before time.Time, after int64, most int) (int, int64, error) {
			if want := at.Add(-30 * day); o.plans == nil && !before.Equal(want) || most != atOnce {
				return 0, 0, fmt.Errorf("asked for %s, %d", before, most)
			}
			o.asked = append(o.asked, fmt.Sprintf("%d of %d days", user, at.Sub(before)/day))
			if !limit.IsExpiring(ctx) {
				return 0, 0, errors.New("deleted as by a person")
			}
			err := o.did(fmt.Sprintf("delete %d after %d", user, after))
			if err == errList {
				return 0, after, err
			}
			if err := ctx.Err(); err != nil {
				return 0, after, err
			}
			n := min(most, len(o.tasks[user]))
			gone := o.tasks[user][:n]
			o.tasks[user] = o.tasks[user][n:]
			if n < most {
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
	want := []string{"start", "count 7", "count 8", "count 9", "delete 7 after 0", "delete 9 after 0", "end"}
	if !slices.Equal(o.ops, want) || !o.next.Equal(at.Add(day)) {
		t.Errorf("did %q, due again %s", o.ops, o.next)
	}
	if !strings.Contains(line, `"tasks":4,"accounts":2`) || strings.Index(line, "deleting the finished") > strings.Index(line, "deleted old") {
		t.Errorf("logged %s", line)
	}
	// And how many went for whom.
	for _, each := range []string{`"user_id":7,"tasks":3,"days":30`, `"user_id":9,"tasks":1,"days":30`} {
		if !strings.Contains(line, each) {
			t.Errorf("no %s in %s", each, line)
		}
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

// A number no server looked at for a day, as with the add-on off, deletes
// nothing until another day has passed.
func TestANumberNobodyLookedAtWaitsADay(t *testing.T) {
	o := newOld()
	o.unseen = true
	line := logged(t, func() {
		if err := o.data().once(ctx); err != nil {
			t.Error(err)
		}
	})
	if len(o.ops) > 0 || !strings.Contains(line, "counts as set now") {
		t.Errorf("did %q, logged %s", o.ops, line)
	}
	o.rows[1].UpdatedAt = at.Add(-day) // a day later
	if err := o.data().once(ctx); err != nil || len(o.tasks[7])+len(o.tasks[9]) > 0 {
		t.Errorf("a day later: %v, left %v", err, o.tasks)
	}
	// Where it cannot be told, nothing goes.
	o = newOld()
	o.fail["watch"] = down
	if err := o.data().once(ctx); !errors.Is(err, down) || len(o.ops) > 0 {
		t.Errorf("%v, did %q", err, o.ops)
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

// many are n old tasks, from 1 on.
func many(n int) []int64 {
	out := make([]int64, n)
	for i := range out {
		out[i] = int64(i + 1)
	}
	return out
}

// A number changed or removed meanwhile ends the job after the step it is in.
func TestAnAdminStopsIt(t *testing.T) {
	for name, rows := range map[string][]model.Limit{
		"removed": nil, "changed": {{Kind: "data", Value: 60, UpdatedAt: at}}, "changed long ago, on another clock": {{Kind: "data", Value: 60, UpdatedAt: at.Add(-2 * day)}},
	} {
		o := newOld()
		o.tasks[7] = many(45)
		o.at["delete 7 after 0"] = func() { o.rows = rows }
		if err := o.data().once(ctx); err != nil || o.ops[len(o.ops)-1] != "end" || !o.next.Equal(at) || len(o.tasks[7]) != 45-step || len(o.tasks[9]) != 1 {
			t.Errorf("%s: %v, did %q, due %s, left %v", name, err, o.ops, o.next, o.tasks)
		}
	}
}

func TestWhatFails(t *testing.T) {
	for _, op := range []string{"start", "accounts", "end"} {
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

// An organization whose tasks cannot be counted or listed is left for the
// next day, said once, and the others' go.
func TestOneOrganizationThatFailsStopsNoOther(t *testing.T) {
	for op, ops := range map[string]int{"count 7": 6, "delete 7 after 0": 7, "delete 7 after 5": 8} {
		o := newOld()
		o.tasks[7] = many(7)
		o.fail[op] = errList
		line := logged(t, func() {
			if err := o.data().once(ctx); err != nil {
				t.Errorf("%s: %v", op, err)
			}
		})
		if len(o.tasks[9]) != 0 || len(o.tasks[7]) == 0 || len(o.ops) != ops || !o.next.Equal(at.Add(day)) {
			t.Errorf("%s: did %q, left %v, due %s", op, o.ops, o.tasks, o.next)
		}
		if strings.Count(line, "trying again tomorrow") != 1 || !strings.Contains(line, `"user_id":7`) {
			t.Errorf("%s: logged %s", op, line)
		}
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
	// The tasks that have begun are finished, and no others begin.
	o = newOld()
	o.tasks[7] = many(12)
	until, stop = context.WithCancel(ctx)
	o.at["delete 7 after 0"] = stop
	d := o.data()
	d.Pause = time.Hour
	if err := d.once(until); !errors.Is(err, context.Canceled) || len(o.tasks[7]) != 12-atOnce || len(o.tasks[9]) != 1 {
		t.Errorf("%v, did %q, left %v", err, o.ops, o.tasks)
	}
	// It waits between two steps, and is stopped there too.
	o = newOld()
	o.tasks[7] = many(45)
	d = o.data()
	d.Pause = time.Millisecond
	if err := d.once(ctx); err != nil || len(o.tasks[7])+len(o.tasks[9]) > 0 {
		t.Errorf("%v, left %v", err, o.tasks)
	}
	o = newOld()
	o.tasks[7] = many(45)
	until, stop = context.WithCancel(ctx)
	o.at[fmt.Sprintf("delete 7 after %d", step-atOnce)] = stop
	d = o.data()
	d.Pause = time.Hour
	if err := d.once(until); !errors.Is(err, context.Canceled) || len(o.tasks[7]) != 45-step {
		t.Errorf("%v, left %v", err, o.tasks)
	}
	// Stopped while it counts, it deletes nothing.
	o = newOld()
	until, stop = context.WithCancel(ctx)
	o.at["count 8"], o.fail["count 8"] = stop, errSlow
	o.at["hold"] = func() { o.taken = true }
	if line := logged(t, func() { _ = o.data().once(until) }); strings.Contains(line, "tomorrow") {
		t.Errorf("logged %s", line)
	}
}

// A server that stops waits for the tasks in progress for a while, also when
// its own time is up already.
func TestStopWaitsForTheTasks(t *testing.T) {
	o, begun, goOn := newOld(), make(chan struct{}), make(chan struct{})
	o.tasks[7] = many(12)
	o.at["delete 7 after 0"] = func() { close(begun); <-goOn }
	d := o.data()
	until, stop := context.WithCancel(ctx)
	must := func(err, want error) {
		t.Helper()
		if !errors.Is(err, want) {
			t.Errorf("%v, want %v", err, want)
		}
	}
	must(d.Start(until), nil)
	<-begun
	stop()
	d.Grace = 20 * time.Millisecond
	must(d.Stop(until), context.DeadlineExceeded)
	d.Grace = time.Minute
	time.AfterFunc(20*time.Millisecond, func() { close(goOn) })
	must(d.Stop(until), nil)
	if len(o.tasks[7]) != 12-atOnce || len(o.tasks[9]) != 1 {
		t.Errorf("left %v", o.tasks)
	}
}

func TestPreview(t *testing.T) {
	const now = 365
	for _, c := range []struct {
		kind  string
		value entity.Value
		now   int64
		fail  error
		want  entity.Preview
		err   error
	}{
		{"data", 90, now, nil, entity.Preview{Shorter: true, Days: 90, Tasks: 4, All: true}, nil}, {"data", 90, model.Unlimited, nil, entity.Preview{Shorter: true, Days: 90, Tasks: 4, All: true}, nil},
		{"data", entity.MaxValue, 0, nil, entity.Preview{Shorter: true, Days: int64(entity.MaxValue), Tasks: 4, All: true}, nil},
		{"data", 90, now, errSlow, entity.Preview{Shorter: true, Days: 90, Tasks: 3}, nil}, {"data", 90, now, down, entity.Preview{Shorter: true, Days: 90, Tasks: 3}, down},
		{"data", now, now, down, entity.Preview{}, nil}, {"data", 366, now, down, entity.Preview{}, nil}, {"data", entity.Unlimited, now, nil, entity.Preview{}, nil},
		{"data", 0, now, nil, entity.Preview{}, ErrLeast}, {"data", entity.Unknown, now, nil, entity.Preview{}, ErrValue}, {"agents", 3, now, nil, entity.Preview{}, ErrNoKind}, {"data", entity.Default, now, nil, entity.Preview{}, ErrDefault},
	} {
		o := newOld()
		o.rows = []model.Limit{{Kind: "data", Value: c.now, UpdatedAt: at.Add(-day)}}
		o.fail["count 8"] = c.fail
		got, err := o.data().Preview(ctx, 0, c.kind, c.value)
		if got != c.want || !errors.Is(err, c.err) || err == nil != (c.err == nil) {
			t.Errorf("%s of %d, now %d: %+v, %v", c.kind, c.value, c.now, got, err)
		}
		if c.fail == errSlow && !errors.Is(o.why, planned()) {
			t.Errorf("a slow count was stopped by %v", o.why)
		}
		if slices.ContainsFunc(o.ops, func(op string) bool { return !strings.HasPrefix(op, "count") }) {
			t.Errorf("a preview did %q", o.ops)
		}
	}
	// A number that is not a day old has deleted nothing yet: one to correct
	// it is counted too, longer or not.
	o := newOld()
	o.rows = []model.Limit{{Kind: "data", Value: 3, UpdatedAt: at.Add(time.Second - day)}}
	if got, err := o.data().Preview(ctx, 0, "data", 30); err != nil || got != (entity.Preview{Shorter: true, Days: 30, Tasks: 4, All: true}) {
		t.Errorf("30 days instead of a slip: %+v, %v", got, err)
	}
	o = newOld()
	o.err = down
	if _, err := o.data().Preview(ctx, 0, "data", 90); !errors.Is(err, down) {
		t.Errorf("the time now is not read: %v", err)
	}
}

// limitsOf are what each plan keeps, set long ago but where a test says else.
func limitsOf(days map[int16]int64) (rows []model.Limit) {
	for plan, n := range days {
		rows = append(rows, model.Limit{Plan: plan, Kind: "data", Value: n, UpdatedAt: at.Add(-9 * day)})
	}
	slices.SortFunc(rows, func(a, b model.Limit) int { return int(a.Plan - b.Plan) })
	return rows
}

// Each organization's tasks are kept as long as its plan says, or else the
// system default, and those of one that nobody can work in are not deleted.
func TestEachPlanKeepsItsOwn(t *testing.T) {
	const free, pro, other = 1, 2, 3
	since := func(id int16, ago time.Duration) limit.Plan { return limit.Plan{ID: id, Since: at.Add(-ago)} }
	for name, c := range map[string]struct {
		days  map[int16]int64
		plans map[int64]limit.Plan
		want  []string
	}{
		"each its own":              {map[int16]int64{0: 30, free: 365, pro: 90}, map[int64]limit.Plan{7: since(pro, 9*day), 9: since(free, 9*day)}, []string{"7 of 90 days", "9 of 365 days"}},
		"for ever":                  {map[int16]int64{0: 30, pro: model.Unlimited}, map[int64]limit.Plan{7: since(pro, 9*day)}, []string{"9 of 30 days"}},
		"only a plan has one":       {map[int16]int64{pro: 90}, map[int64]limit.Plan{7: since(pro, 9*day)}, []string{"7 of 90 days"}},
		"follows the system":        {map[int16]int64{0: 30, pro: model.Default}, map[int64]limit.Plan{7: since(pro, 9*day), 9: since(other, 9*day)}, []string{"7 of 30 days", "9 of 30 days"}},
		"another plan since today":  {map[int16]int64{0: 30, free: 60}, map[int64]limit.Plan{7: since(free, day-time.Second), 9: since(pro, day)}, []string{"9 of 30 days"}},
		"closed, or not known what": {map[int16]int64{0: 30}, map[int64]limit.Plan{7: {KeepsData: true}, 9: {}}, []string{"9 of 30 days"}},
	} {
		o := newOld()
		o.rows, o.plans = limitsOf(c.days), c.plans
		if err := o.data().once(ctx); err != nil || !slices.Equal(o.asked, c.want) {
			t.Errorf("%s: %v, deleted %q, want %q", name, err, o.asked, c.want)
		}
	}
	// A plan that begins to follow the system waits a day too, however long ago
	// the system's was set.
	o := newOld()
	o.rows, o.plans = limitsOf(map[int16]int64{0: 30, pro: model.Default}), map[int64]limit.Plan{7: since(pro, 9*day)}
	o.rows[1].UpdatedAt = at.Add(time.Second - day)
	if err := o.data().once(ctx); err != nil || !slices.Equal(o.asked, []string{"9 of 30 days"}) {
		t.Errorf("follows it since today: %v, deleted %q", err, o.asked)
	}
}

// Without the add-on that knows who has which plan nothing goes, whatever is
// set, and the number of days waits again when it is back.
func TestPlansThatNobodyKnows(t *testing.T) {
	o := newOld()
	d := o.data()
	line := logged(t, func() {
		o.noPlans = true
		for range 2 {
			if err := d.once(ctx); err != nil || len(o.tasks[7]) == 0 || len(o.tasks[9]) == 0 || !o.next.IsZero() {
				t.Errorf("away: %v, left %v, due %s", err, o.tasks, o.next)
			}
		}
		if got, err := d.Preview(ctx, 0, "data", 3); err != nil || got != (entity.Preview{Shorter: true, Days: 3, PlansAway: true}) {
			t.Errorf("a shorter time: %+v, %v", got, err)
		}
		if got, err := d.Preview(ctx, 0, "data", 60); err != nil || got != (entity.Preview{}) {
			t.Errorf("a longer time: %+v, %v", got, err)
		}
		o.noPlans = false
		if err := d.once(ctx); err != nil || len(o.tasks[7])+len(o.tasks[9]) != 0 {
			t.Errorf("back: %v, left %v", err, o.tasks)
		}
	})
	if strings.Count(line, "the add-on that knows them does not run") != 1 {
		t.Errorf("logged %s", line)
	}
	o.fail["plans"] = down
	if err := d.once(ctx); !errors.Is(err, down) {
		t.Errorf("the job: %v", err)
	}
	if got, err := d.Preview(ctx, 0, "data", 3); !errors.Is(err, down) || got != (entity.Preview{}) {
		t.Errorf("the count: %+v, %v", got, err)
	}
}

// What is not known, or is another by the time it is deleted, is left for the
// next day, and the others' go.
func TestAPlanThatChangesMeanwhile(t *testing.T) {
	for name, do := range map[string]func(o *old){
		"changed":            func(o *old) { o.at["count 9"] = func() { o.plans[7] = limit.Plan{ID: 2, Since: at} } },
		"not known":          func(o *old) { o.fail["plan of 7"] = down },
		"not known any more": func(o *old) { o.at["count 9"] = func() { o.fail["plan of 7"] = down } },
	} {
		o := newOld()
		o.plans = map[int64]limit.Plan{}
		do(o)
		line := logged(t, func() {
			if err := o.data().once(ctx); err != nil || !o.next.Equal(at.Add(day)) {
				t.Errorf("%s: %v, due %s", name, err, o.next)
			}
		})
		if len(o.tasks[7]) != 3 || len(o.tasks[9]) != 0 || strings.Contains(line, "trying again tomorrow") != (name != "changed") {
			t.Errorf("%s: left %v, logged %s", name, o.tasks, line)
		}
	}
}

// A number counts those it would be for, and nobody else's.
func TestPreviewOfAPlan(t *testing.T) {
	const pro = 2
	of := func(id int16) map[int64]limit.Plan { return map[int64]limit.Plan{7: {ID: id}} }
	for name, c := range map[string]struct {
		days  map[int16]int64
		plans map[int64]limit.Plan
		plan  int16
		value entity.Value
		want  int64 // -1 for no shorter
	}{
		"the plan's":                         {map[int16]int64{pro: 90}, of(pro), pro, 30, 3},
		"the plan's first":                   {nil, of(pro), pro, 30, 3},
		"the plan's, longer":                 {map[int16]int64{pro: 90}, of(pro), pro, 100, -1},
		"the plan's, for ever":               {map[int16]int64{0: 30}, of(pro), pro, entity.Unlimited, -1},
		"no shorter than the system's":       {map[int16]int64{0: 30}, of(pro), pro, 40, -1},
		"back to a shorter system's":         {map[int16]int64{0: 30, pro: 90}, of(pro), pro, entity.Default, 3},
		"back to the system's, which is not": {map[int16]int64{pro: 90}, of(pro), pro, entity.Default, -1},
		"the system's":                       {map[int16]int64{0: 90}, of(pro), 0, 30, 4},
		"the system's, not the plan's own":   {map[int16]int64{0: 90, pro: 100}, of(pro), 0, 30, 1},
		"the system's, not one that is kept": {map[int16]int64{0: 90}, map[int64]limit.Plan{7: {KeepsData: true}}, 0, 30, 1},
	} {
		o := newOld()
		o.rows, o.plans = limitsOf(c.days), c.plans
		// Each is 30 days, typed or the system default.
		want := entity.Preview{Shorter: true, Days: 30, Tasks: c.want, All: true}
		if c.want < 0 {
			want = entity.Preview{}
		}
		if got, err := o.data().Preview(ctx, c.plan, "data", c.value); err != nil || got != want {
			t.Errorf("%s: %+v, %v, want %+v", name, got, err, want)
		}
	}
	o := newOld()
	o.fail["plan of 7"] = down
	if _, err := o.data().Preview(ctx, 0, "data", 3); !errors.Is(err, down) {
		t.Errorf("a plan is not known: %v", err)
	}
}

// The server recovers no goroutine of an add-on's: a panic in the job ends
// that try alone.
func TestRunGoesOnAfterAPanic(t *testing.T) {
	o := newOld()
	until, stop := context.WithCancel(ctx)
	d := o.data()
	tries := 0
	d.NextID = func() int64 {
		if tries++; tries == 1 {
			panic("no ids now")
		}
		stop()
		return 5
	}
	if line := logged(t, func() { d.Run(until) }); !strings.Contains(line, `"panic":"no ids now"`) || tries != 2 {
		t.Errorf("tried %d times, logged %s", tries, line)
	}
}
