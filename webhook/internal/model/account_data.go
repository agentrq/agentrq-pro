// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package model

// OwnWorkspace is a workspace of an account's, in the server's own table.
type OwnWorkspace struct {
	ID       int64
	Name     string
	ForkOfID int64
}

// TableName is the server's workspaces'.
func (OwnWorkspace) TableName() string { return "workspaces" }
