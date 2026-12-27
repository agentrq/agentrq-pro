// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamgit

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/agentrq/agentrq-pro/internal/columns/columnstest"
	"github.com/agentrq/agentrq-pro/teams/teamentity"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq-pro/teams/teamrepo"
	"github.com/agentrq/agentrq-pro/teams/teamtest"
	"github.com/agentrq/agentrq/backend/addon"
)

// These run the controller over the real store, on SQLite and, when a
// server is given, Postgres.

// stored is teamrepo's store, with a member's reads and changes made as the
// controller makes them.
type stored struct{ *teamrepo.Repo }

// controller is one over r that gives out ids in turn.
func (r stored) controller(ids ...int64) Controller {
	p := (&host{}).params(r.Repo)
	p.NextID = func() int64 { id := ids[0]; ids = ids[1:]; return id }
	p.GitTarget = func(_, repo, branch string) (string, string, error) { return repo, branch, nil }
	return New(p)
}

// GetTeamWorkspaceGitSync is the stored row a member's read answers from,
// nil when they are answered none.
func (r stored) GetTeamWorkspaceGitSync(ctx context.Context, userID, teamID, tw int64) (*teammodel.TeamWorkspaceGitSync, error) {
	got, err := r.controller().GetTeamGitSync(ctx, teamentity.TeamGitSyncRequest{UserID: userID, TeamID: teamID, TeamWorkspaceID: tw})
	if err != nil || !got.Enabled {
		return nil, err
	}
	return r.GetGitSync(ctx, tw)
}

func (r stored) SaveTeamWorkspaceGitSync(ctx context.Context, row teammodel.TeamWorkspaceGitSync, version int64, act teammodel.TeamManagementActivity) (int64, error) {
	got, err := r.controller(row.ID, act.ID).SaveTeamGitSync(ctx, teamentity.SaveTeamGitSyncRequest{
		TeamGitSyncRequest: teamentity.TeamGitSyncRequest{UserID: row.UserID, TeamID: row.TeamID, TeamWorkspaceID: row.TeamWorkspaceID, Version: version},
		Provider:           row.Provider, Repo: row.Repo, Branch: row.Branch,
	})
	if err != nil {
		return 0, err
	}
	return got.Version, nil
}

func (r stored) DeleteTeamWorkspaceGitSync(ctx context.Context, userID, teamID, tw, version int64, act teammodel.TeamManagementActivity) (int64, error) {
	return r.controller(act.ID).DeleteTeamGitSync(ctx, teamentity.TeamGitSyncRequest{UserID: userID, TeamID: teamID, TeamWorkspaceID: tw, Version: version})
}

const (
	tsAlice, tsBob, tsCarol = int64(10), int64(11), int64(12)
	tsBackend, tsInfra      = int64(50), int64(60)
)

var (
	teamT0    = time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)
	errTeamDB = errors.New("database unavailable")
	actIDs    atomic.Int64
)

// teamSync is a git sync of the team workspace tw, set by user.
func teamSync(id, teamID, tw, user int64, repo string) teammodel.TeamWorkspaceGitSync {
	return teammodel.TeamWorkspaceGitSync{ID: id, CreatedAt: teamT0, UpdatedAt: teamT0, TeamID: teamID, TeamWorkspaceID: tw, UserID: user, Provider: "github", Repo: repo, Branch: "agentrq"}
}

func act() teammodel.TeamManagementActivity {
	return teammodel.TeamManagementActivity{ID: 1_000_000 + actIDs.Add(1), CreatedAt: teamT0}
}

func openTeamDB(t *testing.T, d gorm.Dialector) *gorm.DB {
	t.Helper()
	db, err := columnstest.Open(d, &gorm.Config{TranslateError: true, Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	if err := teamtest.Migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

func teamDBs(t *testing.T) map[string]*gorm.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "agentrq.db")
	dbs := map[string]*gorm.DB{"sqlite": openTeamDB(t, sqlite.Open("file:"+path+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)"))}
	if dsn := os.Getenv("AGENTRQ_TEST_POSTGRES_DSN"); dsn != "" {
		admin, err := columnstest.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
		if err != nil {
			t.Fatal(err)
		}
		name := fmt.Sprintf("teams_git_%d", time.Now().UnixNano())
		if err := admin.Exec("CREATE DATABASE " + name).Error; err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			admin.Exec("DROP DATABASE " + name + " WITH (FORCE)")
			if sqlDB, err := admin.DB(); err == nil {
				_ = sqlDB.Close()
			}
		})
		dbs["postgres"] = openTeamDB(t, postgres.Open(dsn+" dbname="+name))
	}
	return dbs
}

// forEachTeamDB runs fn over a store with team 1, which Alice is in.
func forEachTeamDB(t *testing.T, fn func(t *testing.T, db *gorm.DB, r stored)) {
	for name, db := range teamDBs(t) {
		t.Run(name, func(t *testing.T) {
			r := teamrepo.New(func(ctx context.Context) *gorm.DB { return db.WithContext(ctx) }, teamrepo.Deps{})
			create(t, db,
				&teammodel.Team{ID: 1, Name: "core", Version: 1, CreatedAt: teamT0},
				&teammodel.TeamMember{ID: 1, TeamID: 1, UserID: tsAlice, CreatedAt: teamT0})
			fn(t, db, stored{r})
		})
	}
}

// seedTeams adds Bob to team 1 and team 2, which Carol is in, with a team
// workspace each.
func seedTeams(t *testing.T, db *gorm.DB) {
	t.Helper()
	create(t, db,
		&teammodel.TeamMember{ID: 2, TeamID: 1, UserID: tsBob, CreatedAt: teamT0},
		&teammodel.Team{ID: 2, Name: "ops", Version: 1, CreatedAt: teamT0},
		&teammodel.TeamMember{ID: 3, TeamID: 2, UserID: tsCarol, CreatedAt: teamT0},
		&teammodel.TeamWorkspace{ID: tsBackend, TeamID: 1, Name: "backend", NameKey: "backend", Version: 1},
		&teammodel.TeamWorkspace{ID: tsInfra, TeamID: 2, Name: "infra", NameKey: "infra", Version: 1})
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

func countTeamRows(db *gorm.DB, m any, where string, args ...any) int64 {
	var n int64
	db.Model(m).Where(where, args...).Count(&n)
	return n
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
	case "delete":
		err = db.Callback().Delete().Before("gorm:delete").Register(name, fail)
	case "query":
		err = db.Callback().Query().Before("gorm:query").Register(name, fail)
	}
	if err != nil {
		t.Fatalf("register: %v", err)
	}
}

// Any member sets, reads and stops a team workspace's sync, from the team's
// version, and each change is in the team's log; nobody outside reaches it.
func TestATeamWorkspacesGitSync(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r stored) {
		seedTeams(t, db)
		ctx := context.Background()

		if row, err := r.GetTeamWorkspaceGitSync(ctx, tsBob, 1, tsBackend); err != nil || row != nil {
			t.Fatalf("backend before a sync reads %+v (%v), want none", row, err)
		}
		if _, err := r.GetTeamWorkspaceGitSync(ctx, tsCarol, 1, tsBackend); !errors.Is(err, addon.ErrNotFound) {
			t.Errorf("Carol, in another team, reads backend's sync: %v", err)
		}

		a := act()
		next, err := r.SaveTeamWorkspaceGitSync(ctx, teamSync(1, 1, tsBackend, tsAlice, "acme/skills"), 1, a)
		if err != nil || next != 2 {
			t.Fatalf("Alice saving backend's sync answered %d (%v)", next, err)
		}
		var logged teammodel.TeamManagementActivity
		db.Where("id = ?", a.ID).First(&logged)
		if logged.Action != teammodel.TeamActivityTeamWorkspaceGitSync || logged.ActorUserID != tsAlice ||
			logged.Details != `{"branch":"agentrq","name":"backend","provider":"github","repo":"acme/skills"}` {
			t.Errorf("the change was recorded as %+v", logged)
		}
		if _, err := r.SaveTeamWorkspaceGitSync(ctx, teamSync(2, 1, tsBackend, tsBob, "bob/skills"), 1, act()); !isConflict(err, 2) {
			t.Errorf("a save from a replaced version answered %v", err)
		}

		// A push's record, then Bob's save replaces the target and forgets it.
		row, _ := r.GetTeamWorkspaceGitSync(ctx, tsBob, 1, tsBackend)
		row.Digest, row.LastCommit, row.LastError = "d1", "c1", "boom"
		if err := r.RecordTeamWorkspaceGitSync(ctx, *row); err != nil {
			t.Fatal(err)
		}
		if got, _ := r.GetTeamWorkspaceGitSync(ctx, tsAlice, 1, tsBackend); got.Digest != "d1" || got.LastCommit != "c1" || got.LastError != "boom" {
			t.Errorf("the push was recorded as %+v", got)
		}
		if next, err = r.SaveTeamWorkspaceGitSync(ctx, teamSync(3, 1, tsBackend, tsBob, "bob/skills"), 2, act()); err != nil || next != 3 {
			t.Fatalf("Bob's save answered %d (%v)", next, err)
		}
		got, _ := r.GetTeamWorkspaceGitSync(ctx, tsAlice, 1, tsBackend)
		if got.UserID != tsBob || got.Repo != "bob/skills" || got.Digest != "" || got.LastError != "" || got.LastCommit != "" {
			t.Errorf("after Bob's save backend's sync is %+v", got)
		}
		if n := countTeamRows(db, &teammodel.TeamWorkspaceGitSync{}, "team_workspace_id = ?", tsBackend); n != 1 {
			t.Errorf("backend has %d syncs, want one", n)
		}

		for what, c := range map[string]struct{ user, team, tw int64 }{
			"Carol, in another team":                {tsCarol, 1, tsBackend},
			"another team's workspace through mine": {tsAlice, 1, tsInfra},
		} {
			if _, err := r.SaveTeamWorkspaceGitSync(ctx, teamSync(9, c.team, c.tw, c.user, "x/y"), 3, act()); !errors.Is(err, addon.ErrNotFound) {
				t.Errorf("%s saving answered %v, want not found", what, err)
			}
			if _, err := r.DeleteTeamWorkspaceGitSync(ctx, c.user, c.team, c.tw, 3, act()); !errors.Is(err, addon.ErrNotFound) {
				t.Errorf("%s stopping answered %v, want not found", what, err)
			}
		}

		// The syncs a change reaches are those of the changer's teams.
		if _, err := r.SaveTeamWorkspaceGitSync(ctx, teamSync(4, 2, tsInfra, tsCarol, "ops/skills"), 1, act()); err != nil {
			t.Fatal(err)
		}
		for who, want := range map[int64]string{tsAlice: "[bob/skills]", tsCarol: "[ops/skills]", 99: "[]"} {
			rows, err := r.ListTeamWorkspaceGitSyncs(ctx, who)
			repos := []string{}
			for _, s := range rows {
				repos = append(repos, s.Repo)
			}
			if err != nil || fmt.Sprint(repos) != want {
				t.Errorf("%d's change reaches %v (%v), want %s", who, repos, err, want)
			}
		}

		if _, err := r.DeleteTeamWorkspaceGitSync(ctx, tsAlice, 1, tsBackend, 2, act()); !isConflict(err, 3) {
			t.Errorf("a stop from a replaced version answered %v", err)
		}
		a = act()
		if next, err = r.DeleteTeamWorkspaceGitSync(ctx, tsAlice, 1, tsBackend, 3, a); err != nil || next != 4 {
			t.Fatalf("Alice stopping backend's sync answered %d (%v)", next, err)
		}
		var stopped teammodel.TeamManagementActivity
		db.Where("id = ?", a.ID).First(&stopped)
		if stopped.Action != teammodel.TeamActivityTeamWorkspaceGitSync || stopped.Details != `{"branch":"","name":"backend","provider":"","repo":""}` {
			t.Errorf("the stop was recorded as %+v", stopped)
		}
		if _, err := r.DeleteTeamWorkspaceGitSync(ctx, tsAlice, 1, tsBackend, 4, act()); !errors.Is(err, addon.ErrNotFound) || teamVersion(db, 1) != 4 {
			t.Errorf("stopping a stopped sync answered %v at version %d, want not found at 4", err, teamVersion(db, 1))
		}
	})
}

// Each statement failing fails the read or change, and a failed change
// leaves the team's version, the sync and the log as they were.
func TestTeamWorkspaceGitSyncFailsWithItsStatements(t *testing.T) {
	for _, c := range []struct{ kind, table string }{
		{"create", "addon_teams_workspace_git_syncs"}, {"create", "addon_teams_management_activities"},
	} {
		forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r stored) {
			seedTeams(t, db)
			failTeamStatement(t, db, c.kind, c.table, 0)
			if _, err := r.SaveTeamWorkspaceGitSync(context.Background(), teamSync(1, 1, tsBackend, tsAlice, "acme/skills"), 1, act()); !errors.Is(err, errTeamDB) {
				t.Errorf("%s %s failing a save answered %v", c.kind, c.table, err)
			}
			if teamVersion(db, 1) != 1 || countTeamRows(db, &teammodel.TeamWorkspaceGitSync{}, "1 = 1") != 0 {
				t.Errorf("a failed save left version %d and a sync", teamVersion(db, 1))
			}
		})
	}
	for _, c := range []struct{ kind, table string }{
		{"delete", "addon_teams_workspace_git_syncs"}, {"create", "addon_teams_management_activities"},
	} {
		forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r stored) {
			seedTeams(t, db)
			db.Create(&teammodel.TeamWorkspaceGitSync{ID: 1, TeamID: 1, TeamWorkspaceID: tsBackend, UserID: tsAlice})
			failTeamStatement(t, db, c.kind, c.table, 0)
			if _, err := r.DeleteTeamWorkspaceGitSync(context.Background(), tsAlice, 1, tsBackend, 1, act()); !errors.Is(err, errTeamDB) {
				t.Errorf("%s %s failing a stop answered %v", c.kind, c.table, err)
			}
			if teamVersion(db, 1) != 1 || countTeamRows(db, &teammodel.TeamWorkspaceGitSync{}, "1 = 1") != 1 {
				t.Errorf("a failed stop left version %d, or took the sync", teamVersion(db, 1))
			}
		})
	}
	for _, c := range []struct {
		table string
		read  func(r stored) error
	}{
		{"addon_teams_workspace_git_syncs", func(r stored) error {
			_, err := r.GetTeamWorkspaceGitSync(context.Background(), tsAlice, 1, tsBackend)
			return err
		}},
		{"addon_teams_workspace_git_syncs", func(r stored) error {
			_, err := r.ListFailedTeamGitSyncAccounts(context.Background())
			return err
		}},
		{"addon_teams_workspace_git_syncs", func(r stored) error {
			_, err := r.HasFailedTeamGitSync(context.Background(), tsAlice)
			return err
		}},
	} {
		forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r stored) {
			seedTeams(t, db)
			failTeamStatement(t, db, "query", c.table, 0)
			if err := c.read(r); !errors.Is(err, errTeamDB) {
				t.Errorf("a %s query failing answered %v", c.table, err)
			}
		})
	}
}
