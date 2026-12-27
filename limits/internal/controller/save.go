// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/agentrq/agentrq-pro/limits/internal/model"
	"github.com/agentrq/agentrq-pro/limits/internal/repository"
)

// errStale rolls a save back.
const errStale err = "limits: a value is another by now"

// SaveDefaults makes the changes, all of them or none, in one transaction, and
// is what each did. stale are the kinds whose value is neither the one the
// change was made over nor the one it sets: with any, nothing is written.
func SaveDefaults(ctx context.Context, r repository.Repository, changes []model.Change) (done []model.Outcome, stale []string, err error) {
	// Rows are held in one order, so that two saves never wait for each other.
	order := make([]int, len(changes))
	for i := range order {
		order[i] = i
	}
	slices.SortFunc(order, func(a, b int) int { return strings.Compare(changes[a].Kind, changes[b].Kind) })
	done = make([]model.Outcome, len(changes))
	err = r.Transaction(ctx, func(tx repository.Repository) error {
		for _, i := range order {
			outcome, changed, err := save(ctx, tx, changes[i])
			// Under REPEATABLE READ, Postgres ends who waited for a row so.
			if repository.WrittenMeanwhile(err) && changes[i].Was != nil {
				stale = append(stale, changes[i].Kind)
				return errStale
			}
			if err != nil {
				return err
			}
			if done[i] = outcome; changed {
				stale = append(stale, changes[i].Kind)
			}
		}
		if len(stale) > 0 {
			return errStale
		}
		return nil
	})
	if errors.Is(err, errStale) {
		return nil, stale, nil
	}
	if err != nil {
		return nil, nil, err
	}
	return done, nil, nil
}

// save makes one change in tx; changed is that it is refused, as its value is
// another by now.
func save(ctx context.Context, tx repository.Repository, c model.Change) (out model.Outcome, changed bool, err error) {
	c.Plan = model.SystemDefault
	// Twice at most: a row another admin makes meanwhile is read.
	for {
		row, err := tx.HoldDefault(ctx, c.Kind)
		there := !errors.Is(err, repository.ErrNotFound)
		if there && err != nil {
			return out, false, err
		}
		before := model.Unlimited
		if there && row.Value >= 0 {
			before = row.Value
		}
		out = model.Outcome{Before: before, Written: true}
		switch {
		case c.Was != nil && before != *c.Was:
			// Who sets what is there already overwrites nothing.
			return model.Outcome{}, before != c.Value, nil
		case c.Value == model.Unlimited:
			if !there {
				return model.Outcome{}, false, nil
			}
			return out, false, tx.DeleteDefault(ctx, c.Kind)
		case there && before == c.Value:
			// No change: a number of days waits a day from when it changed.
			return model.Outcome{}, false, nil
		case there:
			return out, false, tx.SaveDefault(ctx, c.Limit)
		}
		created, err := tx.CreateDefault(ctx, c.Limit)
		if err != nil || created {
			return out, false, err
		}
	}
}
