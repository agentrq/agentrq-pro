// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package workspaceid catches an add-on up on the workspaces whose id
// people reset while a server without the add-on ran: its WorkspaceIDReset
// hook did not run for those.
package workspaceid

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/schema"

	"github.com/agentrq/agentrq-pro/internal/accountid"
	"github.com/agentrq/agentrq/backend/addon"
)

// Move moves an add-on's rows by the resets, oldest first, in tx.
type Move func(tx *gorm.DB, resets []addon.WorkspaceIDReset) error

// CatchUp runs move, in one transaction, with every workspace id reset the
// server logged. It reads the whole log each time: an add-on that is off
// has no start to remember, and moving a row moved already changes nothing.
//
// Call it in Build, not Start: the server's events reach the add-ons before
// their Start, and a task moved then would leave its issue, its workspace
// on the project by its former id only.
func CatchUp(ctx context.Context, h addon.Host, move Move) error {
	resets, err := h.WorkspaceIDResets(ctx, time.Time{})
	if err != nil {
		return fmt.Errorf("%w: %w", ErrReadResets, err)
	}
	if len(resets) == 0 {
		return nil
	}
	err = h.DB(ctx).WithContext(ctx).Transaction(func(tx *gorm.DB) error { return move(tx, resets) })
	if err != nil {
		return fmt.Errorf("%w: %w", ErrMoveRows, err)
	}
	return nil
}

// Latest is the id each workspace reset has now, by every id it had: one
// reset twice has the last from either.
func Latest(resets []addon.WorkspaceIDReset) map[int64]int64 {
	now := make(map[int64]int64, len(resets))
	for _, r := range slices.Backward(resets) {
		id := r.NewID
		if later, ok := now[id]; ok {
			id = later
		}
		now[r.OldID] = id
	}
	return now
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
	now := Latest(resets)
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
			holds := make(map[int64]bool, len(ids))
			for _, id := range ids {
				holds[id] = true
			}
			// The last id first, so of one reset twice its row stays.
			for _, r := range slices.Backward(resets) {
				if !holds[r.OldID] {
					continue
				}
				if err := accountid.MoveField(tx, s, f, r.OldID, now[r.OldID], accountid.KeepNew); err != nil {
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
