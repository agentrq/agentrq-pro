// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package retrytx_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/internal/accountid/accountidtest"
	"github.com/agentrq/agentrq-pro/internal/retrytx"
	"github.com/agentrq/agentrq/backend/addon/servertest"
)

// stateErr is an error as Postgres' driver gives it.
type stateErr string

func (e stateErr) Error() string    { return "SQLSTATE " + string(e) }
func (e stateErr) SQLState() string { return string(e) }

type row struct {
	ID int64
	N  int
}

func (row) TableName() string { return "retry_rows" }

// start is a server's database with two rows.
func start(t *testing.T, config map[string]string) *gorm.DB {
	t.Helper()
	db := servertest.Start(t, servertest.Options{Config: config}).DB()
	if err := errors.Join(db.AutoMigrate(&row{}), db.Create([]row{{ID: 1}, {ID: 2}}).Error); err != nil {
		t.Fatal(err)
	}
	return db
}

func add(tx *gorm.DB, id int64) error {
	return tx.Model(&row{}).Where("id = ?", id).UpdateColumn("n", gorm.Expr("n + 1")).Error
}

func counts(t *testing.T, db *gorm.DB) (n [2]int) {
	t.Helper()
	var rows []row
	if err := db.Order("id").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	return [2]int{rows[0].N, rows[1].N}
}

// A change that met another is made again from its start, a while; any other
// failure is passed on at once, and nothing of a failed try is kept.
func TestRun(t *testing.T) {
	down := errors.New("database unavailable")
	retrytx.Limit(t, 5, time.Minute)
	accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		db := start(t, config)
		want := 0
		for _, c := range []struct {
			name  string
			err   error
			fails int
			ends  error
			runs  int
		}{
			{"no failure", nil, 0, nil, 1},
			{"a lock not had", stateErr("55P03"), 1, nil, 2},
			{"a deadlock", stateErr("40P01"), 2, nil, 3},
			{"a row there already", gorm.ErrDuplicatedKey, 1, nil, 2},
			{"another state", stateErr("42P01"), 1, stateErr("42P01"), 1},
			{"another failure", down, 1, down, 1},
			{"a conflict that stays", stateErr("23505"), 99, stateErr("23505"), 5},
		} {
			runs := 0
			err := retrytx.Run(context.Background(), db, func(tx *gorm.DB) error {
				runs++
				if err := add(tx, 1); err != nil {
					return err
				}
				if runs <= c.fails {
					return c.err
				}
				return nil
			})
			if c.ends == nil {
				want++
			}
			if got := counts(t, db); !errors.Is(err, c.ends) || runs != c.runs || got[0] != want {
				t.Errorf("%s: %v after %d runs, the row at %d; want %v, %d, %d", c.name, err, runs, got[0], c.ends, c.runs, want)
			}
		}

		// A server told to stop does not go on trying.
		ctx, cancel := context.WithCancel(context.Background())
		runs := 0
		if err := retrytx.Run(ctx, db, func(*gorm.DB) error { runs++; cancel(); return stateErr("40P01") }); err == nil || runs != 1 {
			t.Errorf("stopped: %v after %d runs", err, runs)
		}
	})
}

// Of a deadlock with a request on another instance the request goes through
// at its first try, and so does the change once the request is over.
func TestRunGivesWayInADeadlock(t *testing.T) {
	accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		db := start(t, config)
		if db.Name() != "postgres" {
			t.Skip("SQLite takes one writer at a time")
		}
		hasOne, hasTwo := make(chan struct{}), make(chan struct{})
		request := make(chan error, 1)
		go func() {
			request <- db.Transaction(func(tx *gorm.DB) error {
				if err := add(tx, 1); err != nil {
					return err
				}
				close(hasOne)
				<-hasTwo
				return add(tx, 2)
			})
		}()
		<-hasOne
		runs := 0
		err := retrytx.Run(context.Background(), db, func(tx *gorm.DB) error {
			runs++
			if err := add(tx, 2); err != nil {
				return err
			}
			if runs == 1 {
				close(hasTwo)
				time.Sleep(50 * time.Millisecond)
			}
			return add(tx, 1)
		})
		if e := <-request; e != nil || err != nil || runs < 2 || counts(t, db) != [2]int{2, 2} {
			t.Errorf("the request: %v; the change: %v after %d runs; the rows %v", e, err, runs, counts(t, db))
		}
	})
}

// Of two instances starting together the second waits for the first, however
// long it takes, and then makes its change at once.
func TestRunWaitsItsTurn(t *testing.T) {
	accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		db := start(t, config)
		if db.Name() != "postgres" {
			t.Skip("SQLite takes one writer at a time")
		}
		in := make(chan struct{})
		first := make(chan error, 1)
		var ended atomic.Bool
		go func() {
			first <- retrytx.Run(context.Background(), db, func(*gorm.DB) error {
				close(in)
				time.Sleep(1200 * time.Millisecond) // more than two waits for a row
				ended.Store(true)
				return nil
			})
		}()
		<-in
		runs := 0
		err := retrytx.Run(context.Background(), db, func(*gorm.DB) error {
			runs++
			if !ended.Load() {
				t.Error("it did not wait")
			}
			return nil
		})
		if e := <-first; e != nil || err != nil || runs != 1 {
			t.Errorf("the first: %v; the second: %v after %d runs", e, err, runs)
		}
	})
}

// One whose transaction never ends, as on a host that hangs, does not keep
// another from starting; and a server told to stop does not wait for it.
func TestRunDoesNotWaitForEver(t *testing.T) {
	accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		db := start(t, config)
		if db.Name() != "postgres" {
			t.Skip("SQLite takes one writer at a time")
		}
		if err := retrytx.Run(context.Background(), db, func(*gorm.DB) error {
			ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
			defer cancel()
			if err := retrytx.Run(ctx, db, func(*gorm.DB) error { t.Error("it ran, though told to stop"); return nil }); err == nil {
				t.Error("told to stop, it says it made its change")
			}
			retrytx.Limit(t, 1, 200*time.Millisecond)
			return retrytx.Run(context.Background(), db, func(tx *gorm.DB) error { return add(tx, 1) })
		}); err != nil || counts(t, db)[0] != 1 {
			t.Errorf("beside one that hangs: %v, the rows %v", err, counts(t, db))
		}
	})
}

// A transaction whose turn or lock wait cannot be had is not run.
func TestRunSaysTheWaitFailed(t *testing.T) {
	down := errors.New("database unavailable")
	accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		db := start(t, config)
		if db.Name() != "postgres" {
			t.Skip("SQLite has no lock wait")
		}
		fail := func(tx *gorm.DB) { _ = tx.AddError(down) }
		for name, register := range map[string]func() error{
			"the lock wait": func() error { return db.Callback().Raw().Before("gorm:raw").Register("test:raw", fail) },
			"the turn":      func() error { return db.Callback().Row().Before("gorm:row").Register("test:row", fail) },
		} {
			if err := register(); err != nil {
				t.Fatal(err)
			}
			if err := retrytx.Run(context.Background(), db, func(*gorm.DB) error { t.Error("it ran"); return nil }); !errors.Is(err, down) {
				t.Errorf("%s: err = %v", name, err)
			}
			_ = db.Callback().Raw().Remove("test:raw")
		}
	})
}
