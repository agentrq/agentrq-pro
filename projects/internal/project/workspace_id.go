// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package project

import (
	"context"
	"errors"
	"time"

	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/internal/workspaceid"
	"github.com/agentrq/agentrq/backend/addon"
)

// ResetRepository is what FollowResets reads and moves.
type ResetRepository interface {
	NamedWorkspaces(ctx context.Context) ([]int64, error)
	MoveWorkspaceID(ctx context.Context, oldID, newID int64) error
}

// FollowResets moves the rows still under a workspace's former id: it was
// reset where no hook ran, by a server without Projects built in. It reads
// every reset, as Projects may have been away for any time, and runs after
// Teams moved its shares, which say what a team can still read. What fails is
// logged, and tried again at the next start: it stops no server.
func FollowResets(ctx context.Context, r ResetRepository, resets func(ctx context.Context, since time.Time) ([]addon.WorkspaceIDReset, error)) {
	if err := followResets(ctx, r, resets); err != nil {
		zlog.Error().Err(err).Msg("[projects] failed to follow the reset workspace ids")
	}
}

func followResets(ctx context.Context, r ResetRepository, resets func(ctx context.Context, since time.Time) ([]addon.WorkspaceIDReset, error)) error {
	logged, err := resets(ctx, time.Time{})
	if err != nil || len(logged) == 0 {
		return err
	}
	ids, err := r.NamedWorkspaces(ctx)
	if err != nil {
		return err
	}
	var failed []error
	for _, m := range workspaceid.Moves(ids, logged) {
		failed = append(failed, r.MoveWorkspaceID(ctx, m.Old, m.New))
	}
	return errors.Join(failed...)
}
