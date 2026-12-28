// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"context"
	"sync/atomic"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/authn/internal/model"
)

// Deletions are the organizations their founder deleted, and what becomes of
// their accounts.
type Deletions interface {
	// CountElsewhere is how many organizations that are there userID is in,
	// besides organizationID.
	CountElsewhere(ctx context.Context, userID, organizationID int64) (int64, error)
	// SaveDeleted marks an organization that is there as deleted at at, and is
	// whether it did.
	SaveDeleted(ctx context.Context, organizationID int64, at time.Time) (bool, error)
	// HoldToEmpty keeps everyone else who holds the deleted organization
	// waiting until the transaction ends. It is whether its account is still
	// to be emptied.
	HoldToEmpty(ctx context.Context, organizationID int64) (bool, error)
	// SaveEmptied notes that the account of an organization deleted by
	// deletedBy was emptied at at, for the last time. Of any other account it
	// notes nothing.
	SaveEmptied(ctx context.Context, accountID int64, at, deletedBy time.Time) error
	// ListToEmpty are the deleted organizations whose account is still to be
	// emptied, the first deleted first.
	ListToEmpty(ctx context.Context) ([]model.Deleted, error)
	// GetDeleted is the deleted organization of the account userID.
	GetDeleted(ctx context.Context, userID int64) (model.Deleted, error)
	// DeleteDeleted removes the row of a deleted organization, and is whether
	// there was one.
	DeleteDeleted(ctx context.Context, organizationID int64) (bool, error)
	// ListDeletedAccounts are the accounts of all deleted organizations.
	ListDeletedAccounts(ctx context.Context) ([]int64, error)
	// TellDeleted runs what another add-on does about the deletion of the
	// organization id, in the transaction r is on.
	TellDeleted(ctx context.Context, id int64) error
}

// onDeleted is OnOrganizationDeleted's.
var onDeleted atomic.Pointer[func(tx *gorm.DB, id int64) error]

// OnOrganizationDeleted has f run in the transaction that deletes an
// organization; nil for none.
func OnOrganizationDeleted(f func(tx *gorm.DB, id int64) error) { onDeleted.Store(&f) }

func (r *repository) TellDeleted(ctx context.Context, id int64) error {
	if deleted := onDeleted.Load(); deleted != nil && *deleted != nil {
		// In the context of the transaction, which knows what is to follow it.
		return (*deleted)(r.DB(ctx), id)
	}
	return nil
}

// ofDeleted joins each deleted organization, o, to its founder's membership,
// m, whose id is the account's.
func ofDeleted(db *gorm.DB) *gorm.DB {
	return db.Table("addon_authn_organizations AS o").
		Joins("JOIN addon_authn_members AS m ON m.organization_id = o.id AND m.id = m.user_id").
		Where("o.deleted_at IS NOT NULL")
}

func (r *repository) CountElsewhere(ctx context.Context, userID, organizationID int64) (n int64, err error) {
	err = r.conn(ctx).Table("addon_authn_members AS m").
		Joins("JOIN addon_authn_organizations AS o ON o.id = m.organization_id").
		Where("m.user_id = ? AND m.organization_id <> ? AND o.deleted_at IS NULL", userID, organizationID).Count(&n).Error
	return n, err
}

func (r *repository) SaveDeleted(ctx context.Context, organizationID int64, at time.Time) (bool, error) {
	res := r.conn(ctx).Model(&model.Organization{}).Where("id = ? AND deleted_at IS NULL", organizationID).UpdateColumn("deleted_at", at)
	return res.RowsAffected > 0, res.Error
}

// HoldToEmpty changes nothing, as HoldPersonal does not.
func (r *repository) HoldToEmpty(ctx context.Context, organizationID int64) (bool, error) {
	res := r.conn(ctx).Model(&model.Organization{}).Where("id = ? AND deleted_at IS NOT NULL AND emptied_at IS NULL", organizationID).
		UpdateColumn("plan", gorm.Expr("plan"))
	return res.RowsAffected > 0, res.Error
}

func (r *repository) SaveEmptied(ctx context.Context, accountID int64, at, deletedBy time.Time) error {
	db := r.conn(ctx)
	return db.Model(&model.Organization{}).
		Where("id = (?) AND deleted_at <= ? AND emptied_at IS NULL", db.Model(&model.Member{}).Select("organization_id").Where("id = ?", accountID), deletedBy).
		UpdateColumn("emptied_at", at).Error
}

func (r *repository) ListToEmpty(ctx context.Context) (out []model.Deleted, err error) {
	err = ofDeleted(r.conn(ctx)).Where("o.emptied_at IS NULL").Order("o.deleted_at, o.id").
		Select("o.id AS organization_id, m.user_id AS account_id").Scan(&out).Error
	return out, err
}

func (r *repository) GetDeleted(ctx context.Context, userID int64) (model.Deleted, error) {
	var found []model.Deleted
	err := ofDeleted(r.conn(ctx)).Where("m.id = ?", userID).Select("o.id AS organization_id, m.user_id AS account_id, o.deleted_at").Scan(&found).Error
	if err == nil && len(found) == 0 {
		err = ErrNotFound
	}
	if err != nil {
		return model.Deleted{}, err
	}
	return found[0], nil
}

func (r *repository) DeleteDeleted(ctx context.Context, organizationID int64) (bool, error) {
	res := r.conn(ctx).Where("id = ? AND deleted_at IS NOT NULL", organizationID).Delete(&model.Organization{})
	return res.RowsAffected > 0, res.Error
}

func (r *repository) ListDeletedAccounts(ctx context.Context) (ids []int64, err error) {
	err = ofDeleted(r.conn(ctx)).Order("m.user_id").Pluck("m.user_id", &ids).Error
	return ids, err
}
