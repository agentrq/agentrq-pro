// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package teamtest helps tests run on the Teams add-on's tables: its own,
// and those of an add-on that reads them.
package teamtest

import (
	"errors"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/internal/people/peopletest"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
)

// Migrate creates the server's own tables in db, with the users table of an
// upgraded server (peopletest.Migrate), and the Teams add-on's after them, as
// a server with Teams migrates them.
func Migrate(db *gorm.DB) error {
	return errors.Join(peopletest.Migrate(db), db.AutoMigrate(teammodel.Models()...))
}
