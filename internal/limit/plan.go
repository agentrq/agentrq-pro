// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package limit

import (
	"context"
	"slices"
	"sync/atomic"
	"time"

	"gorm.io/gorm"
)

// Agents is the key of the kind that a plan itself says the number of: so many
// for each person, and those bought on top for the organization to share. The
// others are the Limits add-on's, under the plan's id.
const Agents = "agents"

type (
	// Plan is the plan an organization has. The zero Plan is none: the system
	// defaults count.
	Plan struct {
		ID int16
		// Agents are those each person has with it, 0 for as many as the system
		// default says, and Extra those bought on top, which the organization's
		// accounts share.
		Agents, Extra int64
		// Times is how often the plan's number is in Agents: the seats of who is
		// alone in the organization, 0 where it is there once.
		Times int64
		// Seats are how many people may be in the organization, 0 for as many as
		// they want. They are fewer than are paid for once some are to go with
		// the next payment.
		Seats int64
		// SeatsUnknown is whether nobody can say how many they are now, as while
		// they are being changed: whoever is in stays, and nobody joins.
		SeatsUnknown bool
		// Ordered are the seats of an order that may be paid any moment, 0 for
		// none, where there are no Seats yet: nobody joins beyond them.
		Ordered int64
		// Closed is an organization that cannot work until it has seen to its
		// plan, which nobody joins either. It has no Seats, and that is no limit
		// for one that is not closed.
		Closed bool
		// Since is from when on the organization has it.
		Since time.Time
		// KeepsData is an organization whose data is not deleted for its age,
		// as nobody can work in it, or it is not known what it bought.
		KeepsData bool
	}

	// NamedPlan is a plan there is.
	NamedPlan struct {
		ID   int16
		Name string
		// Agents are for each person, 0 for a plan that says no number.
		Agents int64
	}

	// Plans is what an add-on with plans knows of them.
	Plans struct {
		// Of is the plan of the organization that what account makes belongs
		// to, as tx sees it.
		Of func(tx *gorm.DB, account int64) (Plan, error)
		// OfEach is Of for each of accounts, in a few queries for all; nil has
		// them asked for one by one.
		OfEach func(tx *gorm.DB, accounts []int64) (map[int64]Plan, error)
		// Member is whether whoever's account this is buys nothing for its
		// organization, being no admin of it; nil is nobody.
		Member func(tx *gorm.DB, account int64) (bool, error)
		// All are the plans there are, in their order.
		All func(ctx context.Context) ([]NamedPlan, error)
		// Closed are the accounts that cannot work until their organization
		// has seen to its plan; nil closes none.
		Closed func(ctx context.Context) ([]int64, error)
		// Unsubscribed is whether the organization that what account makes
		// belongs to has no plan, running or given to it, while one can be
		// bought, as tx sees it; nil is never.
		Unsubscribed func(tx *gorm.DB, account int64) (bool, error)
	}

	// Values are what a plan allows of each kind, by its key: -1 for no limit.
	// The zero plan is the system defaults.
	Values func(ctx context.Context, plan int16) (map[string]int64, error)
)

var (
	hadPlans func(tx *gorm.DB) (bool, error)

	plans  atomic.Pointer[Plans]
	values atomic.Pointer[Values]
)

// HavePlans has p be asked for plans; with nil there are none. An add-on that
// has them calls it at each start, with nil when it does not run.
func HavePlans(p *Plans) { plans.Store(p) }

// HasPlans is whether an add-on that has plans runs.
func HasPlans() bool { return plans.Load() != nil }

// HadPlans has f say whether any organization has or had a plan, also while the
// add-on with the plans does not run. That add-on calls it in its init.
func HadPlans(f func(tx *gorm.DB) (bool, error)) { hadPlans = f }

// PlansAway is whether organizations have plans that nobody can be asked for
// now, as the add-on that knows them does not run.
func PlansAway(tx *gorm.DB) (bool, error) {
	if plans.Load() != nil || hadPlans == nil {
		return false, nil
	}
	return hadPlans(tx)
}

// PlanOf is the plan that account's organization has.
func PlanOf(tx *gorm.DB, account int64) (Plan, error) {
	if p := plans.Load(); p != nil {
		return p.Of(tx, account)
	}
	return Plan{}, nil
}

// PlansOf is PlanOf of each of accounts.
func PlansOf(tx *gorm.DB, accounts []int64) (map[int64]Plan, error) {
	if p := plans.Load(); p != nil && p.OfEach != nil {
		return p.OfEach(tx, accounts)
	}
	return oneByOne(accounts, func(account int64) (Plan, error) { return PlanOf(tx, account) })
}

// oneByOne is what of says of each of accounts.
func oneByOne[T any](accounts []int64, of func(account int64) (T, error)) (map[int64]T, error) {
	out := make(map[int64]T, len(accounts))
	for _, account := range accounts {
		v, err := of(account)
		if err != nil {
			return nil, err
		}
		out[account] = v
	}
	return out, nil
}

// IsMember is whether whoever's account this is buys nothing for its
// organization.
func IsMember(tx *gorm.DB, account int64) (bool, error) {
	if p := plans.Load(); p != nil && p.Member != nil {
		return p.Member(tx, account)
	}
	return false, nil
}

// Unsubscribed is whether account's organization has no plan while one can be
// bought.
func Unsubscribed(tx *gorm.DB, account int64) (bool, error) {
	if p := plans.Load(); p != nil && p.Unsubscribed != nil {
		return p.Unsubscribed(tx, account)
	}
	return false, nil
}

// AllPlans are the plans there are.
func AllPlans(ctx context.Context) ([]NamedPlan, error) {
	if p := plans.Load(); p != nil {
		return p.All(ctx)
	}
	return nil, nil
}

// ClosedAccounts are the accounts that cannot work for want of a plan.
func ClosedAccounts(ctx context.Context) ([]int64, error) {
	if p := plans.Load(); p != nil && p.Closed != nil {
		return p.Closed(ctx)
	}
	return nil, nil
}

// HaveValues has v be asked what a plan allows; with nil nothing is limited.
func HaveValues(v Values) {
	if v == nil {
		values.Store(nil)
		return
	}
	values.Store(&v)
}

// ValuesOf is what plan allows, nil while nothing is limited.
func ValuesOf(ctx context.Context, plan int16) (map[string]int64, error) {
	if v := values.Load(); v != nil {
		return (*v)(ctx, plan)
	}
	return nil, nil
}

// Count is how many of the kind with that key account's organization has, or
// -1 where no add-on here counts them.
func Count(tx *gorm.DB, key string, account int64) (int64, error) {
	if k, ok := countable(key); ok {
		return k.Count(tx, account)
	}
	return -1, nil
}

// CountEach is Count of each of accounts; one that has none may be left out.
func CountEach(tx *gorm.DB, key string, accounts []int64) (map[int64]int64, error) {
	if k, ok := countable(key); ok && k.CountEach != nil {
		return k.CountEach(tx, accounts)
	}
	return oneByOne(accounts, func(account int64) (int64, error) { return Count(tx, key, account) })
}

// countable is the kind with that key, if there is one that is counted.
func countable(key string) (Kind, bool) {
	all := Kinds()
	i := slices.IndexFunc(all, func(k Kind) bool { return k.Key == key && k.Count != nil })
	if i < 0 {
		return Kind{}, false
	}
	return all[i], true
}

// CountByAccount is how many of the rows that db selects each account has, by
// their user_id: what a CountEach answers.
func CountByAccount(db *gorm.DB) (map[int64]int64, error) {
	var rows []struct{ UserID, N int64 }
	err := db.Select("user_id, COUNT(*) AS n").Group("user_id").Scan(&rows).Error
	out := make(map[int64]int64, len(rows))
	for _, r := range rows {
		out[r.UserID] = r.N
	}
	return out, err
}
