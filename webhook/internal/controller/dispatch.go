// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/agentrq/agentrq-pro/internal/recovered"
	"github.com/agentrq/agentrq/backend/addon"
	zlog "github.com/rs/zerolog/log"
	"golang.org/x/sync/singleflight"
)

const (
	// cacheTTL is how long a workspace's webhooks are matched from memory:
	// how soon one added on another instance is sent its first event.
	cacheTTL = 15 * time.Second
	// dispatchers turn events into deliveries. The host buffers the events
	// waiting for one, and drops what it cannot hold.
	dispatchers = 4
)

// hookEntry is one of a workspace's webhooks that is on, for matching.
type hookEntry struct {
	id  int64
	sub subscription
}

// cacheEntry is what an event's workspace sends to: the workspace that
// owns the webhooks (a fork's parent for a fork), only its ID when it was
// deleted, and its webhooks that are on.
type cacheEntry struct {
	ws addon.Workspace
	// in is the workspace the event happened in, by its id now.
	in      int64
	hooks   []hookEntry
	expires time.Time
}

type fifoItem struct {
	key     int64
	expires time.Time
}

// hookCache holds each workspace's entry for a TTL. Every entry lives as
// long, so they expire in the order they were made: a FIFO queue, whose
// expired head is dropped on each read, bounds the map with no sweep.
// Concurrent misses of a workspace share one load.
type hookCache struct {
	ttl  time.Duration
	now  func() time.Time
	load func(ctx context.Context, workspaceID int64) (cacheEntry, error)

	mu     sync.Mutex
	m      map[int64]*cacheEntry
	fifo   []fifoItem
	flight singleflight.Group
}

func newHookCache(ttl time.Duration, now func() time.Time, load func(context.Context, int64) (cacheEntry, error)) *hookCache {
	return &hookCache{ttl: ttl, now: now, load: load, m: map[int64]*cacheEntry{}}
}

// get returns the entry of the workspace an event happened in.
func (h *hookCache) get(ctx context.Context, workspaceID int64) (*cacheEntry, error) {
	now := h.now()
	h.mu.Lock()
	h.expire(now)
	e, ok := h.m[workspaceID]
	h.mu.Unlock()
	if ok {
		return e, nil
	}
	v, err, _ := h.flight.Do(strconv.FormatInt(workspaceID, 10), func() (any, error) {
		// Detached, so one caller giving up does not fail the others.
		entry, err := h.load(context.WithoutCancel(ctx), workspaceID)
		if err != nil {
			return nil, err
		}
		entry.expires = h.now().Add(h.ttl)
		h.mu.Lock()
		h.m[workspaceID] = &entry
		h.fifo = append(h.fifo, fifoItem{workspaceID, entry.expires})
		h.mu.Unlock()
		return &entry, nil
	})
	if err != nil {
		return nil, err
	}
	return v.(*cacheEntry), nil
}

// expire drops the entries past their TTL; h.mu is held.
func (h *hookCache) expire(now time.Time) {
	i := 0
	for ; i < len(h.fifo) && !now.Before(h.fifo[i].expires); i++ {
		it := h.fifo[i]
		// A key forgotten and loaded again has a newer entry: keep it.
		if e, ok := h.m[it.key]; ok && e.expires.Equal(it.expires) {
			delete(h.m, it.key)
		}
	}
	if i > 0 {
		// Compact rather than reslice, so the spent head is freed.
		h.fifo = append(h.fifo[:0], h.fifo[i:]...)
	}
}

// forget drops the entries of a workspace's webhooks after a change on
// this instance, so it is matched from the change at once.
func (h *hookCache) forget(workspaceID int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for k, e := range h.m {
		if e.ws.ID == workspaceID {
			delete(h.m, k)
		}
	}
}

// loadHooks reads the entry of the workspace an event happened in. One that
// has no webhooks may have been reset since the event, or as it was read: it
// is read again, by the id it has now, until no other reset came meanwhile.
// Webhooks still under a former id, reset by an instance without the add-on
// running beside this one, are moved first.
func (c *controller) loadHooks(ctx context.Context, workspaceID int64) (cacheEntry, error) {
	for seen := 0; ; {
		e, err := c.readHooks(ctx, workspaceID)
		if len(e.hooks) > 0 || err != nil && !isNotFound(err) {
			return e, err
		}
		resets, err2 := c.resets(ctx)
		if err2 != nil {
			return cacheEntry{}, err2
		}
		if len(resets) <= seen {
			if err != nil {
				return e, err
			}
			had, err := c.moveStragglers(ctx, e.ws.ID, resets)
			if err != nil || !had {
				return e, err
			}
			// Read again even if this moved none: another may have, since e
			// was read.
			return c.readHooks(ctx, workspaceID)
		}
		seen, workspaceID = len(resets), latest(nextIDs(resets), workspaceID)
	}
}

// readHooks reads a workspace's entry as it is now.
func (c *controller) readHooks(ctx context.Context, workspaceID int64) (cacheEntry, error) {
	ws, err := c.host.Workspace(ctx, workspaceID)
	switch {
	case isNotFound(err):
		// Deleted: its webhooks stay until they are sent workspace.deleted.
		ws = addon.Workspace{ID: workspaceID}
	case err != nil:
		return cacheEntry{}, err
	case ws.ForkOfID != 0:
		if ws, err = c.host.Workspace(ctx, ws.ForkOfID); err != nil {
			return cacheEntry{}, err
		}
	}
	rows, err := c.repo.ListWebhooks(ctx, ws.ID)
	if err != nil {
		return cacheEntry{}, err
	}
	e := cacheEntry{ws: ws, in: workspaceID}
	for _, w := range rows {
		if !w.Enabled {
			continue
		}
		var list []string
		_ = json.Unmarshal([]byte(w.Events), &list) // written by apply, a JSON list
		e.hooks = append(e.hooks, hookEntry{id: w.ID, sub: newSubscription(list)})
	}
	return e, nil
}

// subscribe reads the server's events, for the dispatchers.
func (c *controller) subscribe(ctx context.Context) error {
	events, err := c.host.Events(ctx)
	if err != nil {
		return err
	}
	for range dispatchers {
		c.wg.Add(1)
		go func() {
			defer c.wg.Done()
			for ev := range events {
				func() {
					defer recovered.Log(fmt.Sprintf("webhook: queueing the deliveries of %s in workspace %d", ev.Type, ev.WorkspaceID))
					if err := c.dispatch(ctx, ev); err != nil {
						zlog.Error().Err(err).Str("event", ev.Type).Int64("workspaceID", ev.WorkspaceID).
							Msg("[webhook] failed to queue an event")
					}
				}()
			}
		}()
	}
	return nil
}

// dispatch queues a delivery of an event to each of its workspace's
// webhooks that wants it.
func (c *controller) dispatch(ctx context.Context, ev addon.Event) error {
	code, ok := sent(ev.Type)
	wsID := ev.WorkspaceID
	if !ok || wsID == 0 {
		return nil
	}
	entry, err := c.cache.get(ctx, wsID)
	if err != nil {
		return err
	}
	var targets []int64
	for _, h := range entry.hooks {
		if h.sub.wants(ev.Type) {
			targets = append(targets, h.id)
		}
	}
	if len(targets) == 0 {
		return nil
	}
	now := c.now()
	// A fork's events are its parent's: workspaceId names the parent, and
	// forkId the fork the event happened in.
	data := map[string]any{
		"workspaceId": idString(entry.ws.ID),
		"actor":       ev.Actor,
		"origin":      ev.Origin,
	}
	if entry.ws.ID != entry.in {
		data["forkId"] = idString(entry.in)
	}
	if ev.ResourceID == wsID { // the workspace itself
		ev.ResourceID = entry.in
	}
	if ev.ResourceID != 0 {
		data["resourceId"] = idString(ev.ResourceID)
	}
	key, val, err := c.host.Snapshot(ctx, ev)
	if err == nil && key == "" && ev.Resource == "workspace" && ev.ResourceID == entry.in {
		// Gone under that id: reset since its webhooks were read.
		// With the log unread it is sent as it is: it may be a deleted
		// workspace's last.
		resets, readErr := c.resets(ctx)
		if readErr != nil {
			zlog.Error().Err(readErr).Int64("workspaceID", entry.in).Msg("[webhook] failed to read the workspace id resets")
		}
		if now := latest(nextIDs(resets), entry.in); now != entry.in {
			ev.WorkspaceID, ev.ResourceID = now, now
			key, val, err = c.host.Snapshot(ctx, ev)
		}
	}
	if err != nil {
		return err
	}
	if key != "" {
		data[key] = val
	}
	payload, err := envelope(ev.Type, now, data)
	if err != nil {
		return err
	}
	ms := make([]message, len(targets))
	for i, id := range targets {
		ms[i] = message{id: c.host.NextID(), webhookID: id, event: code, payload: payload}
	}
	return c.enqueue(ctx, ms, now)
}
