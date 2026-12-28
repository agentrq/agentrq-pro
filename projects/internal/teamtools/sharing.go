// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamtools

import (
	"context"

	"github.com/agentrq/agentrq-pro/internal/byperson"
	"github.com/agentrq/agentrq/backend/addon"
)

// Sharing is the context of a call that may share a Pano doc of the account's
// with a team, by linking it. Whoever works in the account would still read it
// there after leaving, and who gave an agent its task is not known, whosever
// its token: while several people work in the account, no agent shares a new
// one.
func Sharing(ctx context.Context, call addon.ToolCall) context.Context {
	if call.OwnAccount != nil {
		if err := call.OwnAccount(ctx); err != nil {
			return byperson.WithoutNewShares(ctx, err)
		}
	}
	return ctx
}
