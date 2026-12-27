// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package repository reads and writes the limits add-on's tables, and counts
// what the server's hold, in small steps. What to read and write is the
// controller's to decide.
package repository

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/agentrq/agentrq-pro/authn"
	"github.com/agentrq/agentrq-pro/limits/internal/model"
)

type (
	// Repository reads and writes the system defaults and whose turn a job is,
	// holds organizations, and counts what they have.
	Repository interface {
		// Transaction runs steps in one transaction: all that they do through
		// the Repository they get is done, or, after an error, none of it.
		Transaction(ctx context.Context, steps func(Repository) error) error

		// ListDefaults are the system defaults that are set, by kind.
		ListDefaults(ctx context.Context) ([]model.Limit, error)
		// GetDefault is the system default for kind; ErrNotFound for none.
		GetDefault(ctx context.Context, kind string) (model.Limit, error)
		// HoldDefault is GetDefault, and nobody else changes the row until the
		// transaction ends.
		HoldDefault(ctx context.Context, kind string) (model.Limit, error)
		// CreateDefault stores l, unless its kind has one, and is whether it
		// did. Another transaction that is adding it is waited for.
		CreateDefault(ctx context.Context, l model.Limit) (bool, error)
		// SaveDefault writes the value of l, and when it was set, to the
		// system default of its kind.
		SaveDefault(ctx context.Context, l model.Limit) error
		// SaveDefaultTime moves when the system default for kind was set to
		// at, where its value is at least least, and is whether there is one.
		SaveDefaultTime(ctx context.Context, kind string, least int64, at time.Time) (bool, error)
		DeleteDefault(ctx context.Context, kind string) error

		// HoldOrganization keeps everyone else who holds the organization that
		// what account makes belongs to waiting until the transaction ends, and
		// is whether there is one.
		HoldOrganization(ctx context.Context, account int64) (bool, error)
		// CountSessions is how many sessions of account's have one of statuses,
		// leaving out those of the kind except.
		CountSessions(ctx context.Context, account int64, statuses []string, except string) (int64, error)
		// CountMachines is how many machines account has.
		CountMachines(ctx context.Context, account int64) (int64, error)
		// ListAccounts are the accounts that have an organization, by id, up
		// to most from after the id after on.
		ListAccounts(ctx context.Context, after int64, most int) ([]int64, error)

		// CreateJob stores the job name, unless it is there.
		CreateJob(ctx context.Context, name string, at time.Time) error
		// SaveJobSeen writes that a server looked at the job name at at, and
		// SaveStaleJobSeen only where none had since before, and is whether it
		// did.
		SaveJobSeen(ctx context.Context, name string, at time.Time) error
		SaveStaleJobSeen(ctx context.Context, name string, before, at time.Time) (bool, error)
		// HoldDueJob gives the job name to by until then, if it is due at now
		// and nobody has it, on any server on the database, and is whether it
		// did.
		HoldDueJob(ctx context.Context, name string, by int64, now, until time.Time) (bool, error)
		// HoldJob keeps it for longer, and is whether it is still by's.
		HoldJob(ctx context.Context, name string, by int64, now, until time.Time) (bool, error)
		// SaveJobEnd gives it back, to be done again from next on, if it is
		// still by's.
		SaveJobEnd(ctx context.Context, name string, by int64, next time.Time) error
	}

	repository struct {
		db func(ctx context.Context) *gorm.DB
	}
)

// New is a Repository on db, the server's database, in the transaction ctx
// carries if any.
func New(db func(ctx context.Context) *gorm.DB) Repository { return &repository{db} }

// Within is a Repository in tx, a transaction of the server's: for what the
// server calls in it.
func Within(tx *gorm.DB) Repository {
	return New(func(context.Context) *gorm.DB { return tx })
}

// ContextOf is the context a transaction of the server's runs in, which what
// the server calls in it goes on in: the root may not read a *gorm.DB itself.
func ContextOf(tx *gorm.DB) context.Context { return tx.Statement.Context }

func (r *repository) conn(ctx context.Context) *gorm.DB { return r.db(ctx).WithContext(ctx) }

func (r *repository) Transaction(ctx context.Context, steps func(Repository) error) error {
	return r.conn(ctx).Transaction(func(tx *gorm.DB) error { return steps(Within(tx)) })
}

// defaults are the system's rows alone.
func defaults(db *gorm.DB) *gorm.DB {
	return db.Model(&model.Limit{}).Where("plan = ?", model.SystemDefault)
}

func (r *repository) ListDefaults(ctx context.Context) ([]model.Limit, error) {
	var out []model.Limit
	err := defaults(r.conn(ctx)).Order("kind").Find(&out).Error
	return out, err
}

func (r *repository) GetDefault(ctx context.Context, kind string) (model.Limit, error) {
	var rows []model.Limit
	err := defaults(r.conn(ctx)).Where("kind = ?", kind).Limit(1).Find(&rows).Error
	if err == nil && len(rows) == 0 {
		err = ErrNotFound
	}
	if err != nil {
		return model.Limit{}, err
	}
	return rows[0], nil
}

// HoldDefault makes the others wait by a write that changes nothing, which
// does on SQLite too.
func (r *repository) HoldDefault(ctx context.Context, kind string) (model.Limit, error) {
	res := defaults(r.conn(ctx)).Where("kind = ?", kind).UpdateColumn("value", gorm.Expr("value"))
	if res.Error != nil {
		return model.Limit{}, res.Error
	}
	if res.RowsAffected == 0 {
		return model.Limit{}, ErrNotFound
	}
	return r.GetDefault(ctx, kind)
}

func (r *repository) CreateDefault(ctx context.Context, l model.Limit) (bool, error) {
	res := r.conn(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "plan"}, {Name: "kind"}}, DoNothing: true}).Create(&l)
	return res.RowsAffected > 0, res.Error
}

func (r *repository) SaveDefault(ctx context.Context, l model.Limit) error {
	return defaults(r.conn(ctx)).Where("kind = ?", l.Kind).Updates(map[string]any{"value": l.Value, "updated_at": l.UpdatedAt}).Error
}

func (r *repository) SaveDefaultTime(ctx context.Context, kind string, least int64, at time.Time) (bool, error) {
	res := defaults(r.conn(ctx)).Where("kind = ? AND value >= ?", kind, least).UpdateColumn("updated_at", at)
	return res.RowsAffected > 0, res.Error
}

func (r *repository) DeleteDefault(ctx context.Context, kind string) error {
	return defaults(r.conn(ctx)).Where("kind = ?", kind).Delete(&model.Limit{}).Error
}

func (r *repository) HoldOrganization(ctx context.Context, account int64) (bool, error) {
	return authn.HoldOrganization(r.conn(ctx), account)
}

func (r *repository) CountSessions(ctx context.Context, account int64, statuses []string, except string) (n int64, err error) {
	err = r.conn(ctx).Model(&model.Session{}).Where("user_id = ? AND status IN ? AND kind <> ?", account, statuses, except).Count(&n).Error
	return n, err
}

func (r *repository) CountMachines(ctx context.Context, account int64) (n int64, err error) {
	err = r.conn(ctx).Model(&model.Machine{}).Where("user_id = ?", account).Count(&n).Error
	return n, err
}

func (r *repository) ListAccounts(ctx context.Context, after int64, most int) ([]int64, error) {
	var out []int64
	// What an account makes belongs to the membership with its own id.
	err := authn.Memberships(r.conn(ctx)).Where("id = user_id AND id > ?", after).Order("id").Limit(most).Pluck("id", &out).Error
	return out, err
}
