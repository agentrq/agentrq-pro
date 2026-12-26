// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teams

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/internal/logtest"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq-pro/teams/teamrepo"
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

// startWorker is a worker on db, as build makes one, whose host records what
// it is told.
func startWorker(db *gorm.DB, now time.Time) (*worker, *heard) {
	h, got := testHost(db, nil)
	store := teamrepo.New(func(ctx context.Context) *gorm.DB { return db.WithContext(ctx) }, teamrepo.Deps{})
	return &worker{h: h, store: store, teams: noExpiry{}, sweep: time.Hour, now: func() time.Time { return now }}, got
}

type noExpiry struct{}

func (noExpiry) CountExpiredInvitations(context.Context) (int, error) { return 0, nil }

// The first start tells the Git Sync of each account with a shared
// workspace, once, that it changed; a later one tells nothing. Each records
// when it began, and one that began before the start recorded leaves it.
func TestCatchUp(t *testing.T) {
	db := teamDB(t)
	for _, row := range []any{
		&teammodel.WorkspaceShare{ID: 1, TeamID: 1, WorkspaceID: 100, UserID: 10},
		&teammodel.WorkspaceShare{ID: 2, TeamID: 2, WorkspaceID: 100, UserID: 10},
		&teammodel.WorkspaceShare{ID: 3, TeamID: 1, WorkspaceID: 200, UserID: 20},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	first := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	later := first.Add(time.Hour)
	for i, c := range []struct {
		began, recorded time.Time
		synced          []int64
	}{{first, first, []int64{10, 20}}, {later, later, nil}, {first, later, nil}} {
		w, got := startWorker(db, c.began)
		if err := w.catchUp(context.Background()); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got.synced, c.synced) {
			t.Errorf("start %d told the Git Sync of %v, want %v", i, got.synced, c.synced)
		}
		var row teammodel.Start
		if err := db.First(&row, teammodel.StartID).Error; err != nil || !row.CaughtUpAt.Equal(c.recorded) {
			t.Errorf("after start %d the one recorded is %v (%v), want %v", i, row.CaughtUpAt, err, c.recorded)
		}
	}
}

// Started, the worker follows the server's events and sweeps until its
// context ends, and its stop waits for both.
func TestStartAndStop(t *testing.T) {
	db := teamDB(t)
	w, _ := startWorker(db, time.Now())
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
	w, _ := startWorker(db, time.Now())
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
	log := logtest.Of(t, "team.invitation.expire")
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
			tc.c.held = make(chan struct{})
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			go sweepInvitations(ctx, tc.c, time.Millisecond)
			<-tc.c.held
			got := auditLinesIn(log.Next())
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

// auditLinesIn reads the audit lines out of those logged.
func auditLinesIn(logged string) []map[string]any {
	var out []map[string]any
	sc := bufio.NewScanner(strings.NewReader(logged))
	for sc.Scan() {
		var l map[string]any
		if json.Unmarshal(sc.Bytes(), &l) == nil && l["audit"] == float64(1) {
			out = append(out, l)
		}
	}
	return out
}
