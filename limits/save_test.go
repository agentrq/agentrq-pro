// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package limits_test

import (
	"context"
	"database/sql"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/limits/internal/controller"
	"github.com/agentrq/agentrq-pro/limits/internal/entity"
	"github.com/agentrq/agentrq-pro/limits/internal/model"
	"github.com/agentrq/agentrq-pro/limits/internal/repository"
)

// system are the system defaults.
func system(ctx context.Context, r repository.Repository) ([]model.Limit, error) {
	rows, err := r.ListLimits(ctx)
	return slices.DeleteFunc(rows, func(l model.Limit) bool { return l.Plan != model.SystemDefault }), err
}

// The system's rows alone are changed and removed: a plan's stays as it is.
func TestDefaults(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		r := repo(db)
		set(t, db, 1, 2, "agents", model.Default)
		if rows, err := system(ctx, r); err != nil || len(rows) != 0 {
			t.Errorf("with none set: %+v, %v", rows, err)
		}
		made := time.Now().Add(-time.Hour).Truncate(time.Second)
		did := func(want []entity.Outcome, changes ...controller.Change) {
			t.Helper()
			if done, stale := saved(t, db, changes...); len(stale) != 0 || !slices.Equal(done, want) {
				t.Errorf("did %+v, refused %v, want %+v", done, stale, want)
			}
		}
		none := entity.Outcome{}
		over := func(v int64) entity.Outcome { return entity.Outcome{Before: entity.Value(v), Written: true} }
		did([]entity.Outcome{over(model.Unlimited), over(model.Unlimited)}, change(2, made, "machines", 4), change(3, made, "agents", 3, model.Unlimited))
		later := made.Add(time.Minute)
		did([]entity.Outcome{over(3)}, change(4, later, "agents", 5, 3))
		rows, err := system(ctx, r)
		if err != nil || len(rows) != 2 || rows[0].ID != 3 || rows[0].Value != 5 || !rows[0].CreatedAt.Equal(made) || !rows[0].UpdatedAt.Equal(later) || rows[1].Kind != "machines" || rows[1].Value != 4 {
			t.Errorf("saved %+v, %v", rows, err)
		}
		// What is saved as it is stays as it was, its time too: a number of
		// days waits a day from when it changed.
		again := later.Add(time.Minute)
		did([]entity.Outcome{{}}, change(8, again, "agents", 5, 5))
		did([]entity.Outcome{{}}, change(8, again, "agents", 5))
		if rows, err := system(ctx, r); err != nil || !rows[0].UpdatedAt.Equal(later) {
			t.Errorf("saved again as it was: %+v, %v", rows, err)
		}
		did([]entity.Outcome{over(4)}, change(5, later, "machines", model.Unlimited, 4))
		did([]entity.Outcome{none}, change(6, later, "machines", model.Unlimited))
		if n := count(t, db, "addon_limits_limits"); n != 2 {
			t.Errorf("%d rows are left, want the agents' and the plan's", n)
		}
	})
}

// A save over a value that is another by now is refused whole, and names every
// such kind. One that sets what is there already overwrites nothing.
func TestSaveOverAChange(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		at := time.Now()
		set(t, db, 1, model.SystemDefault, "agents", 5)
		for name, changes := range map[string][]controller.Change{
			"another number":       {change(2, at, "machines", 9, model.Unlimited), change(3, at, "agents", 9, 4)},
			"there was none":       {change(2, at, "machines", 9, model.Unlimited), change(3, at, "agents", 9, model.Unlimited)},
			"removed meanwhile":    {change(2, at, "machines", 9, 2)},
			"a removal over a set": {change(2, at, "agents", model.Unlimited, 4)},
		} {
			done, stale := saved(t, db, changes...)
			want := changes[len(changes)-1].Kind
			if done != nil || !slices.Equal(stale, []string{want}) || !maps.Equal(values(t, db), map[string]int64{"agents": 5}) {
				t.Errorf("%s: did %+v, refused %v, left %v", name, done, stale, values(t, db))
			}
		}
		if _, stale := saved(t, db, change(2, at, "machines", 1, 7), change(3, at, "agents", 1, 7)); !slices.Equal(stale, []string{"agents", "machines"}) {
			t.Errorf("both changed: refused %v", stale)
		}
		done, stale := saved(t, db, change(2, at, "agents", 5, 4), change(3, at, "machines", model.Unlimited, 7), change(4, at, "things", 1, model.Unlimited))
		if len(stale) != 0 || done[0].Written || done[1].Written || !done[2].Written || !maps.Equal(values(t, db), map[string]int64{"agents": 5, "things": 1}) {
			t.Errorf("what is there already: did %+v, refused %v, left %v", done, stale, values(t, db))
		}
		// A value a later release means something by reads as unlimited.
		set(t, db, 9, model.SystemDefault, "later", -7)
		if done, stale := saved(t, db, change(10, at, "later", 2, model.Unlimited)); len(stale) != 0 || done[0].Before != entity.Unlimited {
			t.Errorf("over a later release's value: %+v, %v", done, stale)
		}
	})
}

// Of two saves at once over the same value, one is made and the other refused
// whole, whether there was a value or not.
func TestTwoSavesAtOnce(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		for round, was := range []int64{model.Unlimited, 1, 2, 3, 4, 5} {
			must(t, db.Exec("DELETE FROM addon_limits_limits").Error)
			if was != model.Unlimited {
				set(t, db, 1, model.SystemDefault, "machines", was)
			}
			var (
				wg    sync.WaitGroup
				stale [2][]string
				mine  = [2]string{"agents", "things"}
			)
			for i := range int64(2) {
				wg.Add(1)
				go func() {
					defer wg.Done()
					// Each has a change of its own too, and they are listed
					// in opposite orders.
					changes := []controller.Change{change(10+i, time.Now(), mine[i], 7, model.Unlimited), change(20+i, time.Now(), "machines", 100+i, was)}
					if i == 1 {
						slices.Reverse(changes)
					}
					var err error
					if _, stale[i], err = controller.SaveLimits(ctx, repo(db), changes); err != nil {
						t.Error(err)
					}
				}()
			}
			wg.Wait()
			won := 0
			if len(stale[0]) > 0 {
				won = 1
			}
			want := map[string]int64{"machines": 100 + int64(won), mine[won]: 7}
			if len(stale[won]) != 0 || !slices.Equal(stale[1-won], []string{"machines"}) || !maps.Equal(values(t, db), want) {
				t.Fatalf("round %d: refused %v, left %v", round, stale, values(t, db))
			}
		}
	})
}

// Where REPEATABLE READ is the database's default, Postgres ends a save over a
// row changed since it began: that one is refused as any other.
func TestSaveOnASnapshot(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		if db.Name() != "postgres" {
			t.Skip("SQLite has no such level")
		}
		set(t, db, 1, model.SystemDefault, "agents", 1)
		for _, was := range [][]int64{{1}, nil} {
			must(t, db.Exec("UPDATE addon_limits_limits SET value = 1").Error)
			var (
				stale []string
				err   error
			)
			_ = db.Transaction(func(tx *gorm.DB) error {
				must(t, tx.Exec("SELECT * FROM addon_limits_limits").Error, db.Exec("UPDATE addon_limits_limits SET value = 2").Error)
				_, stale, err = controller.SaveLimits(ctx, repo(tx), []controller.Change{change(2, time.Now(), "agents", 3, was...)})
				return err
			}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
			if was != nil && (err != nil || !slices.Equal(stale, []string{"agents"})) || was == nil && (err == nil || stale != nil) {
				t.Errorf("over %v: refused %v, %v", was, stale, err)
			}
		}
	})
}

// A database that fails is an error, never a refusal or a save.
func TestSaveWithoutATable(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		must(t, db.Migrator().DropTable(&model.Limit{}))
		done, stale, err := controller.SaveLimits(ctx, repo(db), []controller.Change{change(1, time.Now(), "agents", 1, model.Unlimited)})
		if done != nil || stale != nil || err == nil {
			t.Errorf("saved without a table: %v, %v, %v", done, stale, err)
		}
	})
}

// Those who save one after another at once are each told of the value the one
// before set, so the audit trail has every step, also from the first one.
func TestSaveAtOnce(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		const admins = 8
		var (
			wg     sync.WaitGroup
			mu     sync.Mutex
			before []int64
		)
		for i := range int64(admins) {
			wg.Add(1)
			go func() {
				defer wg.Done()
				done, _, err := controller.SaveLimits(ctx, repo(db), []controller.Change{change(20+i, time.Now(), "agents", i+1)})
				if err != nil {
					t.Error(err)
					return
				}
				mu.Lock()
				defer mu.Unlock()
				before = append(before, int64(done[0].Before))
			}()
		}
		wg.Wait()
		last, ok := values(t, db)["agents"]
		if !ok {
			t.Fatal("nothing was saved")
		}
		// Each value was there once before the next one, but the last.
		slices.Sort(before)
		want := []int64{model.Unlimited}
		for v := range int64(admins) {
			if v+1 != last {
				want = append(want, v+1)
			}
		}
		if !slices.Equal(before, want) {
			t.Errorf("they were told of %v, want %v", before, want)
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
			again, err := controller.WatchJob(ctx, r, "data", "data", at, time.Hour)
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
		if mine, err := controller.StartJob(ctx, r, "data", 1, start, start.Add(time.Minute)); err != nil || !mine {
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
				if ok, err := controller.WatchJob(ctx, r, "data", "data", back, time.Hour); err != nil {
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
		if _, err := controller.WatchJob(ctx, r, "data", "data", back.Add(30*time.Hour), time.Hour); err == nil {
			t.Error("watched without the limits")
		}
		must(t, db.Exec("DROP TABLE addon_limits_jobs").Error)
		if _, err := controller.WatchJob(ctx, r, "data", "data", back, time.Hour); err == nil {
			t.Error("watched without its table")
		}
	})
}
