// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/agentrq/agentrq-pro/authn/internal/model"
)

// Members changes who is in an organization, and who is invited. What changes
// how many they are, or goes by somebody's role, is done in a transaction
// that begins with HoldOrganization.
type Members interface {
	// HoldOrganization keeps everyone else who holds the organization waiting
	// until the transaction ends. It is whether there is one: a deleted one is
	// not.
	HoldOrganization(ctx context.Context, id int64) (bool, error)
	// GetRole is the role of userID in the organization; ErrNotFound when
	// they are not in it.
	GetRole(ctx context.Context, organizationID, userID int64) (model.Role, error)
	// CountPeople is how many are in the organization or invited to it. Here
	// and below, an invitation past its end is none.
	CountPeople(ctx context.Context, organizationID int64) (int64, error)
	// CountSeats is how many may be, by the plan of the account whose
	// organization it is; 0 is no limit.
	CountSeats(ctx context.Context, accountID int64) (int64, error)
	// SaveRole gives a member another role, and DeleteMember has them be in
	// the organization no longer.
	SaveRole(ctx context.Context, organizationID, userID int64, role model.Role) error
	DeleteMember(ctx context.Context, organizationID, userID int64) error

	// CreateInvitation stores i, and reports whether it did: not when the
	// address is invited already.
	CreateInvitation(ctx context.Context, i model.Invitation) (bool, error)
	// ListInvitations are an organization's, and ListInvitationsTo an
	// address's, the oldest first.
	ListInvitations(ctx context.Context, organizationID int64) ([]model.Invitation, error)
	ListInvitationsTo(ctx context.Context, email string) ([]model.Invitation, error)
	// ListInvitedEmails are all addresses with an invitation, each once.
	ListInvitedEmails(ctx context.Context) ([]string, error)
	// SaveInviter has the invitations of the account oldID be newID's.
	SaveInviter(ctx context.Context, oldID, newID int64) error
	// DeleteInvitation is whether there was one.
	DeleteInvitation(ctx context.Context, organizationID, id int64) (bool, error)
	DeleteInvitationsOf(ctx context.Context, organizationID int64) error
	DeleteInvitationsTo(ctx context.Context, email string) error
	// DeleteInvitationsBy deletes those userID made to the organization, and
	// DeleteInvitationsFrom those they made to any.
	DeleteInvitationsBy(ctx context.Context, organizationID, userID int64) error
	DeleteInvitationsFrom(ctx context.Context, userID int64) error
	// DeleteExpired deletes an organization's that are past their end, whose
	// addresses can be invited again then.
	DeleteExpired(ctx context.Context, organizationID int64) error
}

// open are the invitations that are not past their end.
func open(db *gorm.DB) *gorm.DB { return db.Where("expires_at > ?", time.Now().UTC()) }

// CountPeople is how many are in the organization or invited to it, in one
// statement: somebody who joins meanwhile is counted once.
func CountPeople(db *gorm.DB, organizationID int64) (n int64, err error) {
	err = db.Raw("SELECT (SELECT COUNT(*) FROM addon_authn_members WHERE organization_id = ?) + (SELECT COUNT(*) FROM addon_authn_invitations WHERE organization_id = ? AND expires_at > ?)",
		organizationID, organizationID, time.Now().UTC()).Scan(&n).Error
	return n, err
}

// HoldOrganization changes nothing, as HoldPersonal does not.
func (r *repository) HoldOrganization(ctx context.Context, id int64) (bool, error) {
	res := r.conn(ctx).Model(&model.Organization{}).Where("id = ? AND deleted_at IS NULL", id).UpdateColumn("plan", gorm.Expr("plan"))
	return res.RowsAffected > 0, res.Error
}

func (r *repository) GetRole(ctx context.Context, organizationID, userID int64) (model.Role, error) {
	var roles []model.Role
	if err := r.conn(ctx).Model(&model.Member{}).Where("organization_id = ? AND user_id = ?", organizationID, userID).Pluck("role", &roles).Error; err != nil {
		return 0, err
	}
	if len(roles) == 0 {
		return 0, ErrNotFound
	}
	return roles[0], nil
}

func (r *repository) CountPeople(ctx context.Context, organizationID int64) (int64, error) {
	return CountPeople(r.conn(ctx), organizationID)
}

func (r *repository) CountSeats(ctx context.Context, accountID int64) (int64, error) {
	return r.Seats(r.conn(ctx), accountID)
}

func (r *repository) SaveRole(ctx context.Context, organizationID, userID int64, role model.Role) error {
	return r.conn(ctx).Model(&model.Member{}).Where("organization_id = ? AND user_id = ?", organizationID, userID).UpdateColumn("role", role).Error
}

func (r *repository) DeleteMember(ctx context.Context, organizationID, userID int64) error {
	return r.conn(ctx).Where("organization_id = ? AND user_id = ?", organizationID, userID).Delete(&model.Member{}).Error
}

func (r *repository) CreateInvitation(ctx context.Context, i model.Invitation) (bool, error) {
	res := r.conn(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&i)
	return res.RowsAffected > 0, res.Error
}

func (r *repository) ListInvitations(ctx context.Context, organizationID int64) (found []model.Invitation, err error) {
	err = open(r.conn(ctx)).Where("organization_id = ?", organizationID).Order("created_at, id").Find(&found).Error
	return found, err
}

func (r *repository) ListInvitationsTo(ctx context.Context, email string) (found []model.Invitation, err error) {
	err = open(r.conn(ctx)).Where("email = ?", email).Order("created_at, id").Find(&found).Error
	return found, err
}

func (r *repository) ListInvitedEmails(ctx context.Context) (emails []string, err error) {
	err = open(r.conn(ctx)).Model(&model.Invitation{}).Distinct("email").Order("email").Pluck("email", &emails).Error
	return emails, err
}

func (r *repository) SaveInviter(ctx context.Context, oldID, newID int64) error {
	return r.conn(ctx).Model(&model.Invitation{}).Where("invited_by = ?", oldID).UpdateColumn("invited_by", newID).Error
}

func (r *repository) DeleteInvitationsBy(ctx context.Context, organizationID, userID int64) error {
	return r.conn(ctx).Where("organization_id = ? AND invited_by = ?", organizationID, userID).Delete(&model.Invitation{}).Error
}

func (r *repository) DeleteInvitationsFrom(ctx context.Context, userID int64) error {
	return r.conn(ctx).Where("invited_by = ?", userID).Delete(&model.Invitation{}).Error
}

func (r *repository) DeleteExpired(ctx context.Context, organizationID int64) error {
	return r.conn(ctx).Where("organization_id = ? AND expires_at <= ?", organizationID, time.Now().UTC()).Delete(&model.Invitation{}).Error
}

func (r *repository) DeleteInvitation(ctx context.Context, organizationID, id int64) (bool, error) {
	res := r.conn(ctx).Where("id = ? AND organization_id = ?", id, organizationID).Delete(&model.Invitation{})
	return res.RowsAffected > 0, res.Error
}

func (r *repository) DeleteInvitationsOf(ctx context.Context, organizationID int64) error {
	return r.conn(ctx).Where("organization_id = ?", organizationID).Delete(&model.Invitation{}).Error
}

func (r *repository) DeleteInvitationsTo(ctx context.Context, email string) error {
	return r.conn(ctx).Where("email = ?", email).Delete(&model.Invitation{}).Error
}
