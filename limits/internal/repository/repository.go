// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package repository reads and writes the limits add-on's table, and counts
// what the server's hold.
package repository

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/agentrq/agentrq-pro/authn"
	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/limits/internal/model"
)

type (
	// Repository reads and writes the system defaults, and whose turn a job
	// is.
	Repository interface {
		// Defaults are the system defaults that are set.
		Defaults(ctx context.Context) ([]model.Limit, error)
		// SaveDefaults makes the changes, all of them or none, and is what each
		// did. stale are the kinds whose value is neither the one the change
		// was made over nor the one it sets: with any, nothing is written.
		SaveDefaults(ctx context.Context, changes []model.Change) (done []model.Outcome, stale []string, err error)

		// Accounts are the accounts that have an organization, by id, up to
		// most from after the id after on.
		Accounts(ctx context.Context, after int64, most int) ([]int64, error)
		// WatchJob records that a server looks at the job name now. Where none
		// has for longer than away, as with the add-on off, the servers down or
		// their clock moved on, the system default for kind counts as set now,
		// and that is what it answers.
		WatchJob(ctx context.Context, name, kind string, now time.Time, away time.Duration) (bool, error)
		// StartJob gives the job name to by until then, if it is due and
		// nobody has it, on any server on the database.
		StartJob(ctx context.Context, name string, by int64, now, until time.Time) (bool, error)
		// HoldJob keeps it for longer, and is whether it is still by's.
		HoldJob(ctx context.Context, name string, by int64, now, until time.Time) (bool, error)
		// EndJob gives it back, to be done again from next on.
		EndJob(ctx context.Context, name string, by int64, next time.Time) error
	}

	repository struct {
		db func(ctx context.Context) *gorm.DB
	}
)

// New is a Repository on db, the server's database, in the transaction ctx
// carries if any.
func New(db func(ctx context.Context) *gorm.DB) Repository { return &repository{db} }

// defaults are the system's rows alone.
func defaults(db *gorm.DB) *gorm.DB {
	return db.Model(&model.Limit{}).Where("plan = ?", model.SystemDefault)
}

func (r *repository) conn(ctx context.Context) *gorm.DB { return r.db(ctx).WithContext(ctx) }

func (r *repository) Defaults(ctx context.Context) ([]model.Limit, error) {
	var out []model.Limit
	err := defaults(r.conn(ctx)).Order("kind").Find(&out).Error
	return out, err
}

// errStale rolls a save back.
const errStale err = "limits: a value is another by now"

type err string

func (e err) Error() string { return string(e) }

func (r *repository) SaveDefaults(ctx context.Context, changes []model.Change) (done []model.Outcome, stale []string, err error) {
	// Rows are held in one order, so that two saves never wait for each other.
	order := make([]int, len(changes))
	for i := range order {
		order[i] = i
	}
	slices.SortFunc(order, func(a, b int) int { return strings.Compare(changes[a].Kind, changes[b].Kind) })
	done = make([]model.Outcome, len(changes))
	err = r.conn(ctx).Transaction(func(tx *gorm.DB) error {
		for _, i := range order {
			outcome, changed, err := save(tx, changes[i])
			// Under REPEATABLE READ, Postgres ends who waited for a row so.
			if writtenMeanwhile(err) && changes[i].Was != nil {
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
func save(tx *gorm.DB, c model.Change) (out model.Outcome, changed bool, err error) {
	c.Plan = model.SystemDefault
	// Twice at most: a row another admin makes meanwhile is read.
	for {
		before, there, err := held(tx, c.Kind)
		if err != nil {
			return out, false, err
		}
		if before < 0 {
			before = model.Unlimited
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
			return out, false, defaults(tx).Where("kind = ?", c.Kind).Delete(&model.Limit{}).Error
		case there && before == c.Value:
			// No change: a number of days waits a day from when it changed.
			return model.Outcome{}, false, nil
		case there:
			return out, false, defaults(tx).Where("kind = ?", c.Kind).Updates(map[string]any{"value": c.Value, "updated_at": c.UpdatedAt}).Error
		}
		res := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "plan"}, {Name: "kind"}}, DoNothing: true}).Create(&c.Limit)
		if res.Error != nil || res.RowsAffected > 0 {
			return out, false, res.Error
		}
	}
}

// held is the value of the system default for kind, which nobody else changes
// until tx ends: the write that changes nothing makes them wait, on SQLite too.
func held(tx *gorm.DB, kind string) (int64, bool, error) {
	res := defaults(tx).Where("kind = ?", kind).UpdateColumn("value", gorm.Expr("value"))
	if res.Error != nil || res.RowsAffected == 0 {
		return model.Unlimited, false, res.Error
	}
	var row model.Limit
	err := defaults(tx).Where("kind = ?", kind).Take(&row).Error
	return row.Value, true, err
}

// Place is a limit.Keeper: whether what tx made last, for account, is within
// the system default for its kind. Who takes a place in the same organization,
// or in that of one of others, meanwhile waits here until tx ends, on every
// server on the database, and then counts what tx made too.
func Place(tx *gorm.DB, account int64, others []int64, k limit.Kind) (places, over int64, err error) {
	// Read at each time, so an admin's change counts at once and everywhere.
	var set []int64
	if err := defaults(tx).Where("kind = ? AND value >= 0", k.Key).Pluck("value", &set).Error; err != nil || len(set) == 0 {
		return 0, 0, err
	}
	// A limit is an organization's. Everyone gets theirs before their first
	// request is answered, so only an account being deleted has none. Always
	// held in the order of the accounts, or two people who share a team would
	// each wait for the other.
	asked := false
	for _, a := range slices.Compact(slices.Sorted(slices.Values(append([]int64{account}, others...)))) {
		held, err := authn.HoldOrganization(tx, a)
		if writtenMeanwhile(err) {
			return 0, 0, fmt.Errorf("%w: %w", limit.ErrMeanwhile, err)
		}
		if err != nil {
			return 0, 0, err
		}
		asked = asked || held && a == account
	}
	if !asked {
		return 0, 0, nil
	}
	n, err := k.Count(tx, account)
	return set[0], max(n-set[0], 0), err
}

// writtenMeanwhile is whether err is another transaction's doing, which a new
// one gets past. Where the operator made REPEATABLE READ the database's
// default, Postgres ends whoever waited for the organization's row so, as what
// they see is from before the wait. The transaction is the server's, so it
// cannot be started over here.
func writtenMeanwhile(err error) bool {
	var pg interface{ SQLState() string }
	return errors.As(err, &pg) && (pg.SQLState() == "40001" || pg.SQLState() == "40P01") // serialization failure, deadlock
}
