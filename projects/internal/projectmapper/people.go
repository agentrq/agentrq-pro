// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectmapper

import (
	"github.com/agentrq/agentrq-pro/internal/people"
	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
)

// FromTeamOwnerToPerson is the member, for people.Users to name where they
// are.
func FromTeamOwnerToPerson(o *projectentity.TeamOwner) people.Person {
	return people.Person{ID: o.UserID, Name: &o.Name, Picture: &o.Picture}
}
