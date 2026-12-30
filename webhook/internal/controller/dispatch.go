// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/agentrq/agentrq-pro/internal/again"
	"github.com/agentrq/agentrq-pro/internal/recovered"
	"github.com/agentrq/agentrq/backend/addon"
	zlog "github.com/rs/zerolog/log"
	"golang.org/x/sync/singleflight"

	"github.com/agentrq/agentrq-pro/internal/workspaceid"
	"github.com/agentrq/agentrq-pro/webhook/internal/mapper"
)

const (
	// cacheTTL is how long a workspace's webhooks are matched from memory:
	// how soon one added on another instance is sent its first event.
	cacheTTL = 15 * time.Second
	// dispatchers is how many events are turned into deliveries at once, and
	// maxWaiting how many wait for that, in all. The host buffers those that
	// come after, and drops what it cannot hold. maxWaiting is more than one
	// workspace makes in the time an event is tried for, so one whose reads
	// keep failing leaves room for the others: some 10 MB when full.
	dispatchers = 4
	maxWaiting  = 1 << 16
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
		seen, workspaceID = len(resets), workspaceid.Latest(workspaceid.Next(resets), workspaceID)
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
		e.hooks = append(e.hooks, hookEntry{id: w.ID, sub: newSubscription(mapper.FromWebhookModelToEntity(w).Events)})
	}
	return e, nil
}

// waiting is an event not yet queued, and when it came.
type waiting struct {
	ev addon.Event
	at time.Time
}

// subscribe reads the server's events, each into its workspace's line.
func (c *controller) subscribe(ctx context.Context) error {
	events, err := c.host.Events(ctx)
	if err != nil {
		return err
	}
	work := again.Working(ctx)
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		for ev := range events {
			if _, ok := sent(ev.Type); !ok || ev.WorkspaceID == 0 {
				continue
			}
			c.room <- struct{}{}
			c.toLine(ctx, work, waiting{ev, c.now()})
		}
	}()
	return nil
}

// toLine puts an event in its workspace's line, starting the line's one
// goroutine if it has none: an event that has to be read again holds up the
// later ones of its workspace, which stay in order, and no other's.
func (c *controller) toLine(ctx, work context.Context, w waiting) {
	id := w.ev.WorkspaceID
	c.linesMu.Lock()
	line, runs := c.lines[id]
	c.lines[id] = append(line, w)
	c.linesMu.Unlock()
	if runs {
		return
	}
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		for {
			c.linesMu.Lock()
			line := c.lines[id]
			if len(line) == 0 {
				delete(c.lines, id)
				c.linesMu.Unlock()
				return
			}
			c.lines[id] = line[1:]
			c.linesMu.Unlock()
			c.fromLine(ctx, work, line[0])
			<-c.room
		}
	}()
}

// fromLine queues an event's deliveries, and says so when it cannot.
func (c *controller) fromLine(ctx, work context.Context, w waiting) {
	defer recovered.Log(fmt.Sprintf("webhook: queueing the deliveries of %s in workspace %d", w.ev.Type, w.ev.WorkspaceID))
	if err := c.dispatch(ctx, work, w); err != nil {
		zlog.Error().Err(err).Str("event", w.ev.Type).Int64("workspaceID", w.ev.WorkspaceID).Int64("resourceID", w.ev.ResourceID).
			Msg("[webhook] failed to queue an event: its webhooks are not sent it")
	}
}

// dispatch queues a delivery of an event to each of its workspace's
// webhooks that wants it. What fails is tried again until the event is
// again.Longest old, once at least: nothing else sends the event. The
// deliveries keep their ids meanwhile, so one stored by a try whose answer
// was lost is not stored, or sent, twice. The tries run under work, which
// outlives ctx: a server that stops still has each event tried once more.
func (c *controller) dispatch(ctx, work context.Context, w waiting) error {
	var ms []message
	failed := false
	return again.Do(ctx, c.sleep, max(again.Longest-c.now().Sub(w.at), 0), func() error {
		c.dispatching <- struct{}{}
		defer func() { <-c.dispatching }()
		var err error
		if ms == nil {
			ms, err = c.messages(work, w)
		}
		if err == nil && len(ms) > 0 {
			err = c.enqueue(work, ms, w.at)
		}
		if err != nil && !failed {
			failed = true
			zlog.Warn().Err(err).Str("event", w.ev.Type).Int64("workspaceID", w.ev.WorkspaceID).Msg("[webhook] an event could not be queued at once")
		}
		return err
	})
}

// messages are an event's, one for each of its workspace's webhooks that
// wants it.
func (c *controller) messages(ctx context.Context, w waiting) ([]message, error) {
	ev, wsID := w.ev, w.ev.WorkspaceID
	code, ok := sent(ev.Type)
	if !ok || wsID == 0 {
		return nil, nil
	}
	entry, err := c.cache.get(ctx, wsID)
	if isNotFound(err) {
		return nil, again.Final(err)
	}
	if err != nil {
		return nil, err
	}
	var targets []int64
	for _, h := range entry.hooks {
		if h.sub.wants(ev.Type) {
			targets = append(targets, h.id)
		}
	}
	if len(targets) == 0 {
		return nil, nil
	}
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
		// Gone under that id: deleted, or reset since its webhooks were read.
		resets, err2 := c.resets(ctx)
		if err2 != nil {
			return nil, err2
		}
		if now := workspaceid.Latest(workspaceid.Next(resets), entry.in); now != entry.in {
			ev.WorkspaceID, ev.ResourceID = now, now
			key, val, err = c.host.Snapshot(ctx, ev)
		}
	}
	if err != nil {
		return nil, err
	}
	if key != "" {
		data[key] = val
	}
	payload, err := envelope(ev.Type, w.at, data)
	if err != nil {
		return nil, again.Final(err)
	}
	ms := make([]message, len(targets))
	for i, id := range targets {
		ms[i] = message{id: c.host.NextID(), webhookID: id, event: code, payload: payload}
	}
	return ms, nil
}
