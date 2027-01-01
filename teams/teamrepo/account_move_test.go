// Copyright 2027 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamrepo

import (
	"context"
	"fmt"
	"testing"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq/backend/addon"
)

// moveRows seeds the team core, which the account 10 is in and 11 joins, with
// a workspace and a doc each of them shared, and a team workspace whose Git Sync
// each of them set up.
func moveRows(t *testing.T, db *gorm.DB) {
	t.Helper()
	rows := []any{&teammodel.TeamMember{ID: 2, TeamID: 1, UserID: 11}}
	for i, user := range []int64{10, 11} {
		id := int64(i + 1)
		name := fmt.Sprint("of ", user)
		rows = append(rows,
			&Workspace{ID: 100 + id, UserID: user, Name: name},
			&PanoDoc{ID: 200 + id, UserID: user, Title: name},
			&teammodel.TeamWorkspace{ID: 50 + id, TeamID: 1, Name: name, NameKey: name, Version: 1},
			&teammodel.WorkspaceShare{ID: id, TeamID: 1, WorkspaceID: 100 + id, UserID: user, TeamWorkspaceID: 50 + id},
			&teammodel.PanoDocShare{ID: id, TeamID: 1, DocID: 200 + id, UserID: user},
			&teammodel.MemoryExclusion{WorkspaceID: 100 + id, UserID: user, ExcludedUserID: 12},
			&teammodel.TeamSkillChoice{ID: id, SkillID: 500, WorkspaceID: 100 + id, UserID: user},
			&teammodel.ImportedWorkspace{UserID: user, FileWorkspaceID: 9000, WorkspaceID: 100 + id},
			&teammodel.TeamWorkspaceGitSync{ID: id, TeamWorkspaceID: 50 + id, TeamID: 1, UserID: user},
		)
	}
	for _, row := range rows {
		if err := db.Create(row).Error; err != nil {
			t.Fatalf("%T: %v", row, err)
		}
	}
}

// An account that moved shares nothing with its teams any more, and is in them
// still; what another shares stays. Projects hears of each doc that left.
func TestMoveAccount(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, _ *Repo) {
		moveRows(t, db)
		hooks := &hookRecorder{}
		r := New(func(context.Context) *gorm.DB { return db }, hooks.deps())
		got, err := r.Staying(context.Background(), 10)
		if want := "[{Teams [core]} {Workspaces no longer shared with a team [of 10 (core)]} {Pano docs no longer shared with a team [of 10 (core)]} {Git Sync of team workspaces, which you set up [of 10 (core)]}]"; err != nil || fmt.Sprint(got) != want {
			t.Errorf("what stays is %v, %v, want %s", got, err, want)
		}

		// A hook that refuses keeps all as it was.
		hooks.fail = "PanoDocUnshared"
		if err := db.Transaction(func(tx *gorm.DB) error { return r.MoveAccount(tx, 10) }); err == nil || countTeamRows(db, &teammodel.WorkspaceShare{}, "user_id = ?", 10) != 1 {
			t.Errorf("refused: %v", err)
		}
		hooks.fail, hooks.calls = "", nil
		if err := db.Transaction(func(tx *gorm.DB) error { return r.MoveAccount(tx, 10) }); err != nil {
			t.Fatal(err)
		}
		if took := hooks.took(); took != "PanoDocUnshared 1 201; after PanoDocUnshared" {
			t.Errorf("the hooks heard %q", took)
		}
		for _, m := range ownRows() {
			if moved, other := countTeamRows(db, m, "user_id = ?", 10), countTeamRows(db, m, "user_id = ?", 11); moved != 0 || other != 1 {
				t.Errorf("%T: %d of the account's are left, and %d of another's", m, moved, other)
			}
		}
		if n := countTeamRows(db, &teammodel.TeamMember{}, "team_id = ?", 1); n != 2 {
			t.Errorf("%d are in the team", n)
		}
		if got, err := r.Staying(context.Background(), 10); err != nil || fmt.Sprint(got[1:]) != "[{Workspaces no longer shared with a team []} {Pano docs no longer shared with a team []} {Git Sync of team workspaces, which you set up []}]" {
			t.Errorf("afterwards %v, %v", got, err)
		}
		for id, want := range map[int64]bool{101: false, 102: true} {
			if used, err := UsesWorkspace(db, id); err != nil || used != want {
				t.Errorf("a team uses workspace %d: %v, %v", id, used, err)
			}
		}
	})
}

func TestMoveAccountFails(t *testing.T) {
	for _, table := range []any{&teammodel.TeamMember{}, &teammodel.PanoDocShare{}, &teammodel.WorkspaceShare{}} {
		db := teamDBs(t)["sqlite"]
		if err := db.Migrator().DropTable(table); err != nil {
			t.Fatal(err)
		}
		r := New(func(context.Context) *gorm.DB { return db }, Deps{})
		_, stays := r.Staying(context.Background(), 10)
		_, used := UsesWorkspace(db, 100)
		moved := r.MoveAccount(db, 10)
		switch table.(type) {
		case *teammodel.TeamMember:
			if stays == nil {
				t.Error("no members, and nothing said")
			}
		case *teammodel.PanoDocShare:
			if stays == nil || moved == nil {
				t.Errorf("no doc shares: %v, %v", stays, moved)
			}
		default:
			if stays == nil || moved == nil || used == nil {
				t.Errorf("no workspace shares: %v, %v, %v", stays, moved, used)
			}
		}
	}
}

// A workspace is not merged into by one of its name while it is shared with a
// team. A share of the one that comes ends, and keeps nothing apart.
func TestSharedApart(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, _ *Repo) {
		moveRows(t, db)
		if err := db.Where("workspace_id = ?", 101).Delete(&teammodel.WorkspaceShare{}).Error; err != nil {
			t.Fatal(err)
		}
		merges := []addon.WorkspaceMerge{{WorkspaceID: 101, OtherID: 102, Name: "api"}, {WorkspaceID: 102, OtherID: 101, Name: "web"}}
		got, err := SharedApart(db, merges)
		if want := "[{101 The one there is shared with a team, which would see your tasks.}]"; err != nil || fmt.Sprint(got) != want {
			t.Errorf("apart %v, %v, want %s", got, err, want)
		}
		if err := db.Migrator().DropTable(&teammodel.WorkspaceShare{}); err != nil {
			t.Fatal(err)
		}
		if got, err := SharedApart(db, merges); err == nil {
			t.Errorf("unread: %v", got)
		}
	})
}
