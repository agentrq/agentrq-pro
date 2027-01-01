// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/limits/internal/entity"
	"github.com/agentrq/agentrq-pro/limits/internal/mapper"
	"github.com/agentrq/agentrq-pro/limits/internal/model"
	"github.com/agentrq/agentrq/backend/addon"
)

var (
	ctx  = context.Background()
	down = errors.New("down")
	at   = time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)
)

// The plans there are, and who has which: their accounts have twice, or three
// times, as many of a kind as their id.
var (
	plans = []limit.NamedPlan{{ID: 1, Name: "Free"}, {ID: 2, Name: "Pro", Agents: 10}}
	has   = map[int64]limit.Plan{7: {ID: 2, Agents: 10}, 8: {ID: 1}, 9: {ID: 2, Agents: 10, Extra: 3}}
)

func params(f *fake) Params {
	return Params{Repository: f, NextID: func() int64 { return 5 }, Now: func() time.Time { return at }, Patience: 50 * time.Millisecond,
		Kinds: func() []limit.Kind {
			return []limit.Kind{{Key: "agents", Label: "Active agent connections"}, {Key: "machines", Label: "Machines"}, {Key: "data", Least: 1, Deletes: true}}
		},
		Plans:     func(context.Context) ([]limit.NamedPlan, error) { return plans, f.fail["plans"] },
		PlansAway: func(context.Context) (bool, error) { return f.away, f.fail["away"] },
		PlansOf:   plansOf(func(id int64) (limit.Plan, error) { return has[id], f.fail["plan"] }),
		Count: func(_ context.Context, key string, ids []int64) (map[int64]int64, error) {
			return each(ids, func(id int64) (int64, error) {
				if key == "agents" {
					return 2 * id, f.fail["count"]
				}
				return id, f.fail["count"]
			})
		},
	}
}

// plansOf is a Params.PlansOf with the plan that of says for each account.
func plansOf(of func(id int64) (limit.Plan, error)) func(context.Context, []int64) (map[int64]limit.Plan, error) {
	return func(_ context.Context, ids []int64) (map[int64]limit.Plan, error) { return each(ids, of) }
}

func newOn(f *fake) Controller { return New(params(f)) }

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
	agents, machines := entity.Kind{Key: "agents", Label: "Active agent connections"}, entity.Kind{Key: "machines", Label: "Machines"}
	want := entity.Limits{Set: []entity.Limit{{Kind: agents, Value: 3}, {Kind: machines, Value: entity.Unlimited}}, Kinds: []entity.Kind{agents, machines, {Key: "data", Least: 1, Deletes: true}},
		Plans: []entity.Plan{{ID: 1, Name: "Free"}, {ID: 2, Name: "Pro", Agents: 10}}}
	if got, err := newOn(f).Limits(ctx); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("the limits are %+v, %v", got, err)
	}
	f.away, want.PlansAway = true, true
	if got, err := newOn(f).Limits(ctx); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("without the plans they are %+v, %v", got, err)
	}
	f.fail = map[string]error{"away": down}
	if _, err := newOn(f).Limits(ctx); !errors.Is(err, down) {
		t.Errorf("not known whether there are plans: %v", err)
	}
	f.err, f.fail = down, nil
	if _, err := newOn(f).Limits(ctx); !errors.Is(err, down) {
		t.Errorf("not read: %v", err)
	}
	if _, err := newOn(&fake{fail: map[string]error{"plans": down}}).Limits(ctx); !errors.Is(err, down) {
		t.Errorf("the plans are not read: %v", err)
	}
}

// A plan's own limits are told apart from the system's that it follows, and its
// agents are not among them.
func TestPlanLimits(t *testing.T) {
	f := &fake{rows: []model.Limit{{Kind: "machines", Value: 3}, {Plan: 1, Kind: "machines", Value: model.Default}, {Plan: 2, Kind: "machines", Value: 7}, {Plan: 2, Kind: "data", Value: 30, UpdatedAt: at}}}
	machines, data := entity.Kind{Key: "machines", Label: "Machines"}, entity.Kind{Key: "data", Least: 1, Deletes: true}
	own := []entity.Limit{{Kind: machines, Value: 7}, {Kind: data, Value: 30, DeletesFrom: at.Add(day)}}
	for plan, want := range map[int16]entity.Limits{1: {Kinds: []entity.Kind{machines, data}}, 2: {Set: own, Kinds: []entity.Kind{machines, data}}} {
		if got, err := newOn(f).PlanLimits(ctx, plan); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("plan %d: %+v, %v", plan, got, err)
		}
	}
	if got, err := newOn(f).Limits(ctx); err != nil || got.Plans[0].Set != nil || !reflect.DeepEqual(got.Plans[1].Set, own) || len(got.Set) != 1 {
		t.Errorf("beside the system's: %+v, %v", got, err)
	}
	for plan, want := range map[int16]map[string]int64{0: {"agents": -1, "machines": 3, "data": -1}, 1: {"agents": -1, "machines": 3, "data": -1}, 2: {"agents": -1, "machines": 7, "data": 30}} {
		if got, err := newOn(f).Allowed(ctx, plan); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("plan %d allows %v, %v", plan, got, err)
		}
	}
	if _, err := newOn(f).PlanLimits(ctx, 3); err != ErrNoPlan {
		t.Errorf("no such plan: %v", err)
	}
	f.err = down
	_, own2 := newOn(f).PlanLimits(ctx, 2)
	_, all := newOn(f).Allowed(ctx, 2)
	if !errors.Is(own2, down) || !errors.Is(all, down) {
		t.Errorf("not read: %v, %v", own2, all)
	}
}

func TestSavePlan(t *testing.T) {
	ptr := func(v entity.Value) *entity.Value { return &v }
	for name, c := range map[string]struct {
		plan   int16
		change entity.Change
		had    []model.Limit
		value  int64 // stored, -9 for nothing
		line   string
		err    error
	}{
		"a first one":           {2, entity.Change{Kind: "machines", Value: 4, Was: ptr(entity.Default)}, []model.Limit{{Kind: "machines", Value: 9}}, 4, `"plan":2,"limit":"machines","before":"__DEFAULT__","after":"4"`, nil},
		"unlimited":             {2, entity.Change{Kind: "machines", Value: entity.Unlimited, Was: ptr(4)}, []model.Limit{{Plan: 2, Kind: "machines", Value: 4}}, model.Unlimited, `"action":"admin.limit.save"`, nil},
		"back to the system's":  {2, entity.Change{Kind: "data", Value: entity.Default, Was: ptr(4)}, []model.Limit{{Plan: 2, Kind: "data", Value: 4}}, model.Default, `"before":"4","after":"__DEFAULT__"`, nil},
		"it follows it already": {2, entity.Change{Kind: "data", Value: entity.Default}, nil, -9, "", nil},
		"follows it again":      {2, entity.Change{Kind: "data", Value: entity.Default}, []model.Limit{{Plan: 2, Kind: "data", Value: model.Default}}, -9, "", nil},
		"unlimited already":     {2, entity.Change{Kind: "data", Value: entity.Unlimited}, []model.Limit{{Plan: 2, Kind: "data", Value: model.Unlimited}}, -9, "", nil},
		"over another":          {2, entity.Change{Kind: "machines", Value: 4, Was: ptr(entity.Default)}, []model.Limit{{Plan: 2, Kind: "machines", Value: 5}}, -9, "", ChangedError{Kinds: []string{"machines"}}},
		"its agents":            {2, entity.Change{Kind: "agents", Value: 4}, nil, -9, "", ErrPlansAgents},
		"too few":               {2, entity.Change{Kind: "data"}, nil, -9, "", ErrLeast},
		"no value":              {2, entity.Change{Kind: "data", Value: entity.Unknown}, nil, -9, "", ErrValue},
		"no plan":               {3, entity.Change{Kind: "data", Value: 3}, nil, -9, "", ErrNoPlan},
	} {
		f := &fake{rows: c.had}
		var err error
		line := logged(t, func() { err = newOn(f).SavePlan(ctx, c.plan, c.change) })
		if !reflect.DeepEqual(err, c.err) || !strings.Contains(line, c.line) || c.line == "" && line != "" {
			t.Errorf("%s: %v, logged %q", name, err, line)
		}
		if stored := len(f.written) == 1 && f.written[0].Plan == 2 && f.written[0].Value == c.value; stored != (c.value != -9) || len(f.deleted) > 0 {
			t.Errorf("%s: stored %+v, deleted %v", name, f.written, f.deleted)
		}
	}
	unknown := entity.Default
	if err := newOn(&fake{}).Save(ctx, entity.Change{Kind: "agents", Value: 3, Was: &unknown}); err != ErrValue {
		t.Errorf("the system default over itself: %v", err)
	}
}

// How many are on a plan, and who would have more than allowed.
func TestImpact(t *testing.T) {
	rows := []model.Limit{{Kind: "agents", Value: 15}, {Kind: "machines", Value: 8}, {Plan: 2, Kind: "machines", Value: 20}}
	all := []int64{7, 8, 9}
	for name, c := range map[string]struct {
		values map[string]entity.Value
		fail   map[string]error
		want   entity.Impact
		err    error
	}{
		"fewer agents":                     {map[string]entity.Value{"agents": 6}, nil, entity.Impact{Organizations: 2, Over: map[string]int64{"agents": 2}, All: true}, nil},
		"fewer, but bought on top":         {map[string]entity.Value{"agents": 15}, nil, entity.Impact{Organizations: 2, Over: map[string]int64{}, All: true}, nil},
		"more than bought on top":          {map[string]entity.Value{"agents": 14}, nil, entity.Impact{Organizations: 2, Over: map[string]int64{"agents": 1}, All: true}, nil},
		"both, for one who has more":       {map[string]entity.Value{"agents": 14, "machines": 8}, nil, entity.Impact{Organizations: 2, Over: map[string]int64{"agents": 1, "machines": 1}, All: true}, nil},
		"the system's":                     {map[string]entity.Value{"machines": entity.Default}, nil, entity.Impact{Organizations: 2, Over: map[string]int64{"machines": 1}, All: true}, nil},
		"unlimited":                        {map[string]entity.Value{"machines": entity.Unlimited}, map[string]error{"count": down}, entity.Impact{Organizations: 2, Over: map[string]int64{}, All: true}, nil},
		"nothing":                          {nil, nil, entity.Impact{Organizations: 2, Over: map[string]int64{}, All: true}, nil},
		"days":                             {map[string]entity.Value{"data": 3}, nil, entity.Impact{Over: map[string]int64{}}, ErrNoKind},
		"nothing there is":                 {map[string]entity.Value{"things": 3}, nil, entity.Impact{Over: map[string]int64{}}, ErrNoKind},
		"no number":                        {map[string]entity.Value{"machines": entity.Unknown}, nil, entity.Impact{Over: map[string]int64{}}, ErrValue},
		"agents without end":               {map[string]entity.Value{"agents": entity.Unlimited}, nil, entity.Impact{Over: map[string]int64{}}, ErrValue},
		"not counted":                      {map[string]entity.Value{"machines": 3}, map[string]error{"count": down}, entity.Impact{Organizations: 2, Over: map[string]int64{}}, down},
		"it is not known who has it":       {nil, map[string]error{"plan": down}, entity.Impact{Over: map[string]int64{}}, down},
		"the organizations cannot be read": {nil, map[string]error{"accounts": down}, entity.Impact{Over: map[string]int64{}}, down},
		"it is not known whose it is":      {nil, map[string]error{"memberships": down}, entity.Impact{Over: map[string]int64{}}, down},
		"the plans cannot be read":         {nil, map[string]error{"plans": down}, entity.Impact{Over: map[string]int64{}}, down},
	} {
		if got, err := newOn(&fake{rows: rows, organizations: all, fail: c.fail}).Impact(ctx, 2, c.values); !errors.Is(err, c.err) || err == nil != (c.err == nil) || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, %v, want %+v", name, got, err, c.want)
		}
	}
	if _, err := newOn(&fake{err: down}).Impact(ctx, 2, nil); !errors.Is(err, down) {
		t.Errorf("the limits cannot be read: %v", err)
	}
	// One organization of two people: it is one, and they share what was
	// bought on top. A frozen account runs nothing.
	bought := params(&fake{rows: rows, organizations: []int64{7, 9}, of: map[int64]int64{9: 7}, frozen: []int64{6}})
	bought.PlansOf = plansOf(func(int64) (limit.Plan, error) { return limit.Plan{ID: 2, Agents: 10, Extra: 5}, nil })
	for agents, want := range map[entity.Value]map[string]int64{14: {}, 13: {"agents": 1}} {
		got, err := New(bought).Impact(ctx, 2, map[string]entity.Value{"agents": agents})
		if err != nil || got.Organizations != 1 || !reflect.DeepEqual(got.Over, want) {
			t.Errorf("at %d: %+v, %v", agents, got, err)
		}
	}
	// Who is alone with three seats has the number three times, as it would
	// be then too.
	alone := params(&fake{rows: rows, organizations: []int64{7}})
	alone.PlansOf = plansOf(func(int64) (limit.Plan, error) { return limit.Plan{ID: 2, Agents: 30, Times: 3}, nil })
	for agents, want := range map[entity.Value]map[string]int64{5: {}, 4: {"agents": 1}} {
		got, err := New(alone).Impact(ctx, 2, map[string]entity.Value{"agents": agents})
		if err != nil || !reflect.DeepEqual(got.Over, want) {
			t.Errorf("14 agents, three times %d: %+v, %v", agents, got, err)
		}
	}
	// Nobody on a page has the plan: nothing more is asked about it.
	if got, err := newOn(&fake{rows: rows, organizations: []int64{8}, fail: map[string]error{"memberships": down}}).Impact(ctx, 2, nil); err != nil || got.Organizations != 0 || !got.All {
		t.Errorf("nobody has it: %+v, %v", got, err)
	}
	// Or only accounts of people who are out of their organization.
	out := params(&fake{rows: rows, frozen: []int64{7}})
	if got, err := New(out).Impact(ctx, 2, map[string]entity.Value{"machines": 0}); err != nil || got.Organizations != 0 || len(got.Over) != 0 || !got.All {
		t.Errorf("all are frozen: %+v, %v", got, err)
	}
	// Agents where the plan says no number any more are the system's.
	p := params(&fake{rows: rows, organizations: []int64{7}})
	if got, err := New(p).Impact(ctx, 2, map[string]entity.Value{"agents": 0}); err != nil || got.Over["agents"] != 0 || got.Organizations != 1 {
		t.Errorf("14 agents, 15 by the system: %+v, %v", got, err)
	}
	// Who waits too long is told what was counted by then.
	var why error
	p.Count = func(ctx context.Context, _ string, _ []int64) (map[int64]int64, error) {
		<-ctx.Done()
		why = context.Cause(ctx)
		return nil, errors.New("canceling statement due to user request")
	}
	if got, err := New(p).Impact(ctx, 2, map[string]entity.Value{"machines": 1}); err != nil || got.All || got.Organizations != 1 || !errors.Is(why, planned()) {
		t.Errorf("slow: %+v, %v, stopped by %v", got, err, why)
	}
}

// planned is why a context ends whose limit was planned, so that the query it
// stops is not reported as a fault.
func planned() error {
	ctx, cancel := addon.Budget(ctx, 0)
	defer cancel()
	return context.Cause(ctx)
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
	// stored is the row that is written, none for a removal of what is not
	// there.
	for _, c := range []struct {
		change entity.Change
		stored model.Limit
		there  int64 // the value there before, if any
		err    error
	}{
		{change: entity.Change{Kind: "agents"}, stored: row("agents", 0)},
		{change: entity.Change{Kind: "agents", Value: entity.MaxValue, Was: ptr(entity.Unlimited)}, stored: row("agents", 1_000_000)},
		{change: entity.Change{Kind: "machines", Value: entity.Unlimited}, there: 7},
		{change: entity.Change{Kind: "agents", Value: entity.MaxValue + 1}, err: ErrValue},
		{change: entity.Change{Kind: "agents", Value: entity.Unknown}, err: ErrValue},
		{change: entity.Change{Kind: "agents", Value: 1, Was: ptr(entity.Unknown)}, err: ErrValue},
		{change: entity.Change{Kind: "agents", Value: entity.Default}, err: ErrDefault},
		{change: entity.Change{Kind: "nothing", Value: 3}, err: ErrNoKind},
		{change: entity.Change{Kind: "data"}, err: ErrLeast},
		{change: entity.Change{Kind: "data", Value: 1}, stored: row("data", 1)},
		{change: entity.Change{Kind: "data", Value: entity.Unlimited}, there: 7},
	} {
		f, before := &fake{}, "unlimited"
		if c.there > 0 {
			f.rows, before = []model.Limit{{Kind: c.change.Kind, Value: c.there}}, "7"
		}
		var err error
		line := logged(t, func() { err = newOn(f).Save(ctx, c.change) })
		if !errors.Is(err, c.err) {
			t.Errorf("%+v: %v, want %v", c.change, err, c.err)
		}
		if c.err != nil {
			if len(f.written)+len(f.deleted) != 0 || line != "" {
				t.Errorf("%+v saved %+v and logged %q", c.change, f.written, line)
			}
			continue
		}
		if c.there > 0 {
			if !slices.Equal(f.deleted, []string{c.change.Kind}) || f.written != nil {
				t.Errorf("%+v removed %v and saved %+v", c.change, f.deleted, f.written)
			}
		} else if !reflect.DeepEqual(f.written, []model.Limit{c.stored}) {
			t.Errorf("saved %+v, want %+v", f.written, c.stored)
		}
		action, after := "admin.limit.save", mapper.ValueToView(c.change.Value)
		if c.change.Value == entity.Unlimited {
			action = "admin.limit.delete"
		}
		if !strings.Contains(line, `"action":"`+action+`"`) || !strings.Contains(line, `"limit":"`+c.change.Kind+`","before":"`+before+`","after":"`+after+`"`) {
			t.Errorf("%+v is logged as %q", c.change, line)
		}
	}
}

// Several are saved as one, and only what was written is in the audit trail.
func TestSaveSeveral(t *testing.T) {
	both := []entity.Change{{Kind: "agents", Value: 2}, {Kind: "machines", Value: 3}}
	// The agents' value is there already, the machines' is another.
	one := func() []model.Limit { return []model.Limit{{Kind: "agents", Value: 2}, {Kind: "machines", Value: 4}} }
	since := entity.Value(9)
	for name, c := range map[string]struct {
		changes []entity.Change
		f       fake
		err     error
		lines   int
	}{
		"one written":           {both, fake{rows: one()}, nil, 1},
		"a change since":        {[]entity.Change{{Kind: "agents", Value: 3, Was: &since}, both[1]}, fake{rows: one()}, ChangedError{Kinds: []string{"agents"}}, 0},
		"not saved":             {both, fake{fail: map[string]error{"hold": down}}, down, 0},
		"one of them cannot be": {[]entity.Change{both[0], {Kind: "nothing"}}, fake{rows: one()}, ErrNoKind, 0},
		"the same limit twice":  {[]entity.Change{both[0], both[0]}, fake{rows: one()}, ErrTwice, 0},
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
