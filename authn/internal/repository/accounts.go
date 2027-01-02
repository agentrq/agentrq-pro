// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/authn/internal/model"
	"github.com/agentrq/agentrq/backend/addon"
)

// Accounts keeps the server's accounts in the add-on's table. The rules of
// addon.Accounts are its own, and addontest.CheckAccounts holds it to them.
//
// A person has one account, and one more in each organization they join: a
// membership's id, which keeps it once they are out (model.Frozen). Get, List
// and Lock answer such an account with the person's, under its own id, so the
// server knows whose it is. What counts or finds people leaves them out.
type Accounts struct{}

var _ addon.Accounts = Accounts{}

// AccountIDs selects the id of every account but the deleted ones, and root's,
// which is on every server and no row of the table.
func AccountIDs(tx *gorm.DB) *gorm.DB {
	return tx.Raw("SELECT id FROM "+model.AccountsTable+" WHERE deleted_at IS NULL UNION ALL SELECT CAST(? AS BIGINT)", addon.RootAccountID)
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

// inOrganizations is how many ids one read of personsOf asks for: each twice,
// and SQLite takes at most 32766 values in a statement.
const inOrganizations = 15000

// personsOf maps those of ids that are an account in an organization, other
// than the person's own, to the person.
func personsOf(db *gorm.DB, ids []int64) (map[int64]int64, error) {
	persons := map[int64]int64{}
	for some := range slices.Chunk(ids, inOrganizations) {
		var rows []struct{ ID, UserID int64 }
		err := db.Raw("SELECT id, user_id FROM addon_authn_members WHERE id IN (?) AND id <> user_id UNION ALL SELECT id, user_id FROM addon_authn_frozen WHERE id IN (?)", some, some).Scan(&rows).Error
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			persons[r.ID] = r.UserID
		}
	}
	return persons, nil
}

// Get is addon.Accounts.Get, and so on for the others.
func (Accounts) Get(db *gorm.DB, id int64) (addon.Account, error) {
	db = db.Session(&gorm.Session{})
	a, err := first(active(db).Where("id = ?", id))
	if !errors.Is(err, addon.ErrNotFound) {
		return a, err
	}
	persons, err := personsOf(db, []int64{id})
	if err != nil {
		return addon.Account{}, err
	}
	person, in := persons[id]
	if !in {
		return addon.Account{}, addon.ErrNotFound
	}
	a, err = first(active(db).Where("id = ?", person))
	if errors.Is(err, addon.ErrNotFound) {
		a, err = left(db, id, person)
	}
	a.ID = id
	return a, err
}

// left answers a deleted person's row for their account in another
// organization of theirs, deleted with them, or in one they were out of or left
// with their deletion, whose data it is until that goes. What it holds is still
// to be emptied, which the server does only for an account there is. Nobody
// works on it: it is among the closed ones.
func left(db *gorm.DB, id, person int64) (addon.Account, error) {
	var n int64
	err := db.Table("addon_authn_members AS m").Joins("JOIN addon_authn_organizations AS o ON o.id = m.organization_id").
		Where("m.id = ? AND m.founded AND o.deleted_at IS NOT NULL", id).Count(&n).Error
	if err != nil {
		return addon.Account{}, err
	}
	if n == 0 {
		if err := db.Table("addon_authn_frozen").Where("id = ? AND id <> user_id", id).Count(&n).Error; err != nil {
			return addon.Account{}, err
		}
	}
	if n == 0 {
		return addon.Account{}, addon.ErrNotFound
	}
	a, err := first(deleted(db).Where("id = ?", person))
	a.DeletedAt = nil
	return a, err
}

func (Accounts) List(db *gorm.DB, ids []int64) ([]addon.Account, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	db = db.Session(&gorm.Session{})
	as, err := list(active(db).Where("id IN ?", ids))
	if err != nil {
		return nil, err
	}
	found := map[int64]bool{}
	for _, a := range as {
		found[a.ID] = true
	}
	var rest []int64
	for _, id := range ids {
		if !found[id] {
			found[id] = true // once, however often it is named
			rest = append(rest, id)
		}
	}
	persons, err := personsOf(db, rest)
	if err != nil || len(persons) == 0 {
		return as, err
	}
	people, err := list(active(db).Where("id IN ?", slices.Collect(maps.Values(persons))))
	if err != nil {
		return nil, err
	}
	of := map[int64]addon.Account{}
	for _, a := range people {
		of[a.ID] = a
	}
	for _, id := range rest {
		if a, there := of[persons[id]]; there {
			a.ID = id
			as = append(as, a)
		}
	}
	return as, nil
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

func (Accounts) IDs(db *gorm.DB, after int64, limit int) ([]int64, error) {
	var ids []int64
	err := active(db).Where("id > ?", after).Order("id").Limit(limit).Pluck("id", &ids).Error
	return ids, err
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

// Lock holds the person's row, also for an account of theirs in an
// organization: whatever deletes the person waits then.
func (Accounts) Lock(tx *gorm.DB, id int64) error {
	tx = tx.Session(&gorm.Session{})
	lock := func(id int64) error {
		return found(tx.Model(&model.Account{}).Where("id = ?", id).UpdateColumn("id", gorm.Expr("id")))
	}
	err := lock(id)
	if !errors.Is(err, addon.ErrNotFound) {
		return err
	}
	persons, err := personsOf(tx, []int64{id})
	if err != nil {
		return err
	}
	person, in := persons[id]
	if !in {
		return addon.ErrNotFound
	}
	return lock(person)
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

// HoldPerson is Lock, and no failure for one who is not there.
func HoldPerson(tx *gorm.DB, personID int64) error {
	err := Accounts{}.Lock(tx, personID)
	if errors.Is(err, addon.ErrNotFound) {
		return nil
	}
	return err
}

// People selects the id, name and address of every account that is not deleted.
func People(db *gorm.DB) *gorm.DB { return active(db).Select("id", "name", "email") }
