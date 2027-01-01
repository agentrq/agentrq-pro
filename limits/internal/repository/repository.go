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
	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/limits/internal/model"
)

type (
	// Repository reads and writes the limits and whose turn a job is,
	// holds organizations, and counts what they have.
	Repository interface {
		// Transaction runs steps in one transaction: all that they do through
		// the Repository they get is done, or, after an error, none of it.
		Transaction(ctx context.Context, steps func(Repository) error) error

		// ListLimits are those that are set, by plan and kind: the system's
		// first, whose plan is SystemDefault. ListLimitsOf are those of plans
		// for kind.
		ListLimits(ctx context.Context) ([]model.Limit, error)
		ListLimitsOf(ctx context.Context, kind string, plans []int16) ([]model.Limit, error)
		// HoldLimit is plan's limit of kind, ErrNotFound for none, and nobody
		// else changes the row until the transaction ends.
		HoldLimit(ctx context.Context, plan int16, kind string) (model.Limit, error)
		// CreateLimit stores l, unless its plan has one of its kind, and is
		// whether it did. Another transaction that is adding it is waited for.
		CreateLimit(ctx context.Context, l model.Limit) (bool, error)
		// SaveLimit writes the value of l, and when it was set, to its plan's
		// limit of its kind.
		SaveLimit(ctx context.Context, l model.Limit) error
		// SaveLimitTimes moves when the limits of kind were set to at, every
		// plan's whose value is at least least, and is whether there is one.
		SaveLimitTimes(ctx context.Context, kind string, least int64, at time.Time) (bool, error)
		DeleteLimit(ctx context.Context, plan int16, kind string) error

		// ListMemberships are those of accounts that are in an organization,
		// in the order of the organizations.
		ListMemberships(ctx context.Context, accounts []int64) ([]model.Membership, error)
		// HoldOrganization keeps everyone else who holds the organization that
		// what account makes belongs to waiting until the transaction ends, and
		// is whether there is one.
		HoldOrganization(ctx context.Context, account int64) (bool, error)
		// CountSessions is how many sessions of account's have one of statuses,
		// leaving out those of the kind except.
		CountSessions(ctx context.Context, account int64, statuses []string, except string) (int64, error)
		// CountSessionsBy is CountSessions of each of accounts that has any.
		CountSessionsBy(ctx context.Context, accounts []int64, statuses []string, except string) (map[int64]int64, error)
		// CountSessionsOfEach is CountSessions of each account of the
		// organization that has such a session, in no order.
		CountSessionsOfEach(ctx context.Context, organizationID int64, statuses []string, except string) ([]int64, error)
		// CountMachines is how many machines account has.
		CountMachines(ctx context.Context, account int64) (int64, error)
		// CountMachinesBy is CountMachines of each of accounts that has any.
		CountMachinesBy(ctx context.Context, accounts []int64) (map[int64]int64, error)
		// ListAccounts are the accounts of the organizations, the frozen ones
		// too, by id, up to most from after the id after on.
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

// one is plan's limit of kind.
func one(db *gorm.DB, plan int16, kind string) *gorm.DB {
	return db.Model(&model.Limit{}).Where("plan = ? AND kind = ?", plan, kind)
}

func (r *repository) ListLimits(ctx context.Context) (out []model.Limit, err error) {
	err = r.conn(ctx).Order("plan, kind").Find(&out).Error
	return out, err
}

func (r *repository) ListLimitsOf(ctx context.Context, kind string, plans []int16) (out []model.Limit, err error) {
	err = r.conn(ctx).Where("kind = ? AND plan IN ?", kind, plans).Order("plan").Find(&out).Error
	return out, err
}

// HoldLimit makes the others wait by a write that changes nothing, which does
// on SQLite too.
func (r *repository) HoldLimit(ctx context.Context, plan int16, kind string) (model.Limit, error) {
	res := one(r.conn(ctx), plan, kind).UpdateColumn("value", gorm.Expr("value"))
	if res.Error != nil {
		return model.Limit{}, res.Error
	}
	if res.RowsAffected == 0 {
		return model.Limit{}, ErrNotFound
	}
	var row model.Limit
	err := one(r.conn(ctx), plan, kind).Take(&row).Error
	return row, err
}

func (r *repository) CreateLimit(ctx context.Context, l model.Limit) (bool, error) {
	res := r.conn(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "plan"}, {Name: "kind"}}, DoNothing: true}).Create(&l)
	return res.RowsAffected > 0, res.Error
}

func (r *repository) SaveLimit(ctx context.Context, l model.Limit) error {
	return one(r.conn(ctx), l.Plan, l.Kind).Updates(map[string]any{"value": l.Value, "updated_at": l.UpdatedAt}).Error
}

func (r *repository) SaveLimitTimes(ctx context.Context, kind string, least int64, at time.Time) (bool, error) {
	res := r.conn(ctx).Model(&model.Limit{}).Where("kind = ? AND value >= ?", kind, least).UpdateColumn("updated_at", at)
	return res.RowsAffected > 0, res.Error
}

func (r *repository) DeleteLimit(ctx context.Context, plan int16, kind string) error {
	return one(r.conn(ctx), plan, kind).Delete(&model.Limit{}).Error
}

func (r *repository) ListMemberships(ctx context.Context, accounts []int64) (out []model.Membership, err error) {
	err = authn.Memberships(r.conn(ctx)).Where("id IN ?", accounts).Order("organization_id, id").Scan(&out).Error
	return out, err
}

func (r *repository) HoldOrganization(ctx context.Context, account int64) (bool, error) {
	return authn.HoldOrganization(r.conn(ctx), account)
}

func (r *repository) CountSessions(ctx context.Context, account int64, statuses []string, except string) (n int64, err error) {
	err = r.conn(ctx).Model(&model.Session{}).Where("user_id = ? AND status IN ? AND kind <> ?", account, statuses, except).Count(&n).Error
	return n, err
}

func (r *repository) CountSessionsBy(ctx context.Context, accounts []int64, statuses []string, except string) (map[int64]int64, error) {
	return limit.CountByAccount(r.conn(ctx).Model(&model.Session{}).Where("user_id IN ? AND status IN ? AND kind <> ?", accounts, statuses, except))
}

func (r *repository) CountSessionsOfEach(ctx context.Context, organizationID int64, statuses []string, except string) (out []int64, err error) {
	db := r.conn(ctx)
	err = db.Model(&model.Session{}).Select("COUNT(*)").Where("user_id IN (?) AND status IN ? AND kind <> ?", authn.OrganizationAccounts(db, organizationID), statuses, except).
		Group("user_id").Scan(&out).Error
	return out, err
}

func (r *repository) CountMachines(ctx context.Context, account int64) (n int64, err error) {
	err = r.conn(ctx).Model(&model.Machine{}).Where("user_id = ?", account).Count(&n).Error
	return n, err
}

func (r *repository) CountMachinesBy(ctx context.Context, accounts []int64) (map[int64]int64, error) {
	return limit.CountByAccount(r.conn(ctx).Model(&model.Machine{}).Where("user_id IN ?", accounts))
}

func (r *repository) ListAccounts(ctx context.Context, after int64, most int) ([]int64, error) {
	var out []int64
	db := r.conn(ctx)
	err := db.Raw("SELECT id FROM (?) AS a WHERE id > ? ORDER BY id LIMIT ?", authn.OrganizationAccounts(db, authn.Organizations(db)), after, most).Scan(&out).Error
	return out, err
}
