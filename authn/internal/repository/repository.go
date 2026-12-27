// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package repository reads and writes the sign-in add-on's tables.
package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync/atomic"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/agentrq/agentrq-pro/authn/internal/model"
)

const (
	// batch is how many rows one INSERT writes.
	batch = 500
	// attempts is how many times CreateMissingPersonal starts over when
	// another instance writes the same rows.
	attempts = 10
)

type (
	// Repository reads and writes organizations and their members.
	Repository interface {
		// PersonalID is the id of a person's Personal organization;
		// ErrNotFound when they have none yet.
		PersonalID(ctx context.Context, userID int64) (int64, error)
		// CreatePersonal stores p, and reports whether it did: not when the
		// person has one already. ErrNotFound when there is no such account.
		CreatePersonal(ctx context.Context, p model.Personal) (bool, error)
		// CreateMissingPersonal stores what personal gives for each account
		// without a Personal organization, all of them or, when any account
		// would still not have one, none: ErrCounts.
		CreateMissingPersonal(ctx context.Context, personal func(userID int64) model.Personal) (model.Counts, error)
		// Organization is an organization and its members, the first to join
		// first; ErrNotFound when there is none. It does not ask who reads.
		Organization(ctx context.Context, id int64) (model.Organization, []model.Member, error)
		// MoveAccounts is MoveAccount for each, in turn, all or none.
		MoveAccounts(ctx context.Context, moves []model.Move) error
	}

	// Params are what New makes a Repository from.
	Params struct {
		// DB is the server's database, in the transaction ctx carries if any.
		DB func(ctx context.Context) *gorm.DB
		// Accounts selects the id of every account there is, in tx.
		Accounts func(tx *gorm.DB) *gorm.DB
	}

	repository struct{ Params }
)

// New is a Repository on p's database.
func New(p Params) Repository { return &repository{p} }

// Memberships selects who is in which organization: id, organization_id and
// user_id.
func Memberships(db *gorm.DB) *gorm.DB {
	return db.Model(&model.Member{}).Select("id", "organization_id", "user_id")
}

// Admins selects the admins among them: organization_id and user_id.
func Admins(db *gorm.DB) *gorm.DB {
	return db.Model(&model.Member{}).Select("organization_id", "user_id").Where("role = ?", model.RoleAdmin)
}

// HoldPersonal holds the account's Personal organization until tx ends, and is
// whether it has one. The write changes nothing: on Postgres it locks the row,
// and on SQLite it takes the one writer's lock.
func HoldPersonal(tx *gorm.DB, userID int64) (bool, error) {
	res := tx.Model(&model.Organization{}).
		Where("id = (?)", tx.Model(&model.Member{}).Select("organization_id").Where("id = ?", userID)).
		UpdateColumn("plan", gorm.Expr("plan"))
	return res.RowsAffected > 0, res.Error
}

// Organizations selects the id of every organization.
func Organizations(db *gorm.DB) *gorm.DB {
	return db.Model(&model.Organization{}).Select("id")
}

// OrganizationNames selects every organization's id and name.
func OrganizationNames(db *gorm.DB) *gorm.DB {
	return db.Model(&model.Organization{}).Select("id", "name")
}

func (r *repository) conn(ctx context.Context) *gorm.DB { return r.DB(ctx).WithContext(ctx) }

func (r *repository) PersonalID(ctx context.Context, userID int64) (int64, error) {
	var ids []int64
	if err := r.conn(ctx).Model(&model.Member{}).Where("id = ?", userID).Pluck("organization_id", &ids).Error; err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, ErrNotFound
	}
	return ids[0], nil
}

func (r *repository) CreatePersonal(ctx context.Context, p model.Personal) (bool, error) {
	created := false
	err := r.conn(ctx).Transaction(func(tx *gorm.DB) error {
		// The membership first: of two at once the second waits here for the
		// first, then finds its row.
		res := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&p.Member)
		if res.Error != nil || res.RowsAffected == 0 {
			return res.Error
		}
		var there int64
		if err := tx.Table("(?) AS a", r.Accounts(tx)).Where("a.id = ?", p.Member.UserID).Count(&there).Error; err != nil {
			return err
		}
		if there == 0 {
			return ErrNotFound
		}
		if err := tx.Create(&p.Organization).Error; err != nil {
			return err
		}
		created = true
		if made := onNewOrganization.Load(); made != nil && *made != nil {
			return (*made)(tx, p.Organization.ID)
		}
		return nil
	})
	return created && err == nil, err
}

func (r *repository) CreateMissingPersonal(ctx context.Context, personal func(userID int64) model.Personal) (model.Counts, error) {
	for attempt := 1; ; attempt++ {
		var c model.Counts
		err := r.conn(ctx).Transaction(func(tx *gorm.DB) (err error) {
			if err := writeFirst(tx); err != nil {
				return err
			}
			c, err = r.createMissingPersonal(tx, personal)
			return err
		}, snapshot(r.conn(ctx))...)
		if !writtenMeanwhile(err) || attempt == attempts {
			return c, err
		}
	}
}

func (r *repository) createMissingPersonal(tx *gorm.DB, personal func(userID int64) model.Personal) (model.Counts, error) {
	var c model.Counts
	var missing []int64
	if err := tx.Table("(?) AS a", r.Accounts(tx)).Joins("LEFT JOIN addon_authn_members AS m ON m.id = a.id").
		Where("m.id IS NULL").Order("a.id").Pluck("a.id", &missing).Error; err != nil {
		return c, err
	}
	if len(missing) > 0 {
		organizations, members := make([]model.Organization, len(missing)), make([]model.Member, len(missing))
		for i, userID := range missing {
			p := personal(userID)
			organizations[i], members[i] = p.Organization, p.Member
		}
		// A membership another instance stores meanwhile fails this one on
		// Postgres, by the snapshot, as a conflict to start over from.
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(members, batch).Error; err != nil {
			return c, err
		}
		if err := tx.CreateInBatches(organizations, batch).Error; err != nil {
			return c, err
		}
	}
	if err := tx.Table("(?) AS a", r.Accounts(tx)).
		Joins("LEFT JOIN addon_authn_members AS m ON m.id = a.id AND m.user_id = a.id AND m.role = ?", model.RoleAdmin).
		Joins("LEFT JOIN addon_authn_organizations AS o ON o.id = m.organization_id").
		Select("COUNT(*) AS accounts, COUNT(m.id) AS members, COUNT(DISTINCT o.id) AS organizations").Scan(&c).Error; err != nil {
		return c, err
	}
	if c.Members != c.Accounts || c.Organizations != c.Accounts {
		return c, fmt.Errorf("%w: %d accounts, %d admins of their own, %d organizations", ErrCounts, c.Accounts, c.Members, c.Organizations)
	}
	c.Created = int64(len(missing))
	return c, nil
}

// onNewOrganization is OnNewOrganization's.
var onNewOrganization atomic.Pointer[func(tx *gorm.DB, id int64) error]

// OnNewOrganization has f run in the transaction that makes an organization
// for somebody who has just come; nil for none.
func OnNewOrganization(f func(tx *gorm.DB, id int64) error) { onNewOrganization.Store(&f) }

// writeFirst makes a transaction that reads before it writes start with a
// write, of nothing. On SQLite it then waits for another's write; begun with
// a read, it would fail with "database is locked" when one lands in between,
// as an operator's DSN need not have _txlock=immediate.
func writeFirst(tx *gorm.DB) error {
	return tx.Model(&model.Member{}).Where("id = 0").UpdateColumn("role", gorm.Expr("role")).Error
}

// snapshot has a Postgres transaction see one moment, so that an account
// signing up meanwhile is in all of its counts or in none. SQLite's always
// does.
func snapshot(db *gorm.DB) []*sql.TxOptions {
	if db.Name() == "postgres" {
		return []*sql.TxOptions{{Isolation: sql.LevelRepeatableRead}}
	}
	return nil
}

// writtenMeanwhile is whether err is another transaction's doing, which a new
// one gets past.
func writtenMeanwhile(err error) bool {
	var pg interface{ SQLState() string }
	return errors.As(err, &pg) && (pg.SQLState() == "40001" || pg.SQLState() == "40P01") // serialization failure, deadlock
}

func (r *repository) Organization(ctx context.Context, id int64) (model.Organization, []model.Member, error) {
	var found []model.Organization
	if err := r.conn(ctx).Where("id = ?", id).Find(&found).Error; err != nil {
		return model.Organization{}, nil, err
	}
	if len(found) == 0 {
		return model.Organization{}, nil, ErrNotFound
	}
	var members []model.Member
	if err := r.conn(ctx).Where("organization_id = ?", id).Order("created_at, id").Find(&members).Error; err != nil {
		return model.Organization{}, nil, err
	}
	return found[0], members, nil
}

func (r *repository) MoveAccounts(ctx context.Context, moves []model.Move) error {
	return r.conn(ctx).Transaction(func(tx *gorm.DB) error {
		if err := writeFirst(tx); err != nil {
			return err
		}
		for _, m := range moves {
			if err := MoveAccount(tx, m.OldID, m.NewID); err != nil {
				return err
			}
		}
		return nil
	})
}

// MoveAccount moves the memberships of the account oldID to newID, in tx, the
// Personal one's own id with it. Again, it finds nothing to move. When newID
// has a Personal organization already, that one stays and oldID's goes: a
// person has one.
func MoveAccount(tx *gorm.DB, oldID, newID int64) error {
	if oldID == 0 || oldID == newID {
		return nil
	}
	var taken int64
	if err := tx.Model(&model.Member{}).Where("id = ?", newID).Count(&taken).Error; err != nil {
		return err
	}
	if taken > 0 {
		if err := deletePersonal(tx, oldID); err != nil {
			return err
		}
	}
	if err := tx.Model(&model.Member{}).Where("id = ?", oldID).UpdateColumn("id", newID).Error; err != nil {
		return err
	}
	return tx.Model(&model.Member{}).Where("user_id = ?", oldID).UpdateColumn("user_id", newID).Error
}

// DeleteAccount deletes a deleted account's Personal organization and every
// membership of theirs, in tx. Again, it finds nothing to delete.
func DeleteAccount(tx *gorm.DB, userID int64) error {
	if err := deletePersonal(tx, userID); err != nil {
		return err
	}
	return tx.Where("user_id = ?", userID).Delete(&model.Member{}).Error
}

// deletePersonal deletes a person's Personal organization with everyone's
// membership of it.
func deletePersonal(tx *gorm.DB, userID int64) error {
	var ids []int64
	if err := tx.Model(&model.Member{}).Where("id = ?", userID).Pluck("organization_id", &ids).Error; err != nil || len(ids) == 0 {
		return err
	}
	if err := tx.Where("organization_id IN ?", ids).Delete(&model.Member{}).Error; err != nil {
		return err
	}
	return tx.Where("id IN ?", ids).Delete(&model.Organization{}).Error
}
