// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamrepo

import (
	"context"
	"reflect"
	"testing"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/teams/teammodel"
)

// While two releases share a database, this one reads tables the newer one has
// added columns to. On Postgres a statement answering * then fails once on
// every connection that had it cached: these, read before and after on one
// connection, must not.
func TestAnAddedColumnFailsNoRead(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		sqlDB, err := db.DB()
		if err != nil {
			t.Fatal(err)
		}
		sqlDB.SetMaxOpenConns(1)
		seedTeamSkills(t, db)
		ctx := context.Background()
		leaving := SkillsLeaving{TeamID: 1}
		reads := func() []any {
			t.Helper()
			var got []any
			must := func(v any, err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
				got = append(got, v)
			}
			v, err := r.ListWorkspaceTeamSkills(ctx, 100, "", false)
			must(v, err)
			one, err := r.GetWorkspaceTeamSkill(ctx, 100, "deploy")
			must(one, err)
			list, err := r.ListTeamWorkspaceSkills(ctx, tsAlice, 1, tsBackend)
			must(list, err)
			byID, err := r.GetTeamSkill(ctx, tsAlice, 1, tsDeploy)
			must(byID, err)
			target, err := reachTeamWorkspace(db, fromWorkspace(100), tsBackend)
			must(target, err)
			keep, err := r.ListSkillsToKeep(ctx, leaving)
			must(keep, err)
			if len(v) != 2 || len(list) != 2 || len(keep) == 0 || one.Name != "deploy" || byID.TeamWorkspaceName != "backend" ||
				target.TeamWorkspace.Name != "backend" || target.ActorID != tsAlice {
				t.Fatalf("read %+v", got)
			}
			return got
		}
		before := reads()
		for _, m := range teammodel.Models() {
			s := &gorm.Statement{DB: db}
			if err := s.Parse(m); err != nil {
				t.Fatal(err)
			}
			if err := db.Exec("ALTER TABLE " + s.Schema.Table + " ADD COLUMN added_later text").Error; err != nil {
				t.Fatal(err)
			}
		}
		if after := reads(); !reflect.DeepEqual(before, after) {
			t.Errorf("after an added column:\n%+v\nbefore:\n%+v", after, before)
		}
	})
}
