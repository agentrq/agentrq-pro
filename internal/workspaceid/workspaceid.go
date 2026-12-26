// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package workspaceid catches an add-on up on the workspaces whose id
// people reset while a server without the add-on ran: its WorkspaceIDReset
// hook did not run for those.
package workspaceid

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/schema"

	"github.com/agentrq/agentrq-pro/internal/accountid"
	"github.com/agentrq/agentrq-pro/internal/retrytx"
	"github.com/agentrq/agentrq/backend/addon"
)

// Move moves an add-on's rows by the resets, oldest first, in tx.
type Move func(tx *gorm.DB, resets []addon.WorkspaceIDReset) error

// CatchUp runs move, in one transaction (retrytx), with every workspace id
// reset the server logged. It reads the whole log each time: an add-on that
// is off has no start to remember, and moving a row moved already changes
// nothing.
//
// The workspaces keep their ids until it is done: another instance that
// resets one again waits, and its hooks find the rows moved.
//
// Call it in Build, not Start: the server's events reach the add-ons before
// their Start, and a task moved then would leave its issue, its workspace
// on the project by its former id only.
func CatchUp(ctx context.Context, h addon.Host, move Move) error {
	deleted := map[int64]bool{}
	for known := -1; ; {
		resets, err := h.WorkspaceIDResets(ctx, time.Time{})
		if err != nil {
			return fmt.Errorf("%w: %w", ErrReadResets, err)
		}
		if len(resets) == 0 {
			return nil
		}
		var gone []int64
		err = retrytx.Run(ctx, h.DB(ctx), func(tx *gorm.DB) error {
			var err error
			if gone, err = hold(tx, Latest(resets)); err != nil {
				return err
			}
			if slices.ContainsFunc(gone, func(id int64) bool { return !deleted[id] }) {
				return errGone
			}
			return move(tx, resets)
		})
		if !errors.Is(err, errGone) {
			if err != nil {
				return fmt.Errorf("%w: %w", ErrMoveRows, err)
			}
			return nil
		}
		// Reset again since the log was read, which it says now; or, when it
		// says no more than before, deleted.
		if len(resets) == known {
			for _, id := range gone {
				deleted[id] = true
			}
		}
		known = len(resets)
	}
}

// hold keeps the workspaces' ids, the values of now, as they are until tx
// ends, and answers those that no workspace has. Any other change to a
// workspace goes on meanwhile.
func hold(tx *gorm.DB, now map[int64]int64) ([]int64, error) {
	ids := slices.Compact(slices.Sorted(maps.Values(now)))
	var gone []int64
	for some := range slices.Chunk(ids, 1000) {
		var held []int64
		if err := tx.Table("workspaces").Clauses(clause.Locking{Strength: "KEY SHARE"}).Where("id IN ?", some).Order("id").Pluck("id", &held).Error; err != nil {
			return nil, err
		}
		for _, id := range some {
			if _, ok := slices.BinarySearch(held, id); !ok {
				gone = append(gone, id)
			}
		}
	}
	return gone, nil
}

// Latest is the id each workspace reset has now, by every id it had: one
// reset twice has the last from either.
func Latest(resets []addon.WorkspaceIDReset) map[int64]int64 {
	next := nextIDs(resets)
	now := make(map[int64]int64, len(next))
	for id := range next {
		now[id], _ = last(next, id)
	}
	return now
}

// Age is how many resets ago a workspace had each id: 0, or none, for the
// one it has now. A row by a younger id was made later.
func Age(resets []addon.WorkspaceIDReset) map[int64]int {
	next := nextIDs(resets)
	age := make(map[int64]int, len(next))
	for id := range next {
		_, age[id] = last(next, id)
	}
	return age
}

// nextIDs is the id that replaced each one. An id is reset once, and never
// used again.
func nextIDs(resets []addon.WorkspaceIDReset) map[int64]int64 {
	next := make(map[int64]int64, len(resets))
	for _, r := range resets {
		next[r.OldID] = r.NewID
	}
	return next
}

// last follows id to the one it has now, and counts the resets on the way.
// It goes by the ids alone: the log is in the order of the instances'
// clocks, and two that differ list a workspace's resets the wrong way round.
func last(next map[int64]int64, id int64) (int64, int) {
	for n := 0; ; n++ {
		to, ok := next[id]
		if !ok || n == len(next) {
			return id, n
		}
		id = to
	}
}

// Held are the ids in a table's column that a reset replaced, by now, the
// Latest ids. The column is read once, however long the log.
func Held(tx *gorm.DB, table, column string, now map[int64]int64) ([]int64, error) {
	var ids []int64
	if err := tx.Table(table).Where(column+" <> 0").Distinct().Pluck(column, &ids).Error; err != nil {
		return nil, err
	}
	return slices.DeleteFunc(ids, func(id int64) bool { _, reset := now[id]; return !reset }), nil
}

// Columns moves every column of the models' tables that names a workspace
// (IsWorkspace) to the id the workspace has now.
//
// Where a unique index has a row of a later id already, as when its owner
// shared it again, that one stays: it was made after the reset, so its
// settings, such as tasks held back, are the owner's last word.
func Columns(tx *gorm.DB, resets []addon.WorkspaceIDReset, models ...any) error {
	now, age := Latest(resets), Age(resets)
	for _, m := range models {
		s, err := accountid.Schema(tx, m)
		if err != nil {
			return err
		}
		for _, f := range s.Fields {
			if !IsWorkspace(f) {
				continue
			}
			ids, err := Held(tx, s.Table, f.DBName, now)
			if err != nil {
				return err
			}
			// The latest id first, so of one reset twice its row stays.
			slices.SortFunc(ids, func(a, b int64) int {
				return cmp.Or(cmp.Compare(age[a], age[b]), cmp.Compare(a, b))
			})
			for _, id := range ids {
				if err := accountid.MoveField(tx, s, f, id, now[id], accountid.KeepNew); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// IsWorkspace is whether a field names an account's workspace: a stored
// ...WorkspaceID, but not a ...TeamWorkspaceID, whose id is never reset.
func IsWorkspace(f *schema.Field) bool {
	return f.DBName != "" && strings.HasSuffix(f.Name, "WorkspaceID") && !strings.HasSuffix(f.Name, "TeamWorkspaceID")
}
