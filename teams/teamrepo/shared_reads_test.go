// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamrepo

import (
	"context"
	"fmt"
	"testing"

	"gorm.io/gorm"
)

type readKey struct{}

func TestTheReadsOfOtherAddOnsSelectTheColumnsTheyName(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, _ *Repo) {
		for name, c := range map[string]struct {
			read    func(*gorm.DB) *gorm.DB
			columns []string
		}{
			"members":          {SelectMembers, []string{"team_id", "user_id"}},
			"teams":            {SelectTeams, []string{"id", "name"}},
			"workspace shares": {SelectWorkspaceShares, []string{"team_id", "workspace_id", "user_id", "hide_tasks", "team_workspace_id"}},
			"team workspaces":  {SelectTeamWorkspaces, []string{"id", "team_id", "name", "name_key"}},
			"Pano doc shares":  {SelectPanoDocShares, []string{"team_id", "doc_id", "user_id"}},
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
