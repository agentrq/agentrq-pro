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

// Columns moves every column of the models' tables that names a workspace
// (IsWorkspace) to the id the workspace has now, and answers the ids it
// moved rows to. A column is read once, however long the log: only an id a
// row still holds is moved.
//
// Where a unique index has a row of a later id already, as when its owner
// shared it again, that one stays: it was made after the reset, so its
// settings, such as tasks held back, are the owner's last word.
func Columns(tx *gorm.DB, resets []addon.WorkspaceIDReset, models ...any) ([]int64, error) {
	now := Latest(resets)
	var moved []int64
	for _, m := range models {
		s, err := accountid.Schema(tx, m)
		if err != nil {
			return nil, err
		}
		for _, f := range s.Fields {
			if !IsWorkspace(f) {
				continue
			}
			var held []int64
			if err := tx.Table(s.Table).Where(f.DBName+" <> 0").Distinct().Pluck(f.DBName, &held).Error; err != nil {
				return nil, err
			}
			holds := make(map[int64]bool, len(held))
			for _, id := range held {
				holds[id] = true
			}
			// The last id first, so of one reset twice its row stays.
			for _, r := range slices.Backward(resets) {
				if !holds[r.OldID] {
					continue
				}
				to := now[r.OldID]
				if err := accountid.MoveField(tx, s, f, r.OldID, to, accountid.KeepNew); err != nil {
					return nil, err
				}
				if !slices.Contains(moved, to) {
					moved = append(moved, to)
				}
			}
		}
	}
	return moved, nil
}

// IsWorkspace is whether a field names an account's workspace: a stored
// ...WorkspaceID, but not a ...TeamWorkspaceID, whose id is never reset.
func IsWorkspace(f *schema.Field) bool {
	return f.DBName != "" && strings.HasSuffix(f.Name, "WorkspaceID") && !strings.HasSuffix(f.Name, "TeamWorkspaceID")
}
