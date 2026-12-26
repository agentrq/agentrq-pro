// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/authn/internal/model"
	"github.com/agentrq/agentrq/backend/addon"
)

// Accounts keeps the server's accounts in the add-on's table. The rules of
// addon.Accounts are its own, and addontest.CheckAccounts holds it to them.
type Accounts struct{}

var _ addon.Accounts = Accounts{}

// AccountIDs selects the id of every account but the deleted ones, and root's,
// which is on every server and no row of the table.
func AccountIDs(tx *gorm.DB) *gorm.DB {
	return tx.Raw("SELECT id FROM "+model.AccountsTable+" WHERE deleted_at IS NULL UNION ALL SELECT CAST(? AS BIGINT)", addon.RootAccountID)
}

// CheckNew refuses the new account a.ID, as ErrAccountsElsewhere, when it is
// not in the add-on's table while others are: a person who has an account
// there would get a second one.
func CheckNew(tx *gorm.DB, id int64) error {
	if id == addon.RootAccountID {
		return nil
	}
	if itself, err := HasAccounts(tx.Where("id = ?", id)); err != nil || itself {
		return err
	}
	if others, err := HasAccounts(tx); err != nil || !others {
		return err
	}
	return ErrAccountsElsewhere
}

// HaveMoved is whether the accounts are where only the add-on finds them: some
// are in its table, or the server's is gone, as where only root had one.
// ErrBothTables when people have accounts in both.
func HaveMoved(db *gorm.DB) (bool, error) {
	there, err := hasTable(db, addon.AccountsTable)
	if err != nil || !there {
		return err == nil, err
	}
	moved, err := HasAccounts(db)
	if err != nil || !moved {
		return false, err
	}
	var people int64
	err = db.Table(addon.AccountsTable).Where("id <> ? AND email <> ?", addon.RootAccountID, RootEmail).Count(&people).Error
	if people > 0 {
		err = bothTables(db, people)
	}
	return err == nil, err
}

// HasAccounts is whether the add-on's table has an account that q finds: any,
// once the accounts have moved there.
func HasAccounts(q *gorm.DB) (bool, error) {
	var ids []int64
	err := q.Model(&model.Account{}).Limit(1).Pluck("id", &ids).Error
	return len(ids) > 0, err
}

func active(db *gorm.DB) *gorm.DB {
	return db.Model(&model.Account{}).Where("deleted_at IS NULL")
}

func deleted(db *gorm.DB) *gorm.DB {
	return db.Model(&model.Account{}).Where("deleted_at IS NOT NULL")
}

// Get is addon.Accounts.Get, and so on for the others.
func (Accounts) Get(db *gorm.DB, id int64) (addon.Account, error) {
	return first(active(db).Where("id = ?", id))
}

func (Accounts) List(db *gorm.DB, ids []int64) ([]addon.Account, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	return list(active(db).Where("id IN ?", ids))
}

func (Accounts) ByEmail(db *gorm.DB, email string) (addon.Account, error) {
	return first(active(db).Where("email = ?", email))
}

// ByEmailFold finds the oldest of several, as the server's own table does.
func (Accounts) ByEmailFold(db *gorm.DB, email string) (addon.Account, error) {
	return first(active(db).Where("LOWER(email) = ?", strings.ToLower(email)))
}

func (Accounts) Count(db *gorm.DB) (int64, error) {
	var n int64
	err := active(db).Count(&n).Error
	return n, err
}

func (Accounts) CountEmails(db *gorm.DB, emails []string) (int64, error) {
	if len(emails) == 0 {
		return 0, nil
	}
	var n int64
	err := active(db).Where("LOWER(email) IN ?", emails).Distinct("LOWER(email)").Count(&n).Error
	return n, err
}

func (Accounts) Create(tx *gorm.DB, a addon.Account) error {
	row := model.Account(a)
	return tx.Create(&row).Error
}

// UpdateProfile never uses Save: finding no row, it inserts one, and a sign-in
// under way while the account was deleted would bring it back.
func (Accounts) UpdateProfile(tx *gorm.DB, a addon.Account) error {
	return found(active(tx).Where("id = ?", a.ID).
		UpdateColumns(map[string]any{"email": a.Email, "name": a.Name, "picture": a.Picture, "updated_at": a.UpdatedAt}))
}

func (Accounts) Lock(tx *gorm.DB, id int64) error {
	return found(tx.Model(&model.Account{}).Where("id = ?", id).UpdateColumn("id", gorm.Expr("id")))
}

func (Accounts) MarkDeleted(tx *gorm.DB, a addon.Account) error {
	return found(active(tx).Where("id = ?", a.ID).UpdateColumns(map[string]any{
		"email": a.Email, "name": a.Name, "picture": a.Picture, "updated_at": a.UpdatedAt, "deleted_at": a.DeletedAt,
	}))
}

func (Accounts) MarkCleared(tx *gorm.DB, a addon.Account) error {
	return found(deleted(tx).Where("id = ?", a.ID).UpdateColumns(map[string]any{"cleared_at": a.ClearedAt, "email": a.Email}))
}

func (Accounts) Deleted(db *gorm.DB, id int64) (addon.Account, error) {
	return first(deleted(db).Where("id = ?", id))
}

func (Accounts) DeletedSince(db *gorm.DB, since time.Time) ([]addon.Account, error) {
	return list(deleted(db).Where("deleted_at >= ?", since).Order("id"))
}

func first(q *gorm.DB) (addon.Account, error) {
	var row model.Account
	err := q.First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return addon.Account{}, addon.ErrNotFound
	}
	return addon.Account(row), err
}

func list(q *gorm.DB) ([]addon.Account, error) {
	var rows []model.Account
	if err := q.Find(&rows).Error; err != nil {
		return nil, err
	}
	as := make([]addon.Account, len(rows))
	for i, row := range rows {
		as[i] = addon.Account(row)
	}
	return as, nil
}

// found is addon.ErrNotFound for a write that found no row.
func found(res *gorm.DB) error {
	if res.Error == nil && res.RowsAffected == 0 {
		return addon.ErrNotFound
	}
	return res.Error
}
