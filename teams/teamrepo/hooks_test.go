// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamrepo

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq/backend/addon"
)

var errHookRefused = errors.New("the add-on refused")

// hookRecorder is the team hooks every add-on registered hears, as the host
// gives them in Deps: it records each call, and what each queued to run
// after commit; the hook named fail refuses.
type hookRecorder struct {
	fail  string
	calls []string
}

func (r *hookRecorder) call(tx *gorm.DB, name string, args ...any) error {
	r.calls = append(r.calls, strings.TrimSpace(name+" "+fmt.Sprint(args...)))
	addon.AfterCommit(tx, func(context.Context) { r.calls = append(r.calls, "after "+name) })
	if name == r.fail {
		return errHookRefused
	}
	return nil
}

func (r *hookRecorder) deps() Deps {
	return Deps{
		LockUser:     lockUser,
		TeamDeleting: func(tx *gorm.DB, teamID int64) error { return r.call(tx, "TeamDeleting", teamID) },
		MemberLeaving: func(tx *gorm.DB, teamID, callerID, userID int64, _ time.Time) error {
			return r.call(tx, "MemberLeaving", teamID, " ", callerID, " ", userID)
		},
		WorkspaceUnshared: func(tx *gorm.DB, teamID, workspaceID, userID int64, _ time.Time) error {
			return r.call(tx, "WorkspaceUnshared", teamID, " ", workspaceID, " ", userID)
		},
		MemberLinked: func(tx *gorm.DB, from teammodel.ImportedMember, userID int64, _ time.Time) error {
			return r.call(tx, "MemberLinked", from.TeamID, " ", from.FileID, " ", userID)
		},
		PanoDocUnshared: func(tx *gorm.DB, teamID, docID int64) error {
			return r.call(tx, "PanoDocUnshared", teamID, " ", docID)
		},
	}
}

// took is the calls since the last, which it forgets.
func (r *hookRecorder) took() string {
	got := strings.Join(r.calls, "; ")
	r.calls = nil
	return got
}

// The team changes run the team hooks of every add-on in their
// transaction, and what those queued once it commits: a workspace leaving a
// team, or hiding its tasks, runs WorkspaceUnshared; a doc leaving it,
// PanoDocUnshared; a member leaving, MemberLeaving; the team going,
// TeamDeleting. A hook refusing refuses the change.
func TestHooksTeamChangesRunTheHooks(t *testing.T) {
	for name, db := range teamDBs(t) {
		t.Run(name, func(t *testing.T) {
			rec := &hookRecorder{}
			r := storeOver(db, rec.deps())
			ctx := context.Background()
			for _, row := range []any{
				&Workspace{ID: 100, UserID: 10, Name: "api"}, &Workspace{ID: 103, UserID: 10, Name: "docs"},
				&PanoDoc{ID: 7, UserID: 10, Title: "plan", ExpiresAt: time.Now().Add(time.Hour)},
				&PanoDoc{ID: 8, UserID: 10, Title: "notes", ExpiresAt: time.Now().Add(time.Hour)},
			} {
				if err := db.Create(row).Error; err != nil {
					t.Fatal(err)
				}
			}
			first := teammodel.TeamMember{ID: 1, TeamID: 1, UserID: 10, CreatedAt: teamT0}
			if err := r.CreateTeam(ctx, teammodel.Team{ID: 1, Name: "core", CreatedAt: teamT0}, first, 0, act()); err != nil || rec.took() != "" {
				t.Fatalf("creating: %v", err)
			}
			if err := db.Create(&teammodel.TeamMember{ID: 2, TeamID: 1, UserID: 11}).Error; err != nil {
				t.Fatal(err)
			}
			v := int64(1)
			share := func(workspaceID int64, hide bool) teammodel.WorkspaceShare {
				return teammodel.WorkspaceShare{ID: testIDs(), TeamID: 1, WorkspaceID: workspaceID, UserID: 10, HideTasks: hide, CreatedAt: teamT0, UpdatedAt: teamT0}
			}
			var err error
			if _, v, err = r.SetWorkspaceShare(ctx, share(100, false), sharedIn(), testIDs, v, act()); err != nil || rec.took() != "" {
				t.Fatalf("sharing: %v", err)
			}
			rec.fail = "WorkspaceUnshared"
			if _, _, err := r.SetWorkspaceShare(ctx, share(100, true), sharedIn(), testIDs, v, act()); !errors.Is(err, errHookRefused) {
				t.Errorf("a refused hiding: %v", err)
			}
			if _, err := deleteWorkspaceShare(ctx, r, 100, 1, 10, v, act()); !errors.Is(err, errHookRefused) {
				t.Errorf("a refused unsharing: %v", err)
			}
			if got := rec.took(); strings.Contains(got, "after") {
				t.Errorf("a refused change ran what its hooks queued: %q", got)
			}
			rec.fail = ""
			if _, v, err = r.SetWorkspaceShare(ctx, share(100, true), sharedIn(), testIDs, v, act()); err != nil {
				t.Fatal(err)
			}
			if got := rec.took(); got != "WorkspaceUnshared 1 100 10; after WorkspaceUnshared" {
				t.Errorf("hiding its tasks ran %q", got)
			}
			// Saved again with its tasks held back, or shared anew so, it runs
			// none.
			if _, v, err = r.SetWorkspaceShare(ctx, share(100, true), sharedIn(), testIDs, v, act()); err != nil || rec.took() != "" {
				t.Fatalf("saving it hidden again: %v", err)
			}
			if _, v, err = r.SetWorkspaceShare(ctx, share(103, true), sharedIn(), testIDs, v, act()); err != nil || rec.took() != "" {
				t.Fatalf("sharing it hidden: %v", err)
			}
			if v, err = deleteWorkspaceShare(ctx, r, 100, 1, 10, v, act()); err != nil {
				t.Fatal(err)
			}
			if got := rec.took(); got != "WorkspaceUnshared 1 100 10; after WorkspaceUnshared" {
				t.Errorf("unsharing ran %q", got)
			}

			for _, id := range []int64{7, 8} {
				if _, v, err = r.SetPanoDocShare(ctx, teammodel.PanoDocShare{ID: testIDs(), DocID: id, TeamID: 1, UserID: 10, CreatedAt: teamT0}, v, act()); err != nil {
					t.Fatal(err)
				}
			}
			rec.fail = "PanoDocUnshared"
			if _, err := r.DeletePanoDocShare(ctx, 7, 1, 10, v, act()); !errors.Is(err, errHookRefused) {
				t.Errorf("a refused doc unsharing: %v", err)
			}
			rec.fail = ""
			rec.took()
			if v, err = r.DeletePanoDocShare(ctx, 7, 1, 10, v, act()); err != nil {
				t.Fatal(err)
			}
			if got := rec.took(); got != "PanoDocUnshared 1 7; after PanoDocUnshared" {
				t.Errorf("unsharing a doc ran %q", got)
			}

			rec.fail = "MemberLeaving"
			if _, _, _, err := removeTeamMember(ctx, r, 1, 11, 11, v, act(), 0); !errors.Is(err, errHookRefused) {
				t.Errorf("a refused leaving: %v", err)
			}
			rec.fail = ""
			rec.took()
			if v, _, _, err = removeTeamMember(ctx, r, 1, 10, 11, v, act(), 0); err != nil {
				t.Fatal(err)
			}
			if got := rec.took(); got != "MemberLeaving 1 10 11; after MemberLeaving" {
				t.Errorf("removing ran %q", got)
			}
			rec.fail = "TeamDeleting"
			if _, err := deleteTeam(ctx, r, 1, 10, v, act()); !errors.Is(err, errHookRefused) {
				t.Errorf("a refused team delete: %v", err)
			}
			if n := countTeamRows(db, &teammodel.Team{}, "id = 1"); n != 1 {
				t.Error("a refused delete deleted the team")
			}
			rec.fail = ""
			rec.took()
			// The last member leaving deletes the team.
			if _, deleted, _, err := removeTeamMember(ctx, r, 1, 10, 10, v, act(), testIDs()); err != nil || !deleted {
				t.Fatalf("the last leaving: %v, %v", deleted, err)
			}
			if got := rec.took(); got != "MemberLeaving 1 10 10; TeamDeleting 1; after MemberLeaving; after TeamDeleting" {
				t.Errorf("the last leaving ran %q", got)
			}
			if n := countTeamRows(db, &teammodel.Team{}, "id = 1"); n != 0 {
				t.Error("the team is still there")
			}
		})
	}
}

// hookWorkspaceRows seeds a row of each of WorkspaceRows naming each of the
// workspaces, and a team activity targeting each.
func hookWorkspaceRows(t *testing.T, db *gorm.DB, workspaceIDs ...int64) {
	t.Helper()
	for i, ws := range workspaceIDs {
		id := int64(i + 1)
		for _, row := range []any{
			&teammodel.WorkspaceShare{ID: id, TeamID: 1, WorkspaceID: ws, UserID: 10, TeamWorkspaceID: 50},
			&teammodel.MemoryExclusion{WorkspaceID: ws, UserID: 10, ExcludedUserID: 11},
			&teammodel.TeamSkillChoice{ID: id, SkillID: 500, WorkspaceID: ws, UserID: 10},
			&teammodel.ImportedWorkspace{UserID: 10, FileWorkspaceID: 9000 + id, WorkspaceID: ws},
			&teammodel.TeamManagementActivity{ID: id, TeamID: 1, ActorUserID: 10, Action: teammodel.TeamActivityWorkspaceShared, TargetWorkspaceID: &ws, Details: "{}"},
		} {
			if err := db.Create(row).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
}

// hookRowsOf counts the rows of each of WorkspaceRows naming workspaceID.
func hookRowsOf(db *gorm.DB, workspaceID int64) []int64 {
	out := make([]int64, len(WorkspaceRows))
	for i, m := range WorkspaceRows {
		out[i] = countTeamRows(db, m, "workspace_id = ?", workspaceID)
	}
	return out
}

// A workspace the server deleted, or moved to another account, takes its
// shares, memory exclusions and team skill choices with it; another's stay. A
// table that cannot be cleared fails the hook, and so the server's delete.
func TestHooksWorkspaceDeletedDropsItsTeamRows(t *testing.T) {
	for how, hook := range map[string]func(tx *gorm.DB) error{
		"deleted": func(tx *gorm.DB) error { return Hooks().WorkspaceDeleted(tx, 100) },
		"moved":   func(tx *gorm.DB) error { return Hooks().WorkspaceMoved(tx, 100, 10, 11) },
	} {
		t.Run(how, func(t *testing.T) {
			forEachTeamDB(t, func(t *testing.T, db *gorm.DB, _ *Repo) {
				hookWorkspaceRows(t, db, 100, 101)
				if err := db.Transaction(hook); err != nil {
					t.Fatal(err)
				}
				if got := fmt.Sprint(hookRowsOf(db, 100)); got != "[0 0 0 0]" {
					t.Errorf("the workspace's rows: %s, want none", got)
				}
				if got := fmt.Sprint(hookRowsOf(db, 101)); got != "[1 1 1 1]" {
					t.Errorf("another workspace's rows: %s, want one each", got)
				}
			})
		})
	}
	for _, m := range WorkspaceRows {
		t.Run(fmt.Sprintf("%T unclearable", m), func(t *testing.T) {
			db := teamDBs(t)["sqlite"]
			if err := db.Migrator().DropTable(m); err != nil {
				t.Fatal(err)
			}
			if err := db.Transaction(func(tx *gorm.DB) error { return Hooks().WorkspaceDeleted(tx, 100) }); err == nil {
				t.Error("cleared a table that is not there")
			}
		})
	}
}

// A reset workspace id moves its team rows and the team log's targets to
// the new id, and leaves another workspace's as they are. Moving again by
// the same reset changes nothing, and a second reset in the same process
// moves every row too: UpdateColumn writes the new id back into the model
// it is given, so a shared model matched nothing the second time.
func TestHooksWorkspaceIDResetMovesItsTeamRows(t *testing.T) {
	const oldID, newID, nextID, otherID = int64(100), int64(900), int64(901), int64(101)
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, _ *Repo) {
		hookWorkspaceRows(t, db, oldID, otherID)
		reset := func(from, to int64) {
			t.Helper()
			if err := db.Transaction(func(tx *gorm.DB) error { return Hooks().WorkspaceIDReset(tx, 10, from, to) }); err != nil {
				t.Fatal(err)
			}
		}
		targets := func() string {
			var acts []teammodel.TeamManagementActivity
			db.Where("target_workspace_id IS NOT NULL").Order("id").Find(&acts)
			out := []string{}
			for _, a := range acts {
				out = append(out, fmt.Sprint(*a.TargetWorkspaceID))
			}
			return strings.Join(out, " ")
		}
		reset(oldID, newID)
		reset(oldID, newID)
		if got := fmt.Sprint(hookRowsOf(db, newID)); got != "[1 1 1 1]" {
			t.Errorf("rows under the new id: %s, want one each", got)
		}
		if got := fmt.Sprint(hookRowsOf(db, oldID)); got != "[0 0 0 0]" {
			t.Errorf("rows left under the old id: %s", got)
		}
		if got := fmt.Sprint(hookRowsOf(db, otherID)); got != "[1 1 1 1]" {
			t.Errorf("another workspace's rows: %s, want one each", got)
		}
		if got := targets(); got != fmt.Sprint(newID, " ", otherID) {
			t.Errorf("the team log targets %s", got)
		}
		reset(newID, nextID)
		if got := fmt.Sprint(hookRowsOf(db, nextID)); got != "[1 1 1 1]" {
			t.Errorf("rows under the id of a second reset: %s, want one each", got)
		}
		if got := targets(); got != fmt.Sprint(nextID, " ", otherID) {
			t.Errorf("after a second reset the team log targets %s", got)
		}
		// Merged into another that has its own of each: those stay.
		if err := db.Transaction(func(tx *gorm.DB) error { return Hooks().WorkspaceMerged(tx, 10, otherID, nextID) }); err != nil {
			t.Fatal(err)
		}
		if got := fmt.Sprint(hookRowsOf(db, nextID)); got != "[0 0 0 0]" {
			t.Errorf("rows left under the one that was taken in: %s", got)
		}
		if got := targets(); got != fmt.Sprint(otherID, " ", otherID) {
			t.Errorf("after a merge the team log targets %s", got)
		}
	})
	for _, m := range append(append([]any{}, WorkspaceRows...), &teammodel.TeamManagementActivity{}) {
		t.Run(fmt.Sprintf("%T unmovable", m), func(t *testing.T) {
			db := teamDBs(t)["sqlite"]
			if err := db.Migrator().DropTable(m); err != nil {
				t.Fatal(err)
			}
			if err := db.Transaction(func(tx *gorm.DB) error { return Hooks().WorkspaceIDReset(tx, 10, oldID, newID) }); err == nil {
				t.Error("moved the rows of a table that is not there")
			}
		})
	}
}

// A Pano doc the server deleted takes its team shares with it; another
// doc's stay.
func TestHooksPanoDocDeletedDropsItsShares(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, _ *Repo) {
		for i, doc := range []int64{7, 8} {
			if err := db.Create(&teammodel.PanoDocShare{ID: int64(i + 1), TeamID: 1, DocID: doc, UserID: 10, CreatedAt: teamT0}).Error; err != nil {
				t.Fatal(err)
			}
		}
		if err := db.Transaction(func(tx *gorm.DB) error { return Hooks().PanoDocDeleted(tx, 8) }); err != nil {
			t.Fatal(err)
		}
		if n := countTeamRows(db, &teammodel.PanoDocShare{}, "doc_id = ?", 8); n != 0 {
			t.Errorf("a deleted doc kept %d shares", n)
		}
		if n := countTeamRows(db, &teammodel.PanoDocShare{}, "doc_id = ?", 7); n != 1 {
			t.Errorf("another doc has %d shares, want 1", n)
		}
	})
}

type deadlocked struct{}

func (deadlocked) Error() string    { return "deadlock detected" }
func (deadlocked) SQLState() string { return "40P01" }

// A share's change that ends in a deadlock is made again, from what it was
// asked, and as often as changeTries; any other failure is answered at once.
func TestShareChangesAreMadeAgainAfterADeadlock(t *testing.T) {
	for name, db := range teamDBs(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			var fails []error
			ran := 0
			deps := (&hookRecorder{}).deps()
			deps.WorkspaceUnshared = func(*gorm.DB, int64, int64, int64, time.Time) error {
				ran++
				if ran <= len(fails) {
					return fails[ran-1]
				}
				return nil
			}
			r := storeOver(db, deps)
			for _, row := range []any{
				&Workspace{ID: 100, UserID: 10, Name: "api"}, &teammodel.Team{ID: 1, Name: "core", Version: 1}, &teammodel.TeamMember{ID: 1, TeamID: 1, UserID: 10},
				&teammodel.WorkspaceShare{ID: 1, TeamID: 1, WorkspaceID: 100, UserID: 10},
			} {
				if err := db.Create(row).Error; err != nil {
					t.Fatal(err)
				}
			}
			hide := func() error {
				_, _, err := r.SetWorkspaceShare(ctx, teammodel.WorkspaceShare{ID: 2, TeamID: 1, WorkspaceID: 100, UserID: 10, HideTasks: true}, sharedIn(), testIDs, 1, act())
				return err
			}
			end := func() error { _, err := deleteWorkspaceShare(ctx, r, 100, 1, 10, 2, act()); return err }
			lock := error(deadlocked{})
			for _, c := range []struct {
				what  string
				call  func() error
				fails []error
				want  error
				runs  int
			}{
				{"hiding, refused", hide, []error{errHookRefused}, errHookRefused, 1},
				{"hiding, deadlocked each time", hide, []error{lock, lock, lock, lock}, lock, changeTries},
				{"hiding, deadlocked once", hide, []error{lock}, nil, 2},
				{"unsharing, deadlocked twice", end, []error{lock, lock}, nil, 3},
			} {
				fails, ran = c.fails, 0
				if err := c.call(); !errors.Is(err, c.want) || ran != c.runs {
					t.Errorf("%s: %v after %d runs, want %v after %d", c.what, err, ran, c.want, c.runs)
				}
			}
			var logged int64
			if db.Model(&teammodel.TeamManagementActivity{}).Count(&logged); logged != 2 {
				t.Errorf("%d lines in the team's log, want one for each change", logged)
			}
		})
	}
}

type busyShareTask struct{ *pgconn.PgError }

func (busyShareTask) WaitForTasks(*gorm.DB) error { return errTeamDB }

func TestShareWaitsOutsideTheChange(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		busy := &pgconn.PgError{Code: "55P03"}
		other := &pgconn.PgError{Code: "23505"}
		for _, c := range []struct {
			cause, want error
			runs        int
		}{
			{other, other, 1},
			{busyShareTask{busy}, errTeamDB, 1},
			{busy, ErrWorkspaceBusy, busyTries},
		} {
			runs := 0
			err := r.changeAgain(context.Background(), 100, 10, func(*gorm.DB) error {
				runs++
				return c.cause
			})
			if !errors.Is(err, c.want) || runs != c.runs {
				t.Errorf("%v gave %v after %d attempts, want %v after %d", c.cause, err, runs, c.want, c.runs)
			}
		}
	})
}

// Deadlocks and busy rows are counted apart: a change that met a busy row
// still has all its deadlock attempts.
func TestShareDeadlocksAreCountedApartFromBusyRows(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, _ *gorm.DB, r *Repo) {
		busy, lock := &pgconn.PgError{Code: "55P03"}, &pgconn.PgError{Code: "40P01"}
		fails := []error{busy, lock, busy, lock}
		runs := 0
		err := r.changeAgain(context.Background(), 100, 10, func(*gorm.DB) error {
			runs++
			if runs <= len(fails) {
				return fails[runs-1]
			}
			return nil
		})
		if err != nil || runs != len(fails)+1 {
			t.Errorf("%v after %d attempts", err, runs)
		}
	})
}

// A first share made again seeds its team workspace from what was asked, not
// from what the attempt before left of it.
func TestShareMadeAgainSeedsTheTeamWorkspaceAfresh(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		for _, row := range []any{
			&Workspace{ID: 100, UserID: 10, Name: "api"}, &teammodel.Team{ID: 2, Name: "web", Version: 1},
			&teammodel.WorkspaceShare{ID: 1, TeamID: 2, WorkspaceID: 100, UserID: 10},
		} {
			if err := db.Create(row).Error; err != nil {
				t.Fatal(err)
			}
		}
		// The first attempt keeps its own texts, as team 2 has them in use,
		// and deadlocks. Team 2's share is gone for the second.
		failed := false
		if err := db.Callback().Create().Before("gorm:create").Register("test:deadlock", func(tx *gorm.DB) {
			if tx.Statement.Table != "addon_teams_workspace_shares" || failed {
				return
			}
			failed = true
			_ = tx.AddError(&pgconn.PgError{Code: "40P01"})
		}); err != nil {
			t.Fatal(err)
		}
		ended := false
		if err := db.Callback().Query().Before("gorm:query").Register("test:ended", func(tx *gorm.DB) {
			if !failed || ended {
				return
			}
			ended = true
			if err := tx.Session(&gorm.Session{NewDB: true}).Where("team_id = ?", 2).Delete(&teammodel.WorkspaceShare{}).Error; err != nil {
				_ = tx.AddError(err)
			}
		}); err != nil {
			t.Fatal(err)
		}
		tw := sharedIn()
		tw.Mission, tw.SelfLearningLoopNote = "ship it", "write it down"
		share, _, err := r.SetWorkspaceShare(context.Background(), teammodel.WorkspaceShare{ID: 2, TeamID: 1, WorkspaceID: 100, UserID: 10}, tw, testIDs, 1, act())
		if err != nil || !ended {
			t.Fatalf("%v, ended %v", err, ended)
		}
		var made teammodel.TeamWorkspace
		if err := db.Where("id = ?", share.TeamWorkspaceID).Take(&made).Error; err != nil {
			t.Fatal(err)
		}
		if share.OwnMission || made.Mission != tw.Mission || made.SelfLearningLoopNote != tw.SelfLearningLoopNote {
			t.Errorf("own mission %v, team workspace seeded with %q and %q", share.OwnMission, made.Mission, made.SelfLearningLoopNote)
		}
	})
}
