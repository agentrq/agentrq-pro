// Copyright 2027 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package accountmove is what the add-ons say of everything in an account
// before it moves to another: what stays with the organization it leaves, why
// it cannot go, whether they keep something on a supervisor, and which of its
// workspaces are not merged with one of the same name there. The sign-in add-on
// moves it and knows none of them.
package accountmove

import (
	"context"
	"errors"
	"slices"
	"sync"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq/backend/addon"
)

// Staying are things that stay, as one list of the page before the move.
type Staying struct {
	// Title is the list's, as in "Teams".
	Title string
	// Names are theirs, as people know them.
	Names []string
}

// Part is what one add-on says. A nil func says nothing.
type Part struct {
	// Stays lists what the account from has part in that is other people's too.
	Stays func(db *gorm.DB, from int64) ([]Staying, error)
	// Refuses says in sentences what the account to has no place for, and by how
	// much.
	Refuses func(ctx context.Context, from, to int64) ([]string, error)
	// Uses is whether the add-on keeps something on a workspace that its
	// deletion would take, asked in the transaction that moves the account.
	Uses func(tx *gorm.DB, workspaceID int64) (bool, error)
	// Apart names those of merges that are not to be, each with why. It is asked
	// as the person looks and again as the account moves, through tx alone.
	Apart func(tx *gorm.DB, merges []addon.WorkspaceMerge) ([]Word, error)
	// Merging says what a merge does that the person has to know before.
	Merging func(tx *gorm.DB, merges []addon.WorkspaceMerge) ([]Word, error)

	name string
}

var (
	mu    sync.RWMutex
	parts = map[string]Part{}
)

// Have sets what the add-on called name says. What it has rows for it says from
// its init on, as its hooks move them whether it is on or not; what only holds
// while it is on, from its Build. A zero Part says nothing.
func Have(name string, p Part) {
	mu.Lock()
	defer mu.Unlock()
	p.name = name
	parts[name] = p
}

// all are the parts in one order, Teams' before Projects', whose projects are
// its teams'.
func all() []Part {
	mu.RLock()
	defer mu.RUnlock()
	names := make([]string, 0, len(parts))
	for name := range parts {
		names = append(names, name)
	}
	slices.Sort(names)
	slices.Reverse(names)
	out := make([]Part, len(names))
	for i, name := range names {
		out[i] = parts[name]
	}
	return out
}

// Stays is what stays of the account from, lists with no names left out, read
// from db within ctx.
func Stays(ctx context.Context, db *gorm.DB, from int64) ([]Staying, error) {
	db = db.WithContext(ctx)
	var out []Staying
	var errs []error
	for _, p := range all() {
		if p.Stays == nil {
			continue
		}
		some, err := p.Stays(db, from)
		out, errs = append(out, some...), append(errs, err)
	}
	return slices.DeleteFunc(out, func(s Staying) bool { return len(s.Names) == 0 }), errors.Join(errs...)
}

// Refuses is why the account to cannot take everything of from; none when it
// can.
func Refuses(ctx context.Context, from, to int64) ([]string, error) {
	var out []string
	var errs []error
	for _, p := range all() {
		if p.Refuses == nil {
			continue
		}
		some, err := p.Refuses(ctx, from, to)
		out, errs = append(out, some...), append(errs, err)
	}
	return out, errors.Join(errs...)
}

// Uses is whether any add-on keeps something on the workspace.
func Uses(tx *gorm.DB, workspaceID int64) (bool, error) {
	for _, p := range all() {
		if p.Uses == nil {
			continue
		}
		if used, err := p.Uses(tx, workspaceID); err != nil || used {
			return used, err
		}
	}
	return false, nil
}
