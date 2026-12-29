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
		// Bob is a member of Ada's organization too, by another id, and somebody
		// left it, whose account stays: each of the accounts is one.
		must(t, db.Exec("INSERT INTO addon_authn_members (id, created_at, organization_id, user_id, role) VALUES (?, ?, ?, ?, 1)", 99, time.Now(), ada*10, bob).Error,
			db.Exec("INSERT INTO addon_authn_frozen (id, created_at, organization_id, user_id) VALUES (?, ?, ?, ?)", 98, time.Now(), ada*10, 12).Error)
		for _, c := range []struct {
			after int64
			most  int
			want  []int64
		}{{0, 10, []int64{ada, bob, 98, 99}}, {0, 1, []int64{ada}}, {ada, 10, []int64{bob, 98, 99}}, {99, 10, []int64{}}} {
			if got, err := repo(db).ListAccounts(ctx, c.after, c.most); err != nil || !slices.Equal(got, c.want) {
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
			must(t, r.CreateJob(ctx, "data", at))
			mine, err := r.HoldDueJob(ctx, "data", by, at, at.Add(time.Minute))
			must(t, err)
			return mine
		}
		// Many servers ask at once for a job nobody has done before.
		var wg sync.WaitGroup
		var got, winner atomic.Int64
		for by := int64(1); by <= 8; by++ {
			wg.Go(func() {
				if err := r.CreateJob(ctx, "data", now); err != nil {
					t.Error(err)
				}
				if mine, err := r.HoldDueJob(ctx, "data", by, now, now.Add(time.Minute)); err != nil {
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
		must(t, r.SaveJobEnd(ctx, "data", winner.Load(), now))
		if start(22, now.Add(3*time.Minute)) {
			t.Error("ended by a server that lost it")
		}
		must(t, r.SaveJobEnd(ctx, "data", 21, now.Add(time.Hour)))
		if start(23, now.Add(time.Hour-2*time.Second)) || !start(23, now.Add(time.Hour)) {
			t.Error("not due an hour later")
		}
		must(t, db.Exec("DROP TABLE addon_limits_jobs").Error)
		if _, err := r.HoldDueJob(ctx, "data", 1, now, now); err == nil {
			t.Error("started without its table")
		}
	})
}

// Where nobody has looked for too long, one is told so, once.
func TestAStaleJobIsSeenOnce(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		r, now := repo(db), time.Now().Truncate(time.Second)
		seen := func() (at int64) {
			t.Helper()
			must(t, db.Model(&model.Job{}).Where("name = ?", "data").Pluck("seen_at", &at).Error)
			return at
		}
		must(t, r.CreateJob(ctx, "data", now), r.CreateJob(ctx, "data", now.Add(time.Hour)), r.SaveJobSeen(ctx, "data", now))
		if n := count(t, db, "addon_limits_jobs"); n != 1 || seen() != now.Unix() {
			t.Errorf("%d jobs, seen at %d", n, seen())
		}
		for _, c := range []struct {
			before time.Time
			want   bool
		}{{now, false}, {now.Add(time.Second), true}, {now.Add(time.Second), false}} {
			if stale, err := r.SaveStaleJobSeen(ctx, "data", c.before, now.Add(2*time.Second)); err != nil || stale != c.want {
				t.Errorf("before %s: %v, %v", c.before, stale, err)
			}
		}
	})
}
