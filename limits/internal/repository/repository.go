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
		// SaveDefault sets the one for l.Kind to l.Value, l being its row
		// when it has none, and is the value it had: model.Unlimited without
		// one.
		SaveDefault(ctx context.Context, l model.Limit) (before int64, err error)
		// DeleteDefault removes the one for kind, and is the value it had and
		// whether there was one.
		DeleteDefault(ctx context.Context, kind string) (before int64, there bool, err error)

		// Accounts are the accounts that have an organization, by id, up to
		// most from after the id after on.
		Accounts(ctx context.Context, after int64, most int) ([]int64, error)
		// StartJob gives the job name to by until then, if it is due and
		// nobody has it, on any server on the database.
		StartJob(ctx context.Context, name string, by int64, now, until time.Time) (bool, error)
		// HoldJob keeps it for longer, and is whether it is still by's.
		HoldJob(ctx context.Context, name string, by int64, until time.Time) (bool, error)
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

func (r *repository) SaveDefault(ctx context.Context, l model.Limit) (int64, error) {
	l.Plan = model.SystemDefault
	before := model.Unlimited
	err := r.conn(ctx).Transaction(func(tx *gorm.DB) error {
		// Twice at most: a row another admin makes meanwhile is changed.
		for {
			was, there, err := held(tx, l.Kind)
			if err != nil {
				return err
			}
			if there {
				before = was
				return defaults(tx).Where("kind = ?", l.Kind).Updates(map[string]any{"value": l.Value, "updated_at": l.UpdatedAt}).Error
			}
			res := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "plan"}, {Name: "kind"}}, DoNothing: true}).Create(&l)
			if res.Error != nil || res.RowsAffected > 0 {
				return res.Error
			}
		}
	})
	return before, err
}

func (r *repository) DeleteDefault(ctx context.Context, kind string) (before int64, there bool, err error) {
	err = r.conn(ctx).Transaction(func(tx *gorm.DB) error {
		if before, there, err = held(tx, kind); err != nil || !there {
			return err
		}
		return defaults(tx).Where("kind = ?", kind).Delete(&model.Limit{}).Error
	})
	return before, there, err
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
// the system default for its kind. Who takes a place in the same organization
// meanwhile waits here until tx ends, on every server on the database, and
// then counts what tx made too.
func Place(tx *gorm.DB, account int64, k limit.Kind) (int64, bool, error) {
	// Read at each time, so an admin's change counts at once and everywhere.
	var places []int64
	if err := defaults(tx).Where("kind = ? AND value >= 0", k.Key).Pluck("value", &places).Error; err != nil {
		return 0, false, err
	}
	if len(places) == 0 {
		return 0, true, nil
	}
	// A limit is an organization's. Everyone gets theirs before their first
	// request is answered, so only an account being deleted has none.
	held, err := authn.HoldOrganization(tx, account)
	if writtenMeanwhile(err) {
		return 0, false, fmt.Errorf("%w: %w", limit.ErrMeanwhile, err)
	}
	if err != nil || !held {
		return 0, err == nil, err
	}
	n, err := k.Count(tx, account)
	return places[0], n <= places[0], err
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
