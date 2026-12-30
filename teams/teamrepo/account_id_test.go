// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamrepo

import (
	"errors"
	"testing"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/teams/teammodel"
)

// A member's rows follow their account's new id. Where the new id is in the
// team already, the one who joined first stays in it, once.
func TestMoveAccountID(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, _ *Repo) {
		const was, now = int64(9001), int64(9002)
		for _, row := range []any{
			&teammodel.TeamMember{ID: 901, TeamID: 910, UserID: was, CreatedAt: teamT0},
			&teammodel.TeamMember{ID: 902, TeamID: 910, UserID: now, CreatedAt: teamT0.Add(1e9)},
			&teammodel.TeamMember{ID: 903, TeamID: 911, UserID: was, CreatedAt: teamT0},
			&teammodel.OrganizationTeam{OrganizationID: was, FileTeamID: 1, TeamID: 910}, &teammodel.OrganizationTeam{OrganizationID: was, FileTeamID: 2, TeamID: 911},
			&teammodel.OrganizationTeam{OrganizationID: now, FileTeamID: 2, TeamID: 912}, &teammodel.OrganizationTeam{OrganizationID: 9003, FileTeamID: 1, TeamID: 913},
		} {
			if err := db.Create(row).Error; err != nil {
				t.Fatal(err)
			}
		}
		if err := db.Transaction(func(tx *gorm.DB) error { return MoveAccountID(tx, was, now) }); err != nil {
			t.Fatal(err)
		}
		if n, left := countTeamRows(db, &teammodel.TeamMember{}, "id IN (901, 903) AND user_id = ?", now), countTeamRows(db, &teammodel.TeamMember{}, "id > 900 AND id < 904"); n != 2 || left != 2 {
			t.Errorf("%d of %d members are the new id's, want the 2 who joined first", n, left)
		}
		if n, left := countTeamRows(db, &teammodel.OrganizationTeam{}, "organization_id = ? AND team_id IN (910, 912)", now), countTeamRows(db, &teammodel.OrganizationTeam{}, "team_id > 900"); n != 2 || left != 3 {
			t.Errorf("%d of %d files' teams are the new id's, want 2 of 3", n, left)
		}
		failTeamStatement(t, db, "delete", "addon_teams_organization_teams", 0)
		if err := MoveAccountID(db, now, was); !errors.Is(err, errTeamDB) {
			t.Errorf("the files' teams failing gave %v", err)
		}
		failTeamStatement(t, db, "update", "addon_teams_members", 0)
		if err := MoveAccountID(db, now, was); !errors.Is(err, errTeamDB) {
			t.Errorf("the database failing gave %v", err)
		}
	})
}
