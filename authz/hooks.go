// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package authz

import (
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/authz/internal/controller"
	"github.com/agentrq/agentrq-pro/authz/internal/entity"
	"github.com/agentrq/agentrq-pro/authz/internal/repository"
	"github.com/agentrq/agentrq/backend/addon"
)

// hooks are what the server calls in a transaction of its own: each takes the
// repository on that transaction.
var hooks = addon.Hooks{
	ObjectCreated: func(tx *gorm.DB, o addon.Object) error {
		return controller.ObjectCreated(repository.ContextOf(tx), repository.Within(tx), entity.ObjectType(o.Type), o.ID)
	},
	WorkspaceDeleted: func(tx *gorm.DB, id int64) error {
		return controller.ObjectDeleted(repository.ContextOf(tx), repository.Within(tx), entity.ObjectWorkspace, id)
	},
	PanoDocDeleted: func(tx *gorm.DB, id int64) error {
		return controller.ObjectDeleted(repository.ContextOf(tx), repository.Within(tx), entity.ObjectPano, id)
	},
	WorkspaceMoved: func(tx *gorm.DB, id, _, _ int64) error {
		return controller.WorkspaceMoved(repository.ContextOf(tx), repository.Within(tx), id)
	},
	AccountMoved: func(tx *gorm.DB, _, to int64) error {
		return controller.AccountMoved(repository.ContextOf(tx), repository.Within(tx), to)
	},
	// The one that stays has its own.
	WorkspaceMerged: func(tx *gorm.DB, _, _, otherID int64) error {
		return controller.ObjectDeleted(repository.ContextOf(tx), repository.Within(tx), entity.ObjectWorkspace, otherID)
	},
	WorkspaceIDReset: func(tx *gorm.DB, _, oldID, newID int64) error {
		return controller.WorkspaceIDReset(repository.ContextOf(tx), repository.Within(tx), oldID, newID)
	},
	AccountDeleted: func(tx *gorm.DB, _ int64, _ time.Time) error {
		return controller.AccountDeleted(repository.ContextOf(tx), repository.Within(tx))
	},
}
