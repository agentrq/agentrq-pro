// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package team

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/teams/teamentity"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq-pro/teams/teamrepo"
	"github.com/agentrq/agentrq-pro/teams/teamtest"
	"github.com/agentrq/agentrq/backend/addon"
)

// These run the controller over the real store, on SQLite and, when a
// server is given, Postgres.

// stored is teamrepo's store, with a member's changes made as the controller
// makes them.
type stored struct{ *teamrepo.Repo }

type oneID int64

func (id oneID) NextID() int64 { return int64(id) }

func (r stored) SetTeamWorkspaceTexts(ctx context.Context, tw teammodel.TeamWorkspace, userID, version, from int64, act teammodel.TeamManagementActivity) (teamentity.TeamWorkspaceTexts, int64, error) {
	c := New(Params{Repository: r.Repo, IDGen: oneID(act.ID), Now: func() time.Time { return act.CreatedAt }})
	out, err := c.SetTeamWorkspaceTexts(ctx, teamentity.TeamChange{UserID: userID, TeamID: tw.TeamID, Version: version},
		teamentity.SetTeamWorkspaceTexts{TeamWorkspaceID: tw.ID, Mission: tw.Mission, SelfLearningLoopNote: tw.SelfLearningLoopNote, FromWorkspaceID: from})
	return out, out.Version, err
}

const (
	tsAlice, tsBob, tsCarol    = int64(10), int64(11), int64(12)
	tsBackend, tsDocs, tsInfra = int64(50), int64(52), int64(60)
)

var (
	teamT0    = time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)
	errTeamDB = errors.New("database unavailable")
	actIDs    atomic.Int64
)

func act() teammodel.TeamManagementActivity {
	return teammodel.TeamManagementActivity{ID: 1_000_000 + actIDs.Add(1), CreatedAt: teamT0}
}

// forEachTeamDB runs fn over a store with team 1, which Alice is in.
func forEachTeamDB(t *testing.T, fn func(t *testing.T, db *gorm.DB, r stored)) {
	for name, db := range databases(t) {
		t.Run(name, func(t *testing.T) {
			if db.Name() != "sqlite" { // a SQLite file is a migrated one's copy
				if err := teamtest.Migrate(db); err != nil {
					t.Fatal(err)
				}
			}
			create(t, db,
				&teammodel.Team{ID: 1, Name: "core", Version: 1, CreatedAt: teamT0},
				&teammodel.TeamMember{ID: 1, TeamID: 1, UserID: tsAlice, CreatedAt: teamT0})
			fn(t, db, stored{store(db)})
		})
	}
}

// seedTeamSkills adds Bob to team 1, team 2 which Carol is in, their
// workspaces and what each shares into which team workspace.
func seedTeamSkills(t *testing.T, db *gorm.DB) {
	t.Helper()
	archived := teamT0
	create(t, db,
		&teammodel.TeamMember{ID: 2, TeamID: 1, UserID: tsBob, CreatedAt: teamT0},
		&teammodel.Team{ID: 2, Name: "ops", Version: 1, CreatedAt: teamT0},
		&teammodel.TeamMember{ID: 3, TeamID: 2, UserID: tsCarol, CreatedAt: teamT0},
		&workspaceRow{ID: 100, UserID: tsAlice, Name: "backend"},
		&workspaceRow{ID: 104, UserID: tsAlice, Name: "old", ArchivedAt: &archived},
		&workspaceRow{ID: 200, UserID: tsBob, Name: "backend"},
		&workspaceRow{ID: 201, UserID: tsBob, Name: "docs"},
		&teammodel.TeamWorkspace{ID: tsBackend, TeamID: 1, Name: "backend", NameKey: "backend", Version: 1},
		&teammodel.TeamWorkspace{ID: tsDocs, TeamID: 1, Name: "docs", NameKey: "docs", Version: 1},
		&teammodel.TeamWorkspace{ID: tsInfra, TeamID: 2, Name: "infra", NameKey: "infra", Version: 1},
		&teammodel.WorkspaceShare{ID: 1, TeamID: 1, WorkspaceID: 100, UserID: tsAlice, TeamWorkspaceID: tsBackend},
		&teammodel.WorkspaceShare{ID: 2, TeamID: 1, WorkspaceID: 200, UserID: tsBob, TeamWorkspaceID: tsBackend},
		&teammodel.WorkspaceShare{ID: 3, TeamID: 1, WorkspaceID: 201, UserID: tsBob, TeamWorkspaceID: tsDocs},
		&teammodel.WorkspaceShare{ID: 4, TeamID: 1, WorkspaceID: 104, UserID: tsAlice, TeamWorkspaceID: tsBackend})
}

func create(t *testing.T, db *gorm.DB, rows ...any) {
	t.Helper()
	for _, row := range rows {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
}

func teamVersion(db *gorm.DB, teamID int64) int64 {
	var v int64
	db.Model(&teammodel.Team{}).Where("id = ?", teamID).Pluck("version", &v)
	return v
}

func isConflict(err error, current int64) bool {
	var ve *teamentity.TeamVersionError
	return errors.As(err, &ve) && ve.Version == current
}

// failTeamStatement makes each statement of a kind on table fail, after the
// first skip.
func failTeamStatement(t *testing.T, db *gorm.DB, kind, table string, skip int) {
	t.Helper()
	var seen atomic.Int64
	fail := func(tx *gorm.DB) {
		if tx.Statement.Table == table && seen.Add(1) > int64(skip) {
			_ = tx.AddError(errTeamDB)
		}
	}
	name := fmt.Sprintf("test:team-fail-%s-%s", kind, table)
	var err error
	switch kind {
	case "create":
		err = db.Callback().Create().Before("gorm:create").Register(name, fail)
	case "update":
		err = db.Callback().Update().Before("gorm:update").Register(name, fail)
	}
	if err != nil {
		t.Fatalf("register: %v", err)
	}
}

// setTexts gives a team workspace its mission and note.
func setTexts(t *testing.T, db *gorm.DB, id int64, mission, note string) {
	t.Helper()
	if err := db.Model(&teammodel.TeamWorkspace{}).Where("id = ?", id).
		Updates(map[string]any{"mission": mission, "self_learning_loop_note": note}).Error; err != nil {
		t.Fatal(err)
	}
}

// A member reads and sets a team workspace's texts, or copies them from a
// workspace shared into it, from the team's version; anyone else, and any
// workspace not shared into it, is not found.
func TestSettingATeamWorkspacesTexts(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r stored) {
		seedTeamSkills(t, db)
		ctx := context.Background()
		db.Model(&workspaceRow{}).Where("id = 200").Updates(map[string]any{"description": "Bob's mission.", "self_learning_loop_note": "Bob's note."})

		if tw, err := r.GetTeamWorkspace(ctx, tsBob, 1, tsBackend); err != nil || tw.Name != "backend" {
			t.Errorf("Bob reads backend as %+v (%v)", tw, err)
		}
		if _, err := r.GetTeamWorkspace(ctx, tsCarol, 1, tsBackend); !errors.Is(err, addon.ErrNotFound) {
			t.Errorf("Carol, in another team, reads backend: %v", err)
		}
		if _, err := r.GetTeamWorkspace(ctx, tsAlice, 1, tsInfra); !errors.Is(err, addon.ErrNotFound) {
			t.Errorf("Alice reads team 2's infra through team 1: %v", err)
		}

		a := act()
		tw, next, err := r.SetTeamWorkspaceTexts(ctx, teammodel.TeamWorkspace{ID: tsBackend, TeamID: 1, Mission: "Ship.", SelfLearningLoopNote: "Learn."}, tsAlice, 1, 0, a)
		if err != nil || next != 2 || tw.Mission != "Ship." || tw.SelfLearningLoopNote != "Learn." || tw.Name != "backend" || !tw.UpdatedAt.Equal(a.CreatedAt) {
			t.Fatalf("Alice setting backend's texts answered %+v %d (%v)", tw, next, err)
		}
		var logged teammodel.TeamManagementActivity
		db.Where("id = ?", a.ID).First(&logged)
		if logged.Action != teammodel.TeamActivityTeamWorkspaceTexts || logged.ActorUserID != tsAlice || logged.Details != `{"name":"backend"}` {
			t.Errorf("the change was recorded as %+v", logged)
		}
		if _, _, err := r.SetTeamWorkspaceTexts(ctx, teammodel.TeamWorkspace{ID: tsBackend, TeamID: 1}, tsAlice, 1, 0, act()); !isConflict(err, 2) {
			t.Errorf("a change from a replaced version answered %v", err)
		}

		tw, next, err = r.SetTeamWorkspaceTexts(ctx, teammodel.TeamWorkspace{ID: tsBackend, TeamID: 1, Mission: "ignored"}, tsAlice, 2, 200, act())
		if err != nil || next != 3 || tw.Mission != "Bob's mission." || tw.SelfLearningLoopNote != "Bob's note." {
			t.Errorf("copying from Bob's 200 answered %+v %d (%v)", tw, next, err)
		}
		var stored teammodel.TeamWorkspace
		db.First(&stored, tsBackend)
		if stored.Mission != "Bob's mission." || stored.SelfLearningLoopNote != "Bob's note." {
			t.Errorf("backend stored %+v", stored)
		}

		for what, c := range map[string]struct{ user, tw, from int64 }{
			"Carol, in another team":       {tsCarol, tsBackend, 0},
			"another team's workspace":     {tsAlice, tsInfra, 0},
			"a workspace shared elsewhere": {tsAlice, tsBackend, 201},
			"an archived workspace":        {tsAlice, tsBackend, 104},
		} {
			if _, _, err := r.SetTeamWorkspaceTexts(ctx, teammodel.TeamWorkspace{ID: c.tw, TeamID: 1}, c.user, 3, c.from, act()); !errors.Is(err, addon.ErrNotFound) {
				t.Errorf("%s answered %v, want not found", what, err)
			}
		}
	})
}

// Each statement of a change failing fails the change, and leaves nothing.
func TestSettingTeamTextsFailsWithItsStatements(t *testing.T) {
	for _, c := range []struct{ kind, table string }{
		{"update", "addon_teams_workspaces"}, {"create", "addon_teams_management_activities"},
	} {
		forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r stored) {
			seedTeamSkills(t, db)
			failTeamStatement(t, db, c.kind, c.table, 0)
			if _, _, err := r.SetTeamWorkspaceTexts(context.Background(), teammodel.TeamWorkspace{ID: tsBackend, TeamID: 1, Mission: "x"}, tsAlice, 1, 0, act()); !errors.Is(err, errTeamDB) {
				t.Errorf("%s %s failing answered %v", c.kind, c.table, err)
			}
			var stored teammodel.TeamWorkspace
			db.First(&stored, tsBackend)
			if stored.Mission != "" {
				t.Errorf("a failed change stored %q", stored.Mission)
			}
		})
	}
}

// A teammate's workspace that keeps both texts for its own agent gives the
// team neither, and is not found.
func TestATeammatesOwnTextsAreNotCopied(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r stored) {
		seedTeamSkills(t, db)
		setTexts(t, db, tsBackend, "Ship.", "Learn.")
		if err := db.Model(&teammodel.WorkspaceShare{}).Where("workspace_id = 200 AND team_workspace_id = ?", tsBackend).
			Updates(map[string]any{"own_mission": true, "own_self_learning_note": true}).Error; err != nil {
			t.Fatal(err)
		}
		if _, _, err := r.SetTeamWorkspaceTexts(context.Background(), teammodel.TeamWorkspace{ID: tsBackend, TeamID: 1}, tsAlice, 1, 200, act()); !errors.Is(err, addon.ErrNotFound) {
			t.Errorf("Alice copying what Bob keeps gave %v", err)
		}
		if tw, err := r.GetTeamWorkspace(context.Background(), tsAlice, 1, tsBackend); err != nil || tw.Mission != "Ship." || teamVersion(db, 1) != 1 {
			t.Errorf("the refused copy left %+v at version %d (%v)", tw, teamVersion(db, 1), err)
		}
	})
}
