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

	"gorm.io/gorm"
)

const (
	// tries is how often the change gives way before it fails.
	tries = 50
	// lockWait is how long a try waits for a row. It is shorter than
	// Postgres' deadlock_timeout (1s): of a deadlock with a request, this
	// change gives up, never the request.
	lockWait = "500ms"
	pause    = 100 * time.Millisecond
	// startLock is the advisory lock of a change made in a build.
	startLock = "7230914465021"
)

// conflicts are the SQLSTATEs of a change that met another: a lock not had
// in time, a deadlock, a serialization failure, and a row the other added
// first.
var conflicts = []string{"55P03", "40P01", "40001", "23505"}

// Run runs fn in a transaction, and again when it met another instance's
// change, for half a minute and more: a build that fails stops the server.
// Instances starting together run theirs one at a time. fn may run more than
// once, so it does nothing outside tx.
func Run(ctx context.Context, db *gorm.DB, fn func(tx *gorm.DB) error) (err error) {
	db = db.WithContext(ctx)
	for range tries {
		if err = once(db, fn); !conflict(err) {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(pause):
		}
	}
	return err
}

// once runs fn in a transaction. It waits for another instance's to end as
// long as that takes, holding nothing yet, and for each row lockWait.
func once(db *gorm.DB, fn func(tx *gorm.DB) error) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if tx.Name() == "postgres" {
			for _, set := range []string{
				"SET LOCAL lock_timeout = 0", "SELECT pg_advisory_xact_lock(" + startLock + ")",
				"SET LOCAL lock_timeout = '" + lockWait + "'",
			} {
				if err := tx.Exec(set).Error; err != nil {
					return err
				}
			}
		}
		return fn(tx)
	})
}

func conflict(err error) bool {
	var state interface{ SQLState() string }
	return errors.Is(err, gorm.ErrDuplicatedKey) || errors.As(err, &state) && slices.Contains(conflicts, state.SQLState())
}
