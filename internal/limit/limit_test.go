// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package limit

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/agentrq/agentrq-pro/internal/columns/columnstest"
	"github.com/agentrq/agentrq/backend/addon"
)

func none(*gorm.DB, int64) (int64, error) { return 0, nil }

// only has the registry hold kinds alone, and nothing keep the limits, while
// the test runs.
func only(t *testing.T, all ...Kind) {
	t.Helper()
	before, kept := kinds, keeper.Load()
	kinds = nil
	Keep(nil)
	t.Cleanup(func() { kinds = before; keeper.Store(kept) })
	for _, k := range all {
		Register(k)
	}
}

func TestRegister(t *testing.T) {
	at := Category{"All", "All there is."}
	things := Kind{Key: "things", Label: "Things", Help: "Every thing.", Free: "Drop", Category: at, Order: 20, Count: none}
	only(t, things, Kind{Key: "others", Label: "Others", Help: "The others.", Category: at, Order: 10, Least: 1, Deletes: true})
	if all := Kinds(); len(all) != 2 || all[0].Key != "others" || all[1].Key != "things" {
		t.Errorf("the kinds are %+v, want them in their order", all)
	}
	for name, k := range map[string]Kind{
		"no key": {Label: "More", Help: "More.", Free: "Drop", Category: at, Count: none}, "no label": {Key: "more", Help: "More.", Free: "Drop", Category: at, Count: none},
		"no help": {Key: "more", Label: "More", Free: "Drop", Category: at, Count: none}, "no advice": {Key: "more", Label: "More", Help: "More.", Category: at, Count: none},
		"no category": {Key: "more", Label: "More", Help: "More.", Free: "Drop", Category: Category{Help: "More."}, Count: none}, "a category without its line": {Key: "more", Label: "More", Help: "More.", Free: "Drop", Category: Category{Title: "More"}, Count: none},
		"no count": {Key: "more", Label: "More", Help: "More.", Free: "Drop", Category: at}, "there already": things,
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: registered", name)
				}
			}()
			Register(k)
		}()
	}
	if len(Kinds()) != 2 {
		t.Errorf("a refused kind was registered: %+v", Kinds())
	}
}

func TestTake(t *testing.T) {
	only(t)
	things := Kind{Key: "things", Label: "Active things", Free: "Drop"}
	if err := Take(nil, 7, things); err != nil {
		t.Errorf("with nothing that keeps the limits: %v", err)
	}
	tx, down := &gorm.DB{}, errors.New("down")
	places, over := int64(3), int64(1)
	var failing error
	Keep(func(in *gorm.DB, account int64, others []int64, k Kind) (int64, int64, error) {
		if in != tx || account != 7 || k.Key != "things" || !slices.Equal(others, []int64{8, 9}) {
			t.Errorf("asked for %d, %v, %s, or not in the transaction", account, others, k.Key)
		}
		return places, over, failing
	})
	var refusal *addon.Refusal
	err := Take(tx, 7, things, 8, 9)
	if !errors.As(err, &refusal) || refusal.Status != http.StatusForbidden ||
		refusal.Message != "You have reached your limit of active things (3). Drop one first, or ask the admin of this server for more." {
		t.Errorf("with no place left: %v", err)
	}
	// How many have to go is said as it is, and what else may help.
	over, things.Note, things.Else = 6, "Those of others count too.", "leave"
	if err := Take(tx, 7, things, 8, 9); err == nil || err.Error() != "You have reached your limit of active things (3). Those of others count too. Drop 6 first, leave, or ask the admin of this server for more." {
		t.Errorf("far over the limit: %v", err)
	}
	// Where the limit is zero, nothing else helps.
	places = 0
	if err := Take(tx, 7, things, 8, 9); err == nil || err.Error() != "You have reached your limit of active things (0). Those of others count too. Drop 6 first, or ask the admin of this server for more." {
		t.Errorf("a limit of zero: %v", err)
	}
	places, over = 3, 0
	if err := Take(tx, 7, things, 8, 9); err != nil {
		t.Errorf("with a place: %v", err)
	}
	failing = down
	if err := Take(tx, 7, things, 8, 9); !errors.Is(err, down) || errors.As(err, &refusal) {
		t.Errorf("not known: %v", err)
	}
	failing = fmt.Errorf("%w: %w", ErrMeanwhile, down)
	if err := Take(tx, 7, things, 8, 9); !errors.As(err, &refusal) || refusal.Status != http.StatusConflict || refusal.Message != "Something else was being added to your organization at the same moment. Please try again." {
		t.Errorf("another took one meanwhile: %v", err)
	}
	// A job runs again, so it is told that, and not refused.
	if _, no, err := Short(tx, 7, things, 0, 8, 9); !errors.Is(err, ErrMeanwhile) || no != nil {
		t.Errorf("a job when another took one meanwhile: %v, %v", no, err)
	}
	if ErrMeanwhile.Error() != "somebody else took a place meanwhile" {
		t.Errorf("the error reads %q", ErrMeanwhile)
	}
}

// What would not fit is said beforehand, by how many there would be.
func TestShort(t *testing.T) {
	only(t)
	have := int64(2)
	down := errors.New("down")
	var failing error
	things := Kind{Key: "things", Label: "Things", Free: "Drop", Count: func(*gorm.DB, int64) (int64, error) { return have, failing }}
	if n, no, err := Short(nil, 7, things, 9); n != 0 || no != nil || err != nil {
		t.Errorf("with nothing that keeps the limits: %d, %v, %v", n, no, err)
	}
	Keep(func(tx *gorm.DB, account int64, _ []int64, k Kind) (int64, int64, error) {
		n, err := k.Count(tx, account)
		return 3, max(n-3, 0), err
	})
	if n, no, err := Short(nil, 7, things, 1); n != 0 || no != nil || err != nil {
		t.Errorf("one that fits: %d, %v, %v", n, no, err)
	}
	n, no, err := Short(nil, 7, things, 4)
	if n != 3 || err != nil || no == nil || no.Message != "You have reached your limit of things (3). Drop 3 first, or ask the admin of this server for more." {
		t.Errorf("three that do not: %d, %v, %v", n, no, err)
	}
	failing = down
	if _, _, err := Short(nil, 7, things, 4); !errors.Is(err, down) {
		t.Errorf("not known: %v", err)
	}
}

// What the add-on with plans says is passed on, and without one nobody has any.
func TestPlans(t *testing.T) {
	t.Cleanup(func() { HavePlans(nil); HaveValues(nil); HadPlans(nil) })
	if p, err := PlanOf(nil, 7); err != nil || p != (Plan{}) {
		t.Errorf("without plans: %+v, %v", p, err)
	}
	if all, err := AllPlans(t.Context()); err != nil || all != nil {
		t.Errorf("without plans: %v, %v", all, err)
	}
	if ids, err := ClosedAccounts(t.Context()); err != nil || ids != nil {
		t.Errorf("without plans, closed: %v, %v", ids, err)
	}
	if v, err := ValuesOf(t.Context(), 2); err != nil || v != nil {
		t.Errorf("without limits: %v, %v", v, err)
	}
	tx, down := &gorm.DB{}, errors.New("down")
	if away, err := PlansAway(tx); away || err != nil {
		t.Errorf("without the add-on: %v, %v", away, err)
	}
	HadPlans(func(in *gorm.DB) (bool, error) { return in == tx, down })
	if away, err := PlansAway(tx); !away || err != down {
		t.Errorf("while it does not run: %v, %v", away, err)
	}
	HavePlans(&Plans{
		Of: func(in *gorm.DB, account int64) (Plan, error) {
			return Plan{ID: 2, Agents: account, Extra: 3}, nil
		},
		All: func(context.Context) ([]NamedPlan, error) { return []NamedPlan{{ID: 2, Name: "Pro"}}, nil },
	})
	if ids, err := ClosedAccounts(t.Context()); err != nil || ids != nil {
		t.Errorf("plans that close none: %v, %v", ids, err)
	}
	plans.Load().Closed = func(context.Context) ([]int64, error) { return []int64{7}, down }
	if ids, err := ClosedAccounts(t.Context()); err != down || !slices.Equal(ids, []int64{7}) {
		t.Errorf("closed: %v, %v", ids, err)
	}
	HaveValues(func(_ context.Context, plan int16) (map[string]int64, error) {
		return map[string]int64{"data": int64(plan)}, nil
	})
	if away, err := PlansAway(tx); away || err != nil {
		t.Errorf("while it runs: %v, %v", away, err)
	}
	if p, err := PlanOf(tx, 7); err != nil || p != (Plan{ID: 2, Agents: 7, Extra: 3}) {
		t.Errorf("the plan is %+v, %v", p, err)
	}
	if all, err := AllPlans(t.Context()); err != nil || len(all) != 1 || all[0].Name != "Pro" {
		t.Errorf("the plans are %v, %v", all, err)
	}
	if v, err := ValuesOf(t.Context(), 2); err != nil || v["data"] != 2 {
		t.Errorf("it allows %v, %v", v, err)
	}
}

// Without plans, or ones that do not say, nobody is without a subscription.
func TestUnsubscribed(t *testing.T) {
	t.Cleanup(func() { HavePlans(nil) })
	for what, c := range map[string]struct {
		plans *Plans
		want  bool
	}{
		"no plans":     {nil, false},
		"never asked":  {&Plans{}, false},
		"what is said": {&Plans{Unsubscribed: func(_ *gorm.DB, account int64) (bool, error) { return account == 7, nil }}, true},
	} {
		HavePlans(c.plans)
		if got, err := Unsubscribed(nil, 7); err != nil || got != c.want {
			t.Errorf("%s: %v, %v", what, got, err)
		}
	}
}

// Who has a plan is told where to get another, and a plan that is not known is
// no refusal.
func TestTakeWithAPlan(t *testing.T) {
	only(t)
	t.Cleanup(func() { HavePlans(nil) })
	down := errors.New("down")
	var failing error
	if HavePlans(nil); HasPlans() {
		t.Error("there are plans with nobody to ask")
	}
	HavePlans(&Plans{Of: func(*gorm.DB, int64) (Plan, error) { return Plan{ID: 2}, failing }})
	if !HasPlans() {
		t.Error("there are no plans")
	}
	Keep(func(*gorm.DB, int64, []int64, Kind) (int64, int64, error) { return 3, 1, nil })
	things := Kind{Key: "things", Label: "Things", Free: "Drop"}
	if err := Take(nil, 7, things); err == nil || err.Error() != "You have reached your limit of things (3). Drop one first, or get more under Settings, Billing." {
		t.Errorf("refused with %v", err)
	}
	// Who is no admin has no Billing to go to.
	var lost error
	HavePlans(&Plans{Of: func(*gorm.DB, int64) (Plan, error) { return Plan{ID: 2, Extra: 2}, failing }, Member: func(_ *gorm.DB, account int64) (bool, error) { return account == 7, lost }})
	if err := Take(nil, 7, things); err == nil || err.Error() != "You have reached your limit of things (3). Drop one first, or ask an admin of your organization for more." {
		t.Errorf("a member: %v", err)
	}
	// Agents that were bought are the organization's, and it is not said who
	// has them. Another kind has none.
	agents := Kind{Key: Agents, Label: "Active agent connections", Free: "Stop"}
	if err := Take(nil, 8, agents); err == nil || err.Error() != "You have reached your limit of active agent connections (3). No additional agent connection is free. Stop one first, or get more under Settings, Billing." {
		t.Errorf("with agents bought: %v", err)
	}
	lost = down
	if err := Take(nil, 7, things); !errors.Is(err, down) || errors.As(err, new(*addon.Refusal)) {
		t.Errorf("not known who it is: %v", err)
	}
	failing = down
	var refusal *addon.Refusal
	if err := Take(nil, 7, things); !errors.Is(err, down) || errors.As(err, &refusal) {
		t.Errorf("not known: %v", err)
	}
}

func TestCount(t *testing.T) {
	at := Category{"All", "All there is."}
	only(t, Kind{Key: "things", Label: "Things", Help: "All.", Free: "Drop", Category: at, Count: func(_ *gorm.DB, account int64) (int64, error) { return account, nil }},
		Kind{Key: "data", Label: "Data", Help: "All.", Category: at, Deletes: true})
	if n, err := Count(nil, "things", 7); err != nil || n != 7 {
		t.Errorf("counted %d, %v", n, err)
	}
	for _, key := range []string{"data", "nothing"} {
		if n, err := Count(nil, key, 7); err != nil || n != -1 {
			t.Errorf("counted %d of %s, %v", n, key, err)
		}
	}
}

// Of several accounts: as an add-on answers for all at once, or one by one
// where it does not.
func TestOfEach(t *testing.T) {
	t.Cleanup(func() { HavePlans(nil) })
	down, asked := errors.New("down"), 0
	all := []int64{7, 8}
	if p, err := PlansOf(nil, all); err != nil || !maps.Equal(p, map[int64]Plan{7: {}, 8: {}}) {
		t.Errorf("without plans: %v, %v", p, err)
	}
	HavePlans(&Plans{Of: func(_ *gorm.DB, account int64) (Plan, error) {
		asked++
		if account == 9 {
			return Plan{}, down
		}
		return Plan{ID: 2, Agents: account}, nil
	}})
	want := map[int64]Plan{7: {ID: 2, Agents: 7}, 8: {ID: 2, Agents: 8}}
	if p, err := PlansOf(nil, all); err != nil || !maps.Equal(p, want) || asked != 2 {
		t.Errorf("one by one: %v, %v, asked %d times", p, err, asked)
	}
	if _, err := PlansOf(nil, []int64{9}); err != down {
		t.Errorf("one that cannot be read: %v", err)
	}
	plans.Load().OfEach = func(_ *gorm.DB, accounts []int64) (map[int64]Plan, error) { return want, nil }
	if p, err := PlansOf(nil, all); err != nil || !maps.Equal(p, want) || asked != 3 {
		t.Errorf("all at once: %v, %v, asked %d times", p, err, asked)
	}

	at := Category{"All", "All there is."}
	one := func(_ *gorm.DB, account int64) (int64, error) { return account, nil }
	only(t, Kind{Key: "things", Label: "Things", Help: "All.", Free: "Drop", Category: at, Count: one},
		Kind{Key: "rows", Label: "Rows", Help: "All.", Free: "Drop", Category: at, Count: one, CountEach: func(*gorm.DB, []int64) (map[int64]int64, error) { return map[int64]int64{8: 1}, nil }})
	for key, want := range map[string]map[int64]int64{"things": {7: 7, 8: 8}, "rows": {8: 1}, "nothing": {7: -1, 8: -1}} {
		if n, err := CountEach(nil, key, all); err != nil || !maps.Equal(n, want) {
			t.Errorf("counted %v of %s, %v", n, key, err)
		}
	}
}

func TestCountByAccount(t *testing.T) {
	db, err := columnstest.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := CountByAccount(db.Table("things")); err == nil {
		t.Error("counted without a table")
	}
	if err := errors.Join(db.Exec("CREATE TABLE things (user_id INTEGER)").Error, db.Exec("INSERT INTO things VALUES (7), (7), (8), (9)").Error); err != nil {
		t.Fatal(err)
	}
	if n, err := CountByAccount(db.Table("things").Where("user_id < 9")); err != nil || !maps.Equal(n, map[int64]int64{7: 2, 8: 1}) {
		t.Errorf("counted %v, %v", n, err)
	}
}

func TestExpiring(t *testing.T) {
	if ctx := t.Context(); IsExpiring(ctx) || !IsExpiring(Expiring(ctx)) {
		t.Error("what expires is not told from what a person deletes")
	}
}
