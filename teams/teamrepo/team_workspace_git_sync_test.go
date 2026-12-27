// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamrepo

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/teams/teammodel"
)

// teamSync is a git sync of the team workspace tw, set by user.
func teamSync(id, teamID, tw, user int64, repo string) teammodel.TeamWorkspaceGitSync {
	return teammodel.TeamWorkspaceGitSync{ID: id, CreatedAt: teamT0, UpdatedAt: teamT0, TeamID: teamID, TeamWorkspaceID: tw, UserID: user, Provider: "github", Repo: repo, Branch: "agentrq"}
}

// A restart tries again each account whose last push failed, a team
// workspace's by the member it pushes as, once each; a workspace's own sync
// is the server's to list, not the team's.
func TestFailedGitSyncAccountsIncludeTeamWorkspaces(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		ctx := context.Background()
		for _, row := range []any{
			&gitSyncRow{ID: 1, UserID: 30, WorkspaceID: 1, LastError: "boom"},
			&gitSyncRow{ID: 2, UserID: 20, WorkspaceID: 2, LastError: "boom"},
			&gitSyncRow{ID: 3, UserID: 40, WorkspaceID: 3},
			&teammodel.TeamWorkspaceGitSync{ID: 1, TeamID: 1, UserID: 20, TeamWorkspaceID: 1, LastError: "boom"},
			&teammodel.TeamWorkspaceGitSync{ID: 2, TeamID: 1, UserID: 10, TeamWorkspaceID: 2, LastError: "boom"},
			&teammodel.TeamWorkspaceGitSync{ID: 3, TeamID: 1, UserID: 50, TeamWorkspaceID: 3},
		} {
			if err := db.Create(row).Error; err != nil {
				t.Fatal(err)
			}
		}
		if ids, err := r.ListFailedTeamGitSyncAccounts(ctx); err != nil || fmt.Sprint(ids) != "[10 20]" {
			t.Errorf("failed team accounts: %v (%v), want [10 20]", ids, err)
		}
		// One account at a time, as a cluster instance asks when it is
		// routed there: by its own sync, a team workspace's, or none.
		for account, want := range map[int64]bool{30: false, 10: true, 20: true, 40: false, 50: false, 60: false} {
			if team, err := r.HasFailedTeamGitSync(ctx, account); err != nil || team != want {
				t.Errorf("account %d's team sync failed: %v (%v), want %v", account, team, err, want)
			}
		}
	})
}

// The store's own reads and writes: a team workspace has one sync at most,
// none reads as nil, and a transaction keeps all of its writes or none.
func TestTheGitSyncStore(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		seedTeamSkills(t, db)
		ctx := context.Background()
		if row, err := r.GetGitSync(ctx, tsBackend); err != nil || row != nil {
			t.Fatalf("none yet: %+v (%v)", row, err)
		}
		if found, err := r.DeleteGitSync(ctx, tsBackend); err != nil || found {
			t.Errorf("removing none: %v (%v)", found, err)
		}
		boom := errors.New("boom")
		if err := r.Transaction(ctx, func(tx Repository) error {
			if next, err := tx.ChangeTeam(ctx, 1, tsAlice, 1, teamT0); err != nil || next != 2 {
				t.Errorf("moved to %d (%v)", next, err)
			}
			if err := tx.SaveGitSync(ctx, teamSync(1, 1, tsBackend, tsAlice, "acme/skills")); err != nil {
				t.Error(err)
			}
			if err := tx.Record(ctx, act()); err != nil {
				t.Error(err)
			}
			return boom
		}); !errors.Is(err, boom) || teamVersion(db, 1) != 1 || countTeamRows(db, &teammodel.TeamWorkspaceGitSync{}, "1 = 1") != 0 {
			t.Errorf("a failed transaction: %v, version %d", err, teamVersion(db, 1))
		}
		// A second save replaces the first and forgets its push.
		first := teamSync(2, 1, tsBackend, tsAlice, "acme/skills")
		if err := r.SaveGitSync(ctx, first); err != nil {
			t.Fatal(err)
		}
		first.Digest, first.LastCommit, first.LastError = "d0", "c0", "boom"
		if err := r.RecordTeamWorkspaceGitSync(ctx, first); err != nil {
			t.Fatal(err)
		}
		if err := r.SaveGitSync(ctx, teamSync(2, 1, tsBackend, tsAlice, "acme/other")); err != nil {
			t.Fatal(err)
		}
		if row, err := r.GetGitSync(ctx, tsBackend); err != nil || row == nil || row.Repo != "acme/other" ||
			row.Digest != "" || row.LastCommit != "" || row.LastError != "" {
			t.Fatalf("saved twice: %+v (%v)", row, err)
		}
		if found, err := r.DeleteGitSync(ctx, tsBackend); err != nil || !found {
			t.Errorf("removing it: %v (%v)", found, err)
		}
		// A change reaches the syncs of the changer's teams; a push's outcome
		// is stored on its sync.
		row := teamSync(3, 1, tsBackend, tsAlice, "acme/skills")
		if err := r.SaveGitSync(ctx, row); err != nil {
			t.Fatal(err)
		}
		if err := r.SaveGitSync(ctx, teamSync(4, 2, tsInfra, tsCarol, "ops/skills")); err != nil {
			t.Fatal(err)
		}
		row.Digest, row.LastError = "d1", "boom"
		if err := r.RecordTeamWorkspaceGitSync(ctx, row); err != nil {
			t.Fatal(err)
		}
		if rows, err := r.ListTeamWorkspaceGitSyncs(ctx, tsBob); err != nil || len(rows) != 1 || rows[0].Digest != "d1" || rows[0].LastError != "boom" {
			t.Errorf("Bob's team's syncs: %+v (%v)", rows, err)
		}
		failTeamStatement(t, db, "query", "addon_teams_workspace_git_syncs", 0)
		if _, err := r.GetGitSync(ctx, tsBackend); !errors.Is(err, errTeamDB) {
			t.Errorf("a failed read: %v", err)
		}
		if _, err := r.HasFailedTeamGitSync(ctx, tsAlice); !errors.Is(err, errTeamDB) {
			t.Errorf("a failed check: %v", err)
		}
	})
}
