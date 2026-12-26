// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package peopletest stands in for the server's accounts in tests.
package peopletest

import (
	"context"

	"github.com/agentrq/agentrq-pro/internal/people"
	"github.com/agentrq/agentrq/backend/addon"
)

// Users reads the accounts given as addon.Host's Users does: one not among
// them is left out.
func Users(accounts ...addon.User) people.Users {
	return func(_ context.Context, ids []int64) (map[int64]addon.User, error) {
		out := map[int64]addon.User{}
		for _, id := range ids {
			for _, a := range accounts {
				if a.ID == id {
					out[id] = a
				}
			}
		}
		return out, nil
	}
}
