// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamrepo

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq/backend/addon"
)

// The addresses open invitations hold seats for, which sign-up counts:
// each open invitation's address once, not one expired, accepted or
// revoked, an address with an account among them.
func TestInvitedEmails(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		ctx, now := context.Background(), time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
		if err := db.Create(&teammodel.Team{ID: 2, Name: "ops", Version: 1}).Error; err != nil {
			t.Fatal(err)
		}
		accepted, revoked := now, now
		for i, inv := range []teammodel.TeamInvitation{
			{TeamID: 1, Email: "new@example.com", ExpiresAt: now.Add(time.Hour)},
			{TeamID: 2, Email: "new@example.com", ExpiresAt: now.Add(time.Hour)}, // the same address: one seat
			{TeamID: 1, Email: "ada@example.com", ExpiresAt: now.Add(time.Hour)}, // has an account
			{TeamID: 1, Email: "gone@example.com", ExpiresAt: now.Add(-time.Hour)},
			{TeamID: 1, Email: "in@example.com", ExpiresAt: now.Add(time.Hour), AcceptedAt: &accepted},
			{TeamID: 1, Email: "no@example.com", ExpiresAt: now.Add(time.Hour), RevokedAt: &revoked},
			{TeamID: 1, Email: "room@example.com", ExpiresAt: now.Add(time.Hour), Unreserved: true}, // made without room
			{TeamID: 2, Email: "ada@example.com", ExpiresAt: now.Add(time.Hour), Unreserved: true},  // held by the other
		} {
			inv.ID, inv.TokenHash, inv.InvitedBy = int64(i+1), string(rune('a'+i)), 10
			if err := db.Create(&inv).Error; err != nil {
				t.Fatal(err)
			}
		}
		emails, err := r.InvitedEmails(ctx, now)
		if err != nil || strings.Join(emails, ",") != "ada@example.com,new@example.com" {
			t.Fatalf("InvitedEmails = %q, %v", emails, err)
		}
		if err := db.Migrator().DropTable(&teammodel.TeamInvitation{}); err != nil {
			t.Fatal(err)
		}
		if _, err := r.InvitedEmails(ctx, now); err == nil {
			t.Fatal("no invitations table")
		}
	})
}

// The emails to an address count for a day from the first, however many send at
// once, and nothing is kept longer.
func TestCountInvitationEmail(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		ctx := context.Background()
		for _, c := range []struct {
			hash  string
			after time.Duration
			want  int64
		}{{"a", 0, 1}, {"a", time.Hour, 2}, {"b", time.Hour, 1}, {"a", 24*time.Hour - time.Second, 3}, {"a", 24 * time.Hour, 1}, {"b", 24 * time.Hour, 2}, {"c", 50 * time.Hour, 1}} {
			if n, err := r.CountInvitationEmail(ctx, c.hash, teamT0.Add(c.after)); n != c.want || err != nil {
				t.Errorf("%+v: %d, %v", c, n, err)
			}
		}
		if n := countTeamRows(db, &teammodel.InvitationEmails{}, "1 = 1"); n != 1 {
			t.Errorf("%d addresses are kept", n)
		}
		var wg sync.WaitGroup
		counted := make([]int64, 6)
		for i := range counted {
			wg.Go(func() { counted[i], _ = r.CountInvitationEmail(ctx, "d", teamT0.Add(50*time.Hour)) })
		}
		wg.Wait()
		slices.Sort(counted)
		if !slices.Equal(counted, []int64{1, 2, 3, 4, 5, 6}) {
			t.Errorf("six at once: %v", counted)
		}
		if err := db.Migrator().DropTable(&teammodel.InvitationEmails{}); err != nil {
			t.Fatal(err)
		}
		if n, err := r.CountInvitationEmail(ctx, "a", teamT0); n != 0 || err == nil {
			t.Errorf("no table: %d, %v", n, err)
		}
	})
}

// A teammate's change reaches the Git Sync of a workspace shared with their
// team: the workspaces shared with each of an account's teams, its own
// among them; one outside every team has none.
func TestListTeamSharedWorkspaces(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		for _, row := range []any{
			&teammodel.Team{ID: 5, Name: "five", Version: 1},
			&teammodel.TeamMember{ID: 11, TeamID: 5, UserID: 1}, &teammodel.TeamMember{ID: 12, TeamID: 5, UserID: 3},
			&teammodel.WorkspaceShare{ID: 1, TeamID: 5, WorkspaceID: 10, UserID: 1},
		} {
			if err := db.Create(row).Error; err != nil {
				t.Fatal(err)
			}
		}
		for user, want := range map[int64]string{3: "[10]", 1: "[10]", 4: "[]"} {
			if ids, err := r.ListTeamSharedWorkspaces(context.Background(), user); err != nil || fmt.Sprint(ids) != want {
				t.Fatalf("workspaces shared with %d's teams: %v, %v; want %s", user, ids, err, want)
			}
		}
	})
}

// The teams each of an account's workspaces is shared with, a fork's
// included through its parent: a share naming the fork itself does not
// list its team twice, and an unshared or archived workspace is not listed.
func TestListWorkspaceTeamNames(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		archived := teamT0
		for _, row := range []any{
			&Workspace{ID: 100, UserID: 10, Name: "backend"},
			&Workspace{ID: 101, UserID: 10, Name: "backend fork", ForkOfID: 100},
			&Workspace{ID: 102, UserID: 10, Name: "unshared"},
			&Workspace{ID: 103, UserID: 10, Name: "archived fork", ForkOfID: 100, ArchivedAt: &archived},
			&teammodel.Team{ID: 2, Name: "ops", Version: 1, CreatedAt: teamT0},
			&teammodel.TeamWorkspace{ID: 50, TeamID: 1, Name: "backend", NameKey: "backend", Version: 1},
			&teammodel.TeamWorkspace{ID: 61, TeamID: 2, Name: "backend", NameKey: "backend", Version: 1},
			&teammodel.WorkspaceShare{ID: 1, TeamID: 1, WorkspaceID: 100, UserID: 10, TeamWorkspaceID: 50},
			&teammodel.WorkspaceShare{ID: 6, TeamID: 2, WorkspaceID: 100, UserID: 10, TeamWorkspaceID: 61},
			&teammodel.WorkspaceShare{ID: 7, TeamID: 2, WorkspaceID: 101, UserID: 10, TeamWorkspaceID: 61},
		} {
			if err := db.Create(row).Error; err != nil {
				t.Fatal(err)
			}
		}
		rows, err := r.ListWorkspaceTeamNames(context.Background(), 10)
		if err != nil {
			t.Fatal(err)
		}
		got := map[int64][]int64{}
		for _, row := range rows {
			if row.TeamName == "" {
				t.Errorf("%+v has no team name", row)
			}
			got[row.WorkspaceID] = append(got[row.WorkspaceID], row.TeamID)
		}
		for id := range got {
			if len(got[id]) != 2 {
				t.Errorf("workspace %d is in teams %v, want two", id, got[id])
			}
		}
		if len(got) != 2 || got[100] == nil || got[101] == nil {
			t.Errorf("listed %v, want 100 and its fork 101 only", got)
		}
	})
}

// The reads of a Pano doc's team shares run on a page load, so none may
// scan a whole table: each is answered from an index. The query plan of
// each statement the store sends is checked, on SQLite.
func TestPanoDocShareQueriesUseAnIndex(t *testing.T) {
	ctx := context.Background()
	db := teamDBs(t)["sqlite"]
	r := storeOver(db, noTeamHooks)
	type statement struct {
		sql  string
		vars []any
	}
	var sent []statement
	capture := func(tx *gorm.DB) {
		sent = append(sent, statement{tx.Statement.SQL.String(), append([]any(nil), tx.Statement.Vars...)})
	}
	if err := db.Callback().Query().After("gorm:query").Register("test:plan", capture); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Row().After("gorm:row").Register("test:plan", capture); err != nil {
		t.Fatal(err)
	}
	const user = int64(482467435371298817)
	notFound := func(err error) error {
		if errors.Is(err, addon.ErrNotFound) {
			return nil
		}
		return err
	}
	for _, tc := range []struct {
		name string
		call func() error
	}{
		{"a doc's shares", func() error { _, err := r.ListPanoDocShares(ctx, 1, user); return err }},
		{"a team's shared docs", func() error { _, err := r.ListTeamPanoDocs(ctx, 9, time.Now()); return err }},
		{"a shared doc's owner, for a teammate", func() error {
			_, err := r.PanoDocOwnerInTeam(ctx, user, 9, 1)
			return notFound(err)
		}},
		{"a shared doc's owner, for a teammate's agent", func() error {
			_, err := r.SharedPanoDocOwner(ctx, user, 1)
			return notFound(err)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sent = nil
			if err := tc.call(); err != nil {
				t.Fatal(err)
			}
			if len(sent) == 0 {
				t.Fatal("sent no statement")
			}
			for _, st := range sent {
				var plan []string
				rows, err := db.Raw("EXPLAIN QUERY PLAN "+st.sql, st.vars...).Rows()
				if err != nil {
					t.Fatal(err)
				}
				for rows.Next() {
					var id, parent, unused int
					var detail string
					if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
						t.Fatal(err)
					}
					plan = append(plan, detail)
				}
				_ = rows.Close()
				// A SEARCH reaches rows by an index's key; a SCAN reads all of
				// a table, or all of an index, which is no better.
				for _, step := range plan {
					if strings.HasPrefix(step, "SCAN ") {
						t.Errorf("the plan scans: %q (plan %v, for %s)", step, plan, st.sql)
					}
				}
			}
		})
	}
}
