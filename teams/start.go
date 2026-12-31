// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teams

import (
	"context"
	"fmt"
	"sync"
	"time"

	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/teams/internal/upkeep"
	"github.com/agentrq/agentrq-pro/teams/teamlive"
	"github.com/agentrq/agentrq-pro/teams/teamrepo"
	"github.com/agentrq/agentrq/backend/addon"
)

// invitationSweep is how often expired team invitations are counted.
const invitationSweep = time.Hour

// startStore is what the worker's store reads and records.
type startStore interface {
	teamlive.Repository
	upkeep.Starts
	upkeep.Files
	ForgetImportedMembers(ctx context.Context, now time.Time) error
}

var _ startStore = (*teamrepo.Repo)(nil)

// worker is the add-on's work while the server runs: its catch-up at start,
// the fan-out of task changes to teammates' open pages, the invitation
// expiry sweep, and the files of the teams that went with an account.
type worker struct {
	h     addon.Host
	store startStore
	teams upkeep.Invitations
	live  teamlive.Live
	sweep time.Duration
	now   func() time.Time
	wg    sync.WaitGroup
}

// start catches up, then follows the server's events and sweeps the
// invitations until ctx ends.
func (w *worker) start(ctx context.Context) error {
	if err := w.catchUp(ctx); err != nil {
		return err
	}
	events, err := w.h.Events(ctx)
	if err != nil {
		return fmt.Errorf("follow the server's events: %w", err)
	}
	w.wg.Add(3)
	go func() {
		defer w.wg.Done()
		teamlive.Run(ctx, w.store, w.live, events)
	}()
	go func() {
		defer w.wg.Done()
		sweepInvitations(ctx, w.teams, w.sweep)
	}()
	go func() {
		defer w.wg.Done()
		w.purgeFiles(ctx)
	}()
	return nil
}

// stop waits for the work start began, which ends with its context, within
// ctx.
func (w *worker) stop(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		w.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// catchUp is upkeep.CatchUp, from now.
func (w *worker) catchUp(ctx context.Context) error {
	return upkeep.CatchUp(ctx, w.store, upkeep.Server{WorkspaceIDResets: w.h.WorkspaceIDResets, GitSyncChanged: w.h.GitSyncChanged}, w.now())
}

// sweepInvitations counts expired team invitations every interval until ctx
// is done.
func sweepInvitations(ctx context.Context, c upkeep.Invitations, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			countExpired(ctx, c)
		}
	}
}

func countExpired(ctx context.Context, c upkeep.Invitations) {
	end, ok := addon.Round(ctx)
	if !ok {
		return
	}
	defer end()
	upkeep.CountExpired(ctx, c)
}

// purgeWanted wakes the worker for the files of a team just deleted with an
// account; off, there is no worker, and the next start with Teams on finds
// them.
var purgeWanted = make(chan struct{}, 1)

func wakePurge() {
	select {
	case purgeWanted <- struct{}{}:
	default:
	}
}

// purgeFiles deletes the files of the teams that went with an account: at
// once, when woken, and every sweep, for those another instance's deletion
// left or whose delete failed, until ctx is done.
func (w *worker) purgeFiles(ctx context.Context) {
	t := time.NewTicker(w.sweep)
	defer t.Stop()
	for {
		if err := w.purge(ctx); err != nil && ctx.Err() == nil {
			zlog.Warn().Err(err).Msg("deleting the files of deleted teams failed; trying again later")
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-purgeWanted:
		}
	}
}

// purge is upkeep.Purge, of the host's files, and forgets the addresses of
// imported members that were kept long enough.
func (w *worker) purge(ctx context.Context) error {
	end, ok := addon.Round(ctx)
	if !ok {
		return ctx.Err()
	}
	defer end()
	if err := w.store.ForgetImportedMembers(ctx, w.now()); err != nil {
		return err
	}
	return upkeep.Purge(ctx, w.store, func(f string) error { return w.h.Files.Delete(f) })
}
