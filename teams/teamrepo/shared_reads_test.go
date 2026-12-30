// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamrepo

import (
	"context"
	"fmt"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/teams/teammodel"
)

type readKey struct{}

func TestTheReadsOfOtherAddOnsSelectTheColumnsTheyName(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, _ *Repo) {
		for name, c := range map[string]struct {
			read    func(*gorm.DB) *gorm.DB
			columns []string
		}{
			"members":           {SelectMembers, []string{"team_id", "user_id"}},
			"teams":             {SelectTeams, []string{"id", "name"}},
			"teams with others": {func(db *gorm.DB) *gorm.DB { return SelectTeamsWithOthers(db, 1, time.Now()) }, []string{"id", "name"}},
			"workspace shares":  {SelectWorkspaceShares, []string{"team_id", "workspace_id", "user_id", "hide_tasks", "team_workspace_id"}},
			"team workspaces":   {SelectTeamWorkspaces, []string{"id", "team_id", "name", "name_key"}},
			"Pano doc shares":   {SelectPanoDocShares, []string{"team_id", "doc_id", "user_id"}},
		} {
			rows, err := c.read(db).Rows()
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			got, err := rows.Columns()
			if err != nil || fmt.Sprint(got) != fmt.Sprint(c.columns) {
				t.Errorf("%s selects %v, %v", name, got, err)
			}
			_ = rows.Close()
		}
		on := OnContext(func(context.Context) *gorm.DB { return db })
		ctx := context.WithValue(context.Background(), readKey{}, "this request")
		if got := on(ctx).Statement.Context.Value(readKey{}); got != "this request" {
			t.Errorf("the connection is bound to %v", got)
		}
	})
}

// A team is one with others while somebody else is in it or may still accept
// an invitation.
func TestTeamsWithOthers(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, _ *Repo) {
		now := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)
		const me, other = 7001, 7002
		invite := func(id int64, expires time.Time, accepted, revoked *time.Time) *teammodel.TeamInvitation {
			return &teammodel.TeamInvitation{ID: id, TeamID: id, Email: fmt.Sprint(id, "@example.com"), TokenHash: fmt.Sprint(id), ExpiresAt: expires, AcceptedAt: accepted, RevokedAt: revoked}
		}
		later := now.Add(time.Hour)
		rows := []any{&teammodel.TeamMember{ID: 8101, TeamID: 8002, UserID: other},
			invite(8003, later, nil, nil), invite(8004, now, nil, nil), invite(8005, later, &now, nil), invite(8006, later, nil, &now)}
		for id := int64(8001); id <= 8006; id++ {
			rows = append(rows, &teammodel.Team{ID: id, Name: fmt.Sprint("team ", id), Version: 1}, &teammodel.TeamMember{ID: id, TeamID: id, UserID: me})
		}
		for _, row := range rows {
			if err := db.Create(row).Error; err != nil {
				t.Fatal(err)
			}
		}
		var got []teammodel.Team
		if err := SelectTeamsWithOthers(db, me, now).Where("id > 8000").Order("id").Scan(&got).Error; err != nil || len(got) != 2 || got[0].ID != 8002 || got[1].ID != 8003 || got[1].Name != "team 8003" {
			t.Errorf("the teams with others are %+v, %v", got, err)
		}
	})
}
