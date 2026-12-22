// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package projectmapper maps projects and issues between their models,
// entities and views.
package projectmapper

import (
	"github.com/agentrq/agentrq-pro/projects/internal/projectview"
	"github.com/agentrq/agentrq/backend/storedlink"
	"github.com/mustafaturan/monoflake"
)

func id62(id int64) string { return monoflake.ID(id).String() }

func fromTeamOwner(userID int64, name, picture string) projectview.TeamOwner {
	return projectview.TeamOwner{UserID: id62(userID), Name: name, Picture: storedlink.Read(picture)}
}
