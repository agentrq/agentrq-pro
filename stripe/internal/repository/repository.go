// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package repository reads and writes the Stripe add-on's tables, in small
// steps. What to read and write is the controller's to decide.
package repository

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/agentrq/agentrq-pro/authn"
	"github.com/agentrq/agentrq-pro/internal/accountid"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
)

type (
	// Repository reads and writes the plans, their prices, and what the
	// organizations bought.
	Repository interface {
		// Transaction runs steps in one transaction: all that they do through
		// the Repository they get is done, or, after an error, none of it.
		Transaction(ctx context.Context, steps func(Repository) error) error

		// CreatePlan stores p, unless its id is taken, and is whether it did.
		// Another transaction that is adding it is waited for.
		CreatePlan(ctx context.Context, p model.Plan) (bool, error)
		// LastPlanID is the highest id a plan has or had; 0 for none.
		LastPlanID(ctx context.Context) (int16, error)
		// ListPlans are all of them in their order, also the deleted.
		ListPlans(ctx context.Context) ([]model.Plan, error)
		// GetPlan is the plan id; ErrNotFound for none.
		GetPlan(ctx context.Context, id int16) (model.Plan, error)
		// HoldPlan keeps other transactions that hold the plan id waiting until
		// this one ends.
		HoldPlan(ctx context.Context, id int16) error
		// SavePlan writes what an admin can change of p, if nobody saved the
		// plan since p was read, and is whether it did.
		SavePlan(ctx context.Context, p model.Plan) (bool, error)
		// ListPlanCounts are how many organizations stand at one of statuses,
		// by plan. CountOfPlan is how many have the plan id at any, are about
		// to, or have a checkout for it.
		ListPlanCounts(ctx context.Context, statuses []model.Status) ([]model.PlanCount, error)
		CountOfPlan(ctx context.Context, id int16) (int64, error)
		// CountOfUnknownPrice is how many pay a price that is not known here,
		// also those that had no plan before.
		CountOfUnknownPrice(ctx context.Context) (int64, error)
		// HasSubscriptions is whether there is a row of any organization.
		HasSubscriptions(ctx context.Context) (bool, error)

		// CreateProducts stores those of rows whose plan and item have none in
		// their account, and ListProducts are a plan's in account.
		CreateProducts(ctx context.Context, rows []model.Product) error
		ListProducts(ctx context.Context, account string, planID int16) ([]model.Product, error)
		// SavePrice stores p, or when it was offered last if it is there.
		// ListPricesOfPlan are a plan's in account, those offered last first.
		SavePrice(ctx context.Context, p model.Price) error
		ListPricesOfPlan(ctx context.Context, account string, planID int16) ([]model.Price, error)
		// ListPrices are the stored ones of ids.
		ListPrices(ctx context.Context, ids []string) ([]model.Price, error)

		// CountOrganizationsWithoutRow is how many organizations have no row, and
		// ListOrganizationsWithoutRow the ids of the next of them after an id, up to most.
		CountOrganizationsWithoutRow(ctx context.Context) (int64, error)
		ListOrganizationsWithoutRow(ctx context.Context, after int64, most int) ([]int64, error)
		// ListWithoutOrganization are the rows whose organization is gone, by its
		// id.
		ListWithoutOrganization(ctx context.Context) ([]model.Subscription, error)
		// Create stores those of rows whose organization has none, and is how
		// many. Delete deletes the rows of the organizations ids.
		Create(ctx context.Context, rows []model.Subscription) (int, error)
		Delete(ctx context.Context, ids []int64) error
		// DeleteAsRead deletes s, unless another was saved since it was read,
		// and is whether it did.
		DeleteAsRead(ctx context.Context, s model.Subscription) (bool, error)

		// CreateRecord stores what stays of a subscription, unless that is
		// there. DeleteRecords deletes those of what ended before a
		// time, and is how many.
		CreateRecord(ctx context.Context, rec model.Record) error
		DeleteRecords(ctx context.Context, before time.Time) (int64, error)
		// GetConsent is what was agreed to before the page checkoutID, and false
		// for none of an organization's.
		GetConsent(ctx context.Context, organizationID int64, checkoutID string) (model.Consent, bool, error)
		// HasConsent is whether anybody agreed to anything for the
		// organization, and ListConsentsOfNoAdmin are what people agreed to
		// after since who are no admin of it now.
		HasConsent(ctx context.Context, organizationID int64) (bool, error)
		ListConsentsOfNoAdmin(ctx context.Context, since time.Time) ([]model.Consent, error)
		// CreateConsent stores what somebody agreed to. DeleteConsents deletes
		// those of organizations of which nothing else is left.
		CreateConsent(ctx context.Context, c model.Consent) error
		DeleteConsents(ctx context.Context) error

		// ListNoticesDue are the subscriptions that d asks for, but for those
		// whose notice was sent or is claimed.
		ListNoticesDue(ctx context.Context, d model.NoticesDue) ([]model.Subscription, error)
		// ClaimNotice has one server see to n until its ClaimedUntil, and is
		// whether it is this one. SaveNotice stores what became of it,
		// unless a server that had it later did, and
		// DeleteNotices deletes those of organizations without a row.
		ClaimNotice(ctx context.Context, n model.Notice, now time.Time) (bool, error)
		SaveNotice(ctx context.Context, n model.Notice) error
		// IsNoticeOver is whether a notice was sent, or nobody is to be told.
		IsNoticeOver(ctx context.Context, organizationID int64, kind model.NoticeKind, about time.Time) (bool, error)
		// DeleteNoticesOf forgets those of a kind to one organization.
		DeleteNoticesOf(ctx context.Context, organizationID int64, kind model.NoticeKind) error
		DeleteNotices(ctx context.Context) error
		// CreateTrial stores that a person had their trial, unless that is
		// there, and HasTrial is whether it is. ForgetPerson deletes it, and the
		// person from a checkout they made; a reading that began before is not
		// saved then.
		CreateTrial(ctx context.Context, t model.Trial) error
		HasTrial(ctx context.Context, userID int64) (bool, error)
		// HasTrialPage is whether a page that comes with a trial for them can
		// be paid at now, for an organization other than except.
		HasTrialPage(ctx context.Context, userID, except int64, now time.Time) (bool, error)
		// HoldPerson keeps everyone else who holds the person waiting until
		// the transaction ends.
		HoldPerson(ctx context.Context, userID int64) error
		ForgetPerson(ctx context.Context, userID int64) error
		// SaveAccountID writes newID wherever the account oldID is named.
		SaveAccountID(ctx context.Context, oldID, newID int64) error

		// GetByOrganization and GetByCustomer are a row; ErrNotFound for none.
		GetByOrganization(ctx context.Context, id int64) (model.Subscription, error)
		GetByCustomer(ctx context.Context, customerID string) (model.Subscription, error)
		// SaveReading writes what was read from Stripe, if nobody saved a
		// reading since s was read, and is whether it did. It holds the
		// organization, as who joins does, and does not when others have it for
		// longer than a few seconds.
		SaveReading(ctx context.Context, s model.Subscription) (bool, error)
		// SaveCustomer writes whom Stripe knows the organization of s as, if
		// nobody saved the row since s was read, and is whether it did.
		SaveCustomer(ctx context.Context, s model.Subscription) (bool, error)
		// OrganizationOf is the organization that account is of, frozen or
		// not, and whose account it is; 0 for both where it is of none.
		OrganizationOf(ctx context.Context, account int64) (organization, person int64, err error)
		// CountPeople is how many are in an organization.
		CountPeople(ctx context.Context, organizationID int64) (int64, error)

		// The same of several at a time, for a count over everybody. None has an
		// entry for one that is not there.

		// ListPlaces are OrganizationOf's answers for accounts.
		ListPlaces(ctx context.Context, accounts []int64) (map[int64]model.Place, error)
		// ListByOrganizations are the rows of organizations, by their ids.
		ListByOrganizations(ctx context.Context, organizations []int64) (map[int64]model.Subscription, error)
		// ListFounders are AccountOf's answers for organizations, and
		// CountPeopleIn CountPeople's.
		ListFounders(ctx context.Context, organizations []int64) (map[int64]int64, error)
		CountPeopleIn(ctx context.Context, organizations []int64) (map[int64]int64, error)
		// ListAccountsIn are all the accounts of the organization, the frozen
		// ones too, the founder's last.
		ListAccountsIn(ctx context.Context, organizationID int64) ([]int64, error)
		// CountPlaces is how many are in one and how many are invited to it, of
		// one moment: each has a seat.
		CountPlaces(ctx context.Context, organizationID int64) (in, invited int64, err error)
		// ListAccounts are the accounts of the organizations that stand at one
		// of statuses, of those that CountClosed counts.
		// An unpaid one counts only in the account of Stripe's named.
		ListAccounts(ctx context.Context, statuses []model.Status, account string) ([]int64, error)
		// CountClosed is how many organizations stand at one of statuses, without
		// those that pay a price not known here and those an admin has yet to
		// decide on. SaveReopened leaves them all to an admin.
		CountClosed(ctx context.Context, statuses []model.Status) (int64, error)
		SaveReopened(ctx context.Context, statuses []model.Status, now time.Time) error
		// CountReopened is how many of them are left at one of statuses.
		// SaveDecided gives them all
		// what free says, nil for no more than they have, and is how many.
		CountReopened(ctx context.Context, statuses []model.Status) (int64, error)
		SaveDecided(ctx context.Context, statuses []model.Status, free *model.Subscription, now time.Time) (int64, error)
		// SaveSeen writes in the plan's row that the add-on runs now.
		// SaveSeenAgain does so if it last ran before a time, and is whether it
		// did: false where it never ran.
		SaveSeen(ctx context.Context, plan int16, now time.Time) error
		SaveSeenAgain(ctx context.Context, plan int16, now, before time.Time) (bool, error)
		// SaveAway writes in the plan's row that Stripe does not answer now: since
		// now, unless it did not either at last or later. SaveAnswered writes
		// that it does, and GetAway is what is written, nothing while it does.
		SaveAway(ctx context.Context, plan int16, now, last time.Time) error
		SaveAnswered(ctx context.Context, plan int16) error
		GetAway(ctx context.Context, plan int16) (model.Away, error)
		// CountOfOtherAccounts is how many rows have a customer of another
		// account in Stripe than account.
		CountOfOtherAccounts(ctx context.Context, account string) (int64, error)
		// ListDue are the rows with a customer of account whose next reading is not after
		// now, up to most, those that wait longest first.
		ListDue(ctx context.Context, account string, now time.Time, most int) ([]model.Subscription, error)
		// SaveNextSync moves the next reading of s to next, if nobody moved it
		// since s was read, and is whether it did.
		SaveNextSync(ctx context.Context, s model.Subscription, next time.Time) (bool, error)
		// SaveBritish keeps whether the organization's buyer lives in the United
		// Kingdom.
		SaveBritish(ctx context.Context, organizationID int64, british bool) error
		// HoldChange holds the organization's row for a change, for length from
		// the moment on that it has it, and is whether nobody else holds it, or
		// keeps it from that for longer than a few seconds. Stripe is read again
		// right after the hold, whatever becomes of the change. EndHold ends it.
		HoldChange(ctx context.Context, organizationID int64, clock func() time.Time, length time.Duration) (Hold, bool, error)
		EndHold(ctx context.Context, organizationID int64, h Hold) error

		// ListFreeEndings are the dates that the Free plan of organizations
		// ends at, the first one first, with null for those that keep it.
		ListFreeEndings(ctx context.Context) ([]model.FreeEnding, error)
		// ListFreeDeletions are those whose Free plan has ended, by the date for
		// their data.
		ListFreeDeletions(ctx context.Context) ([]model.FreeDeletion, error)
		// ListFreeOf are the organizations on the Free plan, and those that could
		// get it, that a person is an admin of. ListFree are those that have it or
		// had it, those whose data is deleted first, up to most, and how
		// many there are in all.
		ListFreeOf(ctx context.Context, userID int64) ([]model.FreeOrganization, error)
		ListFree(ctx context.Context, most int) ([]model.FreeOrganization, int64, error)
		// SaveFreeEnd has the Free plan of those that which names, without those
		// that are exempt, get dates, and is for how many that is new. It is seen
		// to at now.
		SaveFreeEnd(ctx context.Context, which model.FreeWhich, dates model.FreeDates, now time.Time) (int64, error)
		// SaveFreeDeletion has the data of those whose Free plan has ended, and
		// whose date for it is was, null for none, be deleted at deletesAt, null
		// for never, and is for how many. They are seen to at now.
		SaveFreeDeletion(ctx context.Context, was, deletesAt *time.Time, now time.Time) (int64, error)
		// SaveFreeKept exempts an organization on the Free plan, or any no more,
		// and is whether it changed. SaveFreeGiven gives one without a plan what
		// free says, and is whether it did: not one of whose data a part is
		// deleted.
		SaveFreeKept(ctx context.Context, organizationID int64, kept bool, now time.Time) (bool, error)
		SaveFreeGiven(ctx context.Context, organizationID int64, free model.Subscription, now time.Time) (bool, error)
		// ListFreeDue are the rows whose Free plan is to be seen to at now, up
		// to most, those that wait longest first. ClaimFree moves that of s to
		// until, if nobody moved it since s was read, and is whether it did.
		// SaveFreeUntoldDue has those whose date no admin was told of be seen to
		// at now, where that is due only later than after.
		SaveFreeUntoldDue(ctx context.Context, now, after time.Time) error
		// SaveFreeTold writes what was told of a claimed one, also if a reading
		// was saved meanwhile, unless the claim was overtaken. SaveFreeEnded
		// writes its end, with what is to become of the data after it, unless
		// either was, and is whether it did.
		ListFreeDue(ctx context.Context, now time.Time, most int) ([]model.Subscription, error)
		ClaimFree(ctx context.Context, s model.Subscription, until time.Time) (bool, error)
		SaveFreeTold(ctx context.Context, s model.Subscription, claimed time.Time) error
		SaveFreeEnded(ctx context.Context, s model.Subscription, claimed time.Time) (bool, error)

		// CountCanceled is how many organizations have a subscription that
		// ended, and ListCanceled those of them whose data is deleted first, up
		// to most.
		CountCanceled(ctx context.Context) (int64, error)
		ListCanceled(ctx context.Context, most int) ([]model.CanceledOrganization, error)
		// ListAdminsOf are the admins of all of these organizations.
		ListAdminsOf(ctx context.Context, organizations []int64) ([]model.Admin, error)
		// ListCanceledDue are the rows whose admins are to be told at now that
		// it ended, or more of it, up to most, and those of another end than
		// they were told of. ClaimCanceled writes what was told in is, if
		// nobody saved the row since was was read, and is whether it did.
		// SaveCanceled does so while the claim stands, which is of one end, also
		// if a reading was saved meanwhile.
		ListCanceledDue(ctx context.Context, now time.Time, most int) ([]model.Subscription, error)
		ClaimCanceled(ctx context.Context, was, is model.Subscription) (bool, error)
		SaveCanceled(ctx context.Context, is, claim model.Subscription) error
		// HoldDeletions waits, in a transaction, for the other servers that
		// count the deletions, on the row of a plan that is always there.
		// CountDeletions is how many were done since where a subscription ended,
		// and since sinceFree where the Free plan did, and how many others than
		// the organization's a claim says are under way at now.
		HoldDeletions(ctx context.Context, plan int16) error
		CountDeletions(ctx context.Context, organizationID int64, since, sinceFree, now time.Time) (model.Deletions, error)
		// SaveEmptying writes, where SaveDeleted would at the time at, that an
		// account of several is being emptied.
		SaveEmptying(ctx context.Context, claim model.Subscription, readings int64, at time.Time) (bool, error)
		// SaveDeleted writes that the data is deleted, in the transaction that
		// deletes it, and holds the row until its end. It is false, and nothing
		// is written, unless it is still due: the claim stands, of this end,
		// they were warned, nobody read the subscription after readings, and no
		// page of Stripe's can be paid, or was not read since. Whatever was read
		// before is overtaken.
		SaveDeleted(ctx context.Context, is, claim model.Subscription, readings int64) (bool, error)
		// SaveCanceledUndated takes the date from all who were told one as their
		// subscription ended, who are seen to at due. SaveCanceledAnew takes every date, also those on which
		// the data only would have been deleted. SaveCanceledMissed has those be
		// warned again whose date came and that no server has seen since, with
		// waiting also those that wait for their turn, and SaveDeletedAgain has those whose data was
		// deleted be looked at again, all at now. They also change those that
		// a server has a claim on, which it loses.
		SaveCanceledUndated(ctx context.Context, due time.Time) error
		SaveCanceledAnew(ctx context.Context, now time.Time) error
		SaveCanceledMissed(ctx context.Context, now time.Time, waiting bool) error
		SaveDeletedAgain(ctx context.Context, now time.Time) error
		// ForgetCanceled drops all that an organization was told of an end, but
		// for that its data was deleted.
		ForgetCanceled(ctx context.Context, organizationID int64, now time.Time) error
		// SaveCanceledDue has those that were told one of told last be seen to
		// at now, where that is due never, or only later than after. So are
		// those told of the end alone without a date it would have been on, or
		// with one that nobody is to look at again, and those whose date was
		// taken from them.
		SaveCanceledDue(ctx context.Context, told []model.CanceledTold, now, after time.Time) error

		// ListAdmins are the accounts of an organization's admins, and
		// OrganizationName what it is called.
		ListAdmins(ctx context.Context, organizationID int64) ([]int64, error)
		OrganizationName(ctx context.Context, organizationID int64) (string, error)
		// AccountOf is the founder's account in an organization; 0 for none.
		// ListAccountsOf are the founders of all of these organizations, by
		// their own ids.
		AccountOf(ctx context.Context, organizationID int64) (int64, error)
		ListAccountsOf(ctx context.Context, organizations []int64) ([]model.Account, error)
		// ListFounded are the rows of the organizations that the person founded
		// and is an admin of: of one that is being deleted nobody is.
		ListFounded(ctx context.Context, userID int64) ([]model.Subscription, error)
	}

	repository struct {
		db func(ctx context.Context) *gorm.DB
	}
)

// New is a Repository on db, the server's database, in the transaction ctx
// carries if any.
func New(db func(ctx context.Context) *gorm.DB) Repository { return &repository{db} }

// In is a Repository in tx, a transaction of the server's, and the context it
// runs in.
func In(tx *gorm.DB) (context.Context, Repository) {
	return tx.Statement.Context, New(func(context.Context) *gorm.DB { return tx })
}

func (r *repository) conn(ctx context.Context) *gorm.DB { return r.db(ctx).WithContext(ctx) }

func (r *repository) Transaction(ctx context.Context, steps func(Repository) error) error {
	return r.conn(ctx).Transaction(func(tx *gorm.DB) error {
		// A write of nothing first: SQLite then waits for another's write,
		// where a transaction begun with a read fails with "database is locked".
		if err := tx.Model(&model.Subscription{}).Where("organization_id = 0").UpdateColumn("readings", 0).Error; err != nil {
			return err
		}
		_, r := In(tx)
		return steps(r)
	})
}

func (r *repository) CreatePlan(ctx context.Context, p model.Plan) (bool, error) {
	res := r.conn(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&p)
	return res.RowsAffected == 1, res.Error
}

func (r *repository) LastPlanID(ctx context.Context) (id int16, err error) {
	err = r.conn(ctx).Model(&model.Plan{}).Select("COALESCE(MAX(id), 0)").Scan(&id).Error
	return id, err
}

func (r *repository) ListPlans(ctx context.Context) (out []model.Plan, err error) {
	err = r.conn(ctx).Order("position, id").Find(&out).Error
	return out, err
}

func (r *repository) GetPlan(ctx context.Context, id int16) (model.Plan, error) {
	var rows []model.Plan
	err := r.conn(ctx).Where("id = ?", id).Limit(1).Find(&rows).Error
	if err == nil && len(rows) == 0 {
		err = ErrNotFound
	}
	if err != nil {
		return model.Plan{}, err
	}
	return rows[0], nil
}

func (r *repository) HoldPlan(ctx context.Context, id int16) error {
	// A write that changes nothing, as SQLite has no lock to ask for.
	return r.conn(ctx).Model(&model.Plan{}).Where("id = ?", id).UpdateColumn("position", gorm.Expr("position")).Error
}

func (r *repository) SavePlan(ctx context.Context, p model.Plan) (bool, error) {
	res := r.conn(ctx).Model(&model.Plan{}).Where("id = ? AND revision = ?", p.ID, p.Revision).UpdateColumns(map[string]any{
		"updated_at": p.UpdatedAt, "name": p.Name, "description": p.Description, "state": p.State, "position": p.Position, "trial_days": p.TrialDays,
		"agents_included": p.AgentsIncluded, "agents_most": p.AgentsMost,
		"seat_month": p.SeatMonth, "seat_year": p.SeatYear, "agent_month": p.AgentMonth, "agent_year": p.AgentYear, "revision": p.Revision + 1,
	})
	return res.RowsAffected == 1, res.Error
}

func (r *repository) ListPlanCounts(ctx context.Context, statuses []model.Status) (out []model.PlanCount, err error) {
	err = r.conn(ctx).Model(&model.Subscription{}).Select("plan_id, COUNT(1) AS organizations").Where("status IN ?", statuses).Group("plan_id").Scan(&out).Error
	return out, err
}

func (r *repository) CountOfPlan(ctx context.Context, id int16) (n int64, err error) {
	err = r.conn(ctx).Model(&model.Subscription{}).Where("plan_id = ? OR next_plan_id = ? OR checkout_plan_id = ?", id, id, id).Count(&n).Error
	return n, err
}

func (r *repository) CountOfUnknownPrice(ctx context.Context) (n int64, err error) {
	err = r.conn(ctx).Model(&model.Subscription{}).Where("unknown_price = ?", true).Count(&n).Error
	return n, err
}

func (r *repository) HasSubscriptions(ctx context.Context) (bool, error) {
	var ids []int64
	err := r.conn(ctx).Model(&model.Subscription{}).Select("organization_id").Limit(1).Find(&ids).Error
	return len(ids) > 0, err
}

func (r *repository) CreateProducts(ctx context.Context, rows []model.Product) error {
	return r.conn(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&rows).Error
}

func (r *repository) ListProducts(ctx context.Context, account string, planID int16) (out []model.Product, err error) {
	err = r.conn(ctx).Where("stripe_account = ? AND plan_id = ?", account, planID).Order("item").Find(&out).Error
	return out, err
}

func (r *repository) SavePrice(ctx context.Context, p model.Price) error {
	return r.conn(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "id"}}, DoUpdates: clause.AssignmentColumns([]string{"offered_at"})}).Create(&p).Error
}

func (r *repository) ListPricesOfPlan(ctx context.Context, account string, planID int16) (out []model.Price, err error) {
	err = r.conn(ctx).Where("stripe_account = ? AND plan_id = ?", account, planID).Order("offered_at DESC, id").Find(&out).Error
	return out, err
}

func (r *repository) ListPrices(ctx context.Context, ids []string) (out []model.Price, err error) {
	err = r.conn(ctx).Where("id IN ?", ids).Find(&out).Error
	return out, err
}

func withoutRow(db *gorm.DB) *gorm.DB {
	return db.Table("(?) AS o", authn.Organizations(db)).
		Where("NOT EXISTS (?)", db.Model(&model.Subscription{}).Select("1").Where("addon_stripe_subscriptions.organization_id = o.id"))
}

func (r *repository) CountOrganizationsWithoutRow(ctx context.Context) (n int64, err error) {
	err = withoutRow(r.conn(ctx)).Count(&n).Error
	return n, err
}

func (r *repository) ListOrganizationsWithoutRow(ctx context.Context, after int64, most int) (ids []int64, err error) {
	err = withoutRow(r.conn(ctx)).Where("o.id > ?", after).Order("o.id").Limit(most).Pluck("o.id", &ids).Error
	return ids, err
}

func (r *repository) ListWithoutOrganization(ctx context.Context) (out []model.Subscription, err error) {
	db := r.conn(ctx)
	err = db.Where("NOT EXISTS (?)",
		db.Table("(?) AS o", authn.Organizations(db)).Select("1").Where("o.id = addon_stripe_subscriptions.organization_id")).
		Order("organization_id").Find(&out).Error
	return out, err
}

func (r *repository) Create(ctx context.Context, rows []model.Subscription) (int, error) {
	res := r.conn(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&rows)
	return int(res.RowsAffected), res.Error
}

func (r *repository) Delete(ctx context.Context, ids []int64) error {
	return r.conn(ctx).Where("organization_id IN ?", ids).Delete(&model.Subscription{}).Error
}

func (r *repository) DeleteAsRead(ctx context.Context, s model.Subscription) (bool, error) {
	res := r.conn(ctx).Where("organization_id = ? AND readings = ?", s.OrganizationID, s.Readings).Delete(&model.Subscription{})
	return res.RowsAffected == 1, res.Error
}

func (r *repository) one(ctx context.Context, where string, value any) (model.Subscription, error) {
	var rows []model.Subscription
	err := r.conn(ctx).Where(where, value).Limit(1).Find(&rows).Error
	if err == nil && len(rows) == 0 {
		err = ErrNotFound
	}
	if err != nil {
		return model.Subscription{}, err
	}
	return rows[0], nil
}

func (r *repository) CreateRecord(ctx context.Context, rec model.Record) error {
	return r.conn(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&rec).Error
}

func (r *repository) DeleteRecords(ctx context.Context, before time.Time) (int64, error) {
	res := r.conn(ctx).Where("ended_at < ?", before.UTC()).Delete(&model.Record{})
	return res.RowsAffected, res.Error
}

func (r *repository) GetConsent(ctx context.Context, organizationID int64, checkoutID string) (model.Consent, bool, error) {
	var out []model.Consent
	err := r.conn(ctx).Where("organization_id = ? AND checkout_id = ?", organizationID, checkoutID).Find(&out).Error
	if err != nil || len(out) == 0 {
		return model.Consent{}, false, err
	}
	return out[0], true, nil
}

func (r *repository) HasConsent(ctx context.Context, organizationID int64) (bool, error) {
	var n int64
	err := r.conn(ctx).Model(&model.Consent{}).Where("organization_id = ?", organizationID).Count(&n).Error
	return n > 0, err
}

func (r *repository) ListConsentsOfNoAdmin(ctx context.Context, since time.Time) (out []model.Consent, err error) {
	admin := authn.Admins(r.conn(ctx)).Where("organization_id = addon_stripe_consents.organization_id AND user_id = addon_stripe_consents.user_id").Select("1")
	err = r.conn(ctx).Where("created_at > ? AND NOT EXISTS (?)", since.UTC(), admin).Order("checkout_id").Find(&out).Error
	return out, err
}

func (r *repository) CreateConsent(ctx context.Context, c model.Consent) error {
	return r.conn(ctx).Create(&c).Error
}

func (r *repository) DeleteConsents(ctx context.Context) error {
	of := func(table any) *gorm.DB { return r.conn(ctx).Model(table).Select("organization_id") }
	return r.conn(ctx).Where("organization_id NOT IN (?) AND organization_id NOT IN (?)", of(&model.Subscription{}), of(&model.Record{})).Delete(&model.Consent{}).Error
}

func (r *repository) CreateTrial(ctx context.Context, t model.Trial) error {
	return r.conn(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&t).Error
}

func (r *repository) HasTrial(ctx context.Context, userID int64) (bool, error) {
	var n int64
	err := r.conn(ctx).Model(&model.Trial{}).Where("user_id = ?", userID).Count(&n).Error
	return n > 0, err
}

func (r *repository) HasTrialPage(ctx context.Context, userID, except int64, now time.Time) (bool, error) {
	var n int64
	err := r.conn(ctx).Model(&model.Subscription{}).Where("checkout_user_id = ? AND organization_id <> ? AND payable_until > ?", userID, except, now).Count(&n).Error
	return n > 0, err
}

func (r *repository) HoldPerson(ctx context.Context, userID int64) error {
	return authn.HoldPerson(r.conn(ctx), userID)
}

func (r *repository) ForgetPerson(ctx context.Context, userID int64) error {
	// The checkouts first: that waits for a reading that is storing the trial.
	if err := r.conn(ctx).Model(&model.Subscription{}).Where("checkout_user_id = ?", userID).
		UpdateColumns(map[string]any{"checkout_user_id": 0, "readings": gorm.Expr("readings + 1")}).Error; err != nil {
		return err
	}
	return r.conn(ctx).Where("user_id = ?", userID).Delete(&model.Trial{}).Error
}

func (r *repository) SaveAccountID(ctx context.Context, oldID, newID int64) error {
	return accountid.Move(r.conn(ctx), oldID, newID, accountid.Columns(&model.Subscription{}, &model.Trial{}, &model.Consent{}, &model.Lead{}, &model.MailPerson{}))
}

func (r *repository) GetByOrganization(ctx context.Context, id int64) (model.Subscription, error) {
	return r.one(ctx, "organization_id = ?", id)
}

func (r *repository) GetByCustomer(ctx context.Context, customerID string) (model.Subscription, error) {
	return r.one(ctx, "customer_id = ?", customerID)
}

func (r *repository) SaveReading(ctx context.Context, s model.Subscription) (bool, error) {
	saved := false
	err := r.conn(ctx).Transaction(func(tx *gorm.DB) error {
		// Whoever is joining is in by then, by what was known before, or is
		// measured against this.
		if _, err := authn.HoldPeople(tx, s.OrganizationID); err != nil {
			return err
		}
		res := tx.Model(&model.Subscription{}).Where("organization_id = ? AND readings = ?", s.OrganizationID, s.Readings).
			UpdateColumns(map[string]any{
				"updated_at": s.UpdatedAt, "subscription_id": s.SubscriptionID, "plan_id": s.PlanID, "plan_since": s.PlanSince, "price_id": s.PriceID, "agent_price_id": s.AgentPriceID, "unknown_price": s.UnknownPrice,
				"status": s.Status, "seats": s.Seats, "extra_agents": s.ExtraAgents, "trial_used": s.TrialUsed, "began_at": s.BeganAt, "ended_at": s.EndedAt,
				"paid_until": s.PaidUntil, "renewed_at": s.RenewedAt, "ends_at": s.EndsAt,
				"next_from": s.NextFrom, "next_plan_id": s.NextPlanID, "next_price_id": s.NextPriceID, "next_seats": s.NextSeats, "next_extra_agents": s.NextExtraAgents,
				"payable_until": s.PayableUntil, "checkout_plan_id": s.CheckoutPlanID, "checkout_seats": s.CheckoutSeats, "checkout_user_id": s.CheckoutUserID, "pending_until": s.PendingUntil, "reopened": s.Reopened, "synced_at": s.SyncedAt, "next_sync_at": s.NextSyncAt, "readings": s.Readings + 1,
			})
		saved = res.RowsAffected == 1
		return res.Error
	})
	if authn.LockedOut(err) {
		return false, nil // whoever has it may change what was read
	}
	return saved && err == nil, err
}

func (r *repository) SaveCustomer(ctx context.Context, s model.Subscription) (bool, error) {
	res := r.conn(ctx).Model(&model.Subscription{}).Where("organization_id = ? AND readings = ?", s.OrganizationID, s.Readings).
		UpdateColumns(map[string]any{
			"updated_at": s.UpdatedAt, "stripe_account": s.StripeAccount, "customer_id": s.CustomerID, "next_sync_at": s.NextSyncAt, "readings": s.Readings + 1,
			"british": nil, // a new customer: Stripe said nothing of where this one lives
		})
	return res.RowsAffected == 1, res.Error
}

func (r *repository) OrganizationOf(ctx context.Context, account int64) (organization, person int64, err error) {
	person, organization, err = authn.AccountOf(r.conn(ctx), account)
	if errors.Is(err, authn.ErrNoMembership) {
		return 0, 0, nil
	}
	return organization, person, err
}

func (r *repository) ListAccountsIn(ctx context.Context, organizationID int64) (ids []int64, err error) {
	db := r.conn(ctx)
	founder := authn.Founders(db).Select("id").Where("organization_id = ?", organizationID)
	err = db.Raw("SELECT id FROM (?) AS a ORDER BY CASE WHEN id IN (?) THEN 1 ELSE 0 END, id", authn.OrganizationAccounts(db, organizationID), founder).Scan(&ids).Error
	return ids, err
}

func (r *repository) AccountOf(ctx context.Context, organizationID int64) (id int64, err error) {
	err = r.conn(ctx).Table("(?) AS m", authn.Founders(r.conn(ctx))).Where("m.organization_id = ?", organizationID).Select("m.id").Scan(&id).Error
	return id, err
}

func (r *repository) ListAccountsOf(ctx context.Context, organizations []int64) (out []model.Account, err error) {
	err = r.conn(ctx).Table("(?) AS m", authn.Founders(r.conn(ctx))).Where("m.organization_id IN ?", organizations).Select("m.organization_id, m.user_id AS id").Order("m.organization_id").Scan(&out).Error
	return out, err
}

func (r *repository) ListFounded(ctx context.Context, userID int64) (out []model.Subscription, err error) {
	db := r.conn(ctx)
	err = db.Where("organization_id IN (?)", db.Table("(?) AS m", authn.Founders(db)).Where("m.user_id = ?", userID).Select("m.organization_id")).
		Where("organization_id IN (?)", db.Table("(?) AS a", authn.Admins(db)).Where("a.user_id = ?", userID).Select("a.organization_id")).
		Order("organization_id").Find(&out).Error
	return out, err
}

func (r *repository) CountPeople(ctx context.Context, organizationID int64) (n int64, err error) {
	err = r.conn(ctx).Table("(?) AS m", authn.Memberships(r.conn(ctx))).Where("m.organization_id = ?", organizationID).Count(&n).Error
	return n, err
}

func (r *repository) ListPlaces(ctx context.Context, accounts []int64) (map[int64]model.Place, error) {
	rows, err := authn.AccountsOf(r.conn(ctx), accounts)
	out := make(map[int64]model.Place, len(rows))
	for _, a := range rows {
		if _, there := out[a.ID]; !there {
			out[a.ID] = model.Place{OrganizationID: a.OrganizationID, UserID: a.UserID}
		}
	}
	return out, err
}

func (r *repository) ListByOrganizations(ctx context.Context, organizations []int64) (map[int64]model.Subscription, error) {
	var rows []model.Subscription
	err := r.conn(ctx).Where("organization_id IN ?", organizations).Find(&rows).Error
	out := make(map[int64]model.Subscription, len(rows))
	for _, s := range rows {
		out[s.OrganizationID] = s
	}
	return out, err
}

func (r *repository) ListFounders(ctx context.Context, organizations []int64) (map[int64]int64, error) {
	return byOrganization(r.conn(ctx).Table("(?) AS m", authn.Founders(r.conn(ctx))).Where("m.organization_id IN ?", organizations).Select("m.organization_id, m.id AS n"))
}

func (r *repository) CountPeopleIn(ctx context.Context, organizations []int64) (map[int64]int64, error) {
	return byOrganization(r.conn(ctx).Table("(?) AS m", authn.Memberships(r.conn(ctx))).Where("m.organization_id IN ?", organizations).Group("m.organization_id").Select("m.organization_id, COUNT(*) AS n"))
}

// byOrganization are the numbers n that db selects, by their organization_id.
func byOrganization(db *gorm.DB) (map[int64]int64, error) {
	var rows []struct{ OrganizationID, N int64 }
	err := db.Scan(&rows).Error
	out := make(map[int64]int64, len(rows))
	for _, r := range rows {
		out[r.OrganizationID] = r.N
	}
	return out, err
}

func (r *repository) CountPlaces(ctx context.Context, organizationID int64) (in, invited int64, err error) {
	return authn.CountPlaces(r.conn(ctx), organizationID)
}

func (r *repository) ListAccounts(ctx context.Context, statuses []model.Status, account string) (ids []int64, err error) {
	at := closed(r.conn(ctx), statuses).Where("status <> ? OR stripe_account = ?", model.StatusUnpaid, account).Select("organization_id")
	db := r.conn(ctx)
	err = db.Raw("SELECT id FROM (?) AS a ORDER BY id", authn.OrganizationAccounts(db, at)).Scan(&ids).Error
	return ids, err
}

func (r *repository) CountOfOtherAccounts(ctx context.Context, account string) (n int64, err error) {
	err = r.conn(ctx).Model(&model.Subscription{}).Where("customer_id IS NOT NULL AND stripe_account <> ?", account).Count(&n).Error
	return n, err
}

func (r *repository) ListDue(ctx context.Context, account string, now time.Time, most int) (out []model.Subscription, err error) {
	err = r.conn(ctx).Where("next_sync_at <= ? AND customer_id IS NOT NULL AND stripe_account = ?", now.Unix(), account).
		Order("next_sync_at, organization_id").Limit(most).Find(&out).Error
	return out, err
}

// Hold is a hold of a subscription, in seconds: until when it is, and until when
// an earlier one was that nobody has read Stripe since, 0 for none.
type Hold struct{ Until, Unread int64 }

// heldRow is the organization's row, which tx has from then on.
func heldRow(tx *gorm.DB, organizationID int64) (row model.Subscription, there bool, err error) {
	of := tx.Model(&model.Subscription{}).Where("organization_id = ?", organizationID)
	res := of.Session(&gorm.Session{}).UpdateColumn("changing_until", gorm.Expr("changing_until"))
	if res.Error != nil || res.RowsAffected == 0 {
		return row, false, res.Error
	}
	err = of.Session(&gorm.Session{}).First(&row).Error
	return row, err == nil, err
}

// HoldChange holds the organization while it says so: whoever is joining is in
// by then, and counted by the change, or finds that there is one. It counts as
// a reading: one that began before it does not know of it, and would have the
// next one be tomorrow.
func (r *repository) HoldChange(ctx context.Context, organizationID int64, clock func() time.Time, length time.Duration) (h Hold, is bool, err error) {
	err = r.conn(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := authn.HoldPeople(tx, organizationID); err != nil {
			return err
		}
		row, there, err := heldRow(tx, organizationID)
		// The time to get here is not of the hold.
		now := clock()
		if err != nil || !there || row.ChangingUntil > now.Unix() {
			return err
		}
		h, is = Hold{Until: now.Add(length).Unix(), Unread: row.ChangingUntil}, true
		return tx.Model(&model.Subscription{}).Where("organization_id = ?", organizationID).
			UpdateColumns(map[string]any{"changing_until": h.Until, "next_sync_at": min(row.NextSyncAt, h.Until+int64(time.Minute/time.Second)), "readings": row.Readings + 1}).Error
	})
	if authn.LockedOut(err) {
		return Hold{}, false, nil // whoever has it changes something
	}
	if err != nil {
		return Hold{}, false, err
	}
	return h, is, nil
}

// EndHold leaves an earlier hold that nobody has read Stripe since: what came
// of that change is not known for this one having failed.
func (r *repository) EndHold(ctx context.Context, organizationID int64, h Hold) error {
	return r.conn(ctx).Transaction(func(tx *gorm.DB) error {
		row, there, err := heldRow(tx, organizationID)
		if err != nil || !there || row.ChangingUntil != h.Until {
			return err
		}
		if row.SyncedAt != nil && row.SyncedAt.Unix() >= h.Unread {
			h.Unread = 0
		}
		return tx.Model(&model.Subscription{}).Where("organization_id = ?", organizationID).UpdateColumn("changing_until", h.Unread).Error
	})
}

func (r *repository) SaveBritish(ctx context.Context, organizationID int64, british bool) error {
	return r.conn(ctx).Model(&model.Subscription{}).Where("organization_id = ?", organizationID).UpdateColumn("british", british).Error
}

func (r *repository) SaveNextSync(ctx context.Context, s model.Subscription, next time.Time) (bool, error) {
	res := r.conn(ctx).Model(&model.Subscription{}).Where("organization_id = ? AND next_sync_at = ?", s.OrganizationID, s.NextSyncAt).
		UpdateColumn("next_sync_at", next.Unix())
	return res.RowsAffected == 1, res.Error
}
