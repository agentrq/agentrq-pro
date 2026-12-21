// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/agentrq/agentrq-pro/imports/internal/entity"
	"github.com/agentrq/agentrq-pro/imports/internal/mapper"
	"github.com/agentrq/agentrq-pro/imports/internal/model"
	"github.com/agentrq/agentrq/backend/addon"
	zlog "github.com/rs/zerolog/log"
)

const (
	// tick is how often the worker looks for a job by default: one queued
	// on another node, or left behind by a node that died.
	tick = 5 * time.Second
	// staleAfter is how long a running job may go without its node's
	// heartbeat before another node takes it: its node died, and with it
	// the import's transaction, so nothing of it was written.
	staleAfter = 5 * time.Minute
	// maxAttempts is how many times a job is run before it fails for good.
	maxAttempts = 3
	// maxResultChars caps a finished job's result.
	maxResultChars = 8000
	// writeTimeout bounds the writes that end a run, made even when the
	// worker is stopping, so a job never stays claimed by a node that is
	// still up.
	writeTimeout = 30 * time.Second
	// emailTimeout bounds an email, so a slow mail server cannot hold up a
	// shutdown.
	emailTimeout = 30 * time.Second
)

func (c *controller) Start(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	c.mu.Lock()
	c.cancel = cancel
	c.mu.Unlock()
	c.wg.Go(func() { c.loop(ctx) })
	return nil
}

func (c *controller) Stop(ctx context.Context) error {
	c.mu.Lock()
	cancel := c.cancel
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	done := make(chan struct{})
	go func() {
		c.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// wake tells the worker of a job just queued; one kick waiting is enough.
func (c *controller) wake() {
	select {
	case c.kick <- struct{}{}:
	default:
	}
}

// loop works the queue at once, then at every tick or kick, until ctx ends.
func (c *controller) loop(ctx context.Context) {
	t := time.NewTicker(c.tick)
	defer t.Stop()
	for {
		c.work(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-c.kick:
		}
	}
}

// work runs the jobs there are, one at a time, until none is left, the
// worker stops, or one goes back in the queue: that one waits for the next
// tick.
func (c *controller) work(ctx context.Context) {
	for ctx.Err() == nil {
		now := c.now().UTC()
		j, ok, err := c.repo.ClaimJob(ctx, now, now.Add(-staleAfter))
		if err != nil {
			if ctx.Err() == nil {
				zlog.Error().Err(err).Msg("[imports] failed to claim a job")
			}
			return
		}
		if !ok || !c.run(ctx, j) {
			return
		}
	}
}

// run brings j in and ends it: done, failed, or back in the queue for
// another attempt, which it answers false for.
func (c *controller) run(ctx context.Context, j model.Job) bool {
	counts, err := c.importJob(ctx, j)
	// What ends the run is written even when the worker is stopping.
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), writeTimeout)
	defer cancel()
	var refusal *entity.ImportError
	switch {
	case err == nil:
		if c.finish(wctx, j, model.JobDone, mapper.FromCountsEntityToJSON(counts)) {
			c.count(wctx, ActionImported, j.UserID, "")
			c.email(wctx, j, doneSubject, doneTemplate, doneData{Counts: countLines(counts), Unchanged: counts.Unchanged, Skipped: counts.Skipped})
		}
	case errors.As(err, &refusal):
		if c.finish(wctx, j, model.JobFailed, strings.Join(refusal.Reasons, "\n")) {
			c.count(wctx, ActionRefused, j.UserID, "")
			c.email(wctx, j, failedSubject, refusedTemplate, refusedData{Reasons: refusal.Reasons})
		}
	case errors.Is(err, addon.ErrNotFound):
		// The account is gone: nobody to tell.
		if c.finish(wctx, j, model.JobFailed, "the account is gone") {
			c.count(wctx, ActionFailed, j.UserID, "")
		}
	case j.Attempts < maxAttempts || ctx.Err() != nil:
		// Cut short by a stop, it is not the job's fault: another node, or
		// the next start, runs it again.
		zlog.Warn().Err(err).Int64("jobID", j.ID).Int("attempt", j.Attempts).Msg("[imports] an import failed; it is queued again")
		if _, rerr := c.repo.RequeueJob(wctx, j.ID, j.Attempts, c.now().UTC()); rerr != nil {
			zlog.Error().Err(rerr).Int64("jobID", j.ID).Msg("[imports] failed to queue an import again")
		}
		return false
	default:
		zlog.Error().Err(err).Int64("jobID", j.ID).Int("attempt", j.Attempts).Msg("[imports] an import failed for good")
		if c.finish(wctx, j, model.JobFailed, err.Error()) {
			c.count(wctx, ActionFailed, j.UserID, "")
			c.email(wctx, j, failedSubject, failedTemplate, nil)
		}
	}
	return true
}

// heartbeat is how often a running job's node says it is still at it, well
// inside staleAfter, so no other node runs it again meanwhile.
var heartbeat = time.Minute

// beat keeps j claimed until done is closed.
func (c *controller) beat(ctx context.Context, j model.Job, done <-chan struct{}) {
	t := time.NewTicker(heartbeat)
	defer t.Stop()
	for {
		select {
		case <-done:
			return
		case <-t.C:
			if err := c.repo.HeartbeatJob(ctx, j.ID, j.Attempts, c.now().UTC()); err != nil {
				zlog.Warn().Err(err).Int64("jobID", j.ID).Msg("[imports] failed to keep an import claimed")
			}
		}
	}
}

// importJob unpacks j's file and brings it in, keeping it claimed while it
// runs. A refusal, the server's or the file's own, is an
// *entity.ImportError with every reason.
func (c *controller) importJob(ctx context.Context, j model.Job) (entity.Counts, error) {
	done := make(chan struct{})
	var beating sync.WaitGroup
	beating.Go(func() { c.beat(context.WithoutCancel(ctx), j, done) })
	defer func() {
		close(done)
		beating.Wait()
	}()
	file, err := unpack(j.File)
	if err != nil {
		ie := err.(*entity.ImportError)
		return entity.Counts{}, &entity.ImportError{Status: ie.Status, Message: ie.Message, Reasons: []string{ie.Message}}
	}
	// The job's id names the run: a retry of one that committed is told so.
	counts, err := c.host.ImportAccount(ctx, j.UserID, strconv.FormatInt(j.ID, 10), file)
	var refusal *addon.Refusal
	if errors.As(err, &refusal) {
		reasons := refusal.Reasons
		if len(reasons) == 0 {
			reasons = []string{refusal.Message}
		}
		return entity.Counts{}, &entity.ImportError{Status: refusal.Status, Message: refusal.Message, Reasons: reasons}
	}
	return counts, err
}

// finish ends j with status and result, capped; false when another node
// took j meanwhile, which then ends it itself.
func (c *controller) finish(ctx context.Context, j model.Job, status int16, result string) bool {
	ok, err := c.repo.FinishJob(ctx, j.ID, j.Attempts, status, capChars(result, maxResultChars), c.now().UTC())
	if err != nil {
		zlog.Error().Err(err).Int64("jobID", j.ID).Msg("[imports] failed to end an import")
		return false
	}
	if !ok {
		zlog.Warn().Int64("jobID", j.ID).Msg("[imports] another node took an import meanwhile")
	}
	return ok
}

// capChars is s cut to at most n characters.
func capChars(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}
