// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package retrytx runs a change an add-on makes as it is built, while other
// instances of the server may be serving the same database.
package retrytx

import (
	"context"
	"errors"
	"slices"
	"time"

	zlog "github.com/rs/zerolog/log"
	"gorm.io/gorm"
)

const (
	// lockWait is how long a try waits for a row. Postgres ends a deadlock
	// at the expense of whoever has waited for its deadlock_timeout (1s), so
	// of one with a request this change is the one to go, all but always:
	// the less it waits, the less often a request's time is up meanwhile.
	lockWait = "50ms"
	pause    = 100 * time.Millisecond
	// startLock is the advisory lock of a change made in a build.
	startLock = "7230914465021"
)

var (
	// tries is how often the change gives way before it fails.
	tries = 200
	// turnWait is how long it waits for another instance's to end. One that
	// takes longer may be stuck, and its rows still keep the two apart.
	turnWait = time.Minute
)

// conflicts are the SQLSTATEs of a change that met another: a lock not had
// in time, a deadlock, a serialization failure, and a row the other added
// first.
var conflicts = []string{"55P03", "40P01", "40001", "23505"}

// Run runs fn in a transaction, and again when it met another instance's
// change, for half a minute: a build that fails stops the server. Instances
// starting together run theirs one at a time. fn may run more than once, so
// it does nothing outside tx.
func Run(ctx context.Context, db *gorm.DB, fn func(tx *gorm.DB) error) (err error) {
	db = db.WithContext(ctx)
	wait := time.Now().Add(turnWait)
	for range tries {
		err = db.Transaction(func(tx *gorm.DB) error {
			if tx.Name() == "postgres" {
				if err := turn(ctx, tx, wait); err != nil {
					return err
				}
				if err := tx.Exec("SET LOCAL lock_timeout = '" + lockWait + "'").Error; err != nil {
					return err
				}
			}
			return fn(tx)
		})
		if !conflict(err) || !sleep(ctx) {
			return err
		}
	}
	return err
}

// turn waits, until the time given, for the change of another instance that
// is starting too, and holds others' off until tx ends.
func turn(ctx context.Context, tx *gorm.DB, until time.Time) error {
	for waited := false; ; waited = true {
		var ours bool
		if err := tx.Raw("SELECT pg_try_advisory_xact_lock(" + startLock + ")").Scan(&ours).Error; err != nil || ours {
			return err
		}
		if !waited {
			zlog.Info().Msg("[addons] waiting for another instance that is starting to move its rows")
		}
		if time.Now().After(until) {
			zlog.Warn().Msg("[addons] another instance has been moving its rows for long: going on beside it")
			return nil
		}
		if !sleep(ctx) {
			return ctx.Err()
		}
	}
}

// sleep pauses, and is false when ctx ends first.
func sleep(ctx context.Context) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(pause):
		return true
	}
}

func conflict(err error) bool {
	var state interface{ SQLState() string }
	return errors.Is(err, gorm.ErrDuplicatedKey) || errors.As(err, &state) && slices.Contains(conflicts, state.SQLState())
}
