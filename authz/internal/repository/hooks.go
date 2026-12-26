// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/authz/internal/model"
	"github.com/agentrq/agentrq/backend/addon"
)

// Hooks keep the relations true to the server's objects, in the transaction
// of each change, whether the add-on is on or not. A deleted machine, skill,
// event, workflow, hook or registration has no hook: its relation stays until
// the next CatchUp, naming an id that is never used again.
var Hooks = addon.Hooks{
	ObjectCreated: func(tx *gorm.DB, o addon.Object) error {
		k, err := kindOf(o.Type)
		if err != nil {
			return nil // of a release after this one, whose add-on knows it
		}
		_, err = relate(tx, k, "o.id = ?", o.ID)
		return err
	},
	WorkspaceDeleted: func(tx *gorm.DB, id int64) error { return unrelate(tx, model.ObjectWorkspace, id) },
	PanoDocDeleted:   func(tx *gorm.DB, id int64) error { return unrelate(tx, model.ObjectPano, id) },
	WorkspaceIDReset: func(tx *gorm.DB, _, oldID, newID int64) error {
		return tx.Model(&model.Relation{}).Where("object_type = ? AND object_id = ?", model.ObjectWorkspace, oldID).UpdateColumn("object_id", newID).Error
	},
	// The sign-in add-on's hook, which runs first, deleted the organization.
	AccountDeleted: func(tx *gorm.DB, _ int64, _ time.Time) error {
		_, err := deleteOfGoneOrganizations(tx)
		return err
	},
}

func unrelate(tx *gorm.DB, t model.ObjectType, id int64) error {
	return tx.Where("object_type = ? AND object_id = ?", t, id).Delete(&model.Relation{}).Error
}
