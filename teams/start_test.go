// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teams

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rs/zerolog"
	zlog "github.com/rs/zerolog/log"
	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/internal/accountid"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq-pro/teams/teamrepo"
	"github.com/agentrq/agentrq/backend/addon"
)

// liveStore is a team store whose members list calls members, of no one.
type liveStore struct{ members func(teamID int64) }

func (liveStore) ListTeamReaders(context.Context, int64) ([]teamrepo.TeamReader, error) {
	return nil, nil
}

func (liveStore) TeamWorkspaceInfo(context.Context, int64) (teamrepo.TeamWorkspaceRow, error) {
	return teamrepo.TeamWorkspaceRow{}, nil
}

func (s liveStore) ListTeamMembers(_ context.Context, teamID int64) ([]teamrepo.TeamMemberWithUser, error) {
	s.members(teamID)
	return nil, nil
}

// startWorker is a worker on db, as build makes one, whose host reports the
// resets given and records what it is told.
func startWorker(db *gorm.DB, resets func(since time.Time) []addon.WorkspaceIDReset, now time.Time) (*worker, *heard) {
	h, got := testHost(db, nil)
	h.WorkspaceIDResets = func(_ context.Context, since time.Time) ([]addon.WorkspaceIDReset, error) {
		return resets(since), nil
	}
	store := teamrepo.New(func(ctx context.Context) *gorm.DB { return db.WithContext(ctx) }, teamrepo.Deps{})
	return &worker{h: h, store: store, teams: noExpiry{}, sweep: time.Hour, now: func() time.Time { return now }}, got
}

type noExpiry struct{}

func (noExpiry) CountExpiredInvitations(context.Context) (int, error) { return 0, nil }

// The first start moves the team rows by every reset logged, and tells the
// Git Sync of each account with a shared workspace, once, that it changed; a
// later one moves them by the resets since the last start, which moves
// nothing moved already, and tells nothing.
func TestCatchUp(t *testing.T) {
	db := teamDB(t)
	for _, row := range []any{
		&teammodel.WorkspaceShare{ID: 1, TeamID: 1, WorkspaceID: 100, UserID: 10},
		&teammodel.WorkspaceShare{ID: 2, TeamID: 2, WorkspaceID: 100, UserID: 10},
		&teammodel.WorkspaceShare{ID: 3, TeamID: 1, WorkspaceID: 200, UserID: 20},
		&teammodel.MemoryExclusion{WorkspaceID: 100, UserID: 10, ExcludedUserID: 20},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	first := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	var asked []time.Time
	resets := func(since time.Time) []addon.WorkspaceIDReset {
		asked = append(asked, since)
		return []addon.WorkspaceIDReset{{OldID: 100, NewID: 101, UserID: 10}, {OldID: 101, NewID: 102, UserID: 10}}
	}
	ctx := context.Background()

	w, got := startWorker(db, resets, first)
	if err := w.catchUp(ctx); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.synced, []int64{10, 20}) || !slices.Equal(asked, []time.Time{{}}) {
		t.Errorf("the first start told the Git Sync of %v and read the resets since %v; want 10 and 20, and since ever", got.synced, asked)
	}
	if ids := workspaceIDs(t, db); ids != "102 102 200 102" {
		t.Errorf("after the first start the rows are of %s", ids)
	}

	later := first.Add(time.Hour)
	w, got = startWorker(db, resets, later)
	if err := w.catchUp(ctx); err != nil {
		t.Fatal(err)
	}
	if len(got.synced) != 0 || !slices.Equal(asked, []time.Time{{}, first}) {
		t.Errorf("a later start told the Git Sync of %v and read the resets since %v; want none, and since %v", got.synced, asked, first)
	}
	if ids := workspaceIDs(t, db); ids != "102 102 200 102" {
		t.Errorf("after a later start the rows are of %s", ids)
	}
	// The next start catches up from this one.
	w, _ = startWorker(db, resets, later.Add(time.Hour))
	if err := w.catchUp(ctx); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(asked, []time.Time{{}, first, later}) {
		t.Errorf("the starts read the resets since %v", asked)
	}
	// One that began before the start recorded leaves it.
	w, _ = startWorker(db, resets, first)
	if err := w.catchUp(ctx); err != nil {
		t.Fatal(err)
	}
	var row teammodel.Start
	if err := db.First(&row, teammodel.StartID).Error; err != nil || !row.CaughtUpAt.Equal(later.Add(time.Hour)) {
		t.Errorf("the start recorded is %v (%v), want %v", row.CaughtUpAt, err, later.Add(time.Hour))
	}
}

// A start whose catch-up fails says why and records no start, so the next
// one does it again.
func TestCatchUpFails(t *testing.T) {
	db := teamDB(t)
	w, _ := startWorker(db, nil, time.Now())
	unavailable := errors.New("reset log unavailable")
	w.h.WorkspaceIDResets = func(context.Context, time.Time) ([]addon.WorkspaceIDReset, error) { return nil, unavailable }
	if err := w.store.MarkStart(context.Background(), time.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := w.start(context.Background()); !errors.Is(err, unavailable) {
		t.Errorf("start = %v, want the reset log's error", err)
	}
}

// A start moves the rows of the add-ons on Teams by the account id resets
// too, with Teams' own or not at all: one that is off has no start, and a
// team's later changes find its rows by the id root has now.
func TestCatchUpMovesTheAddOnsOnTeams(t *testing.T) {
	added.mu.Lock()
	saved := added.all
	added.all = nil
	added.mu.Unlock()
	t.Cleanup(func() {
		added.mu.Lock()
		added.all = saved
		added.mu.Unlock()
	})
	db := teamDB(t)
	if err := db.Create(&teammodel.TeamMember{ID: 1, TeamID: 1, UserID: 42}).Error; err != nil {
		t.Fatal(err)
	}
	var refuse error
	var heard []string
	AddHooks(Hooks{})
	AddHooks(Hooks{AccountIDReset: func(tx *gorm.DB, oldID, newID int64) error {
		var member int64
		err := tx.Model(&teammodel.TeamMember{}).Pluck("user_id", &member).Error
		heard = append(heard, fmt.Sprint(oldID, newID, member))
		return errors.Join(err, refuse)
	}})
	w, _ := startWorker(db, func(time.Time) []addon.WorkspaceIDReset { return nil }, time.Now())
	w.h.AccountIDResets = func(context.Context, time.Time) ([]addon.AccountIDReset, error) {
		return []addon.AccountIDReset{{OldID: 42, NewID: 1}}, nil
	}
	for _, c := range []struct {
		refuse error
		want   int64
	}{{errors.New("refused"), 42}, {nil, 1}} {
		refuse, heard = c.refuse, nil
		err := w.catchUp(context.Background())
		var member int64
		if e := db.Model(&teammodel.TeamMember{}).Pluck("user_id", &member).Error; e != nil {
			t.Fatal(e)
		}
		if !errors.Is(err, c.refuse) || member != c.want || !slices.Equal(heard, []string{"42 1 1"}) {
			t.Errorf("refused with %v: catchUp = %v, the member is %d, and the add-on heard %q", c.refuse, err, member, heard)
		}
	}

	// Teams' own rows failing, the add-ons' are not asked for.
	heard = nil
	if err := db.Migrator().DropTable(&teammodel.TeamMember{}); err != nil {
		t.Fatal(err)
	}
	if err := w.catchUp(context.Background()); !errors.Is(err, accountid.ErrMoveRows) || len(heard) != 0 {
		t.Errorf("without its members catchUp = %v, and the add-on heard %q", err, heard)
	}
}

// Started, the worker follows the server's events and sweeps until its
// context ends, and its stop waits for both.
func TestStartAndStop(t *testing.T) {
	db := teamDB(t)
	w, _ := startWorker(db, func(time.Time) []addon.WorkspaceIDReset { return nil }, time.Now())
	counter := &sweepCounter{}
	w.teams, w.sweep = counter, time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	if err := w.start(ctx); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return counter.runs.Load() > 0 })
	cancel()
	stopCtx, done := context.WithTimeout(context.Background(), 5*time.Second)
	defer done()
	if err := w.stop(stopCtx); err != nil {
		t.Errorf("stop = %v", err)
	}
}

// Started, the worker deletes the files of the teams that went with an
// account: those left from before at once, others when a deletion wakes it,
// and one whose delete failed at the next sweep.
func TestTheWorkerDeletesTheFilesOfTeamsGone(t *testing.T) {
	db := teamDB(t)
	w, _ := startWorker(db, func(time.Time) []addon.WorkspaceIDReset { return nil }, time.Now())
	files := &purgedFiles{errs: map[string]error{"t-2": errors.New("disk down")}}
	w.h.Files = files
	add := func(key string) {
		if err := db.Create(&teammodel.DeletedFile{StorageID: key}).Error; err != nil {
			t.Fatal(err)
		}
	}
	add("t-1")
	ctx, cancel := context.WithCancel(context.Background())
	if err := w.start(ctx); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return slices.Equal(files.deleted(), []string{"t-1"}) })
	add("t-2")
	add("t-3")
	wakePurge()
	wakePurge() // One waiting is enough.
	waitFor(t, func() bool { return slices.Equal(files.deleted(), []string{"t-1", "t-3"}) })
	// Still at work after the run that failed.
	add("t-5")
	wakePurge()
	waitFor(t, func() bool { return slices.Contains(files.deleted(), "t-5") })
	cancel()
	if err := w.stop(context.Background()); err != nil {
		t.Fatal(err)
	}

	files.mu.Lock()
	files.errs = nil
	files.mu.Unlock()
	w.sweep = time.Millisecond
	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	if err := w.start(ctx); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return slices.Contains(files.deleted(), "t-2") })
	add("t-4")
	waitFor(t, func() bool { return slices.Contains(files.deleted(), "t-4") })
	cancel()
	if err := w.stop(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		time.Sleep(time.Millisecond)
	}
}

type sweepCounter struct {
	runs atomic.Int32
	err  error
}

func (s *sweepCounter) CountExpiredInvitations(context.Context) (int, error) {
	s.runs.Add(1)
	return 0, s.err
}

// The sweep runs on every tick, a failed run does not stop it, and it stops
// with its context.
func TestTheInvitationExpirySweepRunsUntilStopped(t *testing.T) {
	for _, err := range []error{nil, errors.New("database unavailable")} {
		ctx, cancel := context.WithCancel(context.Background())
		c := &sweepCounter{err: err}
		ended := make(chan struct{})
		go func() {
			sweepInvitations(ctx, c, time.Millisecond)
			close(ended)
		}()
		waitFor(t, func() bool { return c.runs.Load() >= 3 })
		cancel()
		select {
		case <-ended:
		case <-time.After(5 * time.Second):
			t.Fatal("the sweep kept running after its context ended")
		}
	}
}

// expiringCounter marks n on its first run, and on every later one waits for
// the sweep's end, so the test reads the log while nothing writes to it.
type expiringCounter struct {
	n    int
	err  error
	runs int
	held chan struct{}
}

func (c *expiringCounter) CountExpiredInvitations(ctx context.Context) (int, error) {
	c.runs++
	if c.runs == 1 {
		return c.n, c.err
	}
	if c.runs == 2 {
		close(c.held)
	}
	<-ctx.Done()
	return 0, nil
}

// A run that marked invitations expired writes one audit line with how
// many, failed part way or not; one that marked none writes nothing.
func TestTheInvitationExpirySweepIsAudited(t *testing.T) {
	for _, tc := range []struct {
		name string
		c    *expiringCounter
		want bool
	}{
		{"some", &expiringCounter{n: 3}, true},
		{"some, then a failure", &expiringCounter{n: 3, err: errors.New("database unavailable")}, true},
		{"none", &expiringCounter{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			old := zlog.Logger
			zlog.Logger = zerolog.New(&buf)
			t.Cleanup(func() { zlog.Logger = old })
			tc.c.held = make(chan struct{})
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			go sweepInvitations(ctx, tc.c, time.Millisecond)
			<-tc.c.held
			got := auditLinesIn(&buf)
			if !tc.want {
				if len(got) != 0 {
					t.Errorf("lines %v", got)
				}
				return
			}
			if len(got) != 1 {
				t.Fatalf("lines %v", got)
			}
			l := got[0]
			if l["action"] != "team.invitation.expire" || l["outcome"] != "success" || l["actor"] != "system" ||
				l["request_source"] != "internal" || l["expired"] != float64(3) {
				t.Errorf("line %v", l)
			}
		})
	}
}

// auditLinesIn reads the audit lines out of what zlog wrote to buf.
func auditLinesIn(buf *bytes.Buffer) []map[string]any {
	var out []map[string]any
	sc := bufio.NewScanner(bytes.NewReader(buf.Bytes()))
	for sc.Scan() {
		var l map[string]any
		if json.Unmarshal(sc.Bytes(), &l) == nil && l["audit"] == float64(1) {
			out = append(out, l)
		}
	}
	return out
}
