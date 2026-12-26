// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package repository reads and writes which organization an object belongs to.
package repository

import (
	"context"
	"errors"
	"fmt"
	"math"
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
// is committed by itself: a request about one of its objects waits for it, and
// one that repairs an owner's writes no more of a kind.
var batch = 5000

// aroundFor is how long a start may spend on writes the database refuses, to
// go around them: a few milliseconds each for a constraint, and all of it at
// once when the database is locked.
var aroundFor = 10 * time.Second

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

// kindOf is the kind of an object the server names, as it does to a hook.
func kindOf(t addon.ObjectType) (kind, error) {
	if i := slices.IndexFunc(kinds, func(k kind) bool { return k.of == t }); i >= 0 {
		return kinds[i], nil
	}
	return kind{}, fmt.Errorf("%w: %q", ErrObjectType, t)
}

// kindStored is the kind whose relations are stored as t.
func kindStored(t model.ObjectType) (kind, error) {
	if i := slices.IndexFunc(kinds, func(k kind) bool { return k.stored == t }); i >= 0 {
		return kinds[i], nil
	}
	return kind{}, fmt.Errorf("%w: %d", ErrObjectType, t)
}

type (
	// Repository knows which organization an object belongs to.
	Repository interface {
		// IsMember is whether the person is in the organization the object
		// belongs to; ErrNoRelation when none is known, or one that the
		// object's owner is not in.
		IsMember(ctx context.Context, userID int64, t model.ObjectType, id int64) (bool, error)
		// IsOwners is whether the person is the object's owner, or in the
		// owner's Personal organization: the answer without a relation.
		IsOwners(ctx context.Context, userID int64, t model.ObjectType, id int64) (bool, error)
		// RelateOwners gives every object of the owner of this one that has
		// no organization, or one the owner is not in, theirs, and answers how
		// many it gave one; ErrNoObject when it has no owner.
		RelateOwners(ctx context.Context, t model.ObjectType, id int64) (int64, error)
		// CatchUp gives every object without an organization its owner's, and
		// drops the relations of what is gone and those to an organization the
		// owner is not in. ErrCounts when an object still has none: the first
		// one then changed nothing, and a later one did what it could.
		CatchUp(ctx context.Context) (model.Counts, error)
	}

	repository struct {
		db func(ctx context.Context) *gorm.DB
	}
)

// New is a Repository on the server's database, in the transaction the
// context carries if any.
func New(db func(ctx context.Context) *gorm.DB) Repository { return &repository{db} }

func (r *repository) conn(ctx context.Context) *gorm.DB { return r.db(ctx).WithContext(ctx) }

func (r *repository) IsMember(ctx context.Context, userID int64, t model.ObjectType, id int64) (bool, error) {
	k, err := kindStored(t)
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

func (r *repository) IsOwners(ctx context.Context, userID int64, t model.ObjectType, id int64) (bool, error) {
	k, err := kindStored(t)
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

func (r *repository) RelateOwners(ctx context.Context, t model.ObjectType, id int64) (int64, error) {
	k, err := kindStored(t)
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
	// The object asked about first, as an owner may have more than a batch. Each
	// statement by itself: one the database refuses keeps none of the others back.
	created, err := relate(r.conn(ctx), k, "o.id = ?", id)
	errs := []error{err}
	for _, k := range kinds {
		wrong := unrelateWrong(r.conn(ctx), k, "object_id IN (SELECT id FROM "+k.table+" WHERE user_id = ?)", owner[0])
		n, err := relate(r.conn(ctx), k, "o.user_id = ?", owner[0])
		created += n
		errs = append(errs, wrong.Error, err)
	}
	return created, errors.Join(errs...)
}

func (r *repository) CatchUp(ctx context.Context) (model.Counts, error) {
	var fills int64
	if err := r.conn(ctx).Model(&model.Fill{}).Count(&fills).Error; err != nil {
		return model.Counts{}, fmt.Errorf("%w: %w", ErrFillUnread, err)
	}
	first := fills == 0
	for attempt := 1; ; attempt++ {
		var c model.Counts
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
func (r *repository) fill(ctx context.Context) (model.Counts, error) {
	var c model.Counts
	err := r.conn(ctx).Transaction(func(tx *gorm.DB) error {
		for _, k := range kinds {
			if err := settle(tx, k, nil, &c); err != nil {
				return err
			}
		}
		return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&model.Fill{ID: model.FillID, CreatedAt: time.Now().UTC()}).Error
	})
	return c, err
}

// repair is a later CatchUp: each statement is committed by itself, so nobody
// waits long for it, and what fails for one kind leaves the others.
func (r *repository) repair(ctx context.Context) (model.Counts, error) {
	var c model.Counts
	var errs []error
	around := aroundFor
	for _, k := range kinds {
		errs = append(errs, settle(r.conn(ctx), k, &around, &c))
	}
	return c, errors.Join(errs...)
}

// settle gives the objects of kind k their organization, and adds to c; ErrCounts
// when some still have none. Without around it is part of a whole fill, in one
// transaction. It starts with a write, as a transaction on SQLite that read
// first would fail when another one's write lands in between.
func settle(db *gorm.DB, k kind, around *time.Duration, c *model.Counts) error {
	// A later start goes on past a delete that is refused.
	wrong := unrelateWrong(db, k, "1 = 1")
	if wrong.Error != nil && around == nil {
		return wrong.Error
	}
	c.Deleted += wrong.RowsAffected
	var n model.Counts
	var failed error
	// Again, a few times, when an older release, which writes no relation, made
	// an object before the count.
	for pass := 0; pass < attempts && failed == nil; pass++ {
		var created int64
		created, failed = relateAll(db, k, around)
		c.Created += created
		if failed != nil && around == nil {
			return failed // Postgres answers nothing more in the transaction
		}
		// One statement, which sees one moment: what is made meanwhile is in
		// both of its counts, or in none.
		if err := db.Table(k.table+" AS o").Joins("JOIN (?) AS m ON m.id = o.user_id", authn.Memberships(db)).
			Joins("LEFT JOIN addon_authz_relations AS r ON r.object_type = ? AND r.object_id = o.id", k.stored).
			Joins("LEFT JOIN (?) AS own ON own.organization_id = r.organization_id AND own.user_id = o.user_id", authn.Memberships(db)).
			Select("COUNT(*) AS objects, COUNT(own.id) AS related").Scan(&n).Error; err != nil {
			return errors.Join(wrong.Error, failed, err)
		}
		if n.Objects == n.Related {
			break
		}
	}
	c.Objects += n.Objects
	c.Related += n.Related
	if n.Objects != n.Related {
		return errors.Join(fmt.Errorf("%w: of %d %s, %d have one", ErrCounts, n.Objects, k.table, n.Related), wrong.Error, failed)
	}
	return wrong.Error
}

// relateAll relates every object of kind k that has no relation, once each in
// the order of their ids, a batch at a time, and answers how many. A batch the
// database refuses is halved until the object it refuses is found, which is
// left; the error is the last refusal. It ends at the first without around,
// and else once refusals took that long, which it takes off.
func relateAll(db *gorm.DB, k kind, around *time.Duration) (created int64, refused error) {
	after, size := int64(math.MinInt64), batch
	until := after // where the last batch that was refused at its full size ends
	for {
		var ids []int64
		if err := db.Table(k.table+" AS o").Joins("JOIN (?) AS m ON m.id = o.user_id", authn.Memberships(db)).
			Where("o.id > ? AND NOT EXISTS (SELECT 1 FROM addon_authz_relations AS r WHERE r.object_type = ? AND r.object_id = o.id)", after, k.stored).
			Order("o.id").Limit(size).Pluck("o.id", &ids).Error; err != nil {
			return created, err
		}
		if len(ids) == 0 {
			return created, refused
		}
		last := ids[len(ids)-1]
		began := time.Now()
		n, err := relate(db, k, "o.id > ? AND o.id <= ?", after, last)
		if err != nil {
			refused = err
			if around == nil {
				return created, err
			}
			if *around -= time.Since(began); *around <= 0 {
				return created, err
			}
			until = max(until, last)
			if len(ids) > 1 {
				size = len(ids) / 2
				continue
			}
		}
		created += n
		if after = last; err != nil || last >= until {
			size = batch
		}
	}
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

// unrelateWrong deletes the relations of kind k that where selects and whose
// object is gone, or has an owner who is not in the organization, in tx.
func unrelateWrong(tx *gorm.DB, k kind, where string, args ...any) *gorm.DB {
	return tx.Where("object_type = ? AND NOT EXISTS (SELECT 1 FROM "+k.table+` AS o JOIN (?) AS own ON own.user_id = o.user_id
WHERE o.id = addon_authz_relations.object_id AND own.organization_id = addon_authz_relations.organization_id)`, k.stored, authn.Memberships(tx)).
		Where(where, args...).Delete(&model.Relation{})
}

// deleteOfGoneOrganizations deletes the relations to organizations that are
// not there, in tx, and answers how many.
func deleteOfGoneOrganizations(tx *gorm.DB) (int64, error) {
	// Not NOT IN, which makes Postgres compare each relation with each
	// organization once their ids are more than it hashes in memory.
	res := tx.Where("NOT EXISTS (SELECT 1 FROM (?) AS o WHERE o.id = addon_authz_relations.organization_id)", authn.Organizations(tx)).Delete(&model.Relation{})
	return res.RowsAffected, res.Error
}
