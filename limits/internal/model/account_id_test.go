// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package model

import (
	"testing"

	"github.com/agentrq/agentrq-pro/internal/accountid/accountidtest"
)

// No column names an account, so nothing here moves when root's id does.
func TestEveryAccountColumnMoves(t *testing.T) {
	for _, problem := range accountidtest.Problems([]any{&Limit{}}, accountidtest.Columns{
		Others: map[string]string{
			"addon_limits_limits.id":    "its own id",
			"addon_limits_limits.kind":  "the key of a kind",
			"addon_limits_limits.value": "a number of things",
		},
	}) {
		t.Error(problem)
	}
}

// The server's own tables, as it names them.
func TestTheServersTables(t *testing.T) {
	if got := (Session{}).TableName() + " " + (Machine{}).TableName(); got != "sessions machines" {
		t.Errorf("read %s", got)
	}
}
