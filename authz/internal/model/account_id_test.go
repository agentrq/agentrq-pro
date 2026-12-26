// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package model

import (
	"testing"

	"github.com/agentrq/agentrq-pro/internal/accountid/accountidtest"
)

// No column names an account, so nothing here moves when root's id does: the
// organization stays the same.
func TestEveryAccountColumnMoves(t *testing.T) {
	for _, problem := range accountidtest.Problems([]any{&Relation{}, &Fill{}}, accountidtest.Columns{
		Others: map[string]string{
			"addon_authz_fills.id":                  "always FillID",
			"addon_authz_relations.id":              "its own id",
			"addon_authz_relations.organization_id": "an organization",
			"addon_authz_relations.object_id":       "a workspace, or another object an account has",
		},
	}) {
		t.Error(problem)
	}
}
