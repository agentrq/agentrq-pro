// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package followup reads who is on the admins' list of organizations without a
// subscription, and reads and writes what is kept about them. What to read and
// write is the controller's to decide.
package followup

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/agentrq/agentrq-pro/authn"
	"github.com/agentrq/agentrq-pro/internal/people"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq/backend/addon"
)

type (
	// Repository reads and writes it.
	Repository interface {
		// Transaction runs steps in one transaction: all that they do through the
		// Repository they get is done, or, after an error, none of it.
		Transaction(ctx context.Context, steps func(Repository) error) error

		// ListRows are the organizations at one of statuses that an admin has
		// decided on, with what was written down about them, but for root's and
		// those of an unknown price; of ids alone if there are any. ListAgents is
		// what the server knows of the agents of each of ids.
		ListRows(ctx context.Context, statuses []model.Status, ids ...int64) ([]model.LeadRow, error)
		ListAgents(ctx context.Context, ids []int64) ([]model.LeadAgents, error)
		// CountStatus is how many organizations are at status, as for ListRows.
		CountStatus(ctx context.Context, status model.Status) (int64, error)
		// PlanName is what the plan id is called, "" for one that is not there.
		PlanName(ctx context.Context, id int16) (string, error)
		// ListNames are what the organizations are called, by id.
		ListNames(ctx context.Context, ids []int64) (map[int64]string, error)
		// ListKept is what was written down about the organizations that the
		// account is the founder's of.
		ListKept(ctx context.Context, accountID int64) ([]model.LeadRow, error)
		// PersonOf is whose account it is, 0 for nobody's, and ListPersons that of
		// each of ids that is an account, by it.
		PersonOf(ctx context.Context, accountID int64) (int64, error)
		ListPersons(ctx context.Context, ids []int64) (map[int64]int64, error)

		// ListFound are the organizations of ids as ListRows has them, whatever they
		// are at. ListFounded are those that the people founded.
		ListFound(ctx context.Context, ids []int64) ([]model.LeadRow, error)
		ListFounded(ctx context.Context, userIDs []int64) ([]model.Founded, error)
		// ListPeopleOf are the ids of the people who have one of emails, and FindPeople
		// those of at most most who have one of texts in their name or address;
		// FindOrganizations are the organizations with one in their name. The emails
		// are folded, the texts in lower case.
		ListPeopleOf(ctx context.Context, emails []string) ([]int64, error)
		FindPeople(ctx context.Context, texts []string, most int) ([]int64, error)
		// ListAddresses is everybody's address, by who it is.
		ListAddresses(ctx context.Context) (map[int64]string, error)
		FindOrganizations(ctx context.Context, texts []string, most int) ([]int64, error)

		// BeginPeople stores a row of everybody who has none. ListPeople are those of
		// userIDs that there are, by user.
		BeginPeople(ctx context.Context, now time.Time) error
		ListPeople(ctx context.Context, userIDs ...int64) (map[int64]model.MailPerson, error)
		// SaveContact writes that somebody wrote to the person at p.ContactedAt, and
		// SaveOn that they turned the emails on again, with what p says of when
		// those were off. Both store the row if there is none.
		SaveContact(ctx context.Context, p model.MailPerson) error
		SaveOn(ctx context.Context, p model.MailPerson) error

		// CreateLead stores a row with nothing in it, unless it is there, and
		// SaveLead writes l over the one of revision l.Revision, and is whether it
		// was still there.
		CreateLead(ctx context.Context, organizationID int64, now time.Time) error
		SaveLead(ctx context.Context, l model.Lead) (bool, error)
		// GetLead is the row of an organization, a new one where there is none.
		GetLead(ctx context.Context, organizationID int64) (model.Lead, error)
		// LastContact is the row by which somebody last wrote to the person, a new
		// one for nobody.
		LastContact(ctx context.Context, userID int64) (model.Lead, error)
		// HoldPerson keeps everyone else who holds the person waiting until the
		// transaction ends.
		HoldPerson(ctx context.Context, userID int64) error
		// DeleteGone deletes what is kept of organizations and people that are not
		// there any more, and ForgetPerson what is of the person.
		DeleteGone(ctx context.Context) error
		ForgetPerson(ctx context.Context, userID int64) error

		// StartAlerts is the row of the alerts, and whether it was made just now.
		StartAlerts(ctx context.Context, now time.Time) (row model.LeadAlert, made bool, err error)
		// ClaimAlert has the next alert go at next, if it was to go at was still,
		// and is whether it was. SaveAlertSeen writes that a server looked.
		ClaimAlert(ctx context.Context, was, next int64) (bool, error)
		SaveAlertSeen(ctx context.Context, now time.Time) error
		ListTold(ctx context.Context) ([]model.LeadTold, error)
		CreateTold(ctx context.Context, rows []model.LeadTold) error
		DeleteTold(ctx context.Context, row model.LeadTold) error

		// GetKey is the sealed key, "" for none yet; CreateKey stores one, unless
		// there is one.
		GetKey(ctx context.Context) (string, error)
		CreateKey(ctx context.Context, sealed string, now time.Time) error
		// ListUnsubscribed are those of hashes that are unsubscribed, by hash: of one
		// page or search, never of everybody. CreateUnsubscribe adds one, and
		// DeleteUnsubscribe takes one away; each is whether that changed anything.
		ListUnsubscribed(ctx context.Context, hashes []string) (map[string]model.Unsubscribe, error)
		CreateUnsubscribe(ctx context.Context, u model.Unsubscribe) (bool, error)
		DeleteUnsubscribe(ctx context.Context, hash string) (bool, error)
	}

	repository struct {
		db func(ctx context.Context) *gorm.DB
	}
)

// batch is how many values one statement names: SQLite takes at most 32766.
const batch = 10000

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
		_, in := In(tx)
		return steps(in)
	})
}

// opened are the last payment pages alone, each as the row itself: SQLite says of
// no expression, such as MAX, that it is a time.
func opened(db *gorm.DB) *gorm.DB {
	return db.Model(&model.Consent{}).Select("organization_id, created_at AS opened_at").
		Where("NOT EXISTS (SELECT 1 FROM addon_stripe_consents AS n WHERE n.organization_id = addon_stripe_consents.organization_id AND (n.created_at > addon_stripe_consents.created_at OR n.created_at = addon_stripe_consents.created_at AND n.checkout_id > addon_stripe_consents.checkout_id))")
}

// listed are the organizations at one of statuses that an admin has decided on.
func listed(db *gorm.DB, statuses ...model.Status) *gorm.DB {
	return db.Table("addon_stripe_subscriptions AS s").
		Joins("JOIN (?) AS f ON f.organization_id = s.organization_id", authn.Founders(db)).
		Where("s.status IN ? AND s.unknown_price = ? AND s.reopened = ? AND f.user_id <> ?", statuses, false, false, addon.RootAccountID).
		Where("s.organization_id IN (?)", authn.Organizations(db))
}

func (r *repository) ListRows(ctx context.Context, statuses []model.Status, ids ...int64) (out []model.LeadRow, err error) {
	db := r.conn(ctx)
	q := listed(db, statuses...).Select(rowColumns+", s.status, s.created_at, s.began_at, s.ended_at, s.paid_until, s.payable_until, s.checkout_plan_id, c.opened_at").
		Joins("LEFT JOIN addon_stripe_leads AS l ON l.organization_id = s.organization_id").
		Joins("LEFT JOIN (?) AS c ON c.organization_id = s.organization_id", opened(db))
	if len(ids) > 0 {
		q = q.Where("s.organization_id IN ?", ids)
	}
	err = q.Order("s.organization_id").Scan(&out).Error
	return out, err
}

// rowColumns are those of what was written down, as the other databases have a
// null where there is no row.
const rowColumns = "f.organization_id, f.user_id, COALESCE(l.note, '') AS note, l.contacted_at, l.done_at, COALESCE(l.contacted_admin_id, 0) AS contacted_admin_id, COALESCE(l.done_admin_id, 0) AS done_admin_id, COALESCE(l.revision, 0) AS revision"

func (r *repository) ListKept(ctx context.Context, accountID int64) (out []model.LeadRow, err error) {
	db := r.conn(ctx)
	err = db.Table("addon_stripe_leads AS l").Select(rowColumns).
		Joins("JOIN (?) AS f ON f.organization_id = l.organization_id", authn.Founders(db)).
		Where("f.id = ?", accountID).Order("f.organization_id").Scan(&out).Error
	return out, err
}

func (r *repository) PersonOf(ctx context.Context, accountID int64) (int64, error) {
	person, _, err := authn.AccountOf(r.conn(ctx), accountID)
	if errors.Is(err, authn.ErrNoMembership) {
		err = nil
	}
	return person, err
}

func (r *repository) ListPersons(ctx context.Context, ids []int64) (map[int64]int64, error) {
	all, err := authn.AccountsOf(r.conn(ctx), ids)
	out := make(map[int64]int64, len(all))
	for _, a := range all {
		if _, known := out[a.ID]; !known {
			out[a.ID] = a.UserID
		}
	}
	return out, err
}

func (r *repository) ListFound(ctx context.Context, ids []int64) (out []model.LeadRow, err error) {
	db := r.conn(ctx)
	err = db.Table("(?) AS f", authn.Founders(db)).Select(rowColumns+", COALESCE(s.status, 0) AS status, s.paid_until").
		Joins("LEFT JOIN addon_stripe_subscriptions AS s ON s.organization_id = f.organization_id").
		Joins("LEFT JOIN addon_stripe_leads AS l ON l.organization_id = f.organization_id").
		Where("f.organization_id IN ? AND f.user_id <> ?", ids, addon.RootAccountID).
		Where("f.organization_id IN (?)", authn.Organizations(db)).
		Order("f.organization_id").Scan(&out).Error
	return out, err
}

func (r *repository) ListFounded(ctx context.Context, userIDs []int64) (out []model.Founded, err error) {
	db := r.conn(ctx)
	err = db.Table("(?) AS f", authn.Founders(db)).Select("f.organization_id, f.user_id").
		Where("f.user_id IN ?", userIDs).Where("f.organization_id IN (?)", authn.Organizations(db)).
		Order("f.organization_id").Scan(&out).Error
	return out, err
}

// everybody are all people, the newest first.
func (r *repository) everybody(ctx context.Context) (out []model.Named, err error) {
	err = authn.People(r.conn(ctx)).Order("id DESC").Scan(&out).Error
	return out, err
}

func (r *repository) ListPeopleOf(ctx context.Context, emails []string) ([]int64, error) {
	return find(emails, -1, func() ([]model.Named, error) { return r.everybody(ctx) },
		func(p model.Named) bool { return slices.Contains(emails, people.FoldEmail(p.Email)) })
}

func (r *repository) ListAddresses(ctx context.Context) (map[int64]string, error) {
	all, err := r.everybody(ctx)
	out := make(map[int64]string, len(all))
	for _, p := range all {
		out[p.ID] = p.Email
	}
	return out, err
}

func (r *repository) FindPeople(ctx context.Context, texts []string, most int) ([]int64, error) {
	return find(texts, most, func() ([]model.Named, error) { return r.everybody(ctx) },
		func(p model.Named) bool { return says(p.Name, texts) || says(p.Email, texts) })
}

func (r *repository) FindOrganizations(ctx context.Context, texts []string, most int) ([]int64, error) {
	return find(texts, most, func() (out []model.Named, err error) {
		err = authn.OrganizationNames(r.conn(ctx)).Order("id DESC").Scan(&out).Error
		return out, err
	}, func(o model.Named) bool { return says(o.Name, texts) })
}

// says is whether one of texts, in lower case, is in s. It is not asked of the
// database: the LOWER of SQLite, and of a Postgres by its locale, leaves the
// letters beyond ASCII.
func says(s string, texts []string) bool {
	s = strings.ToLower(s)
	return slices.ContainsFunc(texts, func(t string) bool { return strings.Contains(s, t) })
}

// find are the ids of those of all that are the ones looked for, at most most; -1
// for every one.
func find(terms []string, most int, all func() ([]model.Named, error), is func(model.Named) bool) (ids []int64, err error) {
	if len(terms) == 0 {
		return nil, nil
	}
	rows, err := all()
	for _, row := range rows {
		if len(ids) == most {
			break
		}
		if is(row) {
			ids = append(ids, row.ID)
		}
	}
	return ids, err
}

func (r *repository) ListAgents(ctx context.Context, ids []int64) ([]model.LeadAgents, error) {
	var out []model.LeadAgents
	db := r.conn(ctx)
	for some := range slices.Chunk(ids, batch) {
		// Asked of each account by itself, which ends at the first row: one that
		// works has very many. The founder's in every organization count: a
		// workspace that moves to another takes its telemetries along.
		accounts := db.Raw("SELECT id, organization_id FROM addon_authn_members WHERE organization_id IN ? UNION ALL SELECT id, organization_id FROM addon_authn_frozen WHERE organization_id IN ?"+
			" UNION ALL SELECT m.id, f.organization_id FROM (?) AS f JOIN addon_authn_members AS m ON m.user_id = f.user_id WHERE f.organization_id IN ?", some, some, authn.Founders(db), some)
		var rows []model.LeadAgents
		err := db.Table("(?) AS a", accounts).
			Select("a.organization_id, MAX(CASE WHEN EXISTS (SELECT 1 FROM telemetries AS t WHERE t.user_id = a.id) THEN 1 ELSE 0 END) = 1 AS counted, MAX(CASE WHEN EXISTS (SELECT 1 FROM telemetries AS t WHERE t.user_id = a.id AND t.action IN ?) THEN 1 ELSE 0 END) = 1 AS connected", model.AgentActions).
			Group("a.organization_id").Order("a.organization_id").Scan(&rows).Error
		if err != nil {
			return nil, err
		}
		out = append(out, rows...)
	}
	return out, nil
}

func (r *repository) CountStatus(ctx context.Context, status model.Status) (n int64, err error) {
	err = listed(r.conn(ctx), status).Count(&n).Error
	return n, err
}

func (r *repository) PlanName(ctx context.Context, id int16) (name string, err error) {
	err = r.conn(ctx).Model(&model.Plan{}).Where("id = ?", id).Select("name").Scan(&name).Error
	return name, err
}

func (r *repository) ListNames(ctx context.Context, ids []int64) (map[int64]string, error) {
	out := map[int64]string{}
	for some := range slices.Chunk(ids, batch) {
		var rows []struct {
			ID   int64
			Name string
		}
		if err := authn.OrganizationNames(r.conn(ctx)).Where("id IN ?", some).Scan(&rows).Error; err != nil {
			return nil, err
		}
		for _, o := range rows {
			out[o.ID] = o.Name
		}
	}
	return out, nil
}

func (r *repository) CreateLead(ctx context.Context, organizationID int64, now time.Time) error {
	return r.conn(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&model.Lead{OrganizationID: organizationID, CreatedAt: now, UpdatedAt: now}).Error
}

func (r *repository) SaveLead(ctx context.Context, l model.Lead) (bool, error) {
	res := r.conn(ctx).Model(&model.Lead{}).Where("organization_id = ? AND revision = ?", l.OrganizationID, l.Revision).UpdateColumns(map[string]any{
		"updated_at": l.UpdatedAt, "note": l.Note, "contacted_at": l.ContactedAt, "contacted_user_id": l.ContactedUserID, "contacted_admin_id": l.ContactedAdminID,
		"done_at": l.DoneAt, "done_admin_id": l.DoneAdminID, "revision": l.Revision + 1,
	})
	return res.RowsAffected == 1, res.Error
}

func (r *repository) GetLead(ctx context.Context, organizationID int64) (model.Lead, error) {
	return first(r.conn(ctx).Where("organization_id = ?", organizationID))
}

func (r *repository) LastContact(ctx context.Context, userID int64) (model.Lead, error) {
	return first(r.conn(ctx).Where("contacted_user_id = ? AND contacted_at IS NOT NULL", userID).Order("contacted_at DESC, organization_id"))
}

// first is the first row of q, a new one where there is none.
func first(q *gorm.DB) (model.Lead, error) {
	var rows []model.Lead
	if err := q.Limit(1).Find(&rows).Error; err != nil || len(rows) == 0 {
		return model.Lead{}, err
	}
	return rows[0], nil
}

func (r *repository) HoldPerson(ctx context.Context, userID int64) error {
	return authn.HoldPerson(r.conn(ctx), userID)
}

func (r *repository) DeleteGone(ctx context.Context) error {
	db := r.conn(ctx)
	return errors.Join(
		db.Where("organization_id NOT IN (?)", authn.Organizations(db)).Delete(&model.Lead{}).Error,
		db.Where("organization_id NOT IN (?)", authn.Organizations(db)).Delete(&model.LeadTold{}).Error,
		db.Where("user_id NOT IN (?)", authn.People(db).Select("id")).Delete(&model.MailPerson{}).Error,
	)
}

func (r *repository) ForgetPerson(ctx context.Context, userID int64) error {
	return errors.Join(
		r.conn(ctx).Model(&model.Lead{}).Where("contacted_user_id = ?", userID).
			UpdateColumns(map[string]any{"contacted_user_id": 0, "contacted_at": nil, "contacted_admin_id": 0, "revision": gorm.Expr("revision + 1")}).Error,
		r.conn(ctx).Where("user_id = ?", userID).Delete(&model.MailPerson{}).Error,
	)
}

func (r *repository) BeginPeople(ctx context.Context, now time.Time) error {
	db := r.conn(ctx)
	var ids []int64
	err := authn.People(db).Where("id NOT IN (?)", db.Model(&model.MailPerson{}).Select("user_id")).Order("id").Pluck("id", &ids).Error
	if err != nil || len(ids) == 0 {
		return err
	}
	rows := make([]model.MailPerson, len(ids))
	for i, id := range ids {
		rows[i] = model.MailPerson{UserID: id, CreatedAt: now}
	}
	return db.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(rows, 1000).Error
}

func (r *repository) ListPeople(ctx context.Context, userIDs ...int64) (map[int64]model.MailPerson, error) {
	var rows []model.MailPerson
	err := r.conn(ctx).Where("user_id IN ?", userIDs).Find(&rows).Error
	out := make(map[int64]model.MailPerson, len(rows))
	for _, p := range rows {
		out[p.UserID] = p
	}
	return out, err
}

func (r *repository) SaveContact(ctx context.Context, p model.MailPerson) error {
	return r.savePerson(ctx, p, "contacted_at", "contacted_admin_id")
}

func (r *repository) SaveOn(ctx context.Context, p model.MailPerson) error {
	return r.savePerson(ctx, p, "on_at", "off_at", "off_how")
}

// savePerson writes columns of p alone over the row that is there.
func (r *repository) savePerson(ctx context.Context, p model.MailPerson, columns ...string) error {
	return r.conn(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "user_id"}}, DoUpdates: clause.AssignmentColumns(columns)}).Create(&p).Error
}

func (r *repository) StartAlerts(ctx context.Context, now time.Time) (row model.LeadAlert, made bool, err error) {
	res := r.conn(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&model.LeadAlert{ID: model.LeadAlertID, CreatedAt: now, NextAt: now.Unix(), SeenAt: now.Unix()})
	if res.Error != nil {
		return row, false, res.Error
	}
	err = r.conn(ctx).Where("id = ?", model.LeadAlertID).Take(&row).Error
	return row, res.RowsAffected > 0, err
}

func (r *repository) ClaimAlert(ctx context.Context, was, next int64) (bool, error) {
	res := r.conn(ctx).Model(&model.LeadAlert{}).Where("id = ? AND next_at = ?", model.LeadAlertID, was).UpdateColumn("next_at", next)
	return res.RowsAffected == 1, res.Error
}

func (r *repository) SaveAlertSeen(ctx context.Context, now time.Time) error {
	return r.conn(ctx).Model(&model.LeadAlert{}).Where("id = ?", model.LeadAlertID).UpdateColumn("seen_at", now.Unix()).Error
}

func (r *repository) ListTold(ctx context.Context) (out []model.LeadTold, err error) {
	err = r.conn(ctx).Order("organization_id, reason").Find(&out).Error
	return out, err
}

func (r *repository) CreateTold(ctx context.Context, rows []model.LeadTold) error {
	return r.conn(ctx).Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(rows, 1000).Error
}

func (r *repository) DeleteTold(ctx context.Context, row model.LeadTold) error {
	return r.conn(ctx).Where("organization_id = ? AND reason = ?", row.OrganizationID, row.Reason).Delete(&model.LeadTold{}).Error
}

func (r *repository) GetKey(ctx context.Context) (sealed string, err error) {
	err = r.conn(ctx).Model(&model.MailKey{}).Where("id = ?", model.MailKeyID).Select("secret").Scan(&sealed).Error
	return sealed, err
}

func (r *repository) CreateKey(ctx context.Context, sealed string, now time.Time) error {
	return r.conn(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&model.MailKey{ID: model.MailKeyID, CreatedAt: now, Secret: sealed}).Error
}

func (r *repository) ListUnsubscribed(ctx context.Context, hashes []string) (map[string]model.Unsubscribe, error) {
	var rows []model.Unsubscribe
	err := r.conn(ctx).Where("hash IN ?", hashes).Find(&rows).Error
	out := make(map[string]model.Unsubscribe, len(rows))
	for _, u := range rows {
		out[u.Hash] = u
	}
	return out, err
}

func (r *repository) CreateUnsubscribe(ctx context.Context, u model.Unsubscribe) (bool, error) {
	res := r.conn(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&u)
	return res.RowsAffected > 0, res.Error
}

func (r *repository) DeleteUnsubscribe(ctx context.Context, hash string) (bool, error) {
	res := r.conn(ctx).Where("hash = ?", hash).Delete(&model.Unsubscribe{})
	return res.RowsAffected > 0, res.Error
}
