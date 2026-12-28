// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package team

import (
	"testing"

	"github.com/agentrq/agentrq-pro/internal/byperson"
	"github.com/agentrq/agentrq-pro/teams/teamentity"
)

// Somebody working in an account who leaves for it removed it, and the log
// says both.
func TestLeavingForAnotherAccountReadsAsARemoval(t *testing.T) {
	each(t, func(f *fixture) {
		ch := f.ch(carol)
		expectOK(t, "Dave leaving for Carol", f.c.LeaveTeam(byperson.With(f.ctx, dave, carol), ch))
		a := must(f.c.ListActivities(f.ctx, teamentity.ListTeamActivitiesRequest{UserID: alice, TeamID: f.team, Limit: 1})).Activities[0]
		if a.Action != "member.removed" || a.Actor.UserID != dave || a.Actor.Name != "Dave" || a.Target.UserID != carol || a.Target.Name != "Carol" {
			t.Errorf("the log reads %+v", a)
		}
	})
}
