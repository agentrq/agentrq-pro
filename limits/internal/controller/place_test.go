// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"errors"
	"maps"
	"slices"
	"testing"

	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/limits/internal/entity"
	"github.com/agentrq/agentrq-pro/limits/internal/model"
	"github.com/agentrq/agentrq/backend/addon"
)

// errUnseen has the stand-in say that no server looked at a job.
var errUnseen = errors.New("unseen")

// unless is err, but not the one that only asks for something.
func unless(err, but error) error {
	if err == but {
		return nil
	}
	return err
}

// state is a database's error with an SQLSTATE, as Postgres's driver has it.
type state string

func (s state) Error() string    { return "state " + string(s) }
func (s state) SQLState() string { return string(s) }

// always is an organization that keeps the plan.
func always(plan limit.Plan) func() (limit.Plan, error) {
	return func() (limit.Plan, error) { return plan, nil }
}

// Who held the organization before may have changed its plan: what it is once
// it is held counts.
func TestPlaceWithAPlanChangedMeanwhile(t *testing.T) {
	const ada = int64(7)
	was := limit.Plan{ID: 2, Agents: 2, Extra: 5}
	for name, c := range map[string]struct {
		is           limit.Plan
		err          error
		places, over int64
	}{
		"those on top went": {is: limit.Plan{ID: 2, Agents: 2}, places: 2, over: 1},
		"no limit any more": {is: limit.Plan{ID: 1}},
		"not read again":    {err: down},
	} {
		f := &fake{organizations: []int64{ada}}
		planOf := func() (limit.Plan, error) {
			if f.held == nil {
				return was, nil
			}
			return c.is, c.err
		}
		places, over, err := Place(ctx, f, ada, nil, planOf, "agents", func() (int64, error) { return 3, nil })
		if places != c.places || over != c.over || !errors.Is(err, c.err) {
			t.Errorf("%s: %d places, %d over, %v", name, places, over, err)
		}
	}
}

func TestPlace(t *testing.T) {
	const ada, bob, nobody = int64(7), int64(8), int64(9)
	machines := func(value int64) []model.Limit { return []model.Limit{{Kind: "machines", Value: value}} }
	held := []string{"organization of 7ns", "organization of 8ns"}
	for name, c := range map[string]struct {
		f            fake
		account      int64
		others       []int64
		have         int64
		places, over int64
		err          error
		held         []string
	}{
		"no number":                        {fake{}, ada, []int64{bob}, 5, 0, 0, nil, nil},
		"unlimited":                        {fake{rows: machines(model.Unlimited)}, ada, nil, 5, 0, 0, nil, nil},
		"a later release's":                {fake{rows: machines(-7)}, ada, nil, 5, 0, 0, nil, nil},
		"not read":                         {fake{rows: machines(1), fail: map[string]error{"get": down}}, ada, nil, 5, 0, 0, down, nil},
		"a place left":                     {fake{rows: machines(2), organizations: []int64{ada}}, ada, nil, 2, 2, 0, nil, held[:1]},
		"none left":                        {fake{rows: machines(2), organizations: []int64{ada}}, ada, nil, 5, 2, 3, nil, held[:1]},
		"each held once, in order":         {fake{rows: machines(1), organizations: []int64{ada, bob}}, bob, []int64{nobody, bob, ada}, 2, 1, 1, nil, held[:2]},
		"in order of the organizations":    {fake{rows: machines(1), organizations: []int64{ada, bob}, of: map[int64]int64{ada: 20, bob: 10}}, bob, []int64{ada}, 2, 1, 1, nil, []string{held[1], held[0]}},
		"no organization":                  {fake{rows: machines(0), organizations: []int64{ada, bob}}, nobody, []int64{ada, bob}, 5, 0, 0, nil, held[:2]},
		"not told whose":                   {fake{rows: machines(1), organizations: []int64{ada}, fail: map[string]error{"memberships": down}}, ada, nil, 5, 0, 0, down, nil},
		"not held":                         {fake{rows: machines(1), organizations: []int64{ada}, fail: map[string]error{"organization": down}}, ada, nil, 5, 0, 0, down, held[:1]},
		"taken meanwhile":                  {fake{rows: machines(1), organizations: []int64{ada}, fail: map[string]error{"organization": state("40001")}}, ada, nil, 5, 0, 0, limit.ErrMeanwhile, held[:1]},
		"a deadlock with whoever took one": {fake{rows: machines(1), organizations: []int64{ada}, fail: map[string]error{"organization": state("40P01")}}, ada, nil, 5, 0, 0, limit.ErrMeanwhile, held[:1]},
	} {
		counted := false
		places, over, err := Place(ctx, &c.f, c.account, c.others, always(limit.Plan{}), "machines", func() (int64, error) {
			counted = true
			return c.have, nil
		})
		if places != c.places || over != c.over || !errors.Is(err, c.err) || err == nil != (c.err == nil) || !slices.Equal(c.f.held, c.held) {
			t.Errorf("%s: %d places, %d over, %v, held %q", name, places, over, err, c.f.held)
		}
		if counted != (c.places > 0) {
			t.Errorf("%s: counted %v", name, counted)
		}
	}
	f := &fake{rows: machines(1), organizations: []int64{ada}}
	if _, _, err := Place(ctx, f, ada, nil, always(limit.Plan{}), "machines", func() (int64, error) { return 0, down }); !errors.Is(err, down) {
		t.Errorf("not counted: %v", err)
	}
}

// What counts is what the plan brings, else its own limit, else the system's.
func TestPlaceWithAPlan(t *testing.T) {
	row := func(plan int16, kind string, value int64) model.Limit {
		return model.Limit{Plan: plan, Kind: kind, Value: value}
	}
	pro := limit.Plan{ID: 2, Agents: 10, Extra: 5}
	for name, c := range map[string]struct {
		rows   []model.Limit
		plan   limit.Plan
		kind   string
		places int64
	}{
		"its agents":              {[]model.Limit{row(0, "agents", 3), row(2, "agents", 4)}, pro, "agents", 15},
		"a plan without a number": {[]model.Limit{row(0, "agents", 3)}, limit.Plan{ID: 1}, "agents", 3},
		"and those bought on top": {[]model.Limit{row(0, "agents", 3)}, limit.Plan{ID: 1, Extra: 4}, "agents", 7},
		"on top of no limit":      {nil, limit.Plan{ID: 1, Extra: 4}, "agents", 0},
		"its own":                 {[]model.Limit{row(0, "machines", 3), row(2, "machines", 9), row(3, "machines", 1)}, pro, "machines", 9},
		"its own is unlimited":    {[]model.Limit{row(0, "machines", 3), row(2, "machines", model.Unlimited)}, pro, "machines", 0},
		"it has none":             {[]model.Limit{row(0, "machines", 3), row(1, "machines", 9)}, pro, "machines", 3},
		"it follows the system":   {[]model.Limit{row(0, "machines", 3), row(2, "machines", model.Default)}, pro, "machines", 3},
		"nobody has one":          {nil, pro, "machines", 0},
	} {
		f := &fake{rows: c.rows, organizations: []int64{7}, each: map[int64][]int64{7: {30}}}
		if places, over, err := Place(ctx, f, 7, nil, always(c.plan), c.kind, func() (int64, error) { return 30, nil }); err != nil || places != c.places || places > 0 && over != 30-places {
			t.Errorf("%s: %d places, %d over, %v", name, places, over, err)
		}
	}
}

// What a person runs beyond their own comes out of the agents bought on top,
// which whoever in the organization takes one first has.
func TestPlaceWithExtraAgents(t *testing.T) {
	const ada, org = int64(7), int64(1)
	plan := limit.Plan{ID: 2, Agents: 2, Extra: 3}
	for name, c := range map[string]struct {
		have         int64
		others       []int64
		places, over int64
	}{
		"their own are enough": {2, []int64{2, 9}, 2, 0},
		"all of them free":     {5, []int64{5}, 5, 0},
		"one more than there":  {6, []int64{6}, 5, 1},
		"some taken":           {4, []int64{4, 3, 1}, 4, 0},
		"none left for them":   {3, []int64{3, 5, 0}, 2, 1},
		"fewer than are taken": {4, []int64{4, 6}, 2, 2},
	} {
		f := &fake{organizations: []int64{ada}, of: map[int64]int64{ada: org}, each: map[int64][]int64{org: c.others}}
		places, over, err := Place(ctx, f, ada, nil, always(plan), "agents", func() (int64, error) { return c.have, nil })
		if err != nil || places != c.places || over != c.over {
			t.Errorf("%s: %d places, %d over, %v", name, places, over, err)
		}
	}
	f := &fake{organizations: []int64{ada}, fail: map[string]error{"each": down}}
	if _, _, err := Place(ctx, f, ada, nil, always(plan), "agents", func() (int64, error) { return 3, nil }); !errors.Is(err, down) {
		t.Errorf("the others are not counted: %v", err)
	}
}

func TestSaveLimits(t *testing.T) {
	change := func(kind string, value int64, was ...int64) Change {
		c := Change{entity.Change{Kind: kind, Value: entity.Value(value)}, model.Limit{Kind: kind, Value: value}}
		if len(was) > 0 {
			v := entity.Value(was[0])
			c.Was = &v
		}
		return c
	}
	// Rows are held in one order, whatever that of the changes.
	f := &fake{rows: []model.Limit{{Kind: "b", Value: 2}, {Kind: "c", Value: -7}}}
	done, stale, err := SaveLimits(ctx, f, []Change{change("c", model.Unlimited), change("a", 1), change("b", 3, 2)})
	if err != nil || stale != nil || !slices.Equal(f.held, []string{"a", "b", "c"}) || !slices.Equal(f.deleted, []string{"c"}) ||
		!slices.Equal(done, []entity.Outcome{{Before: entity.Unlimited, Written: true}, {Before: entity.Unlimited, Written: true}, {Before: 2, Written: true}}) {
		t.Errorf("did %+v, refused %v, %v; held %v, deleted %v", done, stale, err, f.held, f.deleted)
	}
	// One that cannot be made leaves none, and every such kind is named.
	f = &fake{rows: []model.Limit{{Kind: "a", Value: 1}, {Kind: "b", Value: 2}}}
	done, stale, err = SaveLimits(ctx, f, []Change{change("new", 4), change("b", 9, 1), change("a", 9, 2)})
	if done != nil || err != nil || !slices.Equal(stale, []string{"a", "b"}) || len(f.rows) != 2 {
		t.Errorf("did %+v, refused %v, %v; rows %+v", done, stale, err, f.rows)
	}
	// What is there already overwrites nothing and is not written.
	f = &fake{rows: []model.Limit{{Kind: "a", Value: 1}}}
	done, stale, err = SaveLimits(ctx, f, []Change{change("a", 1, 5), change("b", model.Unlimited)})
	if err != nil || stale != nil || done[0].Written || done[1].Written || f.written != nil || f.deleted != nil {
		t.Errorf("did %+v, refused %v, %v; wrote %+v", done, stale, err, f.written)
	}
	// A row another admin stores meanwhile is read, and changed.
	f = &fake{taken: map[string]int64{"a": 5}}
	done, stale, err = SaveLimits(ctx, f, []Change{change("a", 6)})
	if err != nil || stale != nil || done[0] != (entity.Outcome{Before: 5, Written: true}) || f.rows[0].Value != 6 {
		t.Errorf("did %+v, refused %v, %v; rows %+v", done, stale, err, f.rows)
	}
	// Ended by the database for a row changed meanwhile, a change made over a
	// value is refused, and one made over whatever there is failed.
	f = &fake{fail: map[string]error{"hold": state("40001")}}
	if done, stale, err = SaveLimits(ctx, f, []Change{change("a", 6, model.Unlimited)}); done != nil || err != nil || !slices.Equal(stale, []string{"a"}) {
		t.Errorf("did %+v, refused %v, %v", done, stale, err)
	}
	if done, stale, err = SaveLimits(ctx, f, []Change{change("a", 6)}); done != nil || stale != nil || !errors.Is(err, state("40001")) {
		t.Errorf("did %+v, refused %v, %v", done, stale, err)
	}
	for step, rows := range map[string][]model.Limit{"create": nil, "save": {{Kind: "a", Value: 1}}} {
		f = &fake{rows: rows, fail: map[string]error{step: down}}
		if done, stale, err = SaveLimits(ctx, f, []Change{change("a", 6)}); done != nil || stale != nil || !errors.Is(err, down) {
			t.Errorf("%s: did %+v, refused %v, %v", step, done, stale, err)
		}
	}
	f = &fake{rows: []model.Limit{{Kind: "a", Value: 1}}, fail: map[string]error{"delete": down}}
	if _, _, err = SaveLimits(ctx, f, []Change{change("a", model.Unlimited)}); !errors.Is(err, down) {
		t.Errorf("delete: %v", err)
	}
	if errStale.Error() != "limits: a value is another by now" {
		t.Error(errStale)
	}
}

func TestWatchJob(t *testing.T) {
	number := []model.Limit{{Kind: "data", Value: 30}}
	for name, c := range map[string]struct {
		rows  []model.Limit
		fail  map[string]error
		again bool
		err   error
	}{
		"looked at lately":     {number, nil, false, nil},
		"unseen":               {number, map[string]error{"unseen": errUnseen}, true, nil},
		"unseen, no number":    {nil, map[string]error{"unseen": errUnseen}, false, nil},
		"unseen, unlimited":    {[]model.Limit{{Kind: "data", Value: model.Unlimited}}, map[string]error{"unseen": errUnseen}, false, nil},
		"no job":               {number, map[string]error{"job": down}, false, down},
		"not told":             {number, map[string]error{"unseen": down}, false, down},
		"not said to be seen":  {number, map[string]error{"seen": down}, false, down},
		"the number not moved": {number, map[string]error{"unseen": errUnseen, "time": down}, false, down},
	} {
		f := &fake{rows: slices.Clone(c.rows), fail: c.fail}
		again, err := WatchJob(ctx, f, "data", "data", at, day)
		if again != c.again || !errors.Is(err, c.err) || err == nil != (c.err == nil) {
			t.Errorf("%s: %v, %v", name, again, err)
		}
		if c.again && !f.rows[0].UpdatedAt.Equal(at) {
			t.Errorf("%s: set at %s", name, f.rows[0].UpdatedAt)
		}
	}
}

func TestStartJob(t *testing.T) {
	for step, want := range map[string]bool{"job": false, "none": true} {
		f := &fake{fail: map[string]error{step: down}}
		if mine, err := StartJob(ctx, f, "data", 1, at, at.Add(day)); mine != want || err == nil != want {
			t.Errorf("%s: %v, %v", step, mine, err)
		}
	}
}

// What counts for each kind, and whose place a thing made takes.
func TestKinds(t *testing.T) {
	if n, err := CountAgents(ctx, &fake{}, 3); err != nil || n != 3 {
		t.Errorf("agents: %d, %v", n, err)
	}
	if n, err := CountMachines(ctx, &fake{}, 3); err != nil || n != 6 {
		t.Errorf("machines: %d, %v", n, err)
	}
	if n, err := CountAgentsBy(ctx, &fake{}, []int64{3, 4}); err != nil || !maps.Equal(n, map[int64]int64{3: 3, 4: 4}) {
		t.Errorf("agents of each: %v, %v", n, err)
	}
	if n, err := CountMachinesBy(ctx, &fake{}, []int64{3, 4}); err != nil || !maps.Equal(n, map[int64]int64{3: 6, 4: 8}) {
		t.Errorf("machines of each: %v, %v", n, err)
	}
	if !IsMachine(addon.ObjectMachine) || IsMachine(addon.ObjectWorkspace) {
		t.Error("only a machine takes a machine's place")
	}
}
