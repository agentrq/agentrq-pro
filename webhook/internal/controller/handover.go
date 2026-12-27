// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/mustafaturan/fq"
	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/webhook/internal/repository/slots"
)

// handOverEvery is how often a server looks for the places of servers that
// are gone: how late a delivery due at once can be for it.
const handOverEvery = 5 * time.Second

// shares says whether other servers may run on the add-on's folder, each in a
// place of its own.
func (c *controller) shares() bool { return c.slot != nil && !c.slot.Alone() }

// resume sends held jobs, each at its own due time.
func (c *controller) resume(ctx context.Context, jobs []job) {
	if len(jobs) == 0 {
		return
	}
	slices.SortStableFunc(jobs, func(a, b job) int { return a.due.Compare(b.due) })
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		for _, j := range jobs {
			if !c.sleep(ctx, j.due.Sub(c.now())) {
				return // stopping: they stay held
			}
			c.toLane(ctx, j)
		}
	}()
}

// watch takes over, until ctx ends, the deliveries of servers that are gone,
// and, while unread, reads again what this server's own held folder would not
// give: left to the next start, its row could be gone by then.
func (c *controller) watch(ctx context.Context, unread bool) {
	for (unread || c.shares()) && c.sleep(ctx, handOverEvery) && ctx.Err() == nil {
		var own []job
		if unread {
			var err error
			own, err = c.held.load()
			unread = err != nil
		}
		c.resume(ctx, append(own, c.adopt(ctx)...))
	}
}

// adopt moves into this server's held folder what waits in the places of
// servers that are gone, and returns it to be sent.
func (c *controller) adopt(ctx context.Context) []job {
	if !c.shares() {
		return nil
	}
	unlock, ok := c.slot.TryGather()
	if !ok {
		return nil // another server is at it
	}
	defer unlock()
	return c.takeOver(ctx, c.held, c.slot.Others())
}

// HandOver leaves what this server has waiting in the first place, where a
// server alone on the folder looks, an older version of the add-on too,
// unless a server runs on it: that one takes it over. A job it could not
// write stays on its queue.
func (c *controller) HandOver(ctx context.Context) {
	if !c.shares() {
		return
	}
	// Given up first, so whoever gathers next finds it free.
	c.slot.Release()
	unlock, ok := c.slot.Gather(ctx)
	if !ok {
		return
	}
	defer unlock()
	first, ok := c.slot.First()
	if !ok {
		return
	}
	defer first.Release()
	// To its end once begun, the stop's deadline over or not: an older
	// version reads no other place's queue.
	c.takeOver(context.WithoutCancel(ctx), newHeld(filepath.Join(first.Dir(), slots.HeldDir)), first.Others())
}

// takeOver moves the jobs of places no server runs on into a held folder,
// releases the places, and returns the jobs the folder did not have. All are
// moved before any is sent: a move cut short can leave one in two places.
func (c *controller) takeOver(ctx context.Context, into *held, gone []*slots.Slot) []job {
	var out []job
	for _, s := range gone {
		before := len(out)
		// What it lacks shows in the moves, which report it.
		_ = os.MkdirAll(into.dir, 0o700)
		jobs, heldErr := takeHeld(into, filepath.Join(s.Dir(), slots.HeldDir))
		queued, queueErr := c.takeQueued(ctx, into, s.Dir())
		out = append(append(out, jobs...), queued...)
		if err := errors.Join(heldErr, queueErr); err != nil {
			c.failedPlace(s.Dir(), err, "[webhook] failed to take over the deliveries of a server that stopped")
		} else {
			c.failed.Delete(s.Dir())
		}
		if n := len(out) - before; n > 0 {
			zlog.Info().Int("deliveries", n).Str("folder", s.Dir()).Msg("[webhook] took over the deliveries of a server that stopped")
		}
		s.Release()
	}
	return out
}

// failedPlace logs what is wrong with a place once, until a look at it goes
// well: it is tried again at every one, and may never work.
func (c *controller) failedPlace(place string, err error, msg string) {
	if _, said := c.failed.LoadOrStore(place, true); !said {
		zlog.Error().Err(err).Str("folder", place).Msg(msg)
	}
}

// writable makes a folder, and checks that a file can be written in it.
func writable(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	probe := filepath.Join(dir, "probe"+tmpSuffix)
	if err := os.WriteFile(probe, []byte{0}, 0o600); err != nil {
		return err
	}
	return os.Remove(probe)
}

// takeHeld moves the held files of dir into another held folder. One that
// cannot be moved stays, for the next time, and is in the error.
func takeHeld(into *held, dir string) ([]job, error) {
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	var out []job
	jobs, err := newHeld(dir).load()
	errs := []error{err}
	for _, j := range jobs {
		name := heldName(j)
		path := filepath.Join(dir, name)
		if !into.reserve(name) {
			_ = os.Remove(path) // the same job, held already
			continue
		}
		if err := os.Rename(path, filepath.Join(into.dir, name)); err != nil {
			into.forget(name)
			errs = append(errs, err)
			continue
		}
		out = append(out, j)
	}
	// Only a folder, which goes only once empty: a link to one is kept.
	if fi, err := os.Lstat(dir); err == nil && fi.IsDir() {
		_ = os.Remove(dir)
	}
	return out, errors.Join(errs...)
}

// takeQueued holds every job of the queue in a place's folder, until ctx ends,
// and removes the queue once it is empty. A job that cannot be written goes
// back on it, and the rest stay there. One that cannot be put back either is
// returned all the same, to be sent from memory, as a worker sends a job it
// cannot hold: a stopping server loses it.
func (c *controller) takeQueued(ctx context.Context, into *held, place string) ([]job, error) {
	dir := filepath.Join(place, slots.QueueDir)
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	// Before a job leaves the queue: a folder that cannot be written, a full
	// disk included, would leave it nowhere.
	if err := writable(into.dir); err != nil {
		return nil, fmt.Errorf("hold its queued deliveries: %w", err)
	}
	q, err := c.openQueue(place)
	if err != nil {
		return nil, fmt.Errorf("open its queue: %w", err)
	}
	// A job read off the queue is moved, or put back, whatever ctx says.
	keep := context.WithoutCancel(ctx)
	var out []job
	var failed error
	stopped := false
drain:
	for tier := range tiers {
		for {
			if stopped = ctx.Err() != nil; stopped {
				break drain // the next look has the rest
			}
			b, err := q.Pop(keep, uint8(tier+1))
			if errors.Is(err, fq.ErrEmpty) {
				break
			}
			if err != nil {
				// The other tiers are read all the same.
				failed = errors.Join(failed, fmt.Errorf("read its queue: %w", err))
				break
			}
			j, ok := decodeJob(b)
			if !ok {
				continue
			}
			added, err := into.put(j)
			if err != nil {
				into.forget(heldName(j))
				failed = errors.Join(failed, fmt.Errorf("hold a queued delivery: %w", err))
				if err := q.Push(keep, uint8(tier+1), b); err != nil {
					zlog.Error().Err(err).Int64("deliveryID", j.id).Msg("[webhook] failed to leave a delivery on its queue")
					out = append(out, j)
				}
				break drain
			}
			if added {
				out = append(out, j)
			}
		}
	}
	q.Close(keep)
	if stopped || failed != nil {
		return out, failed
	}
	if err := os.RemoveAll(dir); err != nil {
		return out, fmt.Errorf("remove its emptied queue: %w", err)
	}
	return out, nil
}
