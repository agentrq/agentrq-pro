// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"errors"
	"time"

	zlog "github.com/rs/zerolog/log"
	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/authz/internal/model"
	"github.com/agentrq/agentrq/backend/addon"
)

// Hooks keep the relations true to the server's objects, in the transaction
// of each change, whether the add-on is on or not. A deleted machine, skill,
// event, workflow, hook or registration has no hook: its relation stays until
// the next CatchUp, naming an id that is never used again.
//
// What the database refuses them, as an operator's trigger might, does not stop
// the change itself, unless it is checked only at the commit: a request or the
// next CatchUp repairs what is left.
var Hooks = addon.Hooks{
	ObjectCreated: func(tx *gorm.DB, o addon.Object) error {
		k, err := kindOf(o.Type)
		if err != nil {
			return nil // of a release after this one, whose add-on knows it
		}
		return unlessRefused(tx, func(tx *gorm.DB) error {
			_, err := relate(tx, k, "o.id = ?", o.ID)
			return err
		})
	},
	WorkspaceDeleted: func(tx *gorm.DB, id int64) error { return unrelate(tx, model.ObjectWorkspace, id) },
	PanoDocDeleted:   func(tx *gorm.DB, id int64) error { return unrelate(tx, model.ObjectPano, id) },
	WorkspaceIDReset: func(tx *gorm.DB, _, oldID, newID int64) error {
		return unlessRefused(tx, func(tx *gorm.DB) error {
			return tx.Model(&model.Relation{}).Where("object_type = ? AND object_id = ?", model.ObjectWorkspace, oldID).UpdateColumn("object_id", newID).Error
		})
	},
	// The sign-in add-on's hook, which runs first, deleted the organization.
	AccountDeleted: func(tx *gorm.DB, _ int64, _ time.Time) error {
		return unlessRefused(tx, func(tx *gorm.DB) error {
			_, err := deleteOfGoneOrganizations(tx)
			return err
		})
	},
}

// unlessRefused runs write in a savepoint of tx, and logs what the database
// refuses: Postgres would take nothing more in tx without one. It passes on
// another transaction's doing, such as a deadlock, which the server tries again.
// It fails when tx itself is lost, as SQLite gives it up for a full disk or a
// trigger's RAISE(ROLLBACK): what is written next would be outside of it, and
// stay. The savepoint is its own: gorm's says nothing when there is no way back
// to it, and is never released, so deleting an account would keep one open for
// each of its docs.
func unlessRefused(tx *gorm.DB, write func(tx *gorm.DB) error) error {
	return tx.Session(&gorm.Session{DisableNestedTransaction: true}).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SAVEPOINT addon_authz").Error; err != nil {
			return err
		}
		if refused := write(tx); refused != nil {
			if writtenMeanwhile(refused) {
				return refused
			}
			if err := tx.Exec("ROLLBACK TO SAVEPOINT addon_authz").Error; err != nil {
				return errors.Join(refused, err)
			}
			zlog.Error().Err(refused).Msg("[authz] the database refused to keep which organization an object belongs to: the change itself is kept, and the next start repairs the rest. Look for a trigger, a rule or a constraint of your own on the table addon_authz_relations")
		}
		return tx.Exec("RELEASE SAVEPOINT addon_authz").Error
	})
}

func unrelate(tx *gorm.DB, t model.ObjectType, id int64) error {
	return unlessRefused(tx, func(tx *gorm.DB) error {
		return tx.Where("object_type = ? AND object_id = ?", t, id).Delete(&model.Relation{}).Error
	})
}
