// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package model

import (
	"testing"

	"github.com/agentrq/agentrq/backend/addon"
)

// The add-on's tables are addon_authn_<table>, as AgentRQ requires.
func TestTableNames(t *testing.T) {
	if n := (Organization{}).TableName(); n != "addon_authn_organizations" {
		t.Error(n)
	}
	if n := (Member{}).TableName(); n != "addon_authn_members" {
		t.Error(n)
	}
	if n := (Frozen{}).TableName(); n != "addon_authn_frozen" {
		t.Error(n)
	}
	if n := (Invitation{}).TableName(); n != "addon_authn_invitations" {
		t.Error(n)
	}
	if n := (Account{}).TableName(); n != "addon_authn_users" {
		t.Error(n)
	}
	// The way back is into the server's own.
	if n := (ServerAccount{}).TableName(); n != addon.AccountsTable {
		t.Error(n)
	}
}
