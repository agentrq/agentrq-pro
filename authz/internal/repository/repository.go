// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package repository reads and writes which organization an object belongs to,
// in small steps. What to read and write is the controller's to decide.
package repository

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/agentrq/agentrq-pro/authn"
	"github.com/agentrq/agentrq-pro/authz/internal/model"
)

type (
	// Repository reads and writes the relations of objects to organizations,
	// and reads the server's objects. A relation counts only while the object's
	// owner is in its organization: any other is stray. A type it does not
	// know is ErrObjectType.
	Repository interface {
		// Transaction runs steps in one transaction: all that they do through
		// the Repository they get is done, or, after an error, none of it. In a
		// transaction of the server's, which Within is on, they are part of it,
		// with no point of their own to go back to: Savepoint makes one.
		Transaction(ctx context.Context, steps func(Repository) error) error
		// Savepoint marks where the transaction is, RollbackToSavepoint goes
		// back there, and ReleaseSavepoint forgets the mark.
		Savepoint(ctx context.Context) error
		RollbackToSavepoint(ctx context.Context) error
		ReleaseSavepoint(ctx context.Context) error

		// IsAdmin is whether userID is an admin of the organization.
		IsAdmin(ctx context.Context, userID, organizationID int64) (bool, error)

		// GetMembership is whether the object, in the organization of the
		// relation that counts for it, is of accountID, an account of the
		// person's; ErrNotFound for no such relation.
		GetMembership(ctx context.Context, userID, accountID int64, t model.ObjectType, id int64) (bool, error)
		// CountOwned is how many objects of type t with that id are of
		// accountID, an account of the person's.
		CountOwned(ctx context.Context, userID, accountID int64, t model.ObjectType, id int64) (int64, error)
		// GetOwner is who the object is of; ErrNotFound for one that is not
		// there, or is nobody's.
		GetOwner(ctx context.Context, t model.ObjectType, id int64) (int64, error)
		// CountNobodys is how many objects of type t with that id are
		// nobody's, as a built-in hook is.
		CountNobodys(ctx context.Context, t model.ObjectType, id int64) (int64, error)
		// CountSessions is how many sessions that name the workspace are of
		// accountID, an account of the person's.
		CountSessions(ctx context.Context, userID, accountID, workspaceID int64) (int64, error)
		// CountObjects are the objects of type t whose owner has a Personal
		// organization, and those of them with a relation that counts.
		CountObjects(ctx context.Context, t model.ObjectType) (model.Counts, error)
		// ListUnrelated are the ids, after the id after on and up to most, of
		// those objects that have no relation.
		ListUnrelated(ctx context.Context, t model.ObjectType, after int64, most int) ([]int64, error)
		// CountFills is how many times the first fill was completed: 0 or 1.
		CountFills(ctx context.Context) (int64, error)

		// CreateFill stores that the first fill is complete, unless that is
		// stored.
		CreateFill(ctx context.Context, f model.Fill) error
		// CreateRelation, CreateRelationsOfOwner and CreateRelationsBetween
		// give objects with no relation their owner's Personal organization,
		// up to most, and are how many: the object id, every object of owner,
		// and those whose ids are over after and no greater than last. One
		// whose owner has none, as before the sign-in add-on was ever on, is
		// left.
		CreateRelation(ctx context.Context, t model.ObjectType, id int64, most int) (int64, error)
		CreateRelationsOfOwner(ctx context.Context, t model.ObjectType, owner int64, most int) (int64, error)
		CreateRelationsBetween(ctx context.Context, t model.ObjectType, after, last int64, most int) (int64, error)

		// DeleteStrayRelations deletes the relations of type t whose object is
		// gone, or has an owner who is not in the organization, and
		// DeleteStrayRelationsOfOwner those of owner's objects alone. Each is
		// how many.
		DeleteStrayRelations(ctx context.Context, t model.ObjectType) (int64, error)
		DeleteStrayRelationsOfOwner(ctx context.Context, t model.ObjectType, owner int64) (int64, error)
		// DeleteRelationsWithoutOrganization deletes the relations to
		// organizations that are not there, and is how many.
		DeleteRelationsWithoutOrganization(ctx context.Context) (int64, error)
		DeleteRelation(ctx context.Context, t model.ObjectType, id int64) error
		// SaveRelationObject moves the relation of the object oldID to newID.
		SaveRelationObject(ctx context.Context, t model.ObjectType, oldID, newID int64) error
	}

	repository struct {
		db func(ctx context.Context) *gorm.DB
		// joins has Transaction be part of one that runs already.
		joins bool
	}
)

// New is a Repository on the server's database, in the transaction the
// context carries if any.
func New(db func(ctx context.Context) *gorm.DB) Repository { return &repository{db: db} }

// Within is a Repository in tx, a transaction of the server's: for what the
// server calls in it.
func Within(tx *gorm.DB) Repository {
	return &repository{db: func(context.Context) *gorm.DB { return tx }, joins: true}
}

// ContextOf is the context a transaction of the server's runs in, which what
// the server calls in it goes on in: the root may not read a *gorm.DB itself.
func ContextOf(tx *gorm.DB) context.Context { return tx.Statement.Context }

func (r *repository) conn(ctx context.Context) *gorm.DB { return r.db(ctx).WithContext(ctx) }

// Transaction leaves the savepoints of the server's transactions to Savepoint:
// gorm's own says nothing when there is no way back to it, and is never
// released, so deleting an account would keep one open for each of its docs.
func (r *repository) Transaction(ctx context.Context, steps func(Repository) error) error {
	db := r.conn(ctx)
	if r.joins {
		db = db.Session(&gorm.Session{DisableNestedTransaction: true})
	}
	return db.Transaction(func(tx *gorm.DB) error {
		return steps(Within(tx))
	})
}

// savepoint is the one point a transaction of this add-on's marks.
const savepoint = "addon_authz"

func (r *repository) Savepoint(ctx context.Context) error {
	return r.conn(ctx).Exec("SAVEPOINT " + savepoint).Error
}

func (r *repository) RollbackToSavepoint(ctx context.Context) error {
	return r.conn(ctx).Exec("ROLLBACK TO SAVEPOINT " + savepoint).Error
}

func (r *repository) ReleaseSavepoint(ctx context.Context) error {
	return r.conn(ctx).Exec("RELEASE SAVEPOINT " + savepoint).Error
}

// table is the server's table of type t.
func table(t model.ObjectType) (string, error) {
	if name := t.Table(); name != "" {
		return name, nil
	}
	return "", fmt.Errorf("%w: %d", ErrObjectType, t)
}

// IsAdmin is whether userID is an admin of the organization.
func (r *repository) IsAdmin(ctx context.Context, userID, organizationID int64) (bool, error) {
	db := r.conn(ctx)
	var n int64
	err := db.Table("(?) AS a", authn.Admins(db)).Where("a.organization_id = ? AND a.user_id = ?", organizationID, userID).Count(&n).Error
	return n > 0, err
}

// GetMembership is whether the object is userID's on accountID: of that
// account, which is theirs, in the organization its relation names. ErrNotFound when it has no relation
// that counts.
func (r *repository) GetMembership(ctx context.Context, userID, accountID int64, t model.ObjectType, id int64) (bool, error) {
	name, err := table(t)
	if err != nil {
		return false, err
	}
	db := r.conn(ctx)
	var theirs []bool
	err = db.Table("addon_authz_relations AS r").
		Joins("JOIN "+name+" AS o ON o.id = r.object_id").
		Joins("JOIN (?) AS own ON own.organization_id = r.organization_id AND own.id = o.user_id", authn.Memberships(db)).
		Where("r.object_type = ? AND r.object_id = ?", t, id).Select("own.user_id = ? AND o.user_id = ?", userID, accountID).Scan(&theirs).Error
	if err != nil {
		return false, err
	}
	if len(theirs) == 0 {
		return false, ErrNotFound
	}
	return theirs[0], nil
}

func (r *repository) CountOwned(ctx context.Context, userID, accountID int64, t model.ObjectType, id int64) (n int64, err error) {
	name, err := table(t)
	if err != nil {
		return 0, err
	}
	err = theirs(r.conn(ctx), name, userID, accountID).Where("o.id = ?", id).Count(&n).Error
	return n, err
}

// theirs are the rows of table as o that are of accountID, when that is an
// account of the person's: their own, or one they have in an organization.
func theirs(db *gorm.DB, table string, userID, accountID int64) *gorm.DB {
	return db.Table(table+" AS o").
		Joins("LEFT JOIN (?) AS own ON own.id = o.user_id", authn.Memberships(db)).
		Where("o.user_id = ? AND (o.user_id = ? OR own.user_id = ?)", accountID, userID, userID)
}

func (r *repository) GetOwner(ctx context.Context, t model.ObjectType, id int64) (int64, error) {
	name, err := table(t)
	if err != nil {
		return 0, err
	}
	var owner []int64
	if err := r.conn(ctx).Table(name).Where("id = ? AND user_id <> 0", id).Pluck("user_id", &owner).Error; err != nil {
		return 0, err
	}
	if len(owner) == 0 {
		return 0, ErrNotFound
	}
	return owner[0], nil
}

func (r *repository) CountNobodys(ctx context.Context, t model.ObjectType, id int64) (n int64, err error) {
	name, err := table(t)
	if err != nil {
		return 0, err
	}
	err = r.conn(ctx).Table(name).Where("id = ? AND user_id = 0", id).Count(&n).Error
	return n, err
}

func (r *repository) CountSessions(ctx context.Context, userID, accountID, workspaceID int64) (n int64, err error) {
	db := r.conn(ctx)
	err = theirs(db, "sessions", userID, accountID).Where("o.workspace_id = ?", workspaceID).Count(&n).Error
	return n, err
}

// CountObjects is one statement, which sees one moment: what is made meanwhile
// is in both of its counts, or in none.
func (r *repository) CountObjects(ctx context.Context, t model.ObjectType) (n model.Counts, err error) {
	name, err := table(t)
	if err != nil {
		return n, err
	}
	db := r.conn(ctx)
	err = db.Table(name+" AS o").Joins("JOIN (?) AS m ON m.id = o.user_id", authn.Memberships(db)).
		Joins("LEFT JOIN addon_authz_relations AS r ON r.object_type = ? AND r.object_id = o.id", t).
		Joins("LEFT JOIN (?) AS own ON own.organization_id = r.organization_id AND own.id = o.user_id", authn.Memberships(db)).
		Select("COUNT(*) AS objects, COUNT(own.id) AS related").Scan(&n).Error
	return n, err
}

func (r *repository) ListUnrelated(ctx context.Context, t model.ObjectType, after int64, most int) (ids []int64, err error) {
	name, err := table(t)
	if err != nil {
		return nil, err
	}
	db := r.conn(ctx)
	err = db.Table(name+" AS o").Joins("JOIN (?) AS m ON m.id = o.user_id", authn.Memberships(db)).
		Where("o.id > ? AND NOT EXISTS (SELECT 1 FROM addon_authz_relations AS r WHERE r.object_type = ? AND r.object_id = o.id)", after, t).
		Order("o.id").Limit(most).Pluck("o.id", &ids).Error
	return ids, err
}

func (r *repository) CountFills(ctx context.Context) (n int64, err error) {
	err = r.conn(ctx).Model(&model.Fill{}).Count(&n).Error
	return n, err
}

func (r *repository) CreateFill(ctx context.Context, f model.Fill) error {
	return r.conn(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&f).Error
}

// create relates the objects of type t, o, that where selects.
func (r *repository) create(ctx context.Context, t model.ObjectType, most int, where string, args ...any) (int64, error) {
	name, err := table(t)
	if err != nil {
		return 0, err
	}
	db := r.conn(ctx)
	values := append([]any{time.Now().UTC(), t, authn.Memberships(db), t}, args...)
	res := db.Exec(`INSERT INTO addon_authz_relations (created_at, organization_id, object_type, object_id)
SELECT ?, m.organization_id, ?, o.id FROM `+name+` AS o JOIN (?) AS m ON m.id = o.user_id
WHERE NOT EXISTS (SELECT 1 FROM addon_authz_relations AS r WHERE r.object_type = ? AND r.object_id = o.id) AND `+where+`
ORDER BY o.id LIMIT ? ON CONFLICT DO NOTHING`, append(values, most)...)
	return res.RowsAffected, res.Error
}

func (r *repository) CreateRelation(ctx context.Context, t model.ObjectType, id int64, most int) (int64, error) {
	return r.create(ctx, t, most, "o.id = ?", id)
}

func (r *repository) CreateRelationsOfOwner(ctx context.Context, t model.ObjectType, owner int64, most int) (int64, error) {
	return r.create(ctx, t, most, "o.user_id = ?", owner)
}

func (r *repository) CreateRelationsBetween(ctx context.Context, t model.ObjectType, after, last int64, most int) (int64, error) {
	return r.create(ctx, t, most, "o.id > ? AND o.id <= ?", after, last)
}

// deleteStray deletes the stray relations of type t that where selects, given
// the table's name.
func (r *repository) deleteStray(ctx context.Context, t model.ObjectType, where func(table string) (string, []any)) (int64, error) {
	name, err := table(t)
	if err != nil {
		return 0, err
	}
	db := r.conn(ctx)
	and, args := where(name)
	res := db.Where("object_type = ? AND NOT EXISTS (SELECT 1 FROM "+name+` AS o JOIN (?) AS own ON own.id = o.user_id
WHERE o.id = addon_authz_relations.object_id AND own.organization_id = addon_authz_relations.organization_id)`, t, authn.Memberships(db)).
		Where(and, args...).Delete(&model.Relation{})
	return res.RowsAffected, res.Error
}

func (r *repository) DeleteStrayRelations(ctx context.Context, t model.ObjectType) (int64, error) {
	return r.deleteStray(ctx, t, func(string) (string, []any) { return "1 = 1", nil })
}

func (r *repository) DeleteStrayRelationsOfOwner(ctx context.Context, t model.ObjectType, owner int64) (int64, error) {
	return r.deleteStray(ctx, t, func(name string) (string, []any) {
		return "object_id IN (SELECT id FROM " + name + " WHERE user_id = ?)", []any{owner}
	})
}

func (r *repository) DeleteRelationsWithoutOrganization(ctx context.Context) (int64, error) {
	db := r.conn(ctx)
	// Not NOT IN, which makes Postgres compare each relation with each
	// organization once their ids are more than it hashes in memory.
	res := db.Where("NOT EXISTS (SELECT 1 FROM (?) AS o WHERE o.id = addon_authz_relations.organization_id)", authn.Organizations(db)).Delete(&model.Relation{})
	return res.RowsAffected, res.Error
}

func (r *repository) DeleteRelation(ctx context.Context, t model.ObjectType, id int64) error {
	return r.conn(ctx).Where("object_type = ? AND object_id = ?", t, id).Delete(&model.Relation{}).Error
}

func (r *repository) SaveRelationObject(ctx context.Context, t model.ObjectType, oldID, newID int64) error {
	return r.conn(ctx).Model(&model.Relation{}).Where("object_type = ? AND object_id = ?", t, oldID).UpdateColumn("object_id", newID).Error
}
