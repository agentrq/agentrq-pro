// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package model

import (
	"testing"

	"github.com/agentrq/agentrq-pro/internal/accountid/accountidtest"
)

// Every column that names an account moves when the account's id is reset
// (repository.MoveAccountID): a new id or text fails here until it is called
// ...UserID or ...By, and so moves, or says what it holds.
func TestEveryAccountColumnMoves(t *testing.T) {
	for _, problem := range accountidtest.Problems(Models(), accountidtest.Columns{
		Accounts: []string{
			"addon_webhook_webhooks.user_id",
		},
		Others: map[string]string{
			"addon_webhook_webhooks.id":                   "its own id",
			"addon_webhook_webhooks.workspace_id":         "a workspace",
			"addon_webhook_webhooks.url":                  "a link",
			"addon_webhook_webhooks.description":          "a person's words",
			"addon_webhook_webhooks.events":               "event types",
			"addon_webhook_webhooks.secret":               "a sealed secret",
			"addon_webhook_webhooks.prev_secret":          "a sealed secret",
			"addon_webhook_webhooks.disabled_reason":      "a reason",
			"addon_webhook_webhook_deliveries.id":         "its own id",
			"addon_webhook_webhook_deliveries.webhook_id": "a webhook",
			"addon_webhook_webhook_deliveries.payload":    "a message, whose writer's account repository.MoveAccountID moves",
		},
	}) {
		t.Error(problem)
	}
}
