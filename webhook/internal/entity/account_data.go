// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package entity

import "time"

// AccountWebhook is a webhook as an account's data export holds it: never its
// signing secret, nor how its deliveries went.
type AccountWebhook struct {
	WorkspaceID int64
	URL         string
	Description string
	Events      []string
	CreatedAt   time.Time
}

// AccountDataImport is the webhooks of a file being imported into AccountID.
// Only AccountID and Workspaces, the account's by their ids in the file, are
// the server's word.
type AccountDataImport struct {
	AccountID  int64
	Cutoff     time.Time
	Workspaces map[int64]int64
	Webhooks   []AccountWebhook
}
