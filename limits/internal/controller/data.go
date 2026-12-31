// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/internal/recovered"
	"github.com/agentrq/agentrq-pro/limits/internal/entity"
	"github.com/agentrq/agentrq-pro/limits/internal/mapper"
	"github.com/agentrq/agentrq-pro/limits/internal/model"
	"github.com/agentrq/agentrq-pro/limits/internal/repository"
	"github.com/agentrq/agentrq/backend/addon"
)

const (
	day = 24 * time.Hour
	// jobData is the job's name in the table: never renamed.
	jobData = "data"
	// step is how many tasks are deleted before the job waits for Pause,
	// atOnce how many a server that stops still waits for, and page how many
	// accounts are read at once.
	step, atOnce, page = 20, 5, 200
	// held is how long the job stays a server's that says nothing, and hold
	// how often it says that it goes on.
	held, hold = 10 * time.Minute, time.Minute
	// away is how long no server may look at the job before the number of
	// days counts as set anew.
	away = day
	// mostDays is the longest time counted back, a hundred years.
	mostDays = 36500
)

type (
	// DataParams are what NewData makes a Data from.
	DataParams struct {
		Repository repository.Repository
		// Count and Delete are the server's, as addon.Host has them.
		Count  func(ctx context.Context, userID int64, before time.Time) (int64, error)
		Delete func(ctx context.Context, userID int64, before time.Time, after int64, most int) (deleted int, last int64, err error)
		// PlanOf is the plan of an account's organization, and PlansAway
		// whether they have plans that nobody can be asked for now.
		PlanOf    func(ctx context.Context, account int64) (limit.Plan, error)
		PlansAway func(ctx context.Context) (bool, error)
		NextID    func() int64
		Now       func() time.Time
		// Every is how often a server looks whether the job is due, and Pause
		// how long it waits after a step, so that others get their turn.
		Every, Pause time.Duration
		// Patience is how long an admin waits for a count, and Grace a server
		// that stops for the step in progress.
		Patience, Grace time.Duration
	}

	// Data deletes the finished tasks that nobody touched for longer than their
	// organization's plan says, or else the system default: once a day, on one
	// server.
	Data struct {
		DataParams
		done chan struct{}
		// away is whether the plans were at the last look, and that was said.
		away bool
	}

	// kept are the numbers of days that are set.
	kept []model.Limit

	account struct{ id, tasks, days int64 }

	// run is the job done once: by whom, since when it is held, when it began,
	// and with which numbers.
	run struct {
		*Data
		me            int64
		heldAt, began time.Time
		kept          kept
	}
)

// NewData is a Data on p.
func NewData(p DataParams) *Data { return &Data{DataParams: p, done: make(chan struct{})} }

// Start does the job whenever it is due, until ctx ends.
func (d *Data) Start(ctx context.Context) error {
	go func() {
		defer close(d.done)
		d.Run(ctx)
	}()
	return nil
}

// Stop waits for the step in progress: a task half deleted would leave its
// files behind. It has time of its own, as the requests before it may have used
// up ctx's.
func (d *Data) Stop(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), d.Grace)
	defer cancel()
	select {
	case <-d.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Run does the job whenever it is due, until ctx ends.
func (d *Data) Run(ctx context.Context) {
	t := time.NewTicker(d.Every)
	defer t.Stop()
	// Asked again, as a tick that is due with the end may be taken first.
	for ctx.Err() == nil {
		func() {
			defer recovered.Log("limits: deleting old finished tasks")
			end, ok := addon.Round(ctx)
			if !ok {
				return
			}
			defer end()
			if err := d.once(ctx); err != nil && ctx.Err() == nil {
				zlog.Warn().Err(err).Msg("[limits] deleting old finished tasks failed; trying again later")
			}
		}()
		select {
		case <-ctx.Done():
		case <-t.C:
		}
	}
}

// kept reads the numbers of days.
func (d *Data) kept(ctx context.Context) (kept, error) {
	rows, err := d.Repository.ListLimits(ctx)
	return slices.DeleteFunc(rows, func(r model.Limit) bool { return r.Kind != DataKept.Key }), err
}

// is whether other are the same numbers, set at the same time.
func (k kept) is(other kept) bool {
	return slices.EqualFunc(k, other, func(a, b model.Limit) bool {
		return a.Plan == b.Plan && a.Value == b.Value && a.UpdatedAt.Equal(b.UpdatedAt)
	})
}

// due is whether any number is a day old.
func (k kept) due(now time.Time) bool {
	return slices.ContainsFunc(k, func(r model.Limit) bool {
		return r.Value >= DataKept.Least && !now.Before(r.UpdatedAt.Add(day))
	})
}

// own is whether plan does not follow the system default.
func (k kept) own(plan int16) bool {
	return slices.ContainsFunc(k, func(r model.Limit) bool {
		return r.Plan == plan && plan != model.SystemDefault && mapper.ValueToEntityFromModel(r) != entity.Default
	})
}

// days is how many days an organization with plan keeps its tasks, 0 for ever,
// and whether that counts yet: a number deletes nothing for a day, whether it
// was set anew or the organization changed its plan.
func (k kept) days(plan limit.Plan, now time.Time) (int64, bool) {
	v, set := allowed(k, plan, DataKept.Key)
	if int64(v) < DataKept.Least {
		return 0, false
	}
	if plan.Since.After(set) {
		set = plan.Since
	}
	return int64(v), !now.Before(set.Add(day))
}

// before is when what is kept for days at now was touched last.
func before(now time.Time, days int64) time.Time {
	return now.Add(-time.Duration(min(days, mostDays)) * day)
}

// once does the job if it is due and no other server does it.
func (d *Data) once(ctx context.Context) error {
	// Without the plans the system default would delete what somebody is
	// promised for longer. It is no look at the job either: when they are back
	// after a day, the number of days counts as set then.
	plansAway, err := d.PlansAway(ctx)
	if err != nil {
		return err
	}
	if plansAway && !d.away {
		zlog.Warn().Msg("[limits] no finished tasks are deleted: organizations have plans, and the add-on that knows them does not run")
	}
	if d.away = plansAway; plansAway {
		return nil
	}
	again, err := WatchJob(ctx, d.Repository, jobData, DataKept.Key, d.Now(), away)
	if err != nil {
		return err
	}
	if again {
		zlog.Warn().Msg("[limits] no server looked at the number of days finished tasks are kept for a day or longer: it counts as set now, and deletes nothing for a day")
	}
	set, err := d.kept(ctx)
	began := d.Now()
	if err != nil || !set.due(began) {
		return err
	}
	r := &run{Data: d, me: d.NextID(), heldAt: began, began: began, kept: set}
	if mine, err := StartJob(ctx, d.Repository, jobData, r.me, began, began.Add(held)); err != nil || !mine {
		return err
	}
	var todo []account
	total, all, err := d.count(ctx, r.days, func(a account, err error) (bool, error) {
		if err != nil && ctx.Err() == nil {
			// The others' tasks go all the same.
			r.passOver(a.id, err)
		} else if a.tasks > 0 {
			todo = append(todo, a)
		}
		return r.hold(ctx)
	})
	if err != nil || !all {
		return err
	}
	if total > 0 {
		zlog.Info().Int64("tasks", total).Int("accounts", len(todo)).Msg("[limits] deleting the finished tasks that nobody touched for longer than they are kept")
	}
	deleted := 0
	for _, a := range todo {
		n, goOn, err := r.delete(ctx, a)
		if deleted += n; err != nil || !goOn {
			zlog.Info().Int("tasks", deleted).Msg("[limits] stopped deleting finished tasks")
			return err
		}
	}
	if total > 0 {
		zlog.Info().Int("tasks", deleted).Msg("[limits] deleted old finished tasks")
	}
	return d.Repository.SaveJobEnd(ctx, jobData, r.me, began.Add(day))
}

// passOver says that the account's tasks are left for the next day.
func (r *run) passOver(id int64, err error) {
	zlog.Warn().Err(err).Int64("user_id", id).Msg("[limits] some old finished tasks could not be deleted; trying again tomorrow")
}

// days is how many days the account's tasks are kept in this run; 0 deletes
// nothing.
func (r *run) days(ctx context.Context, id int64) (int64, error) {
	plan, err := r.PlanOf(ctx, id)
	if err != nil || plan.KeepsData {
		return 0, err
	}
	if n, due := r.kept.days(plan, r.began); due {
		return n, nil
	}
	return 0, nil
}

// count calls do with every account whose tasks are kept for days, a number,
// with its old finished tasks or why they could not be counted, until do says
// no, and is how many they are and whether that was all.
func (d *Data) count(ctx context.Context, days func(ctx context.Context, id int64) (int64, error), do func(account, error) (bool, error)) (total int64, all bool, _ error) {
	all, err := everybody(ctx, d.Repository, func(id int64) (bool, error) {
		n, err := days(ctx, id)
		if err != nil {
			return do(account{id: id}, err)
		}
		a := account{id: id, days: n}
		if n > 0 {
			a.tasks, err = d.Count(ctx, id, before(d.Now(), n))
			total += a.tasks
		}
		return do(a, err)
	})
	return total, all, err
}

// hold says every now and then that the job goes on, and is whether it is
// still this run's.
func (r *run) hold(ctx context.Context) (bool, error) {
	now := r.Now()
	if now.Sub(r.heldAt) < hold {
		return true, nil
	}
	r.heldAt = now
	return r.Repository.HoldJob(ctx, jobData, r.me, now, now.Add(held))
}

// delete deletes the account's old finished tasks step by step, and is how
// many it did and whether the job goes on: not once the admin has changed
// the number, or another server has the job.
func (r *run) delete(ctx context.Context, a account) (deleted int, _ bool, _ error) {
	defer func() {
		if deleted > 0 {
			zlog.Info().Int64("user_id", a.id).Int("tasks", deleted).Int64("days", a.days).Msg("[limits] deleted an account's old finished tasks")
		}
	}()
	last := int64(0)
	for {
		now, err := r.Data.kept(ctx)
		// A server that stops begins no other step.
		if err = cmp.Or(ctx.Err(), err); err != nil {
			return deleted, false, err
		}
		if !now.is(r.kept) {
			// Not done for today: the new number is looked at next time.
			return deleted, false, r.Repository.SaveJobEnd(ctx, jobData, r.me, r.Now())
		}
		if mine, err := r.hold(ctx); err != nil || !mine {
			return deleted, false, err
		}
		if n, err := r.days(ctx, a.id); err != nil || n != a.days {
			// They have another plan by now, and that is looked at tomorrow.
			if err != nil {
				r.passOver(a.id, err)
			}
			return deleted, true, nil
		}
		for range step / atOnce {
			// A server that stops begins no more of them: the whole step
			// would outlast it where files are slow to delete.
			if err := ctx.Err(); err != nil {
				return deleted, false, err
			}
			// What has begun is finished, also as the server stops: a task's
			// files and its audit line follow its row.
			n, next, err := r.Delete(limit.Expiring(context.WithoutCancel(ctx)), a.id, before(r.began, a.days), last, atOnce)
			deleted += n
			if err != nil {
				r.passOver(a.id, err)
			}
			// At the same place still, it could not even list them.
			if next == 0 || next == last {
				return deleted, true, nil
			}
			last = next
		}
		select {
		case <-ctx.Done():
		case <-time.After(r.Pause):
		}
	}
}

// Preview is how many finished tasks v would delete as the number of days that
// plan keeps them, or that the system default is: of those organizations that
// it counts for. While the plans are away none are counted. As long as the one now, or longer, deletes nothing more, so
// nothing is counted. It counts as long as an admin waits for it.
func (d *Data) Preview(ctx context.Context, plan int16, kind string, v entity.Value) (entity.Preview, error) {
	if kind != DataKept.Key {
		return entity.Preview{}, ErrNoKind
	}
	if v == entity.Default {
		if plan == model.SystemDefault {
			return entity.Preview{}, ErrDefault
		}
	} else if err := valid(DataKept, v); err != nil {
		return entity.Preview{}, err
	}
	set, err := d.kept(ctx)
	if err != nil {
		return entity.Preview{}, err
	}
	then := append(slices.DeleteFunc(slices.Clone(set), func(r model.Limit) bool { return r.Plan == plan }), model.Limit{Plan: plan, Kind: DataKept.Key, Value: mapper.ValueToModel(v)})
	days, _ := then.days(limit.Plan{ID: plan}, d.Now())
	// One that does not count yet has deleted nothing: what corrects it is asked
	// about like a first one.
	if now, due := set.days(limit.Plan{ID: plan}, d.Now()); days == 0 || due && days >= now {
		return entity.Preview{}, nil
	}
	if away, err := d.PlansAway(ctx); err != nil {
		return entity.Preview{}, err
	} else if away {
		return entity.Preview{Shorter: true, Days: days, PlansAway: true}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, d.Patience)
	defer cancel()
	n, all, err := d.count(ctx, func(ctx context.Context, id int64) (int64, error) {
		has, err := d.PlanOf(ctx, id)
		if err != nil || has.KeepsData || plan != model.SystemDefault && has.ID != plan {
			return 0, err
		}
		if plan == model.SystemDefault && set.own(has.ID) {
			return 0, nil
		}
		return days, nil
	}, func(_ account, err error) (bool, error) { return true, err })
	// A database says it in its own words when its time is up.
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		all, err = false, nil
	}
	return entity.Preview{Shorter: true, Days: days, Tasks: n, All: all}, err
}
