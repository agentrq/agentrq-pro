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
	for _, problem := range accountidtest.Problems([]any{&Limit{}, &Job{}}, accountidtest.Columns{
		Others: map[string]string{
			"addon_limits_limits.id":       "its own id",
			"addon_limits_limits.kind":     "the key of a kind",
			"addon_limits_limits.value":    "a number of things",
			"addon_limits_jobs.name":       "the name of a job",
			"addon_limits_jobs.next_at":    "a time",
			"addon_limits_jobs.run":        "the id of a run",
			"addon_limits_jobs.held_until": "a time",
			"addon_limits_jobs.seen_at":    "a time",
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
