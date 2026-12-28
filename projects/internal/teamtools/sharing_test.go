// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamtools

import (
	"context"
	"errors"
	"testing"

	"github.com/agentrq/agentrq-pro/internal/byperson"
	"github.com/agentrq/agentrq/backend/addon"
)

func TestSharing(t *testing.T) {
	why := errors.New("several people")
	asks := func(err error) func(context.Context) error { return func(context.Context) error { return err } }
	for name, c := range map[string]struct {
		call addon.ToolCall
		why  error
	}{
		"alone":                {addon.ToolCall{UserID: 1, OwnAccount: asks(nil)}, nil},
		"nothing to ask":       {addon.ToolCall{UserID: 1}, nil},
		"others work in it":    {addon.ToolCall{UserID: 1, OwnAccount: asks(why)}, why},
		"a member's own agent": {addon.ToolCall{UserID: 1, MemberID: 2, OwnAccount: asks(why)}, why},
	} {
		if got := byperson.NoNewShares(Sharing(context.Background(), c.call)); got != c.why {
			t.Errorf("%s: %v, want %v", name, got, c.why)
		}
	}
}
