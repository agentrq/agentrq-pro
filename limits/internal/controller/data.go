// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"time"

	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/limits/internal/entity"
	"github.com/agentrq/agentrq-pro/limits/internal/repository"
)

const (
	day = 24 * time.Hour
	// jobData is the job's name in the table: never renamed.
	jobData = "data"
	// step is how many tasks are deleted before the job waits for Pause, and
	// page how many accounts are read at once.
	step, page = 20, 200
	// held is how long the job stays a server's that says nothing, and hold
	// how often it says that it goes on.
	held, hold = 10 * time.Minute, time.Minute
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
		// Patience is how long an admin waits for a count.
		Patience time.Duration
	}

	// Data deletes the finished tasks that nobody touched for longer than the
	// system default says: once a day, on one server.
	Data struct{ DataParams }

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
func NewData(p DataParams) *Data { return &Data{p} }

// Run does the job whenever it is due, until ctx ends.
func (d *Data) Run(ctx context.Context) {
	t := time.NewTicker(d.Every)
	defer t.Stop()
	for {
		if err := d.once(ctx); err != nil && ctx.Err() == nil {
			zlog.Warn().Err(err).Msg("[limits] deleting old finished tasks failed; trying again later")
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// days is how many days are kept, and whether that counts yet: a number is
// a day old before anything is deleted by it, so that a mistake can be taken
// back.
func (d *Data) days(ctx context.Context) (int64, bool, error) {
	rows, err := d.Repository.Defaults(ctx)
	for _, r := range rows {
		if r.Kind == repository.Data.Key && r.Value >= repository.Data.Least {
			return r.Value, !d.Now().Before(r.UpdatedAt.Add(day)), err
		}
	}
	return 0, false, err
}

func (d *Data) before(days int64) time.Time {
	return d.Now().Add(-time.Duration(min(days, mostDays)) * day)
}

// once does the job if it is due and no other server does it.
func (d *Data) once(ctx context.Context) error {
	days, due, err := d.days(ctx)
	if err != nil || !due {
		return err
	}
	began := d.Now()
	r := &run{Data: d, me: d.NextID(), heldAt: began, days: days, before: d.before(days)}
	if mine, err := d.Repository.StartJob(ctx, jobData, r.me, began, began.Add(held)); err != nil || !mine {
		return err
	}
	var todo []account
	total, all, err := d.count(ctx, r.before, func(a account) (bool, error) {
		if a.tasks > 0 {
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
	return d.Repository.EndJob(ctx, jobData, r.me, began.Add(day))
}

// count calls do with each account and how many finished tasks it would
// lose, until do says no, and is how many those are and whether it was all.
func (d *Data) count(ctx context.Context, before time.Time, do func(account) (bool, error)) (int64, bool, error) {
	var total, last int64
	for {
		ids, err := d.Repository.Accounts(ctx, last, page)
		if err != nil || len(ids) == 0 {
			return total, err == nil, err
		}
		for _, id := range ids {
			n, err := d.Count(ctx, id, before)
			if err != nil {
				return total, false, err
			}
			total, last = total+n, id
			if goOn, err := do(account{id, n}); err != nil || !goOn {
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
	return r.Repository.HoldJob(ctx, jobData, r.me, now.Add(held))
}

// delete deletes the account's old finished tasks step by step, and is how
// many it did and whether the job goes on: not once the admin has changed
// the number, or another server has the job.
func (r *run) delete(ctx context.Context, id int64) (int, bool, error) {
	deleted, last := 0, int64(0)
	for {
		now, due, err := r.Data.days(ctx)
		if err != nil {
			return deleted, false, err
		}
		if !due || now != r.days {
			// Not done for today: the new number is looked at next time.
			return deleted, false, r.Repository.EndJob(ctx, jobData, r.me, r.Now())
		}
		if mine, err := r.hold(ctx); err != nil || !mine {
			return deleted, false, err
		}
		n, next, err := r.Delete(ctx, id, r.before, last, step)
		deleted += n
		if err != nil {
			if ctx.Err() != nil {
				return deleted, false, err
			}
			// Those it names are passed over; tomorrow they are tried again.
			zlog.Warn().Err(err).Int64("user_id", id).Msg("[limits] some old finished tasks could not be deleted")
		}
		if next == 0 {
			return deleted, true, nil
		}
		last = next
		select {
		case <-ctx.Done():
			return deleted, false, ctx.Err()
		case <-time.After(r.Pause):
		}
	}
}

// Preview is how many finished tasks would be deleted if v days were kept,
// and changes nothing: ErrNoKind for a kind that deletes nothing, and
// ErrValue or ErrLeast for what is no number of days. It counts as long as an
// admin waits for it.
func (d *Data) Preview(ctx context.Context, kind string, v entity.Value) (entity.Preview, error) {
	if kind != repository.Data.Key {
		return entity.Preview{}, ErrNoKind
	}
	if err := valid(repository.Data, v); err != nil || v == entity.Unlimited {
		return entity.Preview{}, err
	}
	until := d.Now().Add(d.Patience)
	n, all, err := d.count(ctx, d.before(int64(v)), func(account) (bool, error) { return d.Now().Before(until), nil })
	if errors.Is(err, context.DeadlineExceeded) {
		err = nil
	}
	return entity.Preview{Tasks: n, All: all}, err
}
