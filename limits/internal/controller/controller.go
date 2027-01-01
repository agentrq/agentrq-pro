// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package controller decides what the limits add-on does: what an admin can
// do, who gets a place, and which old tasks go.
package controller

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/limits/internal/entity"
	"github.com/agentrq/agentrq-pro/limits/internal/mapper"
	"github.com/agentrq/agentrq-pro/limits/internal/model"
	"github.com/agentrq/agentrq-pro/limits/internal/repository"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/audit"
)

type err string

func (e err) Error() string { return string(e) }

// The errors are texts for the admin.
const (
	// ErrNoKind is a kind nothing here has.
	ErrNoKind err = "There is no such limit."
	// ErrValue is a value a limit cannot have.
	ErrValue err = "A limit is a whole number from 0 to 1000000, or unlimited."
	// ErrLeast is 0 for a limit that cannot be 0.
	ErrLeast err = "This limit is a whole number from 1 to 1000000, or unlimited."
	// ErrDefault is a system default that would follow itself.
	ErrDefault err = "__DEFAULT__ stands for the system default, so the system default itself must be a number or unlimited."
	// ErrNoPlan is a plan there is not.
	ErrNoPlan err = "There is no such plan."
	// ErrPlansAgents is a plan's number of agents, which is its own.
	ErrPlansAgents err = "How many agent connections a plan has is set with the plan."
	// ErrTwice is one kind set twice at once.
	ErrTwice err = "A limit is there twice in the request."
)

// ChangedError is a save over values that someone has changed since they were
// read: nothing of it is stored.
type ChangedError struct {
	// Kinds are those that changed.
	Kinds []string
}

func (ChangedError) Error() string {
	return "Changed by someone else: reload to see it. Nothing was saved."
}

const (
	// AuditLimitSave is the audit line of a limit set.
	AuditLimitSave audit.Action = "admin.limit.save"
	// AuditLimitDelete is that of a system default removed.
	AuditLimitDelete audit.Action = "admin.limit.delete"
)

type (
	// Controller keeps the system defaults, and the limits of the plans, which
	// are another add-on's.
	Controller interface {
		// Limits are the system defaults that are set, the plans with theirs,
		// and every kind there is, each in the kinds' Order.
		Limits(ctx context.Context) (entity.Limits, error)
		// PlanLimits are one plan's, with the kinds it can have. ErrNoPlan for
		// one there is not.
		PlanLimits(ctx context.Context, plan int16) (entity.Limits, error)
		// Save sets system defaults, all of them or none: ErrNoKind, ErrValue,
		// ErrLeast, ErrDefault or ErrTwice for what cannot be, and a ChangedError for a
		// change over a value that is another by now. Each counts from the
		// next thing made; what there is already stays.
		Save(ctx context.Context, changes ...entity.Change) error
		// Allowed is what plan allows of each kind, the system's where it says
		// nothing itself: entity.Unlimited for no limit.
		Allowed(ctx context.Context, plan int16) (map[string]int64, error)
		// SavePlan is Save for one plan's limits. They count for everybody who
		// has it.
		SavePlan(ctx context.Context, plan int16, changes ...entity.Change) error
		// Impact is what values, by their kinds, would mean for who has the
		// plan, the agents for each person among them. It counts as long as an
		// admin waits for it, and changes nothing.
		Impact(ctx context.Context, plan int16, values map[string]entity.Value) (entity.Impact, error)
	}

	// Params are what New makes a Controller from.
	Params struct {
		Repository repository.Repository
		// Kinds are those that can have a limit.
		Kinds func() []limit.Kind
		// NextID is the server's, as addon.Host has it, and Now the time.
		NextID func() int64
		Now    func() time.Time
		// Plans are those there are, which are another add-on's, and PlanOf
		// that of the organization that what an account makes belongs to.
		Plans  func(ctx context.Context) ([]limit.NamedPlan, error)
		PlanOf func(ctx context.Context, account int64) (limit.Plan, error)
		// PlansAway is whether organizations have plans that nobody can be
		// asked for now. No finished task is deleted then.
		PlansAway func(ctx context.Context) (bool, error)
		// Count is how many of the kind with a key that account has.
		Count func(ctx context.Context, key string, account int64) (int64, error)
		// Patience is how long an admin waits for a count.
		Patience time.Duration
	}

	controller struct{ Params }
)

// New is a Controller on p.
func New(p Params) Controller { return &controller{p} }

func (c *controller) Limits(ctx context.Context) (entity.Limits, error) {
	rows, err := c.Repository.ListLimits(ctx)
	if err != nil {
		return entity.Limits{}, err
	}
	plans, err := c.Plans(ctx)
	if err != nil {
		return entity.Limits{}, err
	}
	away, err := c.PlansAway(ctx)
	if err != nil {
		return entity.Limits{}, err
	}
	out := entity.Limits{Set: c.set(rows, model.SystemDefault), Kinds: kinds(c.Kinds()), PlansAway: away}
	for _, p := range plans {
		out.Plans = append(out.Plans, entity.Plan{ID: p.ID, Name: p.Name, Agents: p.Agents, Set: c.set(rows, p.ID)})
	}
	return out, nil
}

func (c *controller) PlanLimits(ctx context.Context, plan int16) (entity.Limits, error) {
	if err := c.there(ctx, plan); err != nil {
		return entity.Limits{}, err
	}
	rows, err := c.Repository.ListLimits(ctx)
	if err != nil {
		return entity.Limits{}, err
	}
	// A plan's agents are its own.
	theirs := slices.DeleteFunc(slices.Clone(c.Kinds()), func(k limit.Kind) bool { return k.Key == limit.Agents })
	return entity.Limits{Set: c.set(rows, plan), Kinds: kinds(theirs)}, nil
}

func (c *controller) Allowed(ctx context.Context, plan int16) (map[string]int64, error) {
	rows, err := c.Repository.ListLimits(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]int64{}
	for _, k := range c.Kinds() {
		v, _ := allowed(rows, limit.Plan{ID: plan}, k.Key)
		out[k.Key] = int64(v)
	}
	return out, nil
}

// there is ErrNoPlan for a plan there is not.
func (c *controller) there(ctx context.Context, plan int16) error {
	plans, err := c.Plans(ctx)
	if err == nil && !slices.ContainsFunc(plans, func(p limit.NamedPlan) bool { return p.ID == plan }) {
		err = ErrNoPlan
	}
	return err
}

func kinds(all []limit.Kind) []entity.Kind {
	out := make([]entity.Kind, len(all))
	for i, k := range all {
		out[i] = mapper.KindToEntity(k)
	}
	return out
}

// set are the limits of plan that are set, in the kinds' Order.
func (c *controller) set(rows []model.Limit, plan int16) []entity.Limit {
	var out []entity.Limit
	for _, k := range c.Kinds() {
		i := slices.IndexFunc(rows, func(r model.Limit) bool { return r.Plan == plan && r.Kind == k.Key })
		if i < 0 {
			continue
		}
		l := entity.Limit{Kind: mapper.KindToEntity(k), Value: mapper.ValueToEntityFromModel(rows[i])}
		if l.Value == entity.Default {
			continue
		}
		if from := rows[i].UpdatedAt.Add(day); k.Deletes && l.Value > 0 && c.Now().Before(from) {
			l.DeletesFrom = from.UTC()
		}
		out = append(out, l)
	}
	return out
}

// kind is the kind with that key, if there is one.
func (c *controller) kind(key string) (limit.Kind, bool) {
	all := c.Kinds()
	i := slices.IndexFunc(all, func(k limit.Kind) bool { return k.Key == key })
	if i < 0 {
		return limit.Kind{}, false
	}
	return all[i], true
}

// valid is why v cannot be k's limit, or nil.
func valid(k limit.Kind, v entity.Value) error {
	switch {
	case v == entity.Unlimited:
		return nil
	case v < 0 || v > entity.MaxValue:
		return ErrValue
	case int64(v) < k.Least:
		return ErrLeast
	}
	return nil
}

// check is why ch cannot be made to plan's limits, if it cannot.
func (c *controller) check(plan int16, ch entity.Change) error {
	k, ok := c.kind(ch.Kind)
	switch system := plan == model.SystemDefault; {
	case !ok:
		return ErrNoKind
	case !system && k.Key == limit.Agents:
		return ErrPlansAgents
	case system && ch.Value == entity.Default:
		return ErrDefault
	case ch.Value != entity.Default:
		if err := valid(k, ch.Value); err != nil {
			return err
		}
	}
	if was := ch.Was; was != nil && (*was > entity.MaxValue || *was == entity.Unknown || *was == entity.Default && plan == model.SystemDefault) {
		return ErrValue
	}
	return nil
}

func (c *controller) Save(ctx context.Context, changes ...entity.Change) error {
	return c.save(ctx, model.SystemDefault, changes)
}

func (c *controller) SavePlan(ctx context.Context, plan int16, changes ...entity.Change) error {
	if err := c.there(ctx, plan); err != nil {
		return err
	}
	return c.save(ctx, plan, changes)
}

func (c *controller) save(ctx context.Context, plan int16, changes []entity.Change) error {
	now := c.Now()
	rows := make([]Change, len(changes))
	for i, ch := range changes {
		if err := c.check(plan, ch); err != nil {
			return err
		}
		if slices.ContainsFunc(changes[:i], func(o entity.Change) bool { return o.Kind == ch.Kind }) {
			return ErrTwice
		}
		rows[i] = Change{ch, mapper.ChangeToModel(ch, model.Limit{ID: c.NextID(), CreatedAt: now, UpdatedAt: now, Plan: plan})}
	}
	done, stale, err := SaveLimits(ctx, c.Repository, rows)
	if err != nil {
		return err
	}
	if len(stale) > 0 {
		return ChangedError{Kinds: stale}
	}
	for i, o := range done {
		if !o.Written {
			continue
		}
		action, msg := AuditLimitSave, "a limit was set"
		if plan == model.SystemDefault && changes[i].Value == entity.Unlimited {
			action, msg = AuditLimitDelete, "a system default limit was removed"
		}
		audit.SuccessFromContext(ctx, action).Int16("plan", plan).Str("limit", changes[i].Kind).Str("before", mapper.ValueToView(o.Before)).Str("after", mapper.ValueToView(changes[i].Value)).Msg(msg)
	}
	return nil
}

func (c *controller) Impact(ctx context.Context, plan int16, values map[string]entity.Value) (entity.Impact, error) {
	out := entity.Impact{Over: map[string]int64{}}
	if err := c.there(ctx, plan); err != nil {
		return out, err
	}
	rows, err := c.Repository.ListLimits(ctx)
	if err != nil {
		return out, err
	}
	// The limits as they would be then.
	then := slices.DeleteFunc(rows, func(r model.Limit) bool { _, asked := values[r.Kind]; return asked && r.Plan == plan })
	for key, v := range values {
		k, ok := c.kind(key)
		if !ok || k.Deletes {
			return out, ErrNoKind
		}
		if v != entity.Default {
			if err := valid(k, v); err != nil {
				return out, err
			}
		}
		if key != limit.Agents {
			then = append(then, model.Limit{Plan: plan, Kind: key, Value: mapper.ValueToModel(v)})
		} else if v == entity.Unlimited {
			return out, ErrValue
		}
	}
	waits, cancel := addon.Budget(ctx, c.Patience)
	defer cancel()
	// The organizations on the plan, those of them with an account that would
	// have more than allowed, and the agents each runs beyond its accounts' own.
	on, over, beyond := map[int64]bool{}, map[string]map[int64]bool{}, map[int64]int64{}
	out.All, err = everybody(waits, c.Repository, func(account int64) (bool, error) {
		has, err := c.PlanOf(waits, account)
		if err != nil || has.ID != plan {
			return true, err
		}
		rowsOf, err := c.Repository.ListMemberships(waits, []int64{account})
		of := mapper.MembershipsToEntity(rowsOf)
		if err != nil || len(of) == 0 {
			return err == nil, err // Nothing runs in a frozen account.
		}
		organization := of[0].OrganizationID
		on[organization] = true
		out.Organizations = int64(len(on))
		for key, v := range values {
			if key == limit.Agents {
				has.Agents = max(int64(v), 0) * max(has.Times, 1)
			}
			most, _ := allowed(then, has, key)
			if most == entity.Unlimited {
				continue
			}
			n, err := c.Count(waits, key, account)
			if err != nil {
				return false, err
			}
			more := n - int64(most)
			if key == limit.Agents && more > 0 {
				// What is bought on top is the organization's.
				beyond[organization] += more
				more = beyond[organization] - has.Extra
			}
			if more > 0 {
				if over[key] == nil {
					over[key] = map[int64]bool{}
				}
				over[key][organization] = true
				out.Over[key] = int64(len(over[key]))
			}
		}
		return true, nil
	})
	// A database says it in its own words when its time is up.
	if errors.Is(waits.Err(), context.DeadlineExceeded) {
		err = nil
	}
	return out, err
}

// everybody calls do with each account of the organizations until do says
// no, and is whether it was all.
func everybody(ctx context.Context, r repository.Repository, do func(account int64) (bool, error)) (bool, error) {
	for last := int64(0); ; {
		ids, err := r.ListAccounts(ctx, last, page)
		if err != nil || len(ids) == 0 {
			return err == nil, err
		}
		for _, id := range ids {
			if goOn, err := do(id); err != nil || !goOn {
				return false, err
			}
			last = id
		}
	}
}
