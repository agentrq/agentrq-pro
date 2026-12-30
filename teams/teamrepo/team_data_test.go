// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamrepo

import (
	"errors"
	"maps"
	"slices"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq/backend/addon"
)

// A member reads all of the team that its file holds, whoever's it is, and
// nothing of another team's.
func TestTeamRows(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		seedAccounts(t, db)
		if err := db.Model(&Workspace{}).Where("id = ?", 200).Update("archived_at", teamT0).Error; err != nil {
			t.Fatal(err)
		}
		got, err := r.TeamRows(t.Context(), 1, tsAlice, teamT0)
		if err != nil {
			t.Fatal(err)
		}
		var members, places, shares, docs, others []int64
		for _, m := range got.Members {
			members = append(members, m.UserID)
		}
		for _, w := range got.Workspaces {
			places = append(places, w.ID)
		}
		for _, s := range got.Shares {
			shares = append(shares, s.WorkspaceID)
			if s.UserID != tsAlice {
				others = append(others, s.WorkspaceID)
			}
		}
		for _, d := range got.Docs {
			docs = append(docs, d.DocID)
		}
		if got.Team.ID != 1 || got.Invitations != 3 || !slices.Equal(members, []int64{tsAlice, tsBob}) || !slices.Equal(places, []int64{tsBackend, tsDocs}) ||
			!slices.Contains(others, 200) || !slices.Contains(shares, 100) || !slices.Equal(docs, []int64{7, 8}) || !slices.Equal(got.GitSyncs, []int64{tsBackend, tsDocs}) {
			t.Errorf("the team %d has %d invitations, members %v, team workspaces %v, shares %v, docs %v, Git Sync %v", got.Team.ID, got.Invitations, members, places, shares, docs, got.GitSyncs)
		}
		if len(got.Skills) != 3 || got.Skills[0].Name != "deploy" {
			t.Errorf("skills %+v", got.Skills)
		}
		// The name of an archived one is its owner's to see.
		if _, archived := got.Names[200]; archived || got.Names[100] == "" {
			t.Errorf("the shared workspaces are called %v", got.Names)
		}
		// Those long expired are no longer open.
		if got, err := r.TeamRows(t.Context(), 1, tsBob, teamT0.AddDate(1, 0, 0)); err != nil || got.Invitations != 0 {
			t.Errorf("a year on, %d are invited, %v", got.Invitations, err)
		}
		for name, ask := range map[string][2]int64{"somebody not in it": {1, tsErin}, "of no team": {404, tsAlice}, "a member of a team that is gone": {99, tsCarol}} {
			if got, err := r.TeamRows(t.Context(), ask[0], ask[1], teamT0); !errors.Is(err, addon.ErrNotFound) || got.Team.Name != "" || len(got.Members)+len(got.Shares) != 0 {
				t.Errorf("%s reads %+v, %v", name, got, err)
			}
		}
		failTeamStatement(t, db, "query", "addon_teams_skills", 0)
		if _, err := r.TeamRows(t.Context(), 1, tsAlice, teamT0); !errors.Is(err, errTeamDB) {
			t.Errorf("skills that cannot be read: %v", err)
		}
	})
}

// The record of an export is a member's: whoever left meanwhile gets no file.
func TestRecordExport(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		seedAccounts(t, db)
		act := teammodel.TeamManagementActivity{ID: 900, TeamID: 1, ActorUserID: tsBob, Action: teammodel.TeamActivityTeamExported, CreatedAt: teamT0}
		if err := r.RecordExport(t.Context(), act); err != nil {
			t.Fatal(err)
		}
		act.ID, act.ActorUserID = 901, tsErin
		if err := r.RecordExport(t.Context(), act); !errors.Is(err, addon.ErrNotFound) {
			t.Errorf("somebody not in it: %v", err)
		}
		var ids []int64
		if err := db.Model(&act).Where("action = ?", teammodel.TeamActivityTeamExported).Pluck("id", &ids).Error; err != nil || !slices.Equal(ids, []int64{900}) {
			t.Errorf("recorded %v, %v", ids, err)
		}
	})
}

func TestAccountTeams(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		seedAccounts(t, db)
		if got, err := r.AccountTeams(t.Context(), tsErin); err != nil || len(got) != 1 || got[0].ID != 3 || got[0].Name != "solo" {
			t.Errorf("Erin is in %+v, %v", got, err)
		}
	})
}

// What an account's workspaces were called is kept as its last file has it, an
// account's own.
func TestKeepImportedWorkspaces(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		keep := func(rows ...teammodel.ImportedWorkspace) {
			t.Helper()
			if err := r.KeepImportedWorkspaces(t.Context(), rows); err != nil {
				t.Fatal(err)
			}
		}
		keep()
		keep(teammodel.ImportedWorkspace{UserID: tsErin, FileWorkspaceID: 10, WorkspaceID: 500}, teammodel.ImportedWorkspace{UserID: tsErin, FileWorkspaceID: 11, WorkspaceID: 501})
		keep(teammodel.ImportedWorkspace{UserID: tsErin, FileWorkspaceID: 10, WorkspaceID: 502}, teammodel.ImportedWorkspace{UserID: tsBob, FileWorkspaceID: 10, WorkspaceID: 200})
		var rows []teammodel.ImportedWorkspace
		if err := db.Order("workspace_id").Find(&rows).Error; err != nil || !slices.Equal(rows, []teammodel.ImportedWorkspace{{UserID: tsBob, FileWorkspaceID: 10, WorkspaceID: 200}, {UserID: tsErin, FileWorkspaceID: 11, WorkspaceID: 501}, {UserID: tsErin, FileWorkspaceID: 10, WorkspaceID: 502}}) {
			t.Errorf("kept %+v, %v", rows, err)
		}
	})
}

// What an import brings in is there after it, under the account's lock, and
// the next one finds it.
func TestAnImportedTeam(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		seedAccounts(t, db)
		rows := []any{&userRow{ID: tsErin, Name: "Erin", Email: "erin@x.io"}, &PanoDoc{ID: 70, UserID: tsErin, Title: "Plan", ExpiresAt: teamT0.Add(time.Hour)}, &PanoDoc{ID: 71, UserID: tsErin, ExpiresAt: teamT0.Add(-time.Hour)},
			&Workspace{ID: 500, UserID: tsErin, Name: "site"}, &Workspace{ID: 501, UserID: tsErin, Name: "site-2", ForkOfID: 500}}
		for _, row := range rows {
			if err := db.Create(row).Error; err != nil {
				t.Fatal(err)
			}
		}
		act := func(id int64) teammodel.TeamManagementActivity {
			return teammodel.TeamManagementActivity{ID: id, TeamID: 50, ActorUserID: tsErin, CreatedAt: teamT0, Action: teammodel.TeamActivityWorkspaceShared}
		}
		add := func(id int64) error {
			return db.Transaction(func(tx *gorm.DB) error {
				ctx, r := r.In(tx)
				if err := r.LockAccount(ctx, tsErin); err != nil {
					return err
				}
				return r.AddImportedTeam(ctx, teammodel.Team{ID: id, Name: "moved", CreatedAt: teamT0}, teammodel.TeamMember{ID: id + 1000, TeamID: id, UserID: tsErin},
					teammodel.ImportedTeam{UserID: tsErin, FileTeamID: 9, TeamID: id}, teammodel.TeamManagementActivity{ID: id + 2000, CreatedAt: teamT0})
			})
		}
		if err := add(50); err != nil {
			t.Fatal(err)
		}
		into := func(user int64) error {
			return db.Transaction(func(tx *gorm.DB) error {
				ctx, r := r.In(tx)
				return errors.Join(r.AddToTeam(ctx, 50, user, teamT0),
					r.AddTeamWorkspace(ctx, teammodel.TeamWorkspace{ID: 860, TeamID: 50, Name: "Site", NameKey: "site", Version: 1}, act(861)),
					r.AddShare(ctx, teammodel.WorkspaceShare{ID: 862, TeamID: 50, TeamWorkspaceID: 860, WorkspaceID: 500, UserID: user}, act(863)),
					r.AddDocShare(ctx, teammodel.PanoDocShare{ID: 864, TeamID: 50, DocID: 70, UserID: user}, act(865)))
			})
		}
		if err := into(tsBob); !errors.Is(err, addon.ErrNotFound) {
			t.Errorf("somebody else adds to the team: %v", err)
		}
		if err := into(tsErin); err != nil {
			t.Fatal(err)
		}
		state, err := r.AccountState(t.Context(), tsErin, teamT0)
		if err != nil || state.Teams != 2 || !maps.Equal(state.Imported, map[int64]int64{9: 50}) || len(state.TeamWorkspaces) != 1 || state.TeamWorkspaces[0].NameKey != "site" ||
			len(state.Shares) != 1 || state.Shares[0].WorkspaceID != 500 || len(state.DocShares) != 1 || state.DocShares[0].DocID != 70 ||
			len(state.Workspaces) != 2 || state.Workspaces[501].Name != "site-2" || state.Workspaces[501].ForkOfID != 500 || !maps.Equal(state.Docs, map[int64]string{70: "Plan"}) || !maps.Equal(state.Names, map[int64]string{50: "moved"}) {
			t.Errorf("the account has %+v, %v", state, err)
		}
		// Of a team it left, there is nothing to add to.
		if err := db.Where("team_id = ? AND user_id = ?", 50, tsErin).Delete(&teammodel.TeamMember{}).Error; err != nil {
			t.Fatal(err)
		}
		if state, err := r.AccountState(t.Context(), tsErin, teamT0); err != nil || !state.Left[9] || len(state.Imported)+len(state.Names)+len(state.TeamWorkspaces)+len(state.Shares)+len(state.DocShares) != 0 {
			t.Errorf("after it left, %+v, %v", state, err)
		}
	})
}

// The teams of earlier imports are held, and one that is gone stays known, so
// that no later file brings it back.
func TestLockImportedTeams(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		seedAccounts(t, db)
		for _, row := range []any{&teammodel.ImportedTeam{UserID: tsErin, FileTeamID: 8, TeamID: 404}, &teammodel.ImportedTeam{UserID: tsErin, FileTeamID: 9, TeamID: 3}, &teammodel.ImportedTeam{UserID: tsBob, FileTeamID: 9, TeamID: 1}} {
			if err := db.Create(row).Error; err != nil {
				t.Fatal(err)
			}
		}
		if err := r.LockImportedTeams(t.Context(), tsErin); err != nil {
			t.Fatal(err)
		}
		if state, err := r.AccountState(t.Context(), tsErin, teamT0); err != nil || !maps.Equal(state.Imported, map[int64]int64{9: 3}) || !maps.Equal(state.Left, map[int64]bool{8: true}) {
			t.Errorf("Erin has %v and left %v, %v", state.Imported, state.Left, err)
		}
		failTeamStatement(t, db, "raw", "", 0)
		if err := r.LockImportedTeams(t.Context(), tsErin); !errors.Is(err, errTeamDB) {
			t.Errorf("one that cannot be held: %v", err)
		}
		failTeamStatement(t, db, "query", "addon_teams_teams", 0)
		if err := r.LockImportedTeams(t.Context(), tsErin); !errors.Is(err, errTeamDB) {
			t.Errorf("teams that cannot be read: %v", err)
		}
	})
}

// An organization that is full refuses, and one that changed meanwhile is an
// error, so that the import runs again.
func TestAnImportedTeamTakesAPlace(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		t.Cleanup(func() { limit.Keep(nil) })
		var meanwhile error
		limit.Keep(func(*gorm.DB, int64, []int64, limit.Kind) (int64, int64, error) { return 1, 1, meanwhile })
		add := func() error {
			return db.Transaction(func(tx *gorm.DB) error {
				ctx, r := r.In(tx)
				return r.AddImportedTeam(ctx, teammodel.Team{ID: 70, Name: "moved"}, teammodel.TeamMember{ID: 71, TeamID: 70, UserID: tsAlice},
					teammodel.ImportedTeam{UserID: tsAlice, FileTeamID: 9, TeamID: 70}, teammodel.TeamManagementActivity{ID: 72, CreatedAt: teamT0})
			})
		}
		var refused *addon.Refusal
		if err := add(); !errors.As(err, &refused) {
			t.Errorf("a full organization: %v", err)
		}
		meanwhile = limit.ErrMeanwhile
		if err := add(); !errors.Is(err, limit.ErrMeanwhile) || errors.As(err, new(*addon.Refusal)) {
			t.Errorf("a place taken meanwhile: %v", err)
		}
	})
}

// Nothing of somebody else's is shared, whatever the caller asks.
func TestAnImportSharesTheAccountsOwnAlone(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		seedAccounts(t, db)
		for name, add := range map[string]func(tx *gorm.DB) error{
			"a workspace": func(tx *gorm.DB) error {
				ctx, r := r.In(tx)
				return r.AddShare(ctx, teammodel.WorkspaceShare{ID: 90, TeamID: 3, TeamWorkspaceID: 1, WorkspaceID: 200, UserID: tsErin}, teammodel.TeamManagementActivity{ID: 91})
			},
			"a doc": func(tx *gorm.DB) error {
				ctx, r := r.In(tx)
				return r.AddDocShare(ctx, teammodel.PanoDocShare{ID: 90, TeamID: 3, DocID: 8, UserID: tsErin}, teammodel.TeamManagementActivity{ID: 91})
			},
			"a team that is gone": func(tx *gorm.DB) error {
				ctx, r := r.In(tx)
				return r.AddToTeam(ctx, 404, tsErin, teamT0)
			},
		} {
			if err := db.Transaction(add); !errors.Is(err, addon.ErrNotFound) {
				t.Errorf("%s: %v", name, err)
			}
		}
	})
}

func TestAnImportsWritesFail(t *testing.T) {
	share := teammodel.WorkspaceShare{ID: 90, TeamID: 3, TeamWorkspaceID: 1, WorkspaceID: 200, UserID: tsBob}
	for name, c := range map[string]struct {
		kind, table string
		do          func(tx *gorm.DB, r *Repo) error
	}{
		"a team workspace": {"create", "addon_teams_workspaces", func(tx *gorm.DB, r *Repo) error {
			ctx, r := r.In(tx)
			return r.AddTeamWorkspace(ctx, teammodel.TeamWorkspace{ID: 90, TeamID: 3, Name: "x", NameKey: "x"}, teammodel.TeamManagementActivity{ID: 91})
		}},
		"whose texts it takes": {"row", "addon_teams_workspace_shares", func(tx *gorm.DB, r *Repo) error {
			ctx, r := r.In(tx)
			return r.AddShare(ctx, share, teammodel.TeamManagementActivity{ID: 91})
		}},
		"a share": {"create", "addon_teams_workspace_shares", func(tx *gorm.DB, r *Repo) error {
			ctx, r := r.In(tx)
			return r.AddShare(ctx, share, teammodel.TeamManagementActivity{ID: 91})
		}},
	} {
		t.Run(name, func(t *testing.T) {
			forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
				seedAccounts(t, db)
				failTeamStatement(t, db, c.kind, c.table, 0)
				if err := db.Transaction(func(tx *gorm.DB) error { return c.do(tx, r) }); err == nil {
					t.Error("went through")
				}
			})
		})
	}
}

func TestTeamsWithoutPlace(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		t.Cleanup(func() { limit.Keep(nil) })
		if short, why, err := r.TeamsWithoutPlace(t.Context(), tsAlice, 3); short != 0 || why != "" || err != nil {
			t.Errorf("with no limit, %d %q %v", short, why, err)
		}
		limit.Keep(func(*gorm.DB, int64, []int64, limit.Kind) (int64, int64, error) { return 5, 1, nil })
		if short, why, err := r.TeamsWithoutPlace(t.Context(), tsAlice, 3); short != 1 || why == "" || err != nil {
			t.Errorf("past it, %d %q %v", short, why, err)
		}
	})
}
