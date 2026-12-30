// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectentity

// AccountData is Projects' section of an account's file: the names of the
// projects its triggers may create issues in. The projects are in their team's
// file (TeamData).
type AccountData struct {
	Projects []AccountProject
}

// AccountProject is a project of a team the account is in.
type AccountProject struct {
	ID   int64
	Name string
}

// AccountDataImport is a section being imported by the account AccountID, the
// session's, with the file's Triggers into projects.
type AccountDataImport struct {
	AccountID int64
	Data      AccountData
	Triggers  []AccountTrigger
}

// AccountTrigger creates issues in the project ProjectID of the file.
type AccountTrigger struct {
	ID        int64
	Title     string
	ProjectID int64
}
