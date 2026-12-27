// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package issue

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/golang/mock/gomock"

	"github.com/agentrq/agentrq/backend/addon"

	"github.com/agentrq/agentrq-pro/projects/internal/coredb"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq-pro/projects/internal/projectrepo"
)

// blockerStore is the repository inside a transaction changing what an issue
// waits on.
type blockerStore struct {
	linkStore
	teams  map[int64]int64 // each issue's team
	has    bool            // the edge, already
	count  int64
	path   []int64 // by which the blocker waits on the issue
	gone   bool    // the edge to delete
	edge   projectmodel.IssueBlocker
	asked  []string
	events []projectmodel.IssueActivity
}

func (s *blockerStore) LockIssues(_ context.Context, ids []int64) (map[int64]projectmodel.Issue, error) {
	s.asked = append(s.asked, fmt.Sprint("lock ", ids))
	out := map[int64]projectmodel.Issue{}
	for _, id := range ids {
		if team, ok := s.teams[id]; ok {
			out[id] = projectmodel.Issue{ID: id, TeamID: team}
		}
	}
	return out, s.step("lock")
}

func (s *blockerStore) LockIssueCounter(context.Context, int64) error { return s.step("counter") }

func (s *blockerStore) HasIssueBlocker(context.Context, int64, int64) (bool, error) {
	return s.has, s.step("has")
}

func (s *blockerStore) CountIssueBlockers(context.Context, int64) (int64, error) {
	return s.count, s.step("count")
}

func (s *blockerStore) IssueBlockerPath(_ context.Context, from, to int64) ([]int64, error) {
	s.asked = append(s.asked, fmt.Sprint("path ", from, " ", to))
	return s.path, s.step("path")
}

func (s *blockerStore) CreateIssueBlocker(_ context.Context, b projectmodel.IssueBlocker) error {
	s.edge = b
	return s.step("create")
}

func (s *blockerStore) DeleteIssueBlocker(context.Context, int64, int64) (bool, error) {
	return !s.gone, s.step("delete")
}

func (s *blockerStore) AddIssueActivity(_ context.Context, a projectmodel.IssueActivity) error {
	s.events = append(s.events, a)
	return s.step("log" + fmt.Sprint(len(s.events)))
}

// An edge is added or removed in one transaction: the member, both issues
// held in id order, then the team's counter.
func TestAnEdgeIsChangedUnderItsLocks(t *testing.T) {
	const held = "member lock counter"
	both := map[int64]int64{5: 1, 3: 1}
	for name, c := range map[string]struct {
		remove, has, gone bool
		teams             map[int64]int64
		blocker           int64
		cap               int
		count             int64
		path              []int64
		fail              string
		calls             string
		err               error
		full, cycle       bool
	}{
		"added":            {cap: 3, count: 2, calls: held + " has count path create log1 log2"},
		"no cap":           {count: 9, calls: held + " has path create log1 log2"},
		"already":          {has: true, cap: 1, count: 1, calls: held + " has", err: projectrepo.ErrIssueBlockerExists},
		"full":             {cap: 3, count: 3, calls: held + " has count", full: true},
		"a loop":           {path: []int64{3, 5}, calls: held + " has path", cycle: true},
		"on itself":        {blocker: 5, calls: "member", err: projectrepo.ErrIssueBlockerSelf},
		"no such issue":    {teams: map[int64]int64{3: 1}, calls: "member lock", err: coredb.ErrNotFound},
		"another team's":   {teams: map[int64]int64{5: 1, 3: 2}, calls: "member lock", err: projectrepo.ErrIssueBlockerTeam},
		"not a member":     {fail: "member", calls: "member", err: errDB},
		"a failing lock":   {fail: "lock", calls: "member lock", err: errDB},
		"no counter":       {fail: "counter", calls: held, err: errDB},
		"a failing look":   {fail: "has", calls: held + " has", err: errDB},
		"a failing count":  {cap: 3, fail: "count", calls: held + " has count", err: errDB},
		"a failing walk":   {fail: "path", calls: held + " has path", err: errDB},
		"a failing store":  {fail: "create", calls: held + " has path create", err: errDB},
		"a failing log":    {fail: "log1", calls: held + " has path create log1", err: errDB},
		"the other's log":  {fail: "log2", calls: held + " has path create log1 log2", err: errDB},
		"removed":          {remove: true, calls: held + " delete log1 log2"},
		"nothing there":    {remove: true, gone: true, calls: held + " delete", err: coredb.ErrNotFound},
		"remove, a stray":  {remove: true, fail: "member", calls: "member", err: errDB},
		"a failing delete": {remove: true, fail: "delete", calls: held + " delete", err: errDB},
		"its log":          {remove: true, fail: "log1", calls: held + " delete log1", err: errDB},
		"the other's":      {remove: true, fail: "log2", calls: held + " delete log1 log2", err: errDB},
	} {
		if c.teams == nil {
			c.teams = both
		}
		if c.blocker == 0 {
			c.blocker = 3
		}
		tx := &blockerStore{linkStore: linkStore{fail: c.fail}, teams: c.teams, has: c.has, count: c.count, path: c.path, gone: c.gone}
		r := NewMockRepository(gomock.NewController(t))
		r.EXPECT().Transaction(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, steps func(projectrepo.Repository) error) error { return steps(tx) })
		ctrl := &controller{repo: r, caps: caps(), caller: caller}
		ctrl.caps.MaxBlockersPerIssue = c.cap
		ch := projectrepo.IssueChange{TeamID: 1, UserID: 7, ByWorkspaceID: 9, IssueID: 5, At: t0}
		ctx := context.WithValue(context.Background(), callerKey{}, addon.Caller{AgentID: 79})
		var err error
		if c.remove {
			err = ctrl.removeBlocker(ctx, ch, c.blocker)
		} else {
			err = ctrl.addBlocker(ctx, ch, c.blocker)
		}

		var full *projectrepo.ProjectCapReached
		var cycle *projectrepo.IssueBlockerCycle
		switch {
		case c.full:
			if !errors.As(err, &full) || full.Cap != projectrepo.CapIssueBlockers || full.Limit != int64(c.cap) {
				t.Errorf("%s: %v", name, err)
			}
		case c.cycle:
			if !errors.As(err, &cycle) || !slices.Equal(cycle.Path, c.path) {
				t.Errorf("%s: %v", name, err)
			}
		case !errors.Is(err, c.err):
			t.Errorf("%s: %v, want %v", name, err, c.err)
		}
		if got := strings.Join(tx.calls, " "); got != c.calls {
			t.Errorf("%s: asked %q, want %q", name, got, c.calls)
		}
		if err != nil || c.fail != "" {
			continue
		}
		// Held in id order, the walk from the blocker, and each issue's
		// history naming the other.
		asked := []string{"lock [3 5]", "path 3 5"}
		added, removed := [2]int64{0, 3}, [2]int64{3, 0}
		other, otherRemoved := [2]int64{0, 5}, [2]int64{5, 0}
		mine, theirs := added, other
		if c.remove {
			asked, mine, theirs = asked[:1], removed, otherRemoved
		}
		if !slices.Equal(tx.asked, asked) {
			t.Errorf("%s: asked about %q, want %q", name, tx.asked, asked)
		}
		if want := (projectmodel.IssueBlocker{IssueID: 5, BlockerID: 3, TeamID: 1, CreatedByUserID: 7, CreatedByWorkspaceID: 9, CreatedAt: t0}); !c.remove && tx.edge != want {
			t.Errorf("%s: stored %+v", name, tx.edge)
		}
		actions := [2]projectmodel.IssueAction{projectmodel.IssueActionBlockedByAdded, projectmodel.IssueActionBlocksAdded}
		if c.remove {
			actions = [2]projectmodel.IssueAction{projectmodel.IssueActionBlockedByRemoved, projectmodel.IssueActionBlocksRemoved}
		}
		want := []projectmodel.IssueActivity{
			{TeamID: 1, IssueID: 5, ActorUserID: 7, ByWorkspaceID: 9, AgentID: 79, Action: actions[0], FromValue: mine[0], ToValue: mine[1], CreatedAt: t0},
			{TeamID: 1, IssueID: 3, ActorUserID: 7, ByWorkspaceID: 9, AgentID: 79, Action: actions[1], FromValue: theirs[0], ToValue: theirs[1], CreatedAt: t0},
		}
		if !slices.Equal(tx.events, want) {
			t.Errorf("%s: history %+v, want %+v", name, tx.events, want)
		}
	}
}
