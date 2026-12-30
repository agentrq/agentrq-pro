// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package workspaceid

import (
	"slices"
	"testing"

	"github.com/agentrq/agentrq/backend/addon"
)

// A workspace's ids are followed to the last, whatever order the log lists
// its resets in, the newest former one first; an id never reset stays.
func TestMoves(t *testing.T) {
	resets := []addon.WorkspaceIDReset{{OldID: 20, NewID: 30}, {OldID: 5, NewID: 6}, {OldID: 10, NewID: 20}}
	if got, want := Moves([]int64{10, 7, 20, 30, 5, 10}, resets), []Move{{20, 30}, {10, 30}, {5, 6}}; !slices.Equal(got, want) {
		t.Errorf("moves = %v, want %v", got, want)
	}
	if got := Moves([]int64{10}, nil); len(got) != 0 {
		t.Errorf("with no reset, moves = %v", got)
	}
}

// A log that goes round, which no server writes, ends all the same.
func TestLatestEnds(t *testing.T) {
	Latest(Next([]addon.WorkspaceIDReset{{OldID: 1, NewID: 2}, {OldID: 2, NewID: 1}}), 1)
}
