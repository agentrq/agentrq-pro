// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package repository reads and writes the sign-in add-on's tables, and the two
// tables of accounts, in small steps. What to read and write is the
// controller's to decide.
package repository

import (
	"context"
	"database/sql"
	"fmt"
	"sync/atomic"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/agentrq/agentrq-pro/authn/internal/model"
	"github.com/agentrq/agentrq-pro/internal/frozen"
	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq/backend/addon"
)

// batch is how many rows one INSERT writes.
const batch = 500

type (
	// Repository reads and writes organizations and their members.
	Repository interface {
		// Transaction runs steps in one transaction: all that they do through
		// the Repository they get is done, or, after an error, none of it. In a
		// transaction of the server's, which Within is on, they are part of it.
		Transaction(ctx context.Context, steps func(Repository) error) error
		// SnapshotTransaction is a Transaction whose reads are all of one
		// moment.
		SnapshotTransaction(ctx context.Context, steps func(Repository) error) error
		// HoldWrites writes nothing, and holds the right to write until the
		// transaction ends.
		HoldWrites(ctx context.Context) error
		// HoldPerson keeps everyone else who holds the person waiting until the
		// transaction ends.
		HoldPerson(ctx context.Context, personID int64) error

		// GetPersonalID is the id of a person's Personal organization;
		// ErrNotFound when they have none.
		GetPersonalID(ctx context.Context, userID int64) (int64, error)
		// SaveName renames an organization that is there.
		SaveName(ctx context.Context, id int64, name string) error
		// GetOrganization is ErrNotFound when there is none. It does not ask
		// who reads.
		GetOrganization(ctx context.Context, id int64) (model.Organization, error)
		// ListMembers are an organization's, the first to join first.
		ListMembers(ctx context.Context, organizationID int64) ([]model.Member, error)
		// HasMember is whether accountID is the account of a membership of
		// userID's.
		HasMember(ctx context.Context, userID, accountID int64) (bool, error)
		// GetMembershipPlace is the organization of the membership of userID's
		// whose account is accountID; ErrNotFound when they have none such.
		GetMembershipPlace(ctx context.Context, userID, accountID int64) (int64, error)
		// HaveGitLab is whether each of the accounts is connected to GitLab.
		HaveGitLab(ctx context.Context, accounts ...int64) (bool, error)
		// ListJoined are a person's memberships, their Personal organization
		// first and then the first they joined or made.
		ListJoined(ctx context.Context, userID int64) ([]model.Joined, error)
		// CountMembers is how many memberships have the id.
		CountMembers(ctx context.Context, id int64) (int64, error)
		// CountAccounts is how many of the server's accounts have the id.
		CountAccounts(ctx context.Context, id int64) (int64, error)
		// ListAccountsWithoutPersonal are the accounts with no Personal
		// organization that are no guests, by id.
		ListAccountsWithoutPersonal(ctx context.Context) ([]int64, error)
		CountPersonal(ctx context.Context) (model.Counts, error)
		// HasAccount is whether the add-on's table of accounts has the one with
		// the id, and HasAccounts whether it has any.
		HasAccount(ctx context.Context, id int64) (bool, error)
		HasAccounts(ctx context.Context) (bool, error)

		// GetGuest is the guest userID, or ErrNotFound. SaveGuest stores one,
		// but for one who is decided, and SaveDecided has them decided.
		// DeleteGuest has them be none, and DeleteUndecided does if they are
		// undecided, which it answers.
		GetGuest(ctx context.Context, userID int64) (model.Guest, error)
		SaveGuest(ctx context.Context, g model.Guest) error
		// HasNone is whether userID has no organization of their own on
		// purpose: a guest with none, or one who deleted theirs.
		HasNone(ctx context.Context, userID int64) (bool, error)
		SaveDecided(ctx context.Context, userID int64) error
		DeleteGuest(ctx context.Context, userID int64) error
		DeleteUndecided(ctx context.Context, userID int64) (bool, error)

		// CreateMember stores m, and reports whether it did: not when there is
		// a membership in its place already.
		CreateMember(ctx context.Context, m model.Member) (bool, error)
		// CreateMembers stores those that have no membership in their place.
		CreateMembers(ctx context.Context, ms []model.Member) error
		CreateOrganization(ctx context.Context, o model.Organization) error
		CreateOrganizations(ctx context.Context, os []model.Organization) error
		// TellNew runs what another add-on does about the new organization id,
		// in the transaction r is on.
		TellNew(ctx context.Context, id int64) error
		// TellClosed has those that others see into an account by hear that it
		// is nobody's to work in any more.
		TellClosed(ctx context.Context, accountID int64) error
		// GetFrozen is the account userID left behind in the organization;
		// ErrNotFound when they have none.
		GetFrozen(ctx context.Context, organizationID, userID int64) (int64, error)
		// ListFrozen are the accounts of everybody who is out of one.
		ListFrozen(ctx context.Context) ([]int64, error)
		// FreezeMemberships keeps the account of every membership userID has.
		FreezeMemberships(ctx context.Context, userID int64) error
		// SaveFrozen keeps the account of a membership that ends, and
		// DeleteFrozen lets go of it as they are in again.
		SaveFrozen(ctx context.Context, f model.Frozen) error
		DeleteFrozen(ctx context.Context, accountID int64) error

		// SaveMemberID gives the membership oldID the id newID, and
		// SaveMemberUser every membership of the account oldID to newID.
		SaveMemberID(ctx context.Context, oldID, newID int64) error
		SaveMemberUser(ctx context.Context, oldID, newID int64) error

		// DeleteMembersOf deletes every membership of an organization, and
		// DeleteOthers all but the account accountID's.
		DeleteMembersOf(ctx context.Context, organizationID int64) error
		DeleteOthers(ctx context.Context, organizationID, accountID int64) error
		DeleteOrganization(ctx context.Context, id int64) error
		// DeleteMemberships deletes every membership of a person's but those of
		// the organizations they founded beside their Personal one, which
		// FreezeMemberships leaves out too.
		DeleteMemberships(ctx context.Context, userID int64) error
		// ListOwn are the organizations a person is the founder of, the deleted
		// ones too, by id.
		ListOwn(ctx context.Context, userID int64) ([]model.Own, error)

		Members
		Deletions
	}

	// Params are what New makes a Repository from.
	Params struct {
		// DB is the server's database, in the transaction ctx carries if any.
		DB func(ctx context.Context) *gorm.DB
		// Accounts selects the id of every account there is, in tx.
		Accounts func(tx *gorm.DB) *gorm.DB
		// Plan is the plan of account's organization, as tx sees it.
		Plan func(tx *gorm.DB, account int64) (limit.Plan, error)
		// Unsubscribed is whether account's organization has no plan while one
		// can be bought, as tx sees it; nil is never.
		Unsubscribed func(tx *gorm.DB, account int64) (bool, error)
	}

	repository struct {
		Params
		// joins has Transaction be part of one that runs already.
		joins bool
	}
)

// New is a Repository on p's database.
func New(p Params) Repository { return &repository{Params: p} }

// Within is a Repository in tx, a transaction of the server's: for what the
// server calls in it.
func Within(tx *gorm.DB) Repository {
	return &repository{Params: Params{DB: func(context.Context) *gorm.DB { return tx }, Accounts: AccountIDs}, joins: true}
}

// ContextOf is the context a transaction of the server's runs in, which what
// the server calls in it goes on in: the root may not read a *gorm.DB itself.
func ContextOf(tx *gorm.DB) context.Context { return tx.Statement.Context }

// Memberships selects who is in which organization: id, organization_id and
// user_id.
func Memberships(db *gorm.DB) *gorm.DB {
	return db.Model(&model.Member{}).Select("id", "organization_id", "user_id")
}

// MemberAccounts are the accounts of the organization's members, one each.
func MemberAccounts(db *gorm.DB, organizationID int64) (all []int64, err error) {
	return all, db.Model(&model.Member{}).Where("organization_id = ?", organizationID).Order("id").Pluck("id", &all).Error
}

// founders is the condition by which the membership as is its organization's
// founder's: of a Personal one by its id, of any other by the mark.
func founders(as string) string {
	return "(" + as + ".id = " + as + ".user_id OR " + as + ".founded)"
}

// Founders selects the founder's membership of every organization, as
// Memberships does all of them.
func Founders(db *gorm.DB) *gorm.DB {
	return Memberships(db).Where(founders("addon_authn_members"))
}

// Admins selects the admins among them: organization_id and user_id. A deleted
// organization has none.
func Admins(db *gorm.DB) *gorm.DB {
	return db.Model(&model.Member{}).Select("organization_id", "user_id").Where("role = ?", model.RoleAdmin).
		Where("NOT EXISTS (SELECT 1 FROM addon_authn_organizations AS d WHERE d.id = addon_authn_members.organization_id AND d.deleted_at IS NOT NULL)")
}

// Accounts of an organization.
//
// Each membership is an account of its own, with the membership's id: the
// founder's is the account that was theirs before there were organizations,
// every other member's is theirs in this organization alone. Whoever is out of
// it leaves their account behind, frozen. What an organization has is what all
// of these have together.

// OrganizationAccounts selects the id of every account of the organization,
// the frozen ones too. organizationID is an id, or a query that selects ids.
func OrganizationAccounts(db *gorm.DB, organizationID any) *gorm.DB {
	return db.Raw("SELECT id FROM addon_authn_members WHERE organization_id IN (?) UNION ALL SELECT id FROM addon_authn_frozen WHERE organization_id IN (?)",
		organizationID, organizationID)
}

// AccountOf is the person whose account accountID is, and the organization it
// is in, frozen or not; ErrNotFound when it is in none.
func AccountOf(db *gorm.DB, accountID int64) (personID, organizationID int64, err error) {
	var found []struct{ UserID, OrganizationID int64 }
	err = db.Raw("SELECT user_id, organization_id FROM addon_authn_members WHERE id = ? UNION ALL SELECT user_id, organization_id FROM addon_authn_frozen WHERE id = ?",
		accountID, accountID).Scan(&found).Error
	if err != nil {
		return 0, 0, err
	}
	if len(found) == 0 {
		return 0, 0, ErrNotFound
	}
	return found[0].UserID, found[0].OrganizationID, nil
}

// AccountsOf is AccountOf for each of accountIDs; one that is in no
// organization is left out. A membership comes before a frozen account of the
// same id, as AccountOf has it.
func AccountsOf(db *gorm.DB, accountIDs []int64) (out []model.AccountPlace, err error) {
	err = db.Raw("SELECT id, user_id, organization_id, 0 AS frozen FROM addon_authn_members WHERE id IN ? UNION ALL SELECT id, user_id, organization_id, 1 AS frozen FROM addon_authn_frozen WHERE id IN ? ORDER BY frozen, id",
		accountIDs, accountIDs).Scan(&out).Error
	return out, err
}

// HoldPersonal holds the organization of the account until tx ends, and is
// whether it has one. The write changes nothing: on Postgres it locks the row,
// and on SQLite it takes the one writer's lock.
func HoldPersonal(tx *gorm.DB, userID int64) (bool, error) {
	res := tx.Model(&model.Organization{}).
		Where("id = (?)", tx.Model(&model.Member{}).Select("organization_id").Where("id = ?", userID)).
		UpdateColumn("plan", gorm.Expr("plan"))
	return res.RowsAffected > 0, res.Error
}

// there are the organizations that were not deleted.
func there(db *gorm.DB) *gorm.DB {
	return db.Model(&model.Organization{}).Where("deleted_at IS NULL")
}

// Organizations selects the id of every organization there is.
func Organizations(db *gorm.DB) *gorm.DB {
	return there(db).Select("id")
}

// OrganizationNames selects every organization's id and name.
func OrganizationNames(db *gorm.DB) *gorm.DB {
	return there(db).Select("id", "name")
}

func (r *repository) conn(ctx context.Context) *gorm.DB { return r.DB(ctx).WithContext(ctx) }

func (r *repository) Transaction(ctx context.Context, steps func(Repository) error) error {
	return r.transaction(ctx, steps)
}

func (r *repository) SnapshotTransaction(ctx context.Context, steps func(Repository) error) error {
	return r.transaction(ctx, steps, snapshot(r.conn(ctx))...)
}

func (r *repository) transaction(ctx context.Context, steps func(Repository) error, options ...*sql.TxOptions) error {
	// What another add-on does after a change waits for the commit.
	ctx, done := addon.WithAfterCommit(ctx)
	db := r.conn(ctx)
	if r.joins {
		db = db.Session(&gorm.Session{DisableNestedTransaction: true})
	}
	err := db.Transaction(func(tx *gorm.DB) error {
		within := r.Params
		within.DB = func(context.Context) *gorm.DB { return tx }
		return steps(&repository{Params: within, joins: r.joins})
	}, options...)
	done(err)
	if LockedOut(err) {
		return fmt.Errorf("%w: %w", ErrBusy, err)
	}
	return err
}

// onNewOrganization is OnNewOrganization's.
var onNewOrganization atomic.Pointer[func(tx *gorm.DB, id int64) error]

// OnNewOrganization has f run in the transaction that makes an organization
// for somebody who has just come; nil for none.
func OnNewOrganization(f func(tx *gorm.DB, id int64) error) { onNewOrganization.Store(&f) }

// snapshot has a Postgres transaction see one moment, so that an account
// signing up meanwhile is in all of its counts or in none. SQLite's always
// does.
func snapshot(db *gorm.DB) []*sql.TxOptions {
	if db.Name() == "postgres" {
		return []*sql.TxOptions{{Isolation: sql.LevelRepeatableRead}}
	}
	return nil
}

// HoldWrites makes a transaction that reads before it writes start with a
// write, of nothing. On SQLite it then waits for another's write; begun with
// a read, it would fail with "database is locked" when one lands in between,
// as an operator's DSN need not have _txlock=immediate.
func (r *repository) HoldWrites(ctx context.Context) error {
	return r.conn(ctx).Model(&model.Member{}).Where("id = 0").UpdateColumn("role", gorm.Expr("role")).Error
}

func (r *repository) HoldPerson(ctx context.Context, personID int64) error {
	return HoldPerson(r.conn(ctx), personID)
}

func (r *repository) GetPersonalID(ctx context.Context, userID int64) (int64, error) {
	var ids []int64
	if err := r.conn(ctx).Model(&model.Member{}).Where("id = ?", userID).Pluck("organization_id", &ids).Error; err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, ErrNotFound
	}
	return ids[0], nil
}

func (r *repository) GetOrganization(ctx context.Context, id int64) (model.Organization, error) {
	var found []model.Organization
	if err := r.conn(ctx).Where("id = ? AND deleted_at IS NULL", id).Find(&found).Error; err != nil {
		return model.Organization{}, err
	}
	if len(found) == 0 {
		return model.Organization{}, ErrNotFound
	}
	return found[0], nil
}

func (r *repository) ListMembers(ctx context.Context, organizationID int64) ([]model.Member, error) {
	var members []model.Member
	err := r.conn(ctx).Where("organization_id = ?", organizationID).Order("created_at, id").Find(&members).Error
	return members, err
}

// HasMember is asked at every request of a person on another account: one
// lookup, by the primary key.
func (r *repository) HasMember(ctx context.Context, userID, accountID int64) (bool, error) {
	var n int64
	err := r.conn(ctx).Model(&model.Member{}).Where("id = ? AND user_id = ?", accountID, userID).Count(&n).Error
	return n > 0, err
}

func (r *repository) GetMembershipPlace(ctx context.Context, userID, accountID int64) (int64, error) {
	var ids []int64
	if err := r.conn(ctx).Model(&model.Member{}).Where("id = ? AND user_id = ?", accountID, userID).Pluck("organization_id", &ids).Error; err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, ErrNotFound
	}
	return ids[0], nil
}

func (r *repository) HaveGitLab(ctx context.Context, accounts ...int64) (bool, error) {
	var n int64
	err := r.conn(ctx).Table("gitlab_connections").Where("user_id IN ?", accounts).Distinct("user_id").Count(&n).Error
	return err == nil && n == int64(len(accounts)), err
}

func (r *repository) ListJoined(ctx context.Context, userID int64) (joined []model.Joined, err error) {
	err = r.conn(ctx).Table("addon_authn_members AS m").
		Joins("JOIN addon_authn_members AS own ON own.organization_id = m.organization_id AND "+founders("own")).
		Joins("JOIN addon_authn_organizations AS o ON o.id = m.organization_id").
		Where("m.user_id = ? AND o.deleted_at IS NULL", userID).Order("CASE WHEN m.id = m.user_id THEN 0 ELSE 1 END, m.created_at, m.id").
		Select("m.id AS account_id, own.user_id AS owner_id, o.name, m.role").Scan(&joined).Error
	return joined, err
}

func (r *repository) GetFrozen(ctx context.Context, organizationID, userID int64) (int64, error) {
	var ids []int64
	if err := r.conn(ctx).Model(&model.Frozen{}).Where("organization_id = ? AND user_id = ?", organizationID, userID).Pluck("id", &ids).Error; err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, ErrNotFound
	}
	return ids[0], nil
}

func (r *repository) ListFrozen(ctx context.Context) (ids []int64, err error) {
	err = r.conn(ctx).Model(&model.Frozen{}).Order("id").Pluck("id", &ids).Error
	return ids, err
}

func (r *repository) FreezeMemberships(ctx context.Context, userID int64) error {
	var members []model.Member
	if err := r.conn(ctx).Where("user_id = ? AND founded = ?", userID, false).Order("id").Find(&members).Error; err != nil {
		return err
	}
	for _, m := range members {
		if err := r.SaveFrozen(ctx, model.Frozen{ID: m.ID, CreatedAt: time.Now().UTC(), OrganizationID: m.OrganizationID, UserID: userID}); err != nil {
			return err
		}
	}
	return nil
}

func (r *repository) SaveFrozen(ctx context.Context, f model.Frozen) error {
	if err := r.conn(ctx).Create(&f).Error; err != nil {
		return err
	}
	// Their own goes only with the person, whose deletion tells of itself.
	if f.ID == f.UserID {
		return nil
	}
	return frozen.Tell(r.DB(ctx), f.ID)
}

func (r *repository) DeleteFrozen(ctx context.Context, accountID int64) error {
	return r.conn(ctx).Where("id = ?", accountID).Delete(&model.Frozen{}).Error
}

func (r *repository) CountMembers(ctx context.Context, id int64) (n int64, err error) {
	err = r.conn(ctx).Model(&model.Member{}).Where("id = ?", id).Count(&n).Error
	return n, err
}

func (r *repository) CountAccounts(ctx context.Context, id int64) (n int64, err error) {
	db := r.conn(ctx)
	err = db.Table("(?) AS a", r.Accounts(db)).Where("a.id = ?", id).Count(&n).Error
	return n, err
}

func (r *repository) ListAccountsWithoutPersonal(ctx context.Context) (ids []int64, err error) {
	db := r.conn(ctx)
	err = db.Table("(?) AS a", r.Accounts(db)).Joins("LEFT JOIN addon_authn_members AS m ON m.id = a.id").
		Joins("LEFT JOIN addon_authn_guests AS g ON g.id = a.id").Where("m.id IS NULL AND g.id IS NULL").Order("a.id").Pluck("a.id", &ids).Error
	return ids, err
}

// CountPersonal is one statement, which sees one moment.
func (r *repository) CountPersonal(ctx context.Context) (c model.Counts, err error) {
	db := r.conn(ctx)
	err = db.Table("(?) AS a", r.Accounts(db)).
		Joins("LEFT JOIN addon_authn_members AS m ON m.id = a.id AND m.user_id = a.id AND m.role = ?", model.RoleAdmin).
		Joins("LEFT JOIN addon_authn_organizations AS o ON o.id = m.organization_id").
		Joins("LEFT JOIN addon_authn_guests AS g ON g.id = a.id").Where("m.id IS NOT NULL OR g.id IS NULL").
		Select("COUNT(*) AS accounts, COUNT(m.id) AS members, COUNT(DISTINCT o.id) AS organizations").Scan(&c).Error
	return c, err
}

func (r *repository) GetGuest(ctx context.Context, userID int64) (model.Guest, error) {
	var found []model.Guest
	if err := r.conn(ctx).Where("id = ?", userID).Find(&found).Error; err != nil {
		return model.Guest{}, err
	}
	if len(found) == 0 {
		return model.Guest{}, ErrNotFound
	}
	return found[0], nil
}

// HasNone is asked at every request of a person on their own account: one
// statement, by primary keys.
func (r *repository) HasNone(ctx context.Context, userID int64) (bool, error) {
	db := r.conn(ctx)
	guest := db.Model(&model.Guest{}).Select("1").Where("id = ? AND NOT EXISTS (?)", userID, db.Model(&model.Member{}).Select("1").Where("id = ?", userID))
	deleted := ofDeleted(db).Select("1").Where("m.id = ?", userID)
	var none bool
	err := db.Raw("SELECT EXISTS (?) OR EXISTS (?)", guest, deleted).Scan(&none).Error
	return none, err
}

func (r *repository) SaveGuest(ctx context.Context, g model.Guest) error {
	return r.conn(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "id"}}, DoUpdates: clause.AssignmentColumns([]string{"invitation_id"}),
		Where: clause.Where{Exprs: []clause.Expression{clause.Neq{Column: clause.Column{Table: "addon_authn_guests", Name: "invitation_id"}, Value: 0}}},
	}).Create(&g).Error
}

func (r *repository) SaveDecided(ctx context.Context, userID int64) error {
	return r.conn(ctx).Model(&model.Guest{}).Where("id = ?", userID).UpdateColumn("invitation_id", 0).Error
}

func (r *repository) DeleteUndecided(ctx context.Context, userID int64) (bool, error) {
	res := r.conn(ctx).Where("id = ? AND invitation_id <> 0", userID).Delete(&model.Guest{})
	return res.RowsAffected > 0, res.Error
}

func (r *repository) DeleteGuest(ctx context.Context, userID int64) error {
	return r.conn(ctx).Where("id = ?", userID).Delete(&model.Guest{}).Error
}

func (r *repository) HasAccount(ctx context.Context, id int64) (bool, error) {
	return HasAccounts(r.conn(ctx).Where("id = ?", id))
}

func (r *repository) HasAccounts(ctx context.Context) (bool, error) {
	return HasAccounts(r.conn(ctx))
}

func (r *repository) CreateMember(ctx context.Context, m model.Member) (bool, error) {
	res := r.conn(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&m)
	return res.RowsAffected > 0, res.Error
}

func (r *repository) CreateMembers(ctx context.Context, ms []model.Member) error {
	return r.conn(ctx).Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(ms, batch).Error
}

func (r *repository) CreateOrganization(ctx context.Context, o model.Organization) error {
	return r.conn(ctx).Create(&o).Error
}

func (r *repository) CreateOrganizations(ctx context.Context, os []model.Organization) error {
	return r.conn(ctx).CreateInBatches(os, batch).Error
}

func (r *repository) TellNew(ctx context.Context, id int64) error {
	if made := onNewOrganization.Load(); made != nil && *made != nil {
		// In the context of the transaction, which knows what is to follow it.
		return (*made)(r.DB(ctx), id)
	}
	return nil
}

func (r *repository) TellClosed(ctx context.Context, accountID int64) error {
	return frozen.Tell(r.DB(ctx), accountID)
}

func (r *repository) SaveMemberID(ctx context.Context, oldID, newID int64) error {
	return r.conn(ctx).Model(&model.Member{}).Where("id = ?", oldID).UpdateColumn("id", newID).Error
}

func (r *repository) SaveMemberUser(ctx context.Context, oldID, newID int64) error {
	if err := r.conn(ctx).Model(&model.Member{}).Where("user_id = ?", oldID).UpdateColumn("user_id", newID).Error; err != nil {
		return err
	}
	return r.conn(ctx).Model(&model.Frozen{}).Where("user_id = ?", oldID).UpdateColumn("user_id", newID).Error
}

func (r *repository) DeleteMembersOf(ctx context.Context, organizationID int64) error {
	return r.conn(ctx).Where("organization_id = ?", organizationID).Delete(&model.Member{}).Error
}

func (r *repository) DeleteOrganization(ctx context.Context, id int64) error {
	return r.conn(ctx).Where("id = ?", id).Delete(&model.Organization{}).Error
}

func (r *repository) DeleteMemberships(ctx context.Context, userID int64) error {
	return r.conn(ctx).Where("user_id = ? AND founded = ?", userID, false).Delete(&model.Member{}).Error
}

func (r *repository) DeleteOthers(ctx context.Context, organizationID, accountID int64) error {
	return r.conn(ctx).Where("organization_id = ? AND id <> ?", organizationID, accountID).Delete(&model.Member{}).Error
}

func (r *repository) ListOwn(ctx context.Context, userID int64) (out []model.Own, err error) {
	err = r.conn(ctx).Table("addon_authn_members AS m").
		Joins("JOIN addon_authn_organizations AS o ON o.id = m.organization_id").
		Where("m.user_id = ? AND "+founders("m"), userID).Order("o.id").
		Select("o.id AS organization_id, m.id AS account_id, o.deleted_at IS NOT NULL AS deleted").Scan(&out).Error
	return out, err
}
