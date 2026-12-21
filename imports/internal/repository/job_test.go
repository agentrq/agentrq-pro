// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/imports/internal/model"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var (
	t0      = time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	errDown = errors.New("database down")
)

func jobRepo(t *testing.T) (*gorm.DB, *repository) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file::memory:"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.Job{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db, New(func(context.Context) *gorm.DB { return db })
}

func job(id, userID int64, status int16, created time.Time) model.Job {
	return model.Job{ID: id, UserID: userID, Status: status, CreatedAt: created, UpdatedAt: created, File: []byte{0x1f, 0x8b, byte(id)}}
}

func create(t *testing.T, r *repository, js ...model.Job) {
	t.Helper()
	for _, j := range js {
		if err := r.CreateJob(context.Background(), j); err != nil {
			t.Fatal(err)
		}
	}
}

func get(t *testing.T, db *gorm.DB, id int64) model.Job {
	t.Helper()
	var j model.Job
	if err := db.Where("id = ?", id).Take(&j).Error; err != nil {
		t.Fatal(err)
	}
	return j
}

// failOn makes every statement the callback point runs fail, once when is
// true for it.
func failOn(t *testing.T, db *gorm.DB, point string, when func(*gorm.DB) bool) {
	t.Helper()
	name := "fail_" + point + "_" + t.Name()
	cb := func(tx *gorm.DB) {
		if when(tx) {
			_ = tx.AddError(errDown)
		}
	}
	var err error
	switch point {
	case "query":
		err = db.Callback().Query().Before("gorm:query").Register(name, cb)
	case "update":
		err = db.Callback().Update().Before("gorm:update").Register(name, cb)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func always(*gorm.DB) bool { return true }

func TestActiveJobsAndTimes(t *testing.T) {
	_, r := jobRepo(t)
	ctx := context.Background()
	create(t, r,
		job(5, 1, model.JobRunning, t0.Add(-time.Hour)),
		job(3, 1, model.JobQueued, t0.Add(-2*time.Hour)),
		job(2, 1, model.JobDone, t0.Add(-25*time.Hour)),
		job(4, 1, model.JobFailed, t0.Add(-3*time.Hour)),
		job(6, 2, model.JobQueued, t0),
	)
	ids, err := r.ActiveJobIDs(ctx, 1)
	if err != nil || !slices.Equal(ids, []int64{3, 5}) {
		t.Errorf("ActiveJobIDs = %v, %v", ids, err)
	}
	times, err := r.JobTimesSince(ctx, 1, t0.Add(-24*time.Hour))
	if err != nil || len(times) != 3 || !times[0].Equal(t0.Add(-3*time.Hour)) || !times[2].Equal(t0.Add(-time.Hour)) {
		t.Errorf("JobTimesSince = %v, %v", times, err)
	}
	if err := r.DeleteJob(ctx, 5); err != nil {
		t.Fatal(err)
	}
	if ids, _ := r.ActiveJobIDs(ctx, 1); !slices.Equal(ids, []int64{3}) {
		t.Errorf("after a delete = %v", ids)
	}
	if err := r.CreateJob(ctx, job(3, 1, model.JobQueued, t0)); err == nil {
		t.Error("an id twice was stored")
	}
}

func TestClaimTakesTheOldestQueuedOrStale(t *testing.T) {
	db, r := jobRepo(t)
	ctx := context.Background()
	if _, ok, err := r.ClaimJob(ctx, t0, t0.Add(-10*time.Minute)); ok || err != nil {
		t.Fatalf("an empty queue = %v, %v", ok, err)
	}
	fresh, stale := t0.Add(-time.Minute), t0.Add(-11*time.Minute)
	running := job(1, 1, model.JobRunning, t0.Add(-time.Hour))
	running.ClaimedAt, running.Attempts = &fresh, 1
	died := job(4, 2, model.JobRunning, t0.Add(-time.Hour))
	died.ClaimedAt, died.Attempts = &stale, 1
	create(t, r, running, job(2, 1, model.JobDone, t0), job(3, 3, model.JobQueued, t0), died)

	j, ok, err := r.ClaimJob(ctx, t0, t0.Add(-10*time.Minute))
	if err != nil || !ok || j.ID != 3 || j.Status != model.JobRunning || j.Attempts != 1 || !j.ClaimedAt.Equal(t0) || len(j.File) != 3 {
		t.Fatalf("first claim = %+v, %v, %v", j, ok, err)
	}
	j, ok, err = r.ClaimJob(ctx, t0, t0.Add(-10*time.Minute))
	if err != nil || !ok || j.ID != 4 || j.Attempts != 2 {
		t.Fatalf("the stale one = %+v, %v, %v", j, ok, err)
	}
	if _, ok, err := r.ClaimJob(ctx, t0, t0.Add(-10*time.Minute)); ok || err != nil {
		t.Errorf("nothing left = %v, %v", ok, err)
	}
	if got := get(t, db, 1); got.Attempts != 1 || !got.ClaimedAt.Equal(fresh) {
		t.Errorf("a job running elsewhere was taken: %+v", got)
	}
}

// Of nodes claiming one job at once, one wins; the others move on to the
// next, and give up after a few lost.
func TestClaimLosesARace(t *testing.T) {
	db, r := jobRepo(t)
	ctx := context.Background()
	create(t, r, job(1, 1, model.JobQueued, t0), job(2, 1, model.JobQueued, t0))
	// Another node claims the job this one read, just before its update.
	races := 1
	if err := db.Callback().Update().Before("gorm:update").Register("race", func(tx *gorm.DB) {
		if races > 0 {
			races--
			// In the update's own transaction: the one connection is its.
			if _, err := tx.Statement.ConnPool.ExecContext(tx.Statement.Context, "UPDATE addon_imports_jobs SET status = ?, attempts = 1 WHERE id = 1", model.JobRunning); err != nil {
				t.Error(err)
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	j, ok, err := r.ClaimJob(ctx, t0, t0.Add(-10*time.Minute))
	if err != nil || !ok || j.ID != 2 {
		t.Fatalf("after losing the first = %+v, %v, %v", j, ok, err)
	}

	// Losing every try leaves the queue for the next tick.
	create(t, r, job(3, 1, model.JobQueued, t0))
	if err := db.Callback().Update().Replace("race", func(tx *gorm.DB) {
		if _, err := tx.Statement.ConnPool.ExecContext(tx.Statement.Context, "UPDATE addon_imports_jobs SET attempts = attempts + 1 WHERE id = 3"); err != nil {
			t.Error(err)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := r.ClaimJob(ctx, t0, t0.Add(-10*time.Minute)); ok || err != nil {
		t.Errorf("every try lost = %v, %v", ok, err)
	}
	if got := get(t, db, 3); got.Status != model.JobQueued || got.Attempts != claimTries {
		t.Errorf("job 3 = %+v", got)
	}
}

func TestClaimFails(t *testing.T) {
	for name, fail := range map[string]func(*testing.T, *gorm.DB){
		"reading the queue": func(t *testing.T, db *gorm.DB) { failOn(t, db, "query", always) },
		"claiming":          func(t *testing.T, db *gorm.DB) { failOn(t, db, "update", always) },
		// The claim is made; reading the job back is not.
		"reading the job": func(t *testing.T, db *gorm.DB) {
			failOn(t, db, "query", func(tx *gorm.DB) bool { return len(tx.Statement.Selects) == 0 })
		},
	} {
		t.Run(name, func(t *testing.T) {
			db, r := jobRepo(t)
			create(t, r, job(1, 1, model.JobQueued, t0))
			fail(t, db)
			if _, ok, err := r.ClaimJob(context.Background(), t0, t0); ok || !errors.Is(err, errDown) {
				t.Errorf("= %v, %v", ok, err)
			}
		})
	}
}

func TestFinishAndRequeue(t *testing.T) {
	db, r := jobRepo(t)
	ctx := context.Background()
	create(t, r, job(1, 1, model.JobQueued, t0))
	j, _, _ := r.ClaimJob(ctx, t0, t0)

	if ok, err := r.RequeueJob(ctx, 1, j.Attempts, t0.Add(time.Second)); !ok || err != nil {
		t.Fatalf("requeue = %v, %v", ok, err)
	}
	if got := get(t, db, 1); got.Status != model.JobQueued || got.Attempts != 1 || len(got.File) == 0 {
		t.Errorf("requeued = %+v", got)
	}
	// The claim it was is over: it no longer ends the job.
	if ok, err := r.FinishJob(ctx, 1, j.Attempts, model.JobDone, "{}", t0); ok || err != nil {
		t.Errorf("a finish after a requeue = %v, %v", ok, err)
	}

	j, _, _ = r.ClaimJob(ctx, t0, t0)
	if ok, err := r.FinishJob(ctx, 1, j.Attempts-1, model.JobDone, "{}", t0); ok || err != nil {
		t.Errorf("an older claim's finish = %v, %v", ok, err)
	}
	end := t0.Add(time.Minute)
	if ok, err := r.FinishJob(ctx, 1, j.Attempts, model.JobDone, `{"tasks":1}`, end); !ok || err != nil {
		t.Fatalf("finish = %v, %v", ok, err)
	}
	got := get(t, db, 1)
	if got.Status != model.JobDone || got.File != nil || got.Result != `{"tasks":1}` || !got.FinishedAt.Equal(end) || !got.UpdatedAt.Equal(end) {
		t.Errorf("finished = %+v", got)
	}
	if ok, err := r.RequeueJob(ctx, 1, j.Attempts, end); ok || err != nil {
		t.Errorf("a finished job requeued = %v, %v", ok, err)
	}

	failOn(t, db, "update", always)
	if _, err := r.FinishJob(ctx, 1, j.Attempts, model.JobDone, "", end); !errors.Is(err, errDown) {
		t.Errorf("a failing write = %v", err)
	}
}

// A heartbeat moves the claim's time while the claim is still the job's,
// so the job is not stale; an older claim's heartbeat moves nothing.
func TestHeartbeat(t *testing.T) {
	db, r := jobRepo(t)
	ctx := context.Background()
	create(t, r, job(1, 1, model.JobQueued, t0))
	j, _, _ := r.ClaimJob(ctx, t0, t0)
	beat := t0.Add(time.Hour)
	if err := r.HeartbeatJob(ctx, 1, j.Attempts, beat); err != nil {
		t.Fatal(err)
	}
	if got := get(t, db, 1); !got.ClaimedAt.Equal(beat) || got.Status != model.JobRunning {
		t.Errorf("after a beat = %+v", got)
	}
	if _, ok, _ := r.ClaimJob(ctx, beat, beat.Add(-time.Minute)); ok {
		t.Error("a job with a fresh beat was taken")
	}
	if err := r.HeartbeatJob(ctx, 1, j.Attempts-1, beat.Add(time.Hour)); err != nil || !get(t, db, 1).ClaimedAt.Equal(beat) {
		t.Errorf("an older claim's beat = %v", err)
	}
	failOn(t, db, "update", always)
	if err := r.HeartbeatJob(ctx, 1, j.Attempts, beat); !errors.Is(err, errDown) {
		t.Errorf("a failing beat = %v", err)
	}
}
