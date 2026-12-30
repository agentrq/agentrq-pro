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
	"github.com/agentrq/agentrq-pro/internal/organization"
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

// importing adds the team id for Erin, out of the file of a team 9.
func importing(db *gorm.DB, r *Repo, id, organization int64) error {
	return db.Transaction(func(tx *gorm.DB) error {
		ctx, r := r.In(tx)
		if err := r.LockAccount(ctx, tsErin); err != nil {
			return err
		}
		return r.AddImportedTeam(ctx, teammodel.Team{ID: id, Name: "moved", CreatedAt: teamT0}, teammodel.TeamMember{ID: id + 1000, TeamID: id, UserID: tsErin},
			teammodel.OrganizationTeam{OrganizationID: organization, FileTeamID: 9, TeamID: id, CreatedAt: teamT0}, teammodel.TeamManagementActivity{ID: id + 2000, CreatedAt: teamT0})
	})
}

// What an import brings in is there after it, under the account's lock, and
// the next one finds it.
func TestAnImportedTeam(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		seedAccounts(t, db)
		rows := []any{&userRow{ID: tsErin, Name: "Erin", Email: "erin@x.io"}, &PanoDoc{ID: 70, UserID: tsErin, Title: "Plan", ExpiresAt: teamT0.Add(time.Hour)}, &PanoDoc{ID: 71, UserID: tsErin, ExpiresAt: teamT0.Add(-time.Hour)},
			&Workspace{ID: 500, UserID: tsErin, Name: "site"}, &Workspace{ID: 501, UserID: tsErin, Name: "site-2", ForkOfID: 500},
			&teammodel.ImportedWorkspace{UserID: tsErin, FileWorkspaceID: 10, WorkspaceID: 500}, &teammodel.ImportedWorkspace{UserID: tsErin, FileWorkspaceID: 11, WorkspaceID: 404}}
		for _, row := range rows {
			if err := db.Create(row).Error; err != nil {
				t.Fatal(err)
			}
		}
		act := func(id int64) teammodel.TeamManagementActivity {
			return teammodel.TeamManagementActivity{ID: id, TeamID: 50, ActorUserID: tsErin, CreatedAt: teamT0, Action: teammodel.TeamActivityWorkspaceShared}
		}
		if was, err := r.TeamOfFile(t.Context(), tsErin, 9); err != nil || was.OrganizationID != tsErin || was.TeamID != 0 {
			t.Errorf("before, the file's team is %+v, %v", was, err)
		}
		if err := importing(db, r, 50, tsErin); err != nil {
			t.Fatal(err)
		}
		if was, err := r.TeamOfFile(t.Context(), tsErin, 9); err != nil || was.TeamID != 50 || was.Name != "moved" || !was.Member || was.Colleagues != nil {
			t.Errorf("the file's team is %+v, %v", was, err)
		}
		// Another organization is not told of it, but for whoever is in it: one
		// their own made of the file comes first.
		if was, err := r.TeamOfFile(t.Context(), tsBob, 9); err != nil || was.TeamID != 0 {
			t.Errorf("for Bob the file's team is %+v, %v", was, err)
		}
		if err := db.Create(&teammodel.TeamMember{ID: 59, TeamID: 50, UserID: tsBob}).Error; err != nil {
			t.Fatal(err)
		}
		if was, err := r.TeamOfFile(t.Context(), tsBob, 9); err != nil || was.TeamID != 50 || !was.Member {
			t.Errorf("once Bob joined, the file's team is %+v, %v", was, err)
		}
		own := teammodel.OrganizationTeam{OrganizationID: tsBob, FileTeamID: 9, TeamID: 1}
		if err := db.Create(&own).Error; err != nil {
			t.Fatal(err)
		}
		if was, err := r.TeamOfFile(t.Context(), tsBob, 9); err != nil || was.TeamID != 1 || !was.Member {
			t.Errorf("with one of his own, the file's team is %+v, %v", was, err)
		}
		if err := errors.Join(db.Where("organization_id = ?", tsBob).Delete(&own).Error, db.Delete(&teammodel.TeamMember{ID: 59}).Error); err != nil {
			t.Fatal(err)
		}
		into := func(user int64) error {
			return db.Transaction(func(tx *gorm.DB) error {
				ctx, r := r.In(tx)
				return errors.Join(r.HoldTeam(ctx, 50), r.AddToTeam(ctx, 50, user, teamT0), r.AddTeamWorkspaces(ctx, nil), r.AddImportedRows(ctx, nil),
					r.AddImportedRows(ctx, []teammodel.ImportedRow{{TeamID: 50, FileID: 1, RowID: 860}}),
					r.AddTeamWorkspaces(ctx, []teammodel.TeamWorkspace{{ID: 860, TeamID: 50, Name: "Site", NameKey: "site", Version: 1}}),
					r.AddTeamSkill(ctx, teammodel.TeamSkill{ID: 870, TeamWorkspaceID: 860, Name: "ship", Description: "Ships."}, []teammodel.TeamSkillFile{{ID: 871, Path: "SKILL.md", SizeBytes: 3, StorageID: "t-1/2/3", Version: 1}}),
					r.AddShare(ctx, teammodel.WorkspaceShare{ID: 862, TeamID: 50, TeamWorkspaceID: 860, WorkspaceID: 500, UserID: user}, act(863)),
					r.AddDocShare(ctx, teammodel.PanoDocShare{ID: 864, TeamID: 50, DocID: 70, UserID: user}, act(865)),
					r.RecordImport(ctx, act(866)))
			})
		}
		if err := into(tsBob); !errors.Is(err, addon.ErrNotFound) {
			t.Errorf("somebody else adds to the team: %v", err)
		}
		if err := into(tsErin); err != nil {
			t.Fatal(err)
		}
		state, err := r.ImportState(t.Context(), tsErin, 50, teamT0)
		if err != nil || state.Teams != 2 || !slices.Equal(state.MemberIDs, []int64{tsErin}) || !slices.Equal(state.Colleagues, []int64{tsErin}) || len(state.TeamWorkspaces) != 1 || state.TeamWorkspaces[0].NameKey != "site" || len(state.Skills) != 1 || state.Skills[0].Name != "ship" || state.Skills[0].ID != 870 || !maps.Equal(state.Rows, map[int64]int64{1: 860}) ||
			len(state.Shares) != 1 || state.Shares[0].WorkspaceID != 500 || len(state.DocShares) != 1 || state.DocShares[0].DocID != 70 ||
			len(state.Workspaces) != 2 || state.Workspaces[501].Name != "site-2" || state.Workspaces[501].ForkOfID != 500 || !maps.Equal(state.Docs, map[int64]string{70: "Plan"}) || !maps.Equal(state.Files, map[int64]int64{10: 500}) {
			t.Errorf("the account has %+v, %v", state, err)
		}
		var skill teammodel.TeamSkill
		var files []teammodel.TeamSkillFile
		if err := errors.Join(db.Take(&skill, 870).Error, db.Find(&files, "skill_id = ?", 870).Error); err != nil || skill.FileCount != 1 || skill.TotalBytes != 3 || skill.Description != "Ships." || len(files) != 1 || files[0].StorageID != "t-1/2/3" {
			t.Errorf("the skill is %+v with %+v, %v", skill, files, err)
		}
	})
}

// A team is a file's for the whole organization: a colleague finds whom to ask,
// two imports at once make one team, and once nobody of it is in the team, or
// the team is gone, the file makes another.
func TestAFilesTeamIsItsOrganizations(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		seedAccounts(t, db)
		if err := db.Create(&userRow{ID: tsErin, Name: "Erin", Email: "erin@x.io"}).Error; err != nil {
			t.Fatal(err)
		}
		const acme = int64(9000)
		down := false
		organization.Have(&organization.Reader{
			Of: func(*gorm.DB, int64) (int64, error) { return acme, nil },
			Accounts: func(*gorm.DB, int64) ([]int64, error) {
				if down {
					return nil, errTeamDB
				}
				return []int64{tsErin, tsAlice}, nil
			},
		})
		t.Cleanup(func() { organization.Have(nil) })
		if err := importing(db, r, 50, acme); err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&teammodel.TeamMember{ID: 51, TeamID: 50, UserID: tsBob}).Error; err != nil {
			t.Fatal(err)
		}
		if was, err := r.TeamOfFile(t.Context(), tsAlice, 9); err != nil || was.TeamID != 50 || was.Member || !slices.Equal(was.Colleagues, []int64{tsErin}) {
			t.Errorf("for a colleague the file's team is %+v, %v", was, err)
		}
		if err := importing(db, r, 60, acme); !errors.Is(err, limit.ErrMeanwhile) {
			t.Errorf("a second one at the same time: %v", err)
		}
		down = true
		if _, err := r.TeamOfFile(t.Context(), tsAlice, 9); !errors.Is(err, errTeamDB) {
			t.Errorf("with no organizations read: %v", err)
		}
		if err := importing(db, r, 60, acme); !errors.Is(err, errTeamDB) {
			t.Errorf("a second one with none read: %v", err)
		}
		down = false
		// Only Bob, who is of no organization of hers, is left in it.
		if err := db.Where("team_id = ? AND user_id = ?", 50, tsErin).Delete(&teammodel.TeamMember{}).Error; err != nil {
			t.Fatal(err)
		}
		if was, err := r.TeamOfFile(t.Context(), tsErin, 9); err != nil || was.Member || was.Colleagues != nil {
			t.Errorf("once she left, the file's team is %+v, %v", was, err)
		}
		// A colleague makes the file's team theirs between the read and the
		// write of this one.
		name := "test:meanwhile"
		if err := db.Callback().Update().Before("gorm:update").Register(name, func(tx *gorm.DB) {
			if tx.Statement.Table == "addon_teams_organization_teams" {
				tx.AddError(tx.Session(&gorm.Session{NewDB: true}).Exec("UPDATE addon_teams_organization_teams SET team_id = 1 WHERE file_team_id = 9").Error)
			}
		}); err != nil {
			t.Fatal(err)
		}
		err := importing(db, r, 60, acme)
		if err := db.Callback().Update().Remove(name); err != nil {
			t.Fatal(err)
		}
		if !errors.Is(err, limit.ErrMeanwhile) {
			t.Errorf("with a colleague's at the same moment: %v", err)
		}
		if err := importing(db, r, 60, acme); err != nil {
			t.Errorf("another: %v", err)
		}
		if was, err := r.TeamOfFile(t.Context(), tsErin, 9); err != nil || was.TeamID != 60 || !was.Member {
			t.Errorf("the file's team is then %+v, %v", was, err)
		}
		if err := db.Transaction(func(tx *gorm.DB) error {
			_, err := r.deleteTeamRows(tx, 60, teammodel.TeamManagementActivity{ID: 61, TeamID: 60, CreatedAt: teamT0})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if was, err := r.TeamOfFile(t.Context(), tsErin, 9); err != nil || was.TeamID != 0 {
			t.Errorf("once it is deleted, %+v, %v", was, err)
		}
	})
}

// An organization that is full refuses, and one that changed meanwhile is an
// error, so that the import runs again.
func TestAnImportedTeamTakesAPlace(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		seedAccounts(t, db)
		if err := db.Create(&userRow{ID: tsErin, Name: "Erin", Email: "erin@x.io"}).Error; err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { limit.Keep(nil) })
		var meanwhile error
		limit.Keep(func(*gorm.DB, int64, []int64, limit.Kind) (int64, int64, error) { return 1, 1, meanwhile })
		var refused *addon.Refusal
		if err := importing(db, r, 70, tsErin); !errors.As(err, &refused) {
			t.Errorf("a full organization: %v", err)
		}
		meanwhile = limit.ErrMeanwhile
		if err := importing(db, r, 70, tsErin); !errors.Is(err, limit.ErrMeanwhile) || errors.As(err, new(*addon.Refusal)) {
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
			return r.AddTeamWorkspaces(ctx, []teammodel.TeamWorkspace{{ID: 90, TeamID: 3, Name: "x", NameKey: "x"}})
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
