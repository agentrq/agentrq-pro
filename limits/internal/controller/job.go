// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"time"

	"github.com/agentrq/agentrq-pro/limits/internal/repository"
)

// WatchJob records that a server looks at the job name now. Where none has for
// longer than away, as with the add-on off, the servers down or their clock
// moved on, the system default for kind counts as set now, and that is what it
// answers.
func WatchJob(ctx context.Context, r repository.Repository, name, kind string, now time.Time, away time.Duration) (bool, error) {
	again := false
	err := r.Transaction(ctx, func(tx repository.Repository) error {
		if err := tx.CreateJob(ctx, name, now); err != nil {
			return err
		}
		// The first write holds the row, so that no other server finds it
		// looked at before the number is set again.
		unseen, err := tx.SaveStaleJobSeen(ctx, name, now.Add(-away), now)
		switch {
		case err != nil:
			return err
		case !unseen:
			return tx.SaveJobSeen(ctx, name, now)
		}
		// A value below 0 is no number, so there is nothing to wait for.
		again, err = tx.SaveDefaultTime(ctx, kind, 0, now)
		return err
	})
	return again && err == nil, err
}

// StartJob gives the job name to by until then, if it is due and nobody has it,
// on any server on the database.
func StartJob(ctx context.Context, r repository.Repository, name string, by int64, now, until time.Time) (bool, error) {
	if err := r.CreateJob(ctx, name, now); err != nil {
		return false, err
	}
	return r.HoldDueJob(ctx, name, by, now, until)
}
