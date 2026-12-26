// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/limits/internal/model"
)

func TestAccounts(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		// Bob is a member of Ada's organization too, by another id.
		must(t, db.Exec("INSERT INTO addon_authn_members (id, created_at, organization_id, user_id, role) VALUES (?, ?, ?, ?, 1)", 99, time.Now(), ada*10, bob).Error)
		for _, c := range []struct {
			after int64
			most  int
			want  []int64
		}{{0, 10, []int64{ada, bob}}, {0, 1, []int64{ada}}, {ada, 10, []int64{bob}}, {bob, 10, []int64{}}} {
			if got, err := repo(db).Accounts(ctx, c.after, c.most); err != nil || !slices.Equal(got, c.want) {
				t.Errorf("after %d, %d: %v, %v", c.after, c.most, got, err)
			}
		}
	})
}

// A job is one server's at a time: until it gives it back, or says nothing
// for longer than it asked for.
func TestAJobIsOnesAtATime(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		r, now := repo(db), time.Now()
		start := func(by int64, at time.Time) bool {
			t.Helper()
			mine, err := r.StartJob(ctx, "data", by, at, at.Add(time.Minute))
			must(t, err)
			return mine
		}
		// Many servers ask at once for a job nobody has done before.
		var wg sync.WaitGroup
		var got, winner atomic.Int64
		for by := int64(1); by <= 8; by++ {
			wg.Go(func() {
				if mine, err := r.StartJob(ctx, "data", by, now, now.Add(time.Minute)); err != nil {
					t.Error(err)
				} else if mine {
					got.Add(1)
					winner.Store(by)
				}
			})
		}
		wg.Wait()
		if got.Load() != 1 {
			t.Fatalf("%d servers have the job", got.Load())
		}
		hold := func(by int64, at time.Time) bool {
			t.Helper()
			mine, err := r.HoldJob(ctx, "data", by, at.Add(-time.Minute), at)
			must(t, err)
			return mine
		}
		if !hold(winner.Load(), now.Add(3*time.Minute)) || hold(99, now.Add(time.Hour)) || start(20, now.Add(2*time.Minute)) {
			t.Error("the job is not only its server's")
		}
		if !start(21, now.Add(3*time.Minute)) || hold(winner.Load(), now.Add(time.Hour)) {
			t.Error("a server that says nothing keeps the job")
		}
		// Only who has it ends it.
		must(t, r.EndJob(ctx, "data", winner.Load(), now))
		if start(22, now.Add(3*time.Minute)) {
			t.Error("ended by a server that lost it")
		}
		must(t, r.EndJob(ctx, "data", 21, now.Add(time.Hour)))
		if start(23, now.Add(time.Hour-2*time.Second)) || !start(23, now.Add(time.Hour)) {
			t.Error("not due an hour later")
		}
		must(t, db.Exec("DROP TABLE addon_limits_jobs").Error)
		if _, err := r.StartJob(ctx, "data", 1, now, now); err == nil {
			t.Error("started without its table")
		}
	})
}

// A number of days no server looked at for too long counts as set when one
// looks again, on one of them only.
func TestAWatchedJob(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		r, now := repo(db), time.Now().Truncate(time.Second)
		id := int64(100)
		set := func(kind string, value int64, at time.Time) {
			t.Helper()
			id++
			must(t, db.Where("kind = ?", kind).Delete(&model.Limit{}).Error,
				db.Create(&model.Limit{ID: id, Kind: kind, Value: value, CreatedAt: at, UpdatedAt: at}).Error)
		}
		changed := func(kind string) time.Time {
			t.Helper()
			var row model.Limit
			must(t, db.Where("kind = ?", kind).Take(&row).Error)
			return row.UpdatedAt
		}
		watch := func(at time.Time) bool {
			t.Helper()
			again, err := r.WatchJob(ctx, "data", "data", at, time.Hour)
			must(t, err)
			return again
		}
		// Nothing to set again where there is no number.
		if watch(now) {
			t.Error("set again without a number")
		}
		long := now.Add(-100 * time.Hour)
		set("data", 30, long)
		set("agents", 2, long)
		if watch(now.Add(time.Hour)) || !changed("data").Equal(long) {
			t.Error("set again, looked at an hour before")
		}
		// Gone on with the job, a server has looked at it.
		start := now.Add(2 * time.Hour)
		if mine, err := r.StartJob(ctx, "data", 1, start, start.Add(time.Minute)); err != nil || !mine {
			t.Fatal(mine, err)
		}
		if mine, err := r.HoldJob(ctx, "data", 1, now.Add(3*time.Hour), now.Add(4*time.Hour)); err != nil || !mine {
			t.Fatal(mine, err)
		}
		if watch(now.Add(4 * time.Hour)) {
			t.Error("set again while a server was at it")
		}
		// Many servers come back at once.
		back := now.Add(30 * time.Hour)
		var wg sync.WaitGroup
		var again atomic.Int64
		for range 8 {
			wg.Go(func() {
				if ok, err := r.WatchJob(ctx, "data", "data", back, time.Hour); err != nil {
					t.Error(err)
				} else if ok {
					again.Add(1)
				}
			})
		}
		wg.Wait()
		if again.Load() != 1 || !changed("data").Equal(back) || !changed("agents").Equal(long) {
			t.Errorf("set again %d times, data %s, agents %s", again.Load(), changed("data"), changed("agents"))
		}
		must(t, db.Exec("DROP TABLE addon_limits_limits").Error)
		if _, err := r.WatchJob(ctx, "data", "data", back.Add(30*time.Hour), time.Hour); err == nil {
			t.Error("watched without the limits")
		}
		must(t, db.Exec("DROP TABLE addon_limits_jobs").Error)
		if _, err := r.WatchJob(ctx, "data", "data", back, time.Hour); err == nil {
			t.Error("watched without its table")
		}
	})
}
