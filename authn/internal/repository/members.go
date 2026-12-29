// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"context"
	"strconv"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/agentrq/agentrq-pro/authn/internal/model"
	"github.com/agentrq/agentrq-pro/internal/limit"
)

// Members changes who is in an organization, and who is invited. What changes
// how many they are, or goes by somebody's role, is done in a transaction
// that begins with HoldOrganization.
type Members interface {
	// HoldOrganization keeps everyone else who holds the organization waiting
	// until the transaction ends. It is whether there is one: a deleted one is
	// not.
	HoldOrganization(ctx context.Context, id int64) (bool, error)
	// GetMember is userID's membership of the organization; ErrNotFound when
	// they are not in it.
	GetMember(ctx context.Context, organizationID, userID int64) (model.Member, error)
	// CountPeople is how many are in the organization or invited to it. Here
	// and below, an invitation past its end is none.
	CountPeople(ctx context.Context, organizationID int64) (int64, error)
	// CountPlaces is that too, those in it and those invited each by itself.
	CountPlaces(ctx context.Context, organizationID int64) (in, invited int64, err error)
	// PlanOf is the plan of the account whose organization it is, which says
	// how many may be.
	PlanOf(ctx context.Context, accountID int64) (limit.Plan, error)
	// IsUnsubscribed is whether account's organization has no plan while one
	// can be bought.
	IsUnsubscribed(ctx context.Context, accountID int64) (bool, error)
	// SaveRole gives a member another role, and DeleteMember has them be in
	// the organization no longer.
	SaveRole(ctx context.Context, organizationID, userID int64, role model.Role) error
	DeleteMember(ctx context.Context, organizationID, userID int64) error

	// CreateInvitation stores i, and reports whether it did: not when the
	// address is invited already.
	CreateInvitation(ctx context.Context, i model.Invitation) (bool, error)
	// ListInvitations are an organization's, the oldest first.
	ListInvitations(ctx context.Context, organizationID int64) ([]model.Invitation, error)
	// ListOffersTo are the invitations to an address with their organizations,
	// and GetOffer the one whose link has the token; ErrNotFound for none.
	ListOffersTo(ctx context.Context, email string) ([]model.Offer, error)
	GetOffer(ctx context.Context, tokenHash string) (model.Offer, error)
	// SaveSent saves what sending the invitation again changes: its link, its
	// end, and whether it keeps an account. It is whether there was one.
	SaveSent(ctx context.Context, i model.Invitation) (bool, error)
	// SaveAsked keeps that the address answers its invitations later.
	SaveAsked(ctx context.Context, email string, at time.Time) error
	// CountSend counts an invitation the organization sends at now, and
	// answers how many it has sent within a day.
	CountSend(ctx context.Context, organizationID int64, now time.Time) (int64, error)
	// CountEmail counts an invitation emailed at now to the address with the
	// hash, whoever sends it, and answers how many went there within a day.
	CountEmail(ctx context.Context, emailHash string, now time.Time) (int64, error)
	// HasInvitation is whether the invitation is open.
	HasInvitation(ctx context.Context, id int64) (bool, error)
	// ListInvitedEmails are all addresses whose invitation keeps an account of
	// the license, each once.
	ListInvitedEmails(ctx context.Context) ([]string, error)
	// SaveInviter has the invitations of the account oldID be newID's.
	SaveInviter(ctx context.Context, oldID, newID int64) error
	// DeleteInvitation is whether there was one.
	DeleteInvitation(ctx context.Context, organizationID, id int64) (bool, error)
	// UseInvitation deletes one that is not past its end by now, and is whether
	// it did.
	UseInvitation(ctx context.Context, organizationID, id int64) (bool, error)
	DeleteInvitationsOf(ctx context.Context, organizationID int64) error
	DeleteInvitationsTo(ctx context.Context, email string) error
	// DeleteEmails deletes the count of the emails to an address.
	DeleteEmails(ctx context.Context, emailHash string) error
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

// CountPlaces is how many are in the organization and how many are invited to
// it, in one statement: somebody who joins meanwhile is counted once.
func CountPlaces(db *gorm.DB, organizationID int64) (in, invited int64, err error) {
	var n struct{ Members, Invited int64 }
	err = db.Raw("SELECT (SELECT COUNT(*) FROM addon_authn_members WHERE organization_id = ?) AS members, (SELECT COUNT(*) FROM addon_authn_invitations WHERE organization_id = ? AND expires_at > ?) AS invited",
		organizationID, organizationID, time.Now().UTC()).Scan(&n).Error
	return n.Members, n.Invited, err
}

// HoldWait is how long who holds an organization waits for each row that
// somebody else has, on Postgres. SQLite has its own time for that.
var HoldWait = 5 * time.Second

func (r *repository) HoldOrganization(ctx context.Context, id int64) (bool, error) {
	return HoldOrganization(r.conn(ctx), id)
}

// HoldOrganization changes nothing, as HoldPersonal does not. Until tx ends no
// wait in it is longer than HoldWait: others may wait for this one.
func HoldOrganization(tx *gorm.DB, id int64) (bool, error) {
	if tx.Name() == "postgres" {
		if err := tx.Exec("SELECT set_config('lock_timeout', ?, true)", strconv.FormatInt(HoldWait.Milliseconds(), 10)).Error; err != nil {
			return false, err
		}
	}
	res := tx.Model(&model.Organization{}).Where("id = ? AND deleted_at IS NULL", id).UpdateColumn("plan", gorm.Expr("plan"))
	return res.RowsAffected > 0, res.Error
}

func (r *repository) GetMember(ctx context.Context, organizationID, userID int64) (model.Member, error) {
	var found []model.Member
	if err := r.conn(ctx).Where("organization_id = ? AND user_id = ?", organizationID, userID).Find(&found).Error; err != nil {
		return model.Member{}, err
	}
	if len(found) == 0 {
		return model.Member{}, ErrNotFound
	}
	return found[0], nil
}

func (r *repository) CountPeople(ctx context.Context, organizationID int64) (int64, error) {
	in, invited, err := r.CountPlaces(ctx, organizationID)
	return in + invited, err
}

func (r *repository) CountPlaces(ctx context.Context, organizationID int64) (in, invited int64, err error) {
	return CountPlaces(r.conn(ctx), organizationID)
}

func (r *repository) PlanOf(ctx context.Context, accountID int64) (limit.Plan, error) {
	return r.Plan(r.conn(ctx), accountID)
}

func (r *repository) IsUnsubscribed(ctx context.Context, accountID int64) (bool, error) {
	if r.Unsubscribed == nil {
		return false, nil
	}
	return r.Unsubscribed(r.conn(ctx), accountID)
}

func (r *repository) SaveName(ctx context.Context, id int64, name string) error {
	return r.conn(ctx).Model(&model.Organization{}).Where("id = ?", id).Update("name", name).Error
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

// offers selects the open invitations with their organizations.
func (r *repository) offers(ctx context.Context) *gorm.DB {
	return r.conn(ctx).Table("addon_authn_invitations AS i").
		Joins("JOIN addon_authn_organizations AS o ON o.id = i.organization_id").
		Joins("JOIN addon_authn_members AS own ON own.organization_id = i.organization_id AND "+founders("own")).
		Where("i.expires_at > ?", time.Now().UTC()).Order("i.created_at, i.id").
		Select("i.id, i.created_at, i.expires_at, i.invited_by, i.organization_id, i.email, i.role, i.asked_at, own.id AS account_id, own.user_id AS owner_id, o.name")
}

func (r *repository) ListOffersTo(ctx context.Context, email string) (found []model.Offer, err error) {
	err = r.offers(ctx).Where("i.email = ?", email).Scan(&found).Error
	return found, err
}

func (r *repository) GetOffer(ctx context.Context, tokenHash string) (model.Offer, error) {
	var found []model.Offer
	if err := r.offers(ctx).Where("i.token_hash = ?", tokenHash).Scan(&found).Error; err != nil {
		return model.Offer{}, err
	}
	if len(found) == 0 {
		return model.Offer{}, ErrNotFound
	}
	return found[0], nil
}

func (r *repository) SaveSent(ctx context.Context, i model.Invitation) (bool, error) {
	res := r.conn(ctx).Model(&model.Invitation{}).Where("id = ?", i.ID).UpdateColumns(map[string]any{"token_hash": i.TokenHash, "expires_at": i.ExpiresAt, "unreserved": i.Unreserved})
	return res.RowsAffected > 0, res.Error
}

func (r *repository) SaveAsked(ctx context.Context, email string, at time.Time) error {
	return r.conn(ctx).Model(&model.Invitation{}).Where("email = ?", email).UpdateColumn("asked_at", at).Error
}

func (r *repository) CountSend(ctx context.Context, organizationID int64, now time.Time) (int64, error) {
	db, dayAgo := r.conn(ctx), now.Add(-24*time.Hour)
	// The first after a day begins another.
	res := db.Model(&model.Organization{}).Where("id = ? AND (sends_since IS NULL OR sends_since <= ?)", organizationID, dayAgo).
		UpdateColumns(map[string]any{"sends": 0, "sends_since": now})
	if res.Error != nil {
		return 0, res.Error
	}
	if err := db.Model(&model.Organization{}).Where("id = ?", organizationID).UpdateColumn("sends", gorm.Expr("sends + 1")).Error; err != nil {
		return 0, err
	}
	var sends []int64
	err := db.Model(&model.Organization{}).Where("id = ?", organizationID).Pluck("sends", &sends).Error
	if err != nil || len(sends) == 0 {
		return 0, err
	}
	return sends[0], nil
}

func (r *repository) CountEmail(ctx context.Context, emailHash string, now time.Time) (sends int64, err error) {
	db := r.conn(ctx)
	// Nothing is kept longer than it counts.
	if err := db.Where("since <= ?", now.Add(-24*time.Hour)).Delete(&model.InvitationEmails{}).Error; err != nil {
		return 0, err
	}
	err = db.Raw("INSERT INTO addon_authn_invitation_emails (email_hash, since, sends) VALUES (?, ?, 1)"+
		" ON CONFLICT (email_hash) DO UPDATE SET sends = addon_authn_invitation_emails.sends + 1 RETURNING sends", emailHash, now).Scan(&sends).Error
	return sends, err
}

func (r *repository) DeleteEmails(ctx context.Context, emailHash string) error {
	return r.conn(ctx).Where("email_hash = ?", emailHash).Delete(&model.InvitationEmails{}).Error
}

func (r *repository) HasInvitation(ctx context.Context, id int64) (bool, error) {
	var n int64
	err := r.conn(ctx).Model(&model.Invitation{}).Where("id = ? AND expires_at > ?", id, time.Now().UTC()).Count(&n).Error
	return n > 0, err
}

func (r *repository) ListInvitedEmails(ctx context.Context) (emails []string, err error) {
	err = open(r.conn(ctx)).Model(&model.Invitation{}).Where("unreserved = ?", false).Distinct("email").Order("email").Pluck("email", &emails).Error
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

func (r *repository) UseInvitation(ctx context.Context, organizationID, id int64) (bool, error) {
	res := open(r.conn(ctx)).Where("id = ? AND organization_id = ?", id, organizationID).Delete(&model.Invitation{})
	return res.RowsAffected > 0, res.Error
}

func (r *repository) DeleteInvitationsOf(ctx context.Context, organizationID int64) error {
	return r.conn(ctx).Where("organization_id = ?", organizationID).Delete(&model.Invitation{}).Error
}

func (r *repository) DeleteInvitationsTo(ctx context.Context, email string) error {
	return r.conn(ctx).Where("email = ?", email).Delete(&model.Invitation{}).Error
}
