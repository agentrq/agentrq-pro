// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package upkeep

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"testing"
	"time"

	"github.com/agentrq/agentrq/backend/addon"
)

var down = errors.New("down")

// store is what upkeep reads and records, failing at the step fail names.
type store struct {
	fail      string
	started   bool
	marked    time.Time
	since     time.Time
	moved     int
	files     []string
	forgotten []string
}

func (s *store) err(step string) error {
	if s.fail == step {
		return down
	}
	return nil
}

func (s *store) LastStart(context.Context) (time.Time, bool, error) {
	return time.Unix(5, 0), s.started, s.err("last")
}
func (s *store) MarkStart(_ context.Context, at time.Time) error {
	s.marked = at
	return s.err("mark")
}
func (s *store) MoveWorkspaceIDs(_ context.Context, resets []addon.WorkspaceIDReset) error {
	s.moved = len(resets)
	return s.err("move")
}
func (s *store) SharedWorkspaceOwners(context.Context) ([]int64, error) {
	return []int64{7, 8}, s.err("owners")
}
func (s *store) DeletedFiles(context.Context) ([]string, error) { return s.files, s.err("list") }
func (s *store) FileDeleted(_ context.Context, id string) error {
	s.forgotten = append(s.forgotten, id)
	return s.err("forget")
}

func TestCatchUp(t *testing.T) {
	for _, c := range []struct {
		fail    string
		started bool
		says    string
		changed []int64
	}{
		{changed: []int64{7, 8}},
		{started: true},
		{fail: "last", says: "read the last start: down"},
		{fail: "resets", says: "read the workspace id resets: down"},
		{fail: "move", says: "move the team rows by the workspace id resets: down"},
		{fail: "owners", says: "list the shared workspaces' owners: down"},
		{fail: "mark", says: "record the start: down", changed: []int64{7, 8}},
	} {
		s := &store{fail: c.fail, started: c.started}
		var changed []int64
		err := CatchUp(context.Background(), s, Server{
			WorkspaceIDResets: func(_ context.Context, since time.Time) ([]addon.WorkspaceIDReset, error) {
				s.since = since
				return []addon.WorkspaceIDReset{{}}, s.err("resets")
			},
			GitSyncChanged: func(_ context.Context, id int64) { changed = append(changed, id) },
		}, time.Unix(9, 0))
		if (c.says == "" && err != nil) || (c.says != "" && (!errors.Is(err, down) || err.Error() != c.says)) || !slices.Equal(changed, c.changed) {
			t.Errorf("failing at %q, started %v: %v, changed %v", c.fail, c.started, err, changed)
		}
		if c.says == "" && (!s.marked.Equal(time.Unix(9, 0)) || !s.since.Equal(time.Unix(5, 0)) || s.moved != 1) {
			t.Errorf("recorded %+v", s)
		}
	}
}

type invitations struct {
	n    int
	err  error
	runs int
}

func (i *invitations) CountExpiredInvitations(context.Context) (int, error) {
	i.runs++
	return i.n, i.err
}

func TestCountExpired(t *testing.T) {
	for _, i := range []*invitations{{}, {n: 2}, {n: 1, err: down}} {
		CountExpired(context.Background(), i)
		if i.runs != 1 {
			t.Errorf("counted %d times", i.runs)
		}
	}
}

func TestPurge(t *testing.T) {
	remove := func(id string) error {
		return map[string]error{"gone": fmt.Errorf("x: %w", fs.ErrNotExist), "stuck": down}[id]
	}
	s := &store{files: []string{"a", "gone", "stuck"}}
	if err := Purge(context.Background(), s, remove); !errors.Is(err, down) || !slices.Equal(s.forgotten, []string{"a", "gone"}) {
		t.Errorf("purge = %v, forgot %v", err, s.forgotten)
	}
	if err := Purge(context.Background(), &store{fail: "forget", files: []string{"a"}}, remove); !errors.Is(err, down) {
		t.Errorf("a file not forgotten = %v", err)
	}
	if err := Purge(context.Background(), &store{fail: "list"}, remove); !errors.Is(err, down) {
		t.Errorf("no list = %v", err)
	}
}

func TestAccountLeftWakesThePurgeForATeamThatEnded(t *testing.T) {
	woken := 0
	purge := func() { woken++ }
	AccountLeft(context.Background(), 1, []int64{2}, nil, purge)
	AccountLeft(context.Background(), 1, nil, []int64{3, 4}, purge)
	if woken != 1 {
		t.Errorf("woken %d times", woken)
	}
}

func TestAccountEmptiedWakesThePurgeForATeamThatEnded(t *testing.T) {
	woken := 0
	purge := func() { woken++ }
	AccountEmptied(context.Background(), 1, []int64{2}, nil, purge)
	AccountEmptied(context.Background(), 1, nil, []int64{3, 4}, purge)
	if woken != 1 {
		t.Errorf("woken %d times", woken)
	}
}
