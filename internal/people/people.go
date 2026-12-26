// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package people puts accounts' names into rows that hold only their ids.
// Accounts are AgentRQ's, in tables of its own: an add-on's SQL never names
// them, and reads people through AgentRQ's Host alone.
package people

import (
	"context"

	"github.com/agentrq/agentrq/backend/addon"
)

// Users reads accounts by id, as addon.Host's Users does: one that is gone or
// deleted is left out.
type Users func(ctx context.Context, ids []int64) (map[int64]addon.User, error)

// Person is an account a row names by its id, 0 for none, and where the row
// shows it. A nil field is not shown.
type Person struct {
	ID                   int64
	Name, Email, Picture *string
}

// Name fills in everyone in one read, however many rows name them, and reads
// nothing for nobody. Someone gone or deleted keeps what the row has. A nil
// Users leaves the rows as they are.
func (u Users) Name(ctx context.Context, everyone []Person) error {
	if u == nil {
		return nil
	}
	seen := map[int64]bool{0: true}
	var ids []int64
	for _, p := range everyone {
		if !seen[p.ID] {
			seen[p.ID] = true
			ids = append(ids, p.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	users, err := u(ctx, ids)
	if err != nil {
		return err
	}
	for _, p := range everyone {
		if a, ok := users[p.ID]; ok {
			set(p.Name, a.Name)
			set(p.Email, a.Email)
			set(p.Picture, a.Picture)
		}
	}
	return nil
}

func set(to *string, v string) {
	if to != nil {
		*to = v
	}
}
