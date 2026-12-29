// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agentrq/agentrq/backend/addon"

	"github.com/agentrq/agentrq-pro/internal/again"
	entity "github.com/agentrq/agentrq-pro/webhook/internal/entity"
	"github.com/agentrq/agentrq-pro/webhook/internal/model"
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
	if err := f.dispatch(ctx, ev); err != nil {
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
	if err := f.dispatch(ctx, addon.Event{Type: "workspace.updated", WorkspaceID: forkID}); err != nil {
		t.Fatal(err)
	}
	got := f.queued(t)
	data, _ := got[w.ID]["data"].(map[string]any)
	if data == nil || data["workspaceId"] != idString(wsID) || data["forkId"] != idString(forkID) || data["resourceId"] != nil || data["thing"] != nil {
		t.Errorf("queued %v", got)
	}
	// The parent's own events name no fork.
	if err := f.dispatch(ctx, addon.Event{Type: "workspace.updated", WorkspaceID: wsID}); err != nil {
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
	if err := f.dispatch(ctx, addon.Event{Type: "workspace.deleted", WorkspaceID: wsID, Resource: "workspace", ResourceID: wsID}); err != nil {
		t.Fatal(err)
	}
	if got := f.queued(t); got[w.ID]["type"] != "workspace.deleted" {
		t.Errorf("queued %v", got)
	}
}

func TestDispatchPassesOnWhatFails(t *testing.T) {
	ev := addon.Event{Type: "task.created", WorkspaceID: wsID, Resource: "task", ResourceID: 1}
	f := setup(t)
	f.create(t, "https://a.io", "*")
	f.host.set(func(h *host) { h.snapErr = errDown })
	if err := f.dispatch(context.Background(), ev); !errors.Is(err, errDown) {
		t.Errorf("snapshot: err = %v", err)
	}
	f.host.set(func(h *host) { h.snapErr, h.snapBad = nil, true })
	if err := f.dispatch(context.Background(), ev); err == nil {
		t.Error("a payload that cannot be written was queued")
	}
	f.host.set(func(h *host) { h.snapBad = false })
	f.repo.failOn("CreateWebhookDeliveries", errDown)
	if err := f.dispatch(context.Background(), ev); !errors.Is(err, errDown) {
		t.Errorf("store: err = %v", err)
	}
	f = setup(t)
	f.host.set(func(h *host) { h.wsErr = errDown })
	if err := f.dispatch(context.Background(), ev); !errors.Is(err, errDown) {
		t.Errorf("workspace: err = %v", err)
	}
	f = setup(t)
	f.repo.failOn("ListWebhooks", errDown)
	if err := f.dispatch(context.Background(), ev); !errors.Is(err, errDown) {
		t.Errorf("list: err = %v", err)
	}
	// A fork whose parent cannot be read.
	f = setup(t)
	f.host.remove(wsID)
	ev.WorkspaceID = forkID
	if err := f.dispatch(context.Background(), ev); !isNotFound(err) {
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
		if err := f.dispatch(context.Background(), ev); err != nil {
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

// The server recovers no goroutine of an add-on's: a panic while an event is
// queued drops that event, and the next is queued.
func TestAPanicWhileAnEventIsQueuedEndsOnlyThat(t *testing.T) {
	f := setup(t)
	f.host.set(func(h *host) { h.snapEmpty = true })
	w := f.create(t, "https://a.io", "task.created")
	next, asked := f.c.host.NextID, make(chan struct{}, 1)
	var once sync.Once
	f.c.host.NextID = func() int64 {
		once.Do(func() {
			asked <- struct{}{}
			panic("no ids now")
		})
		return next()
	}
	ctx, cancel := context.WithCancel(context.Background())
	if err := f.c.subscribe(ctx); err != nil {
		t.Fatal(err)
	}
	f.host.events <- addon.Event{Type: "task.created", WorkspaceID: wsID}
	<-asked
	f.host.events <- addon.Event{Type: "task.created", WorkspaceID: wsID}
	var got map[int64]map[string]any
	for deadline := time.Now().Add(5 * time.Second); len(got) == 0 && time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		got = f.queued(t)
	}
	cancel()
	f.c.Wait()
	if got[w.ID]["type"] != "task.created" {
		t.Errorf("queued %v", got)
	}
}

// Whatever fails on the way, an event is queued once it no longer does: once,
// and as it was when it came.
func TestAnEventIsQueuedOnceWhatFailedWorks(t *testing.T) {
	for name, fail := range map[string]func(f fixture, err error){
		"the workspace":  func(f fixture, err error) { f.host.set(func(h *host) { h.wsErr = err }) },
		"its webhooks":   func(f fixture, err error) { f.repo.failOn("ListWebhooks", err) },
		"the snapshot":   func(f fixture, err error) { f.host.set(func(h *host) { h.snapErr = err }) },
		"the deliveries": func(f fixture, err error) { f.repo.failOn("CreateWebhookDeliveries", err) },
		"the answer to a commit": func(f fixture, err error) {
			f.repo.mu.Lock()
			defer f.repo.mu.Unlock()
			f.repo.lost = err
		},
	} {
		f := setup(t)
		w := f.create(t, "https://a.io", "*")
		f.create(t, "https://b.io", "*")
		fail(f, errDown)
		came, waits, sleep := f.clock.now(), 0, f.c.sleep
		f.c.sleep = func(ctx context.Context, d time.Duration) bool {
			if waits++; waits == 3 {
				fail(f, nil)
			}
			return sleep(ctx, d)
		}
		if err := f.dispatch(context.Background(), addon.Event{Type: "task.created", WorkspaceID: wsID, Resource: "task", ResourceID: 55}); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var stored int64
		f.repo.db.Model(&model.WebhookDelivery{}).Count(&stored)
		first, ok := f.pop(t, 0)
		second, ok2 := f.pop(t, 0)
		_, more := f.pop(t, 0)
		if stored != 2 || !ok || !ok2 || more || first.webhookID == second.webhookID || waits == 0 {
			t.Fatalf("%s: %d stored, queued %v %v, a third %v, after %d waits", name, stored, first, second, more, waits)
		}
		if first.webhookID != w.ID {
			first = second
		}
		var body map[string]any
		if err := json.Unmarshal(f.delivery(t, first.id).Payload, &body); err != nil || body["timestamp"] != came.Format(time.RFC3339) || !first.due.Equal(came) {
			t.Errorf("%s: %v due %v, came %v (%v)", name, body, first.due, came, err)
		}
	}
}

// types are the events on the first tier, in order, until n are.
func (f fixture) types(t *testing.T, n int) []string {
	t.Helper()
	var out []string
	for deadline := time.Now().Add(5 * time.Second); len(out) < n && time.Now().Before(deadline); {
		if j, ok := f.pop(t, 0); ok {
			out = append(out, idString(j.webhookID)+" "+eventNames[j.event])
		} else {
			time.Sleep(2 * time.Millisecond)
		}
	}
	return out
}

// An event that waits to be read again holds up the later ones of its
// workspace, which keep their order, and no other workspace's. A server that
// stops meanwhile tries each once more.
func TestAWaitingEventHoldsUpOnlyItsWorkspace(t *testing.T) {
	for name, stops := range map[string]bool{"the read works again": false, "the server stops": true} {
		f := setup(t)
		w := f.create(t, "https://a.io", "*")
		f.repo.db.Create(&model.Webhook{ID: 900, WorkspaceID: otherWS, UserID: stranger, URL: "https://b.io", Events: `["*"]`, Enabled: true})
		var down atomic.Bool
		down.Store(true)
		snapshot := f.c.host.Snapshot
		f.c.host.Snapshot = func(ctx context.Context, e addon.Event) (string, any, error) {
			if down.Load() && e.WorkspaceID == wsID {
				return "", nil, errDown
			}
			return snapshot(ctx, e)
		}
		asleep, wake := make(chan struct{}, 1), make(chan struct{})
		f.c.sleep = func(ctx context.Context, _ time.Duration) bool {
			asleep <- struct{}{}
			select {
			case <-wake:
				return true
			case <-ctx.Done():
				return false
			}
		}
		ctx, cancel := context.WithCancel(context.Background())
		if err := f.c.subscribe(ctx); err != nil {
			t.Fatal(err)
		}
		f.host.events <- addon.Event{Type: "task.created", WorkspaceID: wsID}
		<-asleep
		f.host.events <- addon.Event{Type: "task.updated", WorkspaceID: wsID}
		f.host.events <- addon.Event{Type: "task.deleted", WorkspaceID: wsID}
		f.host.events <- addon.Event{Type: "task.created", WorkspaceID: otherWS}
		if got := f.types(t, 1); !slices.Equal(got, []string{idString(900) + " task.created"}) {
			t.Errorf("%s: meanwhile queued %v", name, got)
		}
		down.Store(false)
		if stops {
			cancel()
		} else {
			close(wake)
		}
		want := []string{idString(w.ID) + " task.created", idString(w.ID) + " task.updated", idString(w.ID) + " task.deleted"}
		if got := f.types(t, 3); !slices.Equal(got, want) {
			t.Errorf("%s: queued %v, want %v", name, got, want)
		}
		cancel()
		f.c.Wait()
		if len(f.c.lines) != 0 || len(f.c.room) != 0 || len(f.c.dispatching) != 0 {
			t.Errorf("%s: left %v, %d, %d", name, f.c.lines, len(f.c.room), len(f.c.dispatching))
		}
	}
}

// An event that can never be queued is given up after a while, and the time
// the ones behind it waited counts for them.
func TestAnEventIsGivenUpAfterAWhile(t *testing.T) {
	f := setup(t)
	f.create(t, "https://a.io", "*")
	f.host.set(func(h *host) { h.snapErr = errDown })
	came := f.clock.now()
	ev := addon.Event{Type: "task.created", WorkspaceID: wsID}
	if err := f.dispatch(context.Background(), ev); !errors.Is(err, errDown) || f.clock.now().Sub(came) != again.Longest {
		t.Errorf("err = %v after %v", err, f.clock.now().Sub(came))
	}
	gone := f.clock.now()
	if err := f.c.dispatch(context.Background(), context.Background(), waiting{ev, came}); !errors.Is(err, errDown) || !f.clock.now().Equal(gone) {
		t.Errorf("the next: err = %v after %v", err, f.clock.now().Sub(gone))
	}
}
