// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamentity

// AccountData is Teams' section of an account's file: the names of its teams.
// Each team has a file of its own (TeamData).
type AccountData struct {
	Teams []AccountTeam
}

// AccountTeam is a team the account is in.
type AccountTeam struct {
	ID   int64
	Name string
}

// AccountDataImport is a section being imported by the account AccountID, the
// session's: the names of its Teams, and Workspaces, the account's own by the
// ids the file gives them.
type AccountDataImport struct {
	AccountID  int64
	Teams      []string
	Workspaces map[int64]int64
}
