// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"cmp"
	"context"
	"errors"
	"time"

	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/internal/recovered"
	"github.com/agentrq/agentrq-pro/limits/internal/entity"
	"github.com/agentrq/agentrq-pro/limits/internal/model"
	"github.com/agentrq/agentrq-pro/limits/internal/repository"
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
		NextID func() int64
		Now    func() time.Time
		// Every is how often a server looks whether the job is due, and Pause
		// how long it waits after a step, so that others get their turn.
		Every, Pause time.Duration
		// Patience is how long an admin waits for a count, and Grace a server
		// that stops for the step in progress.
		Patience, Grace time.Duration
	}

	// Data deletes the finished tasks that nobody touched for longer than the
	// system default says: once a day, on one server.
	Data struct {
		DataParams
		done chan struct{}
	}

	account struct{ id, tasks int64 }

	// run is the job done once: by whom, since when it is held, and with
	// which number.
	run struct {
		*Data
		me     int64
		heldAt time.Time
		days   int64
		before time.Time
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
	for {
		func() {
			defer recovered.Log("limits: deleting old finished tasks")
			if err := d.once(ctx); err != nil && ctx.Err() == nil {
				zlog.Warn().Err(err).Msg("[limits] deleting old finished tasks failed; trying again later")
			}
		}()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// deletesFrom is when the number in r begins to delete: once it is a day old,
// so that a mistake can be taken back.
func deletesFrom(r model.Limit) time.Time { return r.UpdatedAt.Add(day) }

// days is how many days are kept, and whether that counts yet.
func (d *Data) days(ctx context.Context) (int64, bool, error) {
	rows, err := d.Repository.ListDefaults(ctx)
	for _, r := range rows {
		if r.Kind == DataKept.Key && r.Value >= DataKept.Least {
			return r.Value, !d.Now().Before(deletesFrom(r)), err
		}
	}
	return 0, false, err
}

func (d *Data) before(days int64) time.Time {
	return d.Now().Add(-time.Duration(min(days, mostDays)) * day)
}

// once does the job if it is due and no other server does it.
func (d *Data) once(ctx context.Context) error {
	again, err := WatchJob(ctx, d.Repository, jobData, DataKept.Key, d.Now(), away)
	if err != nil {
		return err
	}
	if again {
		zlog.Warn().Msg("[limits] no server looked at the number of days finished tasks are kept for a day or longer: it counts as set now, and deletes nothing for a day")
	}
	days, due, err := d.days(ctx)
	if err != nil || !due {
		return err
	}
	began := d.Now()
	r := &run{Data: d, me: d.NextID(), heldAt: began, days: days, before: d.before(days)}
	if mine, err := StartJob(ctx, d.Repository, jobData, r.me, began, began.Add(held)); err != nil || !mine {
		return err
	}
	var todo []account
	total, all, err := d.count(ctx, r.before, func(a account, err error) (bool, error) {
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
		zlog.Info().Int64("tasks", total).Int("organizations", len(todo)).Int64("days", days).Msg("[limits] deleting the finished tasks that nobody touched for longer")
	}
	deleted := 0
	for _, a := range todo {
		n, goOn, err := r.delete(ctx, a.id)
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

// count calls do with each account and how many finished tasks it would
// lose, or why they could not be counted, until do says no, and is how many
// those are and whether it was all.
func (d *Data) count(ctx context.Context, before time.Time, do func(account, error) (bool, error)) (int64, bool, error) {
	var total, last int64
	for {
		ids, err := d.Repository.ListAccounts(ctx, last, page)
		if err != nil || len(ids) == 0 {
			return total, err == nil, err
		}
		for _, id := range ids {
			n, err := d.Count(ctx, id, before)
			total, last = total+n, id
			if goOn, err := do(account{id, n}, err); err != nil || !goOn {
				return total, false, err
			}
		}
	}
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
func (r *run) delete(ctx context.Context, id int64) (deleted int, _ bool, _ error) {
	defer func() {
		if deleted > 0 {
			zlog.Info().Int64("user_id", id).Int("tasks", deleted).Int64("days", r.days).Msg("[limits] deleted an organization's old finished tasks")
		}
	}()
	last := int64(0)
	for {
		now, due, err := r.Data.days(ctx)
		// A server that stops begins no other step.
		if err = cmp.Or(ctx.Err(), err); err != nil {
			return deleted, false, err
		}
		if !due || now != r.days {
			// Not done for today: the new number is looked at next time.
			return deleted, false, r.Repository.SaveJobEnd(ctx, jobData, r.me, r.Now())
		}
		if mine, err := r.hold(ctx); err != nil || !mine {
			return deleted, false, err
		}
		for range step / atOnce {
			// A server that stops begins no more of them: the whole step
			// would outlast it where files are slow to delete.
			if err := ctx.Err(); err != nil {
				return deleted, false, err
			}
			// What has begun is finished, also as the server stops: a task's
			// files and its audit line follow its row.
			n, next, err := r.Delete(limit.Expiring(context.WithoutCancel(ctx)), id, r.before, last, atOnce)
			deleted += n
			if err != nil {
				r.passOver(id, err)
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

// Preview is how many finished tasks would be deleted if v days were kept,
// and changes nothing: ErrNoKind for a kind that deletes nothing, and
// ErrValue or ErrLeast for what is no number of days. A time no shorter than
// the one now deletes nothing more, so nothing is counted. It counts as long
// as an admin waits for it.
func (d *Data) Preview(ctx context.Context, kind string, v entity.Value) (entity.Preview, error) {
	if kind != DataKept.Key {
		return entity.Preview{}, ErrNoKind
	}
	if err := valid(DataKept, v); err != nil || v == entity.Unlimited {
		return entity.Preview{}, err
	}
	// One that does not count yet has deleted nothing: what corrects it is asked
	// about like a first one.
	if now, due, err := d.days(ctx); err != nil || due && int64(v) >= now {
		return entity.Preview{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, d.Patience)
	defer cancel()
	n, all, err := d.count(ctx, d.before(int64(v)), func(_ account, err error) (bool, error) { return true, err })
	// A database says it in its own words when its time is up.
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		all, err = false, nil
	}
	return entity.Preview{Shorter: true, Tasks: n, All: all}, err
}
