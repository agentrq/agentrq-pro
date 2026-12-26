// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectmapper

import (
	"testing"

	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
)

// A member's person writes where the member is.
func TestFromTeamOwnerToPerson(t *testing.T) {
	o := projectentity.TeamOwner{UserID: 7}
	p := FromTeamOwnerToPerson(&o)
	*p.Name, *p.Picture = "Ann", "a.png"
	if p.ID != 7 || o != (projectentity.TeamOwner{UserID: 7, Name: "Ann", Picture: "a.png"}) {
		t.Errorf("%+v names %+v", p, o)
	}
}
