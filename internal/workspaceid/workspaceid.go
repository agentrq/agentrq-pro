// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package workspaceid follows a workspace whose id the server reset, for the
// add-ons whose rows name it: a reset made by a server without the add-on
// built in ran no hook of its.
package workspaceid

import (
	"cmp"
	"slices"

	"github.com/agentrq/agentrq/backend/addon"
)

// Next is the id that replaced each one. An id is reset once, and never
// given again.
func Next(resets []addon.WorkspaceIDReset) map[int64]int64 {
	next := make(map[int64]int64, len(resets))
	for _, r := range resets {
		next[r.OldID] = r.NewID
	}
	return next
}

// Latest follows a workspace's id to the one it has now. It goes by the ids
// alone: the log is in the order of the instances' clocks, and two that
// differ list a workspace's resets the wrong way round.
func Latest(next map[int64]int64, workspaceID int64) int64 {
	for range next {
		to, ok := next[workspaceID]
		if !ok {
			break
		}
		workspaceID = to
	}
	return workspaceID
}

// Move is a former id of a workspace, and the one it has now.
type Move struct{ Old, New int64 }

// Moves are the moves of those ids that were reset, each once. A workspace's
// newest former id comes first, as ids grow: what is at the new id already
// when an older one's things arrive was made after them.
func Moves(ids []int64, resets []addon.WorkspaceIDReset) []Move {
	next := Next(resets)
	var moves []Move
	for _, id := range ids {
		if now := Latest(next, id); now != id {
			moves = append(moves, Move{Old: id, New: now})
		}
	}
	slices.SortFunc(moves, func(a, b Move) int { return cmp.Compare(b.Old, a.Old) })
	return slices.Compact(moves)
}
