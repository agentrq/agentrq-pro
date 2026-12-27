// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"

	"github.com/rs/zerolog"

	"github.com/agentrq/agentrq/backend/audit"

	entity "github.com/agentrq/agentrq-pro/webhook/internal/entity"
)

// audited starts the audit line of action on w, by the client ctx carries:
// the person in the app, the supervisor's agent over CoreMCP, or, with
// none, the server itself, for the webhook's owner.
func audited(ctx context.Context, action audit.Action, w entity.StoredWebhook) *zerolog.Event {
	e := audit.SuccessFromContext(ctx, action).Str("workspace_id", idString(w.WorkspaceID)).Str("webhook_id", idString(w.ID))
	if _, ok := audit.ClientFromContext(ctx); !ok {
		e = e.Str("user_id", idString(w.UserID))
	}
	return e
}
