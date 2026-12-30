// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package model

import "testing"

// The add-on's tables are addon_webhook_<table>, as AgentRQ requires.
func TestTableNames(t *testing.T) {
	if n := (Webhook{}).TableName(); n != "addon_webhook_webhooks" {
		t.Error(n)
	}
	if n := (WebhookDelivery{}).TableName(); n != "addon_webhook_webhook_deliveries" {
		t.Error(n)
	}
}

// The workspaces are the server's, and none of the add-on's tables.
func TestTheWorkspacesAreTheServers(t *testing.T) {
	if got := (OwnWorkspace{}).TableName(); got != "workspaces" || len(Models()) != 2 {
		t.Errorf("read from %q, with %d tables", got, len(Models()))
	}
}
