// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package audits names the webhook add-on's actions in core's audit trail.
package audits

import "github.com/agentrq/agentrq/backend/audit"

// A webhook is a credential and a destination for an account's data: its
// changes, its secret's, and the server turning it off are audited.
const (
	Create       audit.Action = "workspace.webhook.create"
	Update       audit.Action = "workspace.webhook.update"
	Delete       audit.Action = "workspace.webhook.delete"
	SecretReveal audit.Action = "workspace.webhook.secret.reveal"
	SecretRotate audit.Action = "workspace.webhook.secret.rotate"
	Disable      audit.Action = "workspace.webhook.disable"
)
