// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package repository reads and writes which organization an object belongs to.
package repository

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/agentrq/agentrq-pro/authn"
	"github.com/agentrq/agentrq-pro/authz/internal/model"
	"github.com/agentrq/agentrq/backend/addon"
)

// attempts is how many times CatchUp tries again when another instance writes
// meanwhile.
const attempts = 5

// batch is how many relations one statement writes. After the first fill each
// is committed by itself: a request about one of its objects waits for it.
var batch = 5000

// kind is a type of object: how its relations are stored, and the server's
// table its rows are in, each with its owner in user_id.
type kind struct {
	of     addon.ObjectType
	stored model.ObjectType
	table  string
}

// kinds are every type there is. A test fails on one of the server's left out.
var kinds = []kind{
	{addon.ObjectWorkspace, model.ObjectWorkspace, "workspaces"},
	{addon.ObjectMachine, model.ObjectMachine, "machines"},
	{addon.ObjectPano, model.ObjectPano, "pano_docs"},
	// A skill of before they were the account's, too: the server moves it
	// there under the id it has.
	{addon.ObjectSkill, model.ObjectSkill, "skills"},
	{addon.ObjectEvent, model.ObjectEvent, "events"},
	{addon.ObjectWorkflow, model.ObjectWorkflow, "workflows"},
	{addon.ObjectHook, model.ObjectHook, "hooks"},
	{addon.ObjectHookRegistration, model.ObjectHookRegistration, "hook_registrations"},
}

func kindOf(t addon.ObjectType) (kind, error) {
	if i := slices.IndexFunc(kinds, func(k kind) bool { return k.of == t }); i >= 0 {
		return kinds[i], nil
	}
	return kind{}, fmt.Errorf("%w: %q", ErrObjectType, t)
}

type (
	// Repository knows which organization an object belongs to.
	Repository interface {
		// IsMember is whether the person is in the organization the object
		// belongs to; ErrNoRelation when none is known, or one that the
		// object's owner is not in.
		IsMember(ctx context.Context, userID int64, t addon.ObjectType, id int64) (bool, error)
		// IsOwners is whether the person is the object's owner, or in the
		// owner's Personal organization: the answer without a relation.
		IsOwners(ctx context.Context, userID int64, t addon.ObjectType, id int64) (bool, error)
		// RelateOwners gives every object of the owner of this one that has
		// no organization theirs, and answers how many it gave one;
		// ErrNoObject when it has no owner.
		RelateOwners(ctx context.Context, t addon.ObjectType, id int64) (int64, error)
		// CatchUp gives every object without an organization its owner's, and
		// drops the relations of what is gone and those to an organization the
		// owner is not in. ErrCounts when an object still has none: the first
		// one then changed nothing, and a later one did what it could.
		CatchUp(ctx context.Context) (Counts, error)
	}

	// Counts are what CatchUp compared, and the relations it Created and
	// Deleted.
	Counts struct {
		Objects, Related, Created, Deleted int64
		// First is whether no CatchUp was ever completed before this one.
		First bool
	}

	repository struct {
		db func(ctx context.Context) *gorm.DB
	}
)

// New is a Repository on the server's database, in the transaction the
// context carries if any.
func New(db func(ctx context.Context) *gorm.DB) Repository { return &repository{db} }

func (r *repository) conn(ctx context.Context) *gorm.DB { return r.db(ctx).WithContext(ctx) }

func (r *repository) IsMember(ctx context.Context, userID int64, t addon.ObjectType, id int64) (bool, error) {
	k, err := kindOf(t)
	if err != nil {
		return false, err
	}
	db := r.conn(ctx)
	var member []bool
	err = db.Table("addon_authz_relations AS r").
		Joins("JOIN "+k.table+" AS o ON o.id = r.object_id").
		Joins("JOIN (?) AS own ON own.organization_id = r.organization_id AND own.user_id = o.user_id", authn.Memberships(db)).
		Joins("LEFT JOIN (?) AS m ON m.organization_id = r.organization_id AND m.user_id = ?", authn.Memberships(db), userID).
		Where("r.object_type = ? AND r.object_id = ?", k.stored, id).Pluck("m.id IS NOT NULL", &member).Error
	if err != nil {
		return false, err
	}
	if len(member) == 0 {
		return false, ErrNoRelation
	}
	return member[0], nil
}

func (r *repository) IsOwners(ctx context.Context, userID int64, t addon.ObjectType, id int64) (bool, error) {
	k, err := kindOf(t)
	if err != nil {
		return false, err
	}
	db := r.conn(ctx)
	var n int64
	err = db.Table(k.table+" AS o").
		Joins("LEFT JOIN (?) AS own ON own.id = o.user_id", authn.Memberships(db)).
		Joins("LEFT JOIN (?) AS m ON m.organization_id = own.organization_id AND m.user_id = ?", authn.Memberships(db), userID).
		Where("o.id = ? AND (o.user_id = ? OR m.id IS NOT NULL)", id, userID).Count(&n).Error
	return n > 0, err
}

func (r *repository) RelateOwners(ctx context.Context, t addon.ObjectType, id int64) (int64, error) {
	k, err := kindOf(t)
	if err != nil {
		return 0, err
	}
	var owner []int64
	if err := r.conn(ctx).Table(k.table).Where("id = ? AND user_id <> 0", id).Pluck("user_id", &owner).Error; err != nil {
		return 0, err
	}
	if len(owner) == 0 {
		return 0, ErrNoObject
	}
	var created int64
	err = r.conn(ctx).Transaction(func(tx *gorm.DB) error {
		for _, k := range kinds {
			n, err := relate(tx, k, "o.user_id = ?", owner[0])
			if err != nil {
				return err
			}
			created += n
		}
		return nil
	})
	return created, err
}

func (r *repository) CatchUp(ctx context.Context) (Counts, error) {
	var fills int64
	if err := r.conn(ctx).Model(&model.Fill{}).Count(&fills).Error; err != nil {
		return Counts{First: true}, err
	}
	first := fills == 0
	for attempt := 1; ; attempt++ {
		var c Counts
		var err error
		if first {
			c, err = r.fill(ctx)
		} else {
			c, err = r.repair(ctx)
		}
		c.First = first
		if err == nil || attempt == attempts || !writtenMeanwhile(err) {
			return c, err
		}
	}
}

// fill is the first CatchUp: all of it, with the row that says so, or nothing.
func (r *repository) fill(ctx context.Context) (Counts, error) {
	var c Counts
	err := r.conn(ctx).Transaction(func(tx *gorm.DB) error {
		for _, k := range kinds {
			if err := settle(tx, k, &c); err != nil {
				return err
			}
		}
		return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&model.Fill{ID: model.FillID, CreatedAt: time.Now().UTC()}).Error
	})
	return c, err
}

// repair is a later CatchUp: each statement is committed by itself, so nobody
// waits long for it, and what fails for one kind leaves the others.
func (r *repository) repair(ctx context.Context) (Counts, error) {
	var c Counts
	var errs []error
	for _, k := range kinds {
		errs = append(errs, settle(r.conn(ctx), k, &c))
	}
	return c, errors.Join(errs...)
}

// settle gives the objects of kind k their organization, and adds to c; ErrCounts
// when some still have none. It starts with a write, as a transaction on SQLite
// that read first would fail when another one's write lands in between.
func settle(db *gorm.DB, k kind, c *Counts) error {
	wrong := db.Where("object_type = ? AND NOT EXISTS (SELECT 1 FROM "+k.table+` AS o JOIN (?) AS own ON own.user_id = o.user_id
WHERE o.id = addon_authz_relations.object_id AND own.organization_id = addon_authz_relations.organization_id)`, k.stored, authn.Memberships(db)).Delete(&model.Relation{})
	if wrong.Error != nil {
		return wrong.Error
	}
	c.Deleted += wrong.RowsAffected
	// Until all have one, or some batches in a row give none: an older release,
	// which writes no relation, may make an object before each count.
	var n Counts
	for idle := 0; idle < attempts; idle++ {
		created, err := relate(db, k, "1 = 1")
		if err != nil {
			return err
		}
		c.Created += created
		before := n.Related
		// One statement, which sees one moment: what is made meanwhile is in
		// both of its counts, or in none.
		if err := db.Table(k.table+" AS o").Joins("JOIN (?) AS m ON m.id = o.user_id", authn.Memberships(db)).
			Joins("LEFT JOIN addon_authz_relations AS r ON r.object_type = ? AND r.object_id = o.id", k.stored).
			Joins("LEFT JOIN (?) AS own ON own.organization_id = r.organization_id AND own.user_id = o.user_id", authn.Memberships(db)).
			Select("COUNT(*) AS objects, COUNT(own.id) AS related").Scan(&n).Error; err != nil {
			return err
		}
		if n.Objects == n.Related {
			break
		}
		if n.Related > before {
			idle = -1
		}
	}
	c.Objects += n.Objects
	c.Related += n.Related
	if n.Objects != n.Related {
		return fmt.Errorf("%w: of %d %s, %d have one", ErrCounts, n.Objects, k.table, n.Related)
	}
	return nil
}

// writtenMeanwhile is whether err is another transaction's doing, which a new
// one gets past.
func writtenMeanwhile(err error) bool {
	var pg interface{ SQLState() string }
	return errors.As(err, &pg) && (pg.SQLState() == "40001" || pg.SQLState() == "40P01") // serialization failure, deadlock
}

// relate gives the objects of kind k, o, that where selects and that have no
// organization their owner's Personal one, in tx, a batch at most, and answers
// how many. One whose owner has none, as before the sign-in add-on was ever on,
// is left.
func relate(tx *gorm.DB, k kind, where string, args ...any) (int64, error) {
	values := append([]any{time.Now().UTC(), k.stored, authn.Memberships(tx), k.stored}, args...)
	res := tx.Exec(`INSERT INTO addon_authz_relations (created_at, organization_id, object_type, object_id)
SELECT ?, m.organization_id, ?, o.id FROM `+k.table+` AS o JOIN (?) AS m ON m.id = o.user_id
WHERE NOT EXISTS (SELECT 1 FROM addon_authz_relations AS r WHERE r.object_type = ? AND r.object_id = o.id) AND `+where+`
ORDER BY o.id LIMIT ? ON CONFLICT DO NOTHING`, append(values, batch)...)
	return res.RowsAffected, res.Error
}

// deleteOfGoneOrganizations deletes the relations to organizations that are
// not there, in tx, and answers how many.
func deleteOfGoneOrganizations(tx *gorm.DB) (int64, error) {
	res := tx.Where("organization_id NOT IN (?)", authn.Organizations(tx)).Delete(&model.Relation{})
	return res.RowsAffected, res.Error
}
