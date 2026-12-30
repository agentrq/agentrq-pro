// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamrepo

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq/backend/addon"
)

// A start is never recorded until the first is; then the latest start
// recorded is the one read, and an earlier one leaves it.
func TestTheLastStart(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		ctx := context.Background()
		if at, started, err := r.LastStart(ctx); started || !at.IsZero() || err != nil {
			t.Fatalf("before any start: %v %v %v", at, started, err)
		}
		for _, at := range []time.Time{teamT0, teamT0.Add(time.Hour), teamT0} {
			if err := r.MarkStart(ctx, at); err != nil {
				t.Fatal(err)
			}
		}
		if at, started, err := r.LastStart(ctx); !started || !at.Equal(teamT0.Add(time.Hour)) || err != nil {
			t.Errorf("after the starts: %v %v %v", at, started, err)
		}
	})
}

// Reading or recording a start, or moving the team rows by the resets,
// fails with its statement; a failed move moves none of them.
func TestStartsFailWithTheirStatements(t *testing.T) {
	ctx := context.Background()
	moving := func(r *Repo) error {
		return r.MoveWorkspaceIDs(ctx, []addon.WorkspaceIDReset{{OldID: 100, NewID: 101, UserID: 10}})
	}
	t.Run("finding a share", func(t *testing.T) {
		forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
			failTeamStatement(t, db, "query", "addon_teams_workspace_shares", 0)
			if err := moving(r); !errors.Is(err, errTeamDB) {
				t.Errorf("err = %v", err)
			}
		})
	})
	for _, c := range []struct {
		name, kind, table string
		run               func(r *Repo) error
	}{
		{"reading the last start", "query", "addon_teams_starts", func(r *Repo) error {
			_, _, err := r.LastStart(ctx)
			return err
		}},
		{"recording a start", "create", "addon_teams_starts", func(r *Repo) error { return r.MarkStart(ctx, teamT0) }},
		{"moving the team rows", "update", "addon_teams_memory_exclusions", moving},
		{"holding a shared workspace", "query", "workspaces", moving},
		{"dropping what was made again", "delete", "addon_teams_skill_choices", moving},
		{"keeping its own text", "update", "addon_teams_workspace_shares", moving},
	} {
		t.Run(c.name, func(t *testing.T) {
			forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
				if err := db.Create(&teammodel.WorkspaceShare{ID: 1, TeamID: 1, WorkspaceID: 100, UserID: 10}).Error; err != nil {
					t.Fatal(err)
				}
				failTeamStatement(t, db, c.kind, c.table, 0)
				if err := c.run(r); !errors.Is(err, errTeamDB) {
					t.Errorf("failing %s %s gave %v", c.kind, c.table, err)
				}
				if countTeamRows(db, &teammodel.WorkspaceShare{}, "workspace_id = 100") != 1 {
					t.Error("a failed move moved the share")
				}
			})
		})
	}
}

// The resets move the team rows by their ids, in whatever order the clocks of
// the servers list them, once: moving them again, or by none, changes nothing.
func TestMovingTheTeamRowsByTheResets(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		ctx := context.Background()
		if err := db.Create(&teammodel.WorkspaceShare{ID: 1, TeamID: 1, WorkspaceID: 100, UserID: 10}).Error; err != nil {
			t.Fatal(err)
		}
		if err := r.MoveWorkspaceIDs(ctx, nil); err != nil || countTeamRows(db, &teammodel.WorkspaceShare{}, "workspace_id = 100") != 1 {
			t.Errorf("no reset moved the share, or failed: %v", err)
		}
		resets := []addon.WorkspaceIDReset{{OldID: 101, NewID: 102, UserID: 10}, {OldID: 100, NewID: 101, UserID: 10}}
		for range 2 {
			if err := r.MoveWorkspaceIDs(ctx, resets); err != nil || countTeamRows(db, &teammodel.WorkspaceShare{}, "workspace_id = 102") != 1 {
				t.Errorf("the share is not on the last id: %v", err)
			}
		}
	})
}

// A workspace shared again before its rows move, by an owner who saw it shared
// with nobody, keeps what they did then, and one team's mission and note at
// most. Its other rows still move, and moving again changes nothing.
func TestWhatWasSharedAgainStaysWhenTheRestMoves(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		for _, row := range []any{
			&Workspace{ID: 101, UserID: 10, Name: "backend"},
			&teammodel.WorkspaceShare{ID: 1, TeamID: 1, WorkspaceID: 100, UserID: 10, HideTasks: true},
			&teammodel.WorkspaceShare{ID: 2, TeamID: 2, WorkspaceID: 100, UserID: 10},
			&teammodel.WorkspaceShare{ID: 3, TeamID: 1, WorkspaceID: 101, UserID: 10, OwnSelfLearningNote: true},
			&teammodel.TeamSkillChoice{ID: 1, SkillID: 1, WorkspaceID: 100, UserID: 10, Off: true},
			&teammodel.TeamSkillChoice{ID: 2, SkillID: 2, WorkspaceID: 100, UserID: 10, Off: true},
			&teammodel.TeamSkillChoice{ID: 3, SkillID: 1, WorkspaceID: 101, UserID: 10},
			&teammodel.MemoryExclusion{WorkspaceID: 100, UserID: 10, ExcludedUserID: 20},
			&teammodel.MemoryExclusion{WorkspaceID: 100, UserID: 10, ExcludedUserID: 30},
			&teammodel.MemoryExclusion{WorkspaceID: 101, UserID: 10, ExcludedUserID: 20},
		} {
			if err := db.Create(row).Error; err != nil {
				t.Fatal(err)
			}
		}
		for range 2 {
			if err := r.MoveWorkspaceIDs(context.Background(), []addon.WorkspaceIDReset{{OldID: 100, NewID: 101, UserID: 10}}); err != nil {
				t.Fatal(err)
			}
			var shares []teammodel.WorkspaceShare
			var choices []teammodel.TeamSkillChoice
			if err := errors.Join(db.Order("id").Find(&shares).Error, db.Order("id").Find(&choices).Error); err != nil {
				t.Fatal(err)
			}
			if len(shares) != 2 || shares[0].ID != 2 || shares[0].WorkspaceID != 101 || !shares[0].OwnMission || shares[0].OwnSelfLearningNote ||
				shares[1].ID != 3 || shares[1].HideTasks || shares[1].OwnMission {
				t.Errorf("the shares are %+v", shares)
			}
			if len(choices) != 2 || choices[0].ID != 2 || choices[0].WorkspaceID != 101 || choices[1].ID != 3 {
				t.Errorf("the choices are %+v", choices)
			}
			if n := countTeamRows(db, &teammodel.MemoryExclusion{}, "workspace_id = 101"); n != 2 || countTeamRows(db, &teammodel.MemoryExclusion{}, "workspace_id = 100") != 0 {
				t.Errorf("%d exclusions moved, want 2", n)
			}
		}
	})
}

// Two servers that start at once, while the owner shares the workspace with a
// further team, wait for the share, then move the rows once: the team that
// moves gives neither its mission nor its note beside the one just shared with.
func TestTwoStartsWaitForAShareUnderWay(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		if db.Name() == "sqlite" {
			t.Skip("one writer at a time, and this file is opened without the server's _txlock")
		}
		for _, row := range []any{&Workspace{ID: 101, UserID: 10, Name: "w"}, &teammodel.WorkspaceShare{ID: 1, TeamID: 1, WorkspaceID: 100, UserID: 10}} {
			if err := db.Create(row).Error; err != nil {
				t.Fatal(err)
			}
		}
		errs := make(chan error)
		err := db.Transaction(func(tx *gorm.DB) error {
			if err := lockShareWorkspace(tx, 101, 10, "NOWAIT"); err != nil {
				return err
			}
			for range 2 {
				go func() {
					errs <- r.MoveWorkspaceIDs(context.Background(), []addon.WorkspaceIDReset{{OldID: 100, NewID: 101, UserID: 10}})
				}()
			}
			time.Sleep(200 * time.Millisecond)
			return tx.Create(&teammodel.WorkspaceShare{ID: 2, TeamID: 2, WorkspaceID: 101, UserID: 10}).Error
		})
		if err := errors.Join(err, <-errs, <-errs); err != nil {
			t.Fatal(err)
		}
		if countTeamRows(db, &teammodel.WorkspaceShare{}, "id = 1 AND workspace_id = 101 AND own_mission AND own_self_learning_note") != 1 ||
			countTeamRows(db, &teammodel.WorkspaceShare{}, "id = 2 AND NOT own_mission AND NOT own_self_learning_note") != 1 {
			t.Error("two teams give their mission or note")
		}
	})
}

// Whoever shares a workspace is named once, however many they share.
func TestTheOwnersOfSharedWorkspaces(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		ctx := context.Background()
		if ids, err := r.SharedWorkspaceOwners(ctx); err != nil || ids == nil || len(ids) != 0 {
			t.Errorf("with nothing shared: %v %v", ids, err)
		}
		for i, s := range [][2]int64{{200, 11}, {100, 10}, {101, 10}} {
			if err := db.Create(&teammodel.WorkspaceShare{ID: int64(i + 1), TeamID: 1, WorkspaceID: s[0], UserID: s[1]}).Error; err != nil {
				t.Fatal(err)
			}
		}
		if ids, err := r.SharedWorkspaceOwners(ctx); err != nil || !slices.Equal(ids, []int64{10, 11}) {
			t.Errorf("owners are %v (%v), want 10 and 11", ids, err)
		}
	})
}
