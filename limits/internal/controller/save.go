// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/agentrq/agentrq-pro/limits/internal/entity"
	"github.com/agentrq/agentrq-pro/limits/internal/mapper"
	"github.com/agentrq/agentrq-pro/limits/internal/model"
	"github.com/agentrq/agentrq-pro/limits/internal/repository"
)

// errStale rolls a save back.
const errStale err = "limits: a value is another by now"

// Change is a change to make, and the row it stores.
type Change struct {
	entity.Change
	Row model.Limit
}

// SaveDefaults makes the changes, all of them or none, in one transaction, and
// is what each did. stale are the kinds whose value is neither the one the
// change was made over nor the one it sets: with any, nothing is written.
func SaveDefaults(ctx context.Context, r repository.Repository, changes []Change) (done []entity.Outcome, stale []string, err error) {
	// Rows are held in one order, so that two saves never wait for each other.
	order := make([]int, len(changes))
	for i := range order {
		order[i] = i
	}
	slices.SortFunc(order, func(a, b int) int { return strings.Compare(changes[a].Kind, changes[b].Kind) })
	done = make([]entity.Outcome, len(changes))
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
func save(ctx context.Context, tx repository.Repository, c Change) (out entity.Outcome, changed bool, err error) {
	c.Row.Plan = model.SystemDefault
	// Twice at most: a row another admin makes meanwhile is read.
	for {
		row, err := tx.HoldDefault(ctx, c.Kind)
		there := !errors.Is(err, repository.ErrNotFound)
		if there && err != nil {
			return out, false, err
		}
		before := entity.Unlimited
		if there {
			before = mapper.ValueToEntityFromModel(row.Value)
		}
		out = entity.Outcome{Before: before, Written: true}
		switch {
		case c.Was != nil && before != *c.Was:
			// Who sets what is there already overwrites nothing.
			return entity.Outcome{}, before != c.Value, nil
		case c.Value == entity.Unlimited:
			if !there {
				return entity.Outcome{}, false, nil
			}
			return out, false, tx.DeleteDefault(ctx, c.Kind)
		case there && before == c.Value:
			// No change: a number of days waits a day from when it changed.
			return entity.Outcome{}, false, nil
		case there:
			return out, false, tx.SaveDefault(ctx, c.Row)
		}
		created, err := tx.CreateDefault(ctx, c.Row)
		if err != nil || created {
			return out, false, err
		}
	}
}
