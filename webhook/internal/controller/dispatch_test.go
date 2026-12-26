// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	entity "github.com/agentrq/agentrq-pro/webhook/internal/entity"
	"github.com/agentrq/agentrq-pro/webhook/internal/model"
	"github.com/agentrq/agentrq-pro/webhook/internal/repository"
	"github.com/agentrq/agentrq/backend/addon"
)

// queued returns the payloads of the jobs on the first tier, by webhook.
func (f fixture) queued(t *testing.T) map[int64]map[string]any {
	t.Helper()
	out := map[int64]map[string]any{}
	for {
		j, ok := f.pop(t, 0)
		if !ok {
			return out
		}
		d := f.delivery(t, j.id)
		var body map[string]any
		if err := json.Unmarshal(d.Payload, &body); err != nil {
			t.Fatal(err)
		}
		if d.WebhookID != j.webhookID || d.EventType != j.event || eventNames[d.EventType] != body["type"] || d.Status != 0 {
			t.Fatalf("logged %+v for %+v", d, body)
		}
		out[d.WebhookID] = body
	}
}

func TestDispatchSendsAnEventToTheWebhooksThatWantIt(t *testing.T) {
	f, ctx := setup(t), context.Background()
	all := f.create(t, "https://a.io", "*")
	tasks := f.create(t, "https://b.io", "task.*")
	pano := f.create(t, "https://c.io", "pano.created")
	off := f.create(t, "https://d.io", "*")
	if _, err := f.c.Update(ctx, owner, wsID, off.ID, entity.WebhookRequest{Enabled: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	ev := addon.Event{Type: "task.created", WorkspaceID: wsID, UserID: owner, Resource: "task",
		ResourceID: 55, Actor: "agent", Origin: "mcp"}
	if err := f.c.dispatch(ctx, ev); err != nil {
		t.Fatal(err)
	}
	got := f.queued(t)
	if len(got) != 2 || got[all.ID] == nil || got[tasks.ID] == nil || got[pano.ID] != nil {
		t.Fatalf("queued for %v", got)
	}
	body := got[all.ID]
	data := body["data"].(map[string]any)
	if body["type"] != "task.created" || data["workspaceId"] != idString(wsID) || data["actor"] != "agent" ||
		data["origin"] != "mcp" || data["resourceId"] != idString(55) || data["thing"].(map[string]any)["id"] != float64(55) {
		t.Errorf("payload = %v", body)
	}
	if _, err := time.Parse(time.RFC3339, body["timestamp"].(string)); err != nil {
		t.Errorf("timestamp: %v", err)
	}
}

func TestAForksEventsGoToItsParentsWebhooks(t *testing.T) {
	f, ctx := setup(t), context.Background()
	w := f.create(t, "https://a.io", "*")
	f.host.set(func(h *host) { h.snapEmpty = true })
	if err := f.c.dispatch(ctx, addon.Event{Type: "workspace.updated", WorkspaceID: forkID}); err != nil {
		t.Fatal(err)
	}
	got := f.queued(t)
	data, _ := got[w.ID]["data"].(map[string]any)
	if data == nil || data["workspaceId"] != idString(wsID) || data["forkId"] != idString(forkID) || data["resourceId"] != nil || data["thing"] != nil {
		t.Errorf("queued %v", got)
	}
	// The parent's own events name no fork.
	if err := f.c.dispatch(ctx, addon.Event{Type: "workspace.updated", WorkspaceID: wsID}); err != nil {
		t.Fatal(err)
	}
	data, _ = f.queued(t)[w.ID]["data"].(map[string]any)
	if _, ok := data["forkId"]; ok || data["workspaceId"] != idString(wsID) {
		t.Errorf("the parent's event = %v", data)
	}
}

func TestADeletedWorkspacesWebhooksAreSentItsDelete(t *testing.T) {
	f, ctx := setup(t), context.Background()
	w := f.create(t, "https://a.io", "workspace.deleted")
	f.host.remove(wsID)
	if err := f.c.dispatch(ctx, addon.Event{Type: "workspace.deleted", WorkspaceID: wsID, Resource: "workspace", ResourceID: wsID}); err != nil {
		t.Fatal(err)
	}
	if got := f.queued(t); got[w.ID]["type"] != "workspace.deleted" {
		t.Errorf("queued %v", got)
	}
}

// An event still waiting when its workspace's id was reset is sent to the
// webhooks the reset moved, by the ids now: its own, or its parent's for a
// fork. So is the delete of one deleted since.
func TestAnEventFromBeforeAResetIsSent(t *testing.T) {
	const old, oldFork = int64(9001), int64(9002)
	for _, c := range []struct {
		name           string
		was            int64
		gone           bool
		wantWS, wantIn string
	}{
		{"its own", old, false, idString(wsID), ""},
		{"a fork's", oldFork, false, idString(wsID), idString(forkID)},
		{"deleted since", old, true, idString(wsID), ""},
	} {
		f, ctx := setup(t), context.Background()
		w := f.create(t, "https://a.io", "*")
		f.host.set(func(h *host) {
			h.resets = []addon.WorkspaceIDReset{{OldID: old, NewID: 9003}, {OldID: oldFork, NewID: forkID}, {OldID: 9003, NewID: wsID}}
		})
		if c.gone {
			f.host.remove(wsID)
		}
		// What the event is about is the workspace itself, or a task.
		in := c.wantWS
		if c.wantIn != "" {
			in = c.wantIn
		}
		for _, ev := range []struct {
			event addon.Event
			about string
		}{
			{addon.Event{Type: "task.created", Resource: "task", ResourceID: 55}, idString(55)},
			{addon.Event{Type: "workspace.updated", Resource: "workspace", ResourceID: c.was}, in},
		} {
			ev.event.WorkspaceID = c.was
			if err := f.c.dispatch(ctx, ev.event); err != nil {
				t.Fatal(err)
			}
			data, _ := f.queued(t)[w.ID]["data"].(map[string]any)
			fork, _ := data["forkId"].(string)
			if data == nil || data["workspaceId"] != c.wantWS || fork != c.wantIn || data["resourceId"] != ev.about {
				t.Errorf("%s, %s: queued %v", c.name, ev.event.Type, data)
			}
		}
	}
}

// A fork's events name its parent by its new id, and follow its webhooks'
// changes, from the parent's reset on, though the fork was read just before.
func TestAForksEventsFollowItsParentsReset(t *testing.T) {
	const old = int64(9001)
	f, ctx := setup(t), context.Background()
	w := f.create(t, "https://a.io", "*")
	now := addon.Workspace{ID: wsID, UserID: owner}
	f.host.set(func(h *host) { h.workspaces[forkID] = addon.Workspace{ID: forkID, UserID: owner, ForkOfID: old} })
	f.host.set(func(h *host) { h.workspaces[old] = addon.Workspace{ID: old, UserID: owner} })
	if err := repository.MoveWorkspaceID(f.repo.db, owner, wsID, old); err != nil {
		t.Fatal(err)
	}
	send := func(typ string, workspace int64) any {
		t.Helper()
		if err := f.c.dispatch(ctx, addon.Event{Type: typ, WorkspaceID: workspace}); err != nil {
			t.Fatal(err)
		}
		data, _ := f.queued(t)[w.ID]["data"].(map[string]any)
		return data["workspaceId"]
	}
	if got := send("workspace.updated", forkID); got != idString(old) {
		t.Fatalf("before the reset it names %v", got)
	}
	f.host.set(func(h *host) {
		delete(h.workspaces, old)
		h.workspaces[wsID], h.workspaces[forkID] = now, addon.Workspace{ID: forkID, UserID: owner, ForkOfID: wsID}
		h.resets = []addon.WorkspaceIDReset{{OldID: old, NewID: wsID}}
	})
	if err := repository.MoveWorkspaceID(f.repo.db, owner, old, wsID); err != nil {
		t.Fatal(err)
	}
	for _, ev := range []struct {
		typ string
		in  int64
	}{{"workspace.idReset", wsID}, {"workspace.updated", forkID}} {
		if got := send(ev.typ, ev.in); got != idString(wsID) {
			t.Errorf("%s names %v, want %s", ev.typ, got, idString(wsID))
		}
	}
}

// A reset between the reads of an event's workspace and of its webhooks, or
// of its parent, loses it nothing: they are read again.
func TestAnEventIsSentThoughItsWorkspaceIsResetMeanwhile(t *testing.T) {
	const old = int64(9001)
	for _, from := range []int64{old, forkID} {
		f, ctx := setup(t), context.Background()
		w := f.create(t, "https://a.io", "*")
		f.host.set(func(h *host) {
			now := h.workspaces[wsID]
			fork := h.workspaces[forkID]
			delete(h.workspaces, wsID)
			h.workspaces[old] = addon.Workspace{ID: old, UserID: owner, Name: now.Name}
			h.workspaces[forkID] = addon.Workspace{ID: forkID, UserID: owner, ForkOfID: old}
			h.next = func(h *host) {
				delete(h.workspaces, old)
				h.workspaces[wsID], h.workspaces[forkID] = now, fork
				h.resets = []addon.WorkspaceIDReset{{OldID: old, NewID: wsID}}
			}
		})
		if err := f.c.dispatch(ctx, addon.Event{Type: "task.created", WorkspaceID: from, Resource: "task", ResourceID: 55}); err != nil {
			t.Fatal(err)
		}
		if data, _ := f.queued(t)[w.ID]["data"].(map[string]any); data == nil || data["workspaceId"] != idString(wsID) {
			t.Errorf("from %d: queued %v", from, data)
		}
	}
	// A server that cannot say whether it was reset does not take it for
	// one without webhooks.
	f := setup(t)
	f.host.set(func(h *host) { h.next = func(h *host) { h.wsErr = errDown } })
	if err := f.c.dispatch(context.Background(), addon.Event{Type: "task.created", WorkspaceID: wsID}); !errors.Is(err, errDown) {
		t.Errorf("err = %v", err)
	}
}

func TestDispatchPassesOnWhatFails(t *testing.T) {
	ev := addon.Event{Type: "task.created", WorkspaceID: wsID, Resource: "task", ResourceID: 1}
	f := setup(t)
	f.create(t, "https://a.io", "*")
	f.host.set(func(h *host) { h.snapErr = errDown })
	if err := f.c.dispatch(context.Background(), ev); !errors.Is(err, errDown) {
		t.Errorf("snapshot: err = %v", err)
	}
	f.host.set(func(h *host) { h.snapErr, h.snapBad = nil, true })
	if err := f.c.dispatch(context.Background(), ev); err == nil {
		t.Error("a payload that cannot be written was queued")
	}
	f.host.set(func(h *host) { h.snapBad = false })
	f.repo.failOn("CreateWebhookDeliveries", errDown)
	if err := f.c.dispatch(context.Background(), ev); !errors.Is(err, errDown) {
		t.Errorf("store: err = %v", err)
	}
	f = setup(t)
	f.host.set(func(h *host) { h.wsErr = errDown })
	if err := f.c.dispatch(context.Background(), ev); !errors.Is(err, errDown) {
		t.Errorf("workspace: err = %v", err)
	}
	f = setup(t)
	f.host.remove(wsID)
	f.host.set(func(h *host) { h.resetsErr = errDown })
	if err := f.c.dispatch(context.Background(), ev); !errors.Is(err, errDown) {
		t.Errorf("resets: err = %v", err)
	}
	f = setup(t)
	f.repo.failOn("ListWebhooks", errDown)
	if err := f.c.dispatch(context.Background(), ev); !errors.Is(err, errDown) {
		t.Errorf("list: err = %v", err)
	}
	// A fork whose parent cannot be read.
	f = setup(t)
	f.host.remove(wsID)
	ev.WorkspaceID = forkID
	if err := f.c.dispatch(context.Background(), ev); !isNotFound(err) {
		t.Errorf("fork of none: err = %v", err)
	}
	// No workspace, an event no webhook is sent, or one only the page
	// sends: nothing.
	for _, ev := range []addon.Event{
		{Type: "session.created"},
		{Type: "ui.search", WorkspaceID: wsID},
		{Type: TestEventType, WorkspaceID: wsID},
		{Type: "task.created", WorkspaceID: otherWS},
	} {
		if err := f.c.dispatch(context.Background(), ev); err != nil {
			t.Errorf("%s: %v", ev.Type, err)
		}
	}
}

func TestTheCacheMatchesFromMemoryUntilItsTTL(t *testing.T) {
	f, ctx := setup(t), context.Background()
	f.create(t, "https://a.io", "*")
	e1, err := f.c.cache.get(ctx, wsID)
	if err != nil || len(e1.hooks) != 1 {
		t.Fatalf("entry = %+v, %v", e1, err)
	}
	// Added on another instance: not seen until the TTL ends.
	f.repo.db.Create(&model.Webhook{ID: 900, WorkspaceID: wsID, UserID: owner, URL: "https://b.io", Events: `["*"]`, Enabled: true})
	if e, _ := f.c.cache.get(ctx, wsID); len(e.hooks) != 1 {
		t.Errorf("before the TTL: %d hooks", len(e.hooks))
	}
	f.clock.add(cacheTTL)
	if e, _ := f.c.cache.get(ctx, wsID); len(e.hooks) != 2 {
		t.Errorf("after the TTL: %d hooks", len(e.hooks))
	}
	// A change on this instance is seen at once, through a fork's entry too.
	if _, err := f.c.cache.get(ctx, forkID); err != nil {
		t.Fatal(err)
	}
	f.create(t, "https://c.io", "*")
	if e, _ := f.c.cache.get(ctx, forkID); len(e.hooks) != 3 || e.ws.ID != wsID {
		t.Errorf("after a change: %+v", e)
	}
	if len(f.c.cache.m) > 2 {
		t.Errorf("cache holds %d entries", len(f.c.cache.m))
	}
}

func TestExpireKeepsAnEntryLoadedAgain(t *testing.T) {
	now := time.Unix(0, 0)
	var loads atomic.Int32
	h := newHookCache(time.Second, func() time.Time { return now }, func(context.Context, int64) (cacheEntry, error) {
		loads.Add(1)
		return cacheEntry{ws: addon.Workspace{ID: 1}}, nil
	})
	ctx := context.Background()
	_, _ = h.get(ctx, 1)
	h.forget(1)
	now = now.Add(500 * time.Millisecond)
	_, _ = h.get(ctx, 1) // a second fifo item for key 1, expiring later
	now = now.Add(600 * time.Millisecond)
	_, _ = h.get(ctx, 1) // the first item expires; the newer entry stays
	if loads.Load() != 2 || len(h.fifo) != 1 {
		t.Errorf("loads %d, fifo %d", loads.Load(), len(h.fifo))
	}
}

func TestSubscribeDispatchesTheServersEvents(t *testing.T) {
	f := setup(t)
	f.host.set(func(h *host) { h.snapEmpty = true })
	w := f.create(t, "https://a.io", "task.created")
	ctx, cancel := context.WithCancel(context.Background())
	if err := f.c.subscribe(ctx); err != nil {
		t.Fatal(err)
	}
	f.host.events <- addon.Event{Type: "ui.search", WorkspaceID: wsID}
	f.host.events <- addon.Event{Type: "task.created", WorkspaceID: wsID}
	// An event whose workspace cannot be read is logged, not fatal.
	f.host.set(func(h *host) { h.workspaces[otherWS+50] = addon.Workspace{ID: otherWS + 50, ForkOfID: 4242} })
	f.host.events <- addon.Event{Type: "task.created", WorkspaceID: otherWS + 50}
	deadline := time.Now().Add(5 * time.Second)
	var got map[int64]map[string]any
	for time.Now().Before(deadline) {
		if got = f.queued(t); len(got) > 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	f.c.Wait()
	if got[w.ID]["type"] != "task.created" {
		t.Errorf("queued %v", got)
	}
	f.host.set(func(h *host) { h.eventsErr = errDown })
	if err := f.c.subscribe(context.Background()); !errors.Is(err, errDown) {
		t.Errorf("err = %v", err)
	}
	ctx, cancel = context.WithCancel(context.Background())
	if err := f.c.Start(ctx); !errors.Is(err, errDown) {
		t.Errorf("Start: err = %v", err)
	}
	cancel()
	f.c.Wait()
}

func TestSubscribeStopsWhenTheEventsEnd(t *testing.T) {
	f := setup(t)
	if err := f.c.subscribe(context.Background()); err != nil {
		t.Fatal(err)
	}
	close(f.host.events)
	f.c.Wait()
}

func TestLoopbackHosts(t *testing.T) {
	for host, want := range map[string]bool{
		"localhost": true, "LocalHost.": true, "api.localhost": true, "127.0.0.1": true, "127.8.9.10": true,
		"::1": true, "0.0.0.0": true, "::": true, "::ffff:127.0.0.1": true,
		"localhost.example.com": false, "mylocalhost": false, "10.0.0.1": false, "example.com": false, "93.184.216.34": false,
	} {
		if got := isLoopbackHost(host); got != want {
			t.Errorf("isLoopbackHost(%q) = %v, want %v", host, got, want)
		}
	}
}

// An entry read while a change dropped the others may be from before it: it
// is not kept, nor given to who asks after the change.
func TestCacheKeepsNoEntryReadBeforeAChange(t *testing.T) {
	for name, change := range map[string]func(h *hookCache){
		"a reset": func(h *hookCache) { h.clear() }, "a webhook changed": func(h *hookCache) { h.forget(wsID) },
	} {
		var h *hookCache
		loads := int64(0)
		h = newHookCache(time.Minute, time.Now, func(ctx context.Context, id int64) (cacheEntry, error) {
			loads++
			if loads == 1 {
				change(h)
				if e, err := h.get(ctx, id); err != nil || e.in != 2 {
					t.Errorf("%s: asked after it: %+v, %v", name, e, err)
				}
				return cacheEntry{in: 1}, nil
			}
			return cacheEntry{in: loads}, nil
		})
		if _, err := h.get(context.Background(), forkID); err != nil {
			t.Fatal(err)
		}
		if e, err := h.get(context.Background(), forkID); err != nil || e.in != 2 || loads != 2 {
			t.Errorf("%s: kept %+v after %d loads, %v", name, e, loads, err)
		}
	}
}
