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

// A person's own workspace and Pano doc are found for them alone, a doc
// until it expires, and a task for anyone.
func TestReadingTheServersRows(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		ctx := context.Background()
		for _, row := range []any{
			&Workspace{ID: 100, UserID: 10, Name: "api", Description: "Ship."},
			&PanoDoc{ID: 7, UserID: 10, Title: "Plan", ExpiresAt: teamT0.Add(time.Hour)},
			&taskRow{ID: 5, UserID: 10, WorkspaceID: 100, Title: "Fix", Status: "ongoing", CreatedAt: teamT0, UpdatedAt: teamT0},
		} {
			if err := db.Create(row).Error; err != nil {
				t.Fatal(err)
			}
		}

		if ws, err := r.OwnWorkspace(ctx, 100, 10); err != nil || ws.Name != "api" || ws.Description != "Ship." {
			t.Errorf("their workspace is %+v (%v)", ws, err)
		}
		if doc, err := r.OwnPanoDoc(ctx, 10, 7, teamT0); err != nil || doc.Title != "Plan" {
			t.Errorf("their doc is %+v (%v)", doc, err)
		}
		if task, err := r.GetTask(ctx, 5); err != nil || task.WorkspaceID != 100 || task.Title != "Fix" {
			t.Errorf("the task is %+v (%v)", task, err)
		}

		for what, read := range map[string]func() error{
			"someone else's workspace": func() error { _, err := r.OwnWorkspace(ctx, 100, 11); return err },
			"someone else's doc":       func() error { _, err := r.OwnPanoDoc(ctx, 11, 7, teamT0); return err },
			"an expired doc":           func() error { _, err := r.OwnPanoDoc(ctx, 10, 7, teamT0.Add(time.Hour)); return err },
			"no task":                  func() error { _, err := r.GetTask(ctx, 6); return err },
		} {
			if err := read(); !errors.Is(err, addon.ErrNotFound) {
				t.Errorf("%s: %v, want not found", what, err)
			}
		}
	})
}

// An open invitation holds a seat for its address once, until the address is
// an account's, the invitation ends, or it is the address being asked about.
func TestTheSeatsInvitationsHold(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		ctx := context.Background()
		if err := db.Create(&userRow{ID: 11, Name: "Bob", Email: "Bob@x.test"}).Error; err != nil {
			t.Fatal(err)
		}
		ended := teamT0
		accepted, revoked, twice := invitation(3, "in@x.test", teamT0), invitation(4, "out@x.test", teamT0), invitation(6, "new@x.test", teamT0)
		accepted.AcceptedAt, revoked.RevokedAt, twice.TeamID = &ended, &ended, 2
		for _, inv := range []teammodel.TeamInvitation{
			invitation(1, "new@x.test", teamT0), invitation(2, "bob@x.test", teamT0), accepted, revoked,
			invitation(5, "late@x.test", teamT0.Add(-8*24*time.Hour)), twice, invitation(7, "asked@x.test", teamT0),
		} {
			if err := db.Create(&inv).Error; err != nil {
				t.Fatal(err)
			}
		}
		if n, err := r.InvitedSeats(ctx, "asked@x.test", teamT0); err != nil || n != 1 {
			t.Errorf("%d seats held (%v), want new@x.test's alone", n, err)
		}
		if n, err := r.InvitedSeats(ctx, "other@x.test", teamT0); err != nil || n != 2 {
			t.Errorf("%d seats held (%v), want new@x.test's and asked@x.test's", n, err)
		}
	})
}

// An invitation that ran out is counted once, the oldest first: not one
// accepted, or revoked before it ran out.
func TestExpiredInvitationsAreCountedOnce(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		ctx := context.Background()
		week := 7 * 24 * time.Hour
		before, after := teamT0.Add(-week-time.Hour), teamT0
		accepted, revoked, replaced := invitation(3, "in@x.test", teamT0.Add(-week)), invitation(4, "out@x.test", teamT0.Add(-week)), invitation(5, "again@x.test", teamT0.Add(-week))
		accepted.AcceptedAt, revoked.RevokedAt, replaced.RevokedAt = &before, &before, &after
		for _, inv := range []teammodel.TeamInvitation{
			invitation(1, "second@x.test", teamT0.Add(-week-time.Hour)), invitation(2, "first@x.test", teamT0.Add(-week-2*time.Hour)),
			accepted, revoked, replaced, invitation(6, "open@x.test", teamT0),
		} {
			if err := db.Create(&inv).Error; err != nil {
				t.Fatal(err)
			}
		}
		sweep := func(limit int) []int64 {
			t.Helper()
			marked, err := r.MarkExpiredTeamInvitations(ctx, teamT0, limit)
			if err != nil {
				t.Fatal(err)
			}
			ids := []int64{}
			for _, inv := range marked {
				ids = append(ids, inv.ID)
			}
			return ids
		}
		for _, want := range [][]int64{{2, 1}, {5}, {}} {
			if got := sweep(2); !slices.Equal(got, want) {
				t.Errorf("counted %v, want %v", got, want)
			}
		}
	})
}

// A sweep fails with its read, or with its first write that does, naming
// what it had marked by then.
func TestCountingExpiredInvitationsFailsWithItsStatements(t *testing.T) {
	for _, c := range []struct {
		kind   string
		skip   int
		marked int
	}{{"query", 0, 0}, {"update", 1, 1}} {
		t.Run(c.kind, func(t *testing.T) {
			forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
				for id, email := range map[int64]string{1: "a@x.test", 2: "b@x.test"} {
					inv := invitation(id, email, teamT0.Add(-8*24*time.Hour))
					if err := db.Create(&inv).Error; err != nil {
						t.Fatal(err)
					}
				}
				failTeamStatement(t, db, c.kind, "addon_teams_invitations", c.skip)
				if marked, err := r.MarkExpiredTeamInvitations(context.Background(), teamT0, 10); !errors.Is(err, errTeamDB) || len(marked) != c.marked {
					t.Errorf("gave %d and %v, want %d and the statement's error", len(marked), err, c.marked)
				}
			})
		})
	}
}

// LockTeam holds a team's row and leaves its version; a team that is gone is
// not found.
func TestLockTeam(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, _ *Repo) {
		lock := func(id int64) error { return db.Transaction(func(tx *gorm.DB) error { return LockTeam(tx, id) }) }
		if err := lock(1); err != nil || teamVersion(db, 1) != 1 {
			t.Errorf("locking gave %v, the team at version %d", err, teamVersion(db, 1))
		}
		if err := lock(9); !errors.Is(err, addon.ErrNotFound) {
			t.Errorf("locking no team gave %v", err)
		}
		failTeamStatement(t, db, "raw", "", 0)
		if err := lock(1); !errors.Is(err, errTeamDB) {
			t.Errorf("a failed lock gave %v", err)
		}
	})
}
