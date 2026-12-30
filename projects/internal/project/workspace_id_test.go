// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package project

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/internal/logtest"
	"github.com/agentrq/agentrq/backend/addon"
)

// moved is a ResetRepository that names ids, and notes each move.
type moved struct {
	ids  []int64
	err  error
	fail int64 // the id whose move fails
	got  []string
}

func (m *moved) NamedWorkspaces(context.Context) ([]int64, error) { return m.ids, m.err }

func (m *moved) MoveWorkspaceID(_ context.Context, oldID, newID int64) error {
	m.got = append(m.got, fmt.Sprintf("%d to %d", oldID, newID))
	if oldID == m.fail {
		return errors.New("moving is down")
	}
	return nil
}

// Every former id the rows name moves to the workspace's last one, by the
// whole log, and one that fails stops neither the others nor the start.
func TestFollowResets(t *testing.T) {
	lines := logtest.Of(t, "failed to follow the reset workspace ids")
	log := []addon.WorkspaceIDReset{{OldID: 1, NewID: 2}, {OldID: 2, NewID: 3}, {OldID: 7, NewID: 8}}
	for name, c := range map[string]struct {
		repo       moved
		log        []addon.WorkspaceIDReset
		logErr     error
		want, says string
	}{
		"none reset":            {repo: moved{err: errors.New("not read")}},
		"some":                  {repo: moved{ids: []int64{0, 1, 2, 5}}, log: log, want: "2 to 3, 1 to 3"},
		"one that fails":        {repo: moved{ids: []int64{1, 7}, fail: 7}, log: log, want: "7 to 8, 1 to 3", says: "moving is down"},
		"the log down":          {logErr: errors.New("the log is down"), says: "the log is down"},
		"the rows not readable": {repo: moved{err: errors.New("the rows are down")}, log: log, says: "the rows are down"},
	} {
		FollowResets(context.Background(), &c.repo, func(_ context.Context, since time.Time) ([]addon.WorkspaceIDReset, error) {
			if !since.IsZero() {
				t.Errorf("%s: read the resets since %v", name, since)
			}
			return c.log, c.logErr
		})
		if got := strings.Join(c.repo.got, ", "); got != c.want {
			t.Errorf("%s: moved %s, want %s", name, got, c.want)
		}
		if said := lines.Next(); (c.says == "") != (said == "") || !strings.Contains(said, c.says) {
			t.Errorf("%s: logged %q, want %q", name, said, c.says)
		}
	}
}
