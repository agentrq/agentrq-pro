// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package repository reads and writes the import jobs.
package repository

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/imports/internal/model"
)

// claimTries is how many jobs a claim tries before it gives up for now:
// each one it loses, another node took first.
const claimTries = 5

// repository works on the server's database, in the transaction ctx carries.
type repository struct {
	db func(ctx context.Context) *gorm.DB
}

// New returns the repository on db.
func New(db func(ctx context.Context) *gorm.DB) *repository { return &repository{db: db} }

func (r *repository) conn(ctx context.Context) *gorm.DB { return r.db(ctx).WithContext(ctx) }

// jobs is the jobs' table, read without their files: those are read only
// by the worker that claimed one.
func (r *repository) jobs(ctx context.Context) *gorm.DB {
	return r.conn(ctx).Model(&model.Job{}).Omit("file")
}

// CreateJob stores a job, its file with it.
func (r *repository) CreateJob(ctx context.Context, j model.Job) error {
	return r.conn(ctx).Create(&j).Error
}

// DeleteJob removes a job.
func (r *repository) DeleteJob(ctx context.Context, id int64) error {
	return r.conn(ctx).Where("id = ?", id).Delete(&model.Job{}).Error
}

// ActiveJobIDs are the ids of an account's jobs that are queued or
// running, smallest first.
func (r *repository) ActiveJobIDs(ctx context.Context, userID int64) ([]int64, error) {
	var ids []int64
	err := r.jobs(ctx).Where("user_id = ? AND status IN ?", userID, []int16{model.JobQueued, model.JobRunning}).
		Order("id asc").Pluck("id", &ids).Error
	return ids, err
}

// JobTimesSince are when an account's jobs made at since or after were
// made, oldest first.
func (r *repository) JobTimesSince(ctx context.Context, userID int64, since time.Time) ([]time.Time, error) {
	var js []model.Job
	err := r.jobs(ctx).Select("id", "created_at").Where("user_id = ? AND created_at >= ?", userID, since).
		Order("created_at asc").Order("id asc").Find(&js).Error
	times := make([]time.Time, len(js))
	for i, j := range js {
		times[i] = j.CreatedAt
	}
	return times, err
}

// ClaimJob takes the oldest job that is queued, or running but claimed
// before staleBefore (its node died), and marks it running, claimed at now,
// with one more attempt. The update is guarded by the status and attempts
// it read, so of nodes claiming at once one wins; the others try the next.
// The job comes with its file; ok is false when there is none to take.
func (r *repository) ClaimJob(ctx context.Context, now, staleBefore time.Time) (j model.Job, ok bool, err error) {
	for range claimTries {
		var c model.Job
		err := r.jobs(ctx).Select("id", "status", "attempts").
			Where("status = ? OR (status = ? AND claimed_at < ?)", model.JobQueued, model.JobRunning, staleBefore).
			Order("id asc").Take(&c).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return model.Job{}, false, nil
		}
		if err != nil {
			return model.Job{}, false, err
		}
		res := r.conn(ctx).Model(&model.Job{}).Where("id = ? AND status = ? AND attempts = ?", c.ID, c.Status, c.Attempts).
			Updates(map[string]any{"status": model.JobRunning, "attempts": c.Attempts + 1, "claimed_at": now, "updated_at": now})
		if res.Error != nil {
			return model.Job{}, false, res.Error
		}
		if res.RowsAffected == 0 {
			continue
		}
		err = r.conn(ctx).Where("id = ?", c.ID).Take(&j).Error
		return j, err == nil, err
	}
	return model.Job{}, false, nil
}

// FinishJob ends a job a worker claimed, done or failed, with its result,
// and drops its file. It changes nothing, and answers false, when the job
// is no longer the claim attempts names: another node took it meanwhile.
func (r *repository) FinishJob(ctx context.Context, id int64, attempts int, status int16, result string, now time.Time) (bool, error) {
	return r.claimed(ctx, id, attempts, map[string]any{
		"status": status, "file": nil, "result": result, "finished_at": now, "updated_at": now,
	})
}

// RequeueJob puts a job a worker claimed back in the queue, for another
// attempt; false as FinishJob.
func (r *repository) RequeueJob(ctx context.Context, id int64, attempts int, now time.Time) (bool, error) {
	return r.claimed(ctx, id, attempts, map[string]any{"status": model.JobQueued, "updated_at": now})
}

// claimed writes set on a job still running under the claim attempts names.
// HeartbeatJob says j's node is still running it, while j is still its
// claim.
func (r *repository) HeartbeatJob(ctx context.Context, id int64, attempts int, now time.Time) error {
	_, err := r.claimed(ctx, id, attempts, map[string]any{"claimed_at": now})
	return err
}

func (r *repository) claimed(ctx context.Context, id int64, attempts int, set map[string]any) (bool, error) {
	res := r.conn(ctx).Model(&model.Job{}).Where("id = ? AND status = ? AND attempts = ?", id, model.JobRunning, attempts).Updates(set)
	return res.RowsAffected > 0, res.Error
}
