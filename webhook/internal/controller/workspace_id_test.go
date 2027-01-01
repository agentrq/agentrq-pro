// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq/backend/addon"

	entity "github.com/agentrq/agentrq-pro/webhook/internal/entity"
	"github.com/agentrq/agentrq-pro/webhook/internal/mapper"
	"github.com/agentrq/agentrq-pro/webhook/internal/model"
	"github.com/agentrq/agentrq-pro/webhook/internal/repository"
)

// These are ids that wsID and forkID had before.
const wasWS, wasFork, between = int64(9001), int64(9002), int64(9003)

// was puts the server before the resets: the workspace is wasWS, and its fork
// wasFork. The returned func makes them, the workspace's twice in a row.
func (f fixture) was(t *testing.T) func(h *host) {
	t.Helper()
	f.host.set(func(h *host) {
		delete(h.workspaces, wsID)
		delete(h.workspaces, forkID)
		h.workspaces[wasWS] = addon.Workspace{ID: wasWS, UserID: owner}
		h.workspaces[wasFork] = addon.Workspace{ID: wasFork, UserID: owner, ForkOfID: wasWS}
	})
	if err := repository.MoveWorkspaceID(f.repo.db, owner, wsID, wasWS); err != nil {
		t.Fatal(err)
	}
	return func(h *host) {
		delete(h.workspaces, wasWS)
		delete(h.workspaces, wasFork)
		h.workspaces[wsID] = addon.Workspace{ID: wsID, UserID: owner}
		h.workspaces[forkID] = addon.Workspace{ID: forkID, UserID: owner, ForkOfID: wsID}
		h.resets = []addon.WorkspaceIDReset{{OldID: wasWS, NewID: between, UserID: owner}, {OldID: wasFork, NewID: forkID, UserID: owner}, {OldID: between, NewID: wsID, UserID: owner}}
		if err := repository.MoveWorkspaceID(f.repo.db, owner, wasWS, wsID); err != nil {
			t.Error(err)
		}
	}
}

// An event from before the resets reaches the webhooks they moved, by the ids
// now, whether they came before its workspace was read or as it was.
func TestAnEventFromBeforeAResetIsSent(t *testing.T) {
	for _, c := range []struct {
		name             string
		in               int64
		wantIn, wantFork string
	}{
		{"the workspace's", wasWS, idString(wsID), ""},
		{"a fork's", wasFork, idString(forkID), idString(forkID)},
	} {
		for _, during := range []bool{false, true} {
			f := setup(t)
			w := f.create(t, "https://a.io", "*")
			reset := f.was(t)
			f.host.set(func(h *host) {
				if during {
					h.next = reset
				} else {
					reset(h)
				}
			})
			if err := f.dispatch(context.Background(), addon.Event{Type: "workspace.updated", WorkspaceID: c.in, Resource: "workspace", ResourceID: c.in}); err != nil {
				t.Fatal(err)
			}
			data, _ := f.queued(t)[w.ID]["data"].(map[string]any)
			fork, _ := data["forkId"].(string)
			if data == nil || data["workspaceId"] != idString(wsID) || data["resourceId"] != c.wantIn || fork != c.wantFork {
				t.Errorf("%s, during %v: queued %v", c.name, during, data)
			}
		}
	}
}

// A deleted workspace's last event is sent though it was reset before, and a
// server that cannot say whether one was reset says so.
func TestAnEventOfAWorkspaceResetThenDeleted(t *testing.T) {
	f, ev := setup(t), addon.Event{Type: "workspace.updated", WorkspaceID: wasWS}
	w := f.create(t, "https://a.io", "*")
	f.host.set(f.was(t))
	f.host.remove(wsID)
	f.host.set(func(h *host) { h.resetsErr = errDown })
	if err := f.dispatch(context.Background(), ev); !errors.Is(err, errDown) {
		t.Errorf("with the resets failing = %v", err)
	}
	f.host.set(func(h *host) { h.resetsErr = nil })
	if err := f.dispatch(context.Background(), ev); err != nil {
		t.Fatal(err)
	}
	if data, _ := f.queued(t)[w.ID]["data"].(map[string]any); data == nil || data["workspaceId"] != idString(wsID) {
		t.Errorf("queued %v", data)
	}
}

// A message stored with the former ids, its fork read from the cache too,
// is sent with those now. What a person quoted stays.
func TestAWaitingMessageIsSentWithTheIDsNow(t *testing.T) {
	f, ctx := setup(t), context.Background()
	rcv := newReceiver(t, 200)
	f.create(t, rcv.URL, "*")
	reset := f.was(t)
	quoting := addon.Event{Type: "workspace.updated", WorkspaceID: wasFork, Actor: `"` + idString(wasWS) + `"`}
	for _, step := range []func(){func() {}, func() { f.host.set(reset) }} {
		step()
		if err := f.dispatch(ctx, quoting); err != nil {
			t.Fatal(err)
		}
	}
	// A server that cannot read the resets sends nothing, and tries again.
	f.host.set(func(h *host) { h.resetsErr = errDown })
	for range 2 {
		j, ok := f.pop(t, 0)
		if !ok || !f.c.attempt(ctx, j) || rcv.count() != 0 {
			t.Fatalf("queued %v, sent %d", ok, rcv.count())
		}
	}
	f.host.set(func(h *host) { h.resetsErr = nil })
	f.run(t)
	if rcv.count() != 2 {
		t.Fatalf("sent %d, want 2", rcv.count())
	}
	for _, b := range rcv.bodies {
		if got := string(b); !strings.Contains(got, `"workspaceId":"`+idString(wsID)+`"`) || !strings.Contains(got, `"forkId":"`+idString(forkID)+`"`) ||
			!strings.Contains(got, `"actor":"\"`+idString(wasWS)+`\""`) {
			t.Errorf("sent %s", got)
		}
	}
}

// newWS and newerWS are ids that wsID is given.
const newWS, newerWS = int64(9100), int64(9101)

// reset gives from the id to, as a server does where no hook of the add-on's
// runs: the workspace moves, its webhooks do not.
func reset(h *host, from, to int64) {
	delete(h.workspaces, from)
	h.workspaces[to] = addon.Workspace{ID: to, UserID: owner}
	h.resets = append(h.resets, addon.WorkspaceIDReset{OldID: from, NewID: to, UserID: owner})
}

// workspaceOf is the workspace a webhook is stored under.
func (f fixture) workspaceOf(t *testing.T, id int64) int64 {
	t.Helper()
	return f.webhook(t, id).WorkspaceID
}

// A workspace reset where no hook ran, by a server without the add-on, keeps
// its webhooks: the sweep moves them, however long ago it was, and never
// deletes them, whatever fails.
func TestAResetNoHookSawIsFollowedByTheSweep(t *testing.T) {
	for name, fail := range map[string]func(f fixture){
		"nothing":               func(fixture) {},
		"reading the resets":    func(f fixture) { f.host.set(func(h *host) { h.resetsErr = errDown }) },
		"reading the webhooks'": func(f fixture) { f.repo.failOn("WebhookWorkspaces", errDown) },
		"moving them":           func(f fixture) { f.repo.failOn("MoveWorkspaceWebhooks", errDown) },
	} {
		f, ctx := setup(t), context.Background()
		w := f.create(t, "https://a.io", "*")
		f.host.set(func(h *host) { reset(h, wsID, newWS) })
		f.clock.add(disableAfter + 30*24*time.Hour)
		f.c.sleep = func(context.Context, time.Duration) bool { return false }
		fail(f)
		if err := f.c.followResets(ctx); (name == "nothing") != (err == nil) || err != nil && !errors.Is(err, errDown) {
			t.Errorf("%s: err = %v", name, err)
		}
		// Put back, for the sweep to follow or to leave.
		if err := repository.MoveWorkspaceID(f.repo.db, owner, newWS, wsID); err != nil {
			t.Fatal(err)
		}
		f.c.sweep(ctx)
		want := newWS
		if name == "reading the resets" || name == "moving them" {
			want = wsID
		}
		if got := f.workspaceOf(t, w.ID); got != want {
			t.Errorf("%s: the webhook is in %d, want %d", name, got, want)
		}
	}
}

// Start follows before it subscribes to the events, so the first one finds
// its webhooks; one that cannot goes on all the same.
func TestStartFollowsTheResetsNoHookSaw(t *testing.T) {
	for _, down := range []bool{false, true} {
		f := setup(t)
		w := f.create(t, "https://a.io", "*")
		f.host.set(func(h *host) {
			reset(h, wsID, newWS)
			if down {
				h.resetsErr = errDown
			}
		})
		want := newWS
		if down {
			want = wsID
		}
		var at int64
		f.c.host.Events = func(context.Context) (<-chan addon.Event, error) {
			at = f.workspaceOf(t, w.ID)
			return nil, errDown
		}
		ctx, cancel := context.WithCancel(context.Background())
		err := f.c.Start(ctx)
		cancel()
		f.c.Wait()
		if !errors.Is(err, errDown) || at != want {
			t.Errorf("down %v: subscribed with the webhook in %d, want %d (%v)", down, at, want, err)
		}
	}
}

// A webhook saved as its workspace is reset, after the reset's hook ran, goes
// to the new id. One that cannot be moved then is by the next sweep.
func TestAWebhookSavedDuringAResetFollowsIt(t *testing.T) {
	for name, c := range map[string]struct {
		resets, move error
	}{"followed": {}, "the resets down": {resets: errDown}, "the move failing": {move: errDown}} {
		f, ctx := setup(t), context.Background()
		f.repo.failOn("MoveWorkspaceWebhooks", c.move)
		f.host.set(func(h *host) {
			h.resetsErr = c.resets
			h.next = func(h *host) { reset(h, wsID, newWS) }
		})
		w, err := f.c.Create(ctx, owner, wsID, entity.WebhookRequest{URL: ptr("https://a.io"), Events: &[]string{"*"}})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		want := newWS
		if c.resets != nil || c.move != nil {
			want = wsID
		}
		if got := f.workspaceOf(t, w.ID); got != want || w.WorkspaceID != want {
			t.Errorf("%s: answered %d, stored %d, want %d", name, w.WorkspaceID, got, want)
		}
		f.repo.failOn("MoveWorkspaceWebhooks", nil)
		f.host.set(func(h *host) { h.resetsErr = nil })
		if err := f.c.followResets(ctx); err != nil || f.workspaceOf(t, w.ID) != newWS {
			t.Errorf("%s: then in %d (%v)", name, f.workspaceOf(t, w.ID), err)
		}
	}
}

// A webhook saved as its workspace is moved to another account, after the move's
// hook ran, is that account's.
func TestAWebhookSavedDuringAMoveIsOfTheNewAccount(t *testing.T) {
	for name, save := range map[string]error{"followed": nil, "the save failing": errDown} {
		f, ctx := setup(t), context.Background()
		f.repo.failOn("SaveWorkspaceOwner", save)
		f.host.set(func(h *host) {
			h.next = func(h *host) {
				ws := h.workspaces[wsID]
				ws.UserID = stranger
				h.workspaces[wsID] = ws
			}
		})
		w, err := f.c.Create(ctx, owner, wsID, entity.WebhookRequest{URL: ptr("https://a.io"), Events: &[]string{"*"}})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		want := stranger
		if save != nil {
			want = owner
		}
		if got, err := f.repo.GetWebhook(ctx, w.ID, wsID); err != nil || got.UserID != want {
			t.Errorf("%s: it is account %d's, %v, want %d's", name, got.UserID, err, want)
		}
	}
}

// Two instances' clocks differ, so the second of two resets is listed first:
// an event and a message still reach the id the workspace has now.
func TestResetsListedOutOfOrderAreFollowed(t *testing.T) {
	f, ctx := setup(t), context.Background()
	w := f.create(t, "https://a.io", "*")
	resets := []addon.WorkspaceIDReset{{OldID: newWS, NewID: newerWS, UserID: owner}, {OldID: wsID, NewID: newWS, UserID: owner}}
	if err := repository.MoveWorkspaceID(f.repo.db, owner, wsID, newerWS); err != nil {
		t.Fatal(err)
	}
	f.host.set(func(h *host) {
		delete(h.workspaces, wsID)
		h.workspaces[newerWS] = addon.Workspace{ID: newerWS, UserID: owner}
		h.resets = resets
	})
	if err := f.dispatch(ctx, addon.Event{Type: "workspace.updated", WorkspaceID: wsID}); err != nil {
		t.Fatal(err)
	}
	if data, _ := f.queued(t)[w.ID]["data"].(map[string]any); data == nil || data["workspaceId"] != idString(newerWS) {
		t.Errorf("queued %v", data)
	}
	got := string(withIDsNow([]byte(`{"data":{"workspaceId":"`+idString(wsID)+`"}}`), owner, resets))
	if want := `{"data":{"workspaceId":"` + idString(newerWS) + `"}}`; got != want {
		t.Errorf("sent %s, want %s", got, want)
	}
}

// A webhook turned off by a delivery during which its workspace was reset is
// still its owner's to hear of, moved by the reset's hook or not yet.
func TestAWebhookTurnedOffDuringAResetIsEmailed(t *testing.T) {
	for name, c := range map[string]struct{ moved, down bool }{
		"moved": {moved: true}, "not yet moved": {}, "the resets down": {down: true},
	} {
		f, ctx := setup(t), context.Background()
		w := f.create(t, "https://a.io", "*")
		old := f.webhook(t, w.ID)
		f.host.set(func(h *host) {
			reset(h, wsID, newWS)
			if c.down {
				h.resetsErr = errDown
			}
		})
		if c.moved {
			if err := repository.MoveWorkspaceID(f.repo.db, owner, wsID, newWS); err != nil {
				t.Fatal(err)
			}
		}
		f.c.notifyDisabled(ctx, mapper.FromWebhookModelToStoredEntity(old), 500)
		sent := f.host.sent()
		if c.down && len(sent) != 0 || !c.down && (len(sent) != 1 || !strings.Contains(sent[0].body, "/workspaces/"+idString(newWS)+"/")) {
			t.Errorf("%s: emailed %+v", name, sent)
		}
	}
}

// The sweep moves, and does not delete, the webhooks of a workspace reset
// after it read the reset log, by an instance without the add-on.
func TestTheSweepMovesAWorkspaceResetUnderIt(t *testing.T) {
	for name, c := range map[string]struct{ resets, move error }{
		"moved": {}, "the resets down": {resets: errDown}, "the move failing": {move: errDown},
	} {
		f, ctx := setup(t), context.Background()
		w := f.create(t, "https://a.io", "*")
		f.clock.add(disableAfter + time.Hour)
		f.repo.failOn("MoveWorkspaceWebhooks", c.move)
		f.host.set(func(h *host) {
			reset(h, wsID, newWS)
			h.resetsErr = c.resets
		})
		if err := f.c.deleteOrphans(ctx); !errors.Is(err, cmp.Or(c.resets, c.move)) {
			t.Errorf("%s: err = %v", name, err)
		}
		want := newWS
		if c.resets != nil || c.move != nil {
			want = wsID
		}
		if got := f.workspaceOf(t, w.ID); got != want {
			t.Errorf("%s: the webhook is in %d, want %d", name, got, want)
		}
	}
}

// An instance without the add-on resets a workspace while this one runs: the
// first event at the new id, the workspace's or a fork's, finds the webhooks.
func TestAnEventAfterAResetNoHookSawFindsTheWebhooks(t *testing.T) {
	for name, c := range map[string]struct {
		in   int64
		move error
	}{"the workspace's": {in: newWS}, "a fork's": {in: forkID}, "the move failing": {in: newWS, move: errDown}} {
		f, ctx := setup(t), context.Background()
		w := f.create(t, "https://a.io", "*")
		f.repo.failOn("MoveWorkspaceWebhooks", c.move)
		f.host.set(func(h *host) {
			reset(h, otherWS, newerWS) // another's, with no webhook
			reset(h, wsID, newWS)
			h.workspaces[forkID] = addon.Workspace{ID: forkID, UserID: owner, ForkOfID: newWS}
		})
		err := f.dispatch(ctx, addon.Event{Type: "workspace.updated", WorkspaceID: c.in})
		if !errors.Is(err, c.move) || (err == nil) != (c.move == nil) {
			t.Fatalf("%s: err = %v", name, err)
		}
		if data, _ := f.queued(t)[w.ID]["data"].(map[string]any); c.move == nil && (data == nil || data["workspaceId"] != idString(newWS)) {
			t.Errorf("%s: queued %v", name, data)
		}
	}
}

// Another dispatcher, the sweep or another instance moves the webhooks after
// they were read for an event, which is queued all the same.
func TestAnEventWhoseWebhooksAnotherMovedIsQueued(t *testing.T) {
	f, ctx := setup(t), context.Background()
	w := f.create(t, "https://a.io", "*")
	f.host.set(func(h *host) {
		reset(h, wsID, newWS)
		reset(h, newWS, newerWS)
		h.workspaces[forkID] = addon.Workspace{ID: forkID, UserID: owner, ForkOfID: newerWS}
	})
	// After the second read: the first is made again whoever moves them.
	move := func() {
		if err := repository.MoveWorkspaceID(f.repo.db, owner, wsID, newerWS); err != nil {
			t.Error(err)
		}
	}
	f.repo.listed = func() { f.repo.listed = move }
	if err := f.dispatch(ctx, addon.Event{Type: "workspace.updated", WorkspaceID: forkID}); err != nil {
		t.Fatal(err)
	}
	if data, _ := f.queued(t)[w.ID]["data"].(map[string]any); data == nil || data["workspaceId"] != idString(newerWS) {
		t.Errorf("queued %v", data)
	}
}

// After a reset by an instance without the add-on, a request at the new id
// lists and counts the webhooks, with no event or sweep first.
func TestARequestAfterAResetNoHookSawFindsTheWebhooks(t *testing.T) {
	for name, c := range map[string]struct{ resets, move error }{
		"moved": {}, "the resets down": {resets: errDown}, "the move failing": {move: errDown},
	} {
		f, ctx := setup(t), context.Background()
		w := f.create(t, "https://a.io", "*")
		f.repo.failOn("MoveWorkspaceWebhooks", c.move)
		f.host.set(func(h *host) {
			reset(h, wsID, newWS)
			h.resetsErr = c.resets
		})
		list, err := f.c.List(ctx, owner, newWS)
		if want := c.resets == nil && c.move == nil; err != nil || want != (len(list) == 1 && list[0].ID == w.ID) {
			t.Errorf("%s: listed %+v (%v)", name, list, err)
		}
	}
}

// A workspace's own event from before a reset, matched from the cache by its
// former id, still carries the workspace: it waits while the resets cannot be
// read, which are never taken for none.
func TestACachedWorkspaceEventCarriesTheWorkspaceAfterAReset(t *testing.T) {
	for name, down := range map[string]bool{"read": false, "the resets down": true} {
		f, ctx := setup(t), context.Background()
		w := f.create(t, "https://a.io", "*")
		ev := addon.Event{Type: "workspace.updated", WorkspaceID: wsID, Resource: "workspace", ResourceID: wsID}
		// The server's Snapshot, which has nothing for an id that is gone.
		f.c.host.Snapshot = func(_ context.Context, e addon.Event) (string, any, error) {
			f.host.mu.Lock()
			defer f.host.mu.Unlock()
			if _, ok := f.host.workspaces[e.ResourceID]; !ok {
				return "", nil, nil
			}
			return "workspace", map[string]any{"id": idString(e.ResourceID)}, nil
		}
		if err := f.dispatch(ctx, ev); err != nil {
			t.Fatal(err)
		}
		f.queued(t)
		f.host.set(func(h *host) {
			reset(h, wsID, newWS)
			if down {
				h.resetsErr = errDown
			}
		})
		if err := f.dispatch(ctx, ev); down != errors.Is(err, errDown) || !down && err != nil {
			t.Fatalf("%s: err = %v", name, err)
		}
		if down {
			if got := f.queued(t); len(got) != 0 {
				t.Errorf("queued %v with the resets unread", got)
			}
			f.host.set(func(h *host) { h.resetsErr = nil })
			if err := f.dispatch(ctx, ev); err != nil {
				t.Fatal(err)
			}
		}
		data, _ := f.queued(t)[w.ID]["data"].(map[string]any)
		ws, _ := data["workspace"].(map[string]any)
		if data == nil || ws["id"] != idString(newWS) {
			t.Errorf("%s: queued %v", name, data)
		}
	}
}

// Only the account's own resets change its messages, or one could name
// another's former id to be sent the new one; and only in the fields that are
// ids, whatever a person wrote or an agent stored. Any other message stays
// byte for byte.
func TestOnlyItsOwnIDsChangeInAMessage(t *testing.T) {
	const theirs, theirsNow = int64(9004), int64(9005)
	message := func(own int64) string {
		return `{"type":"message.created","data":{"message":{"id":"` + idString(55) + `","text":"` + idString(wasWS) + `","workspaceId":"` + idString(own) +
			`","metadata":{"id":"` + idString(wasWS) + `","children":["` + idString(wasWS) + `"]}},"resourceId":"` + idString(theirs) + `","workspaceId":"` + idString(own) + `"}}`
	}
	resets := []addon.WorkspaceIDReset{{OldID: wasWS, NewID: wsID, UserID: owner}, {OldID: theirs, NewID: theirsNow, UserID: stranger}}
	var got, want any
	if err := errors.Join(json.Unmarshal(withIDsNow([]byte(message(wasWS)), owner, resets), &got), json.Unmarshal([]byte(message(wsID)), &want)); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("sent %v, want %v", got, want)
	}
	for _, same := range []string{message(wsID), "null", "not JSON"} {
		if got := string(withIDsNow([]byte(same), owner, resets)); got != same {
			t.Errorf("sent %s, want %s", got, same)
		}
	}
}

// again stores a webhook as its owner made it at the workspace's new id, on a
// version that left the former one where it was.
func (f fixture) again(t *testing.T, former entity.Webhook, change func(w *model.Webhook)) model.Webhook {
	t.Helper()
	w := f.webhook(t, former.ID)
	w.ID, w.WorkspaceID = former.ID+1000, newWS
	if change != nil {
		change(&w)
	}
	if err := f.repo.db.Create(&w).Error; err != nil {
		t.Fatal(err)
	}
	return w
}

// A webhook its owner made again after a reset sends in the place of the
// former one, which comes off with a reason once it moves. One for another
// address, or for no event of its, takes the place of none.
func TestAWebhookMadeAgainAfterAResetReplacesTheFormer(t *testing.T) {
	for name, c := range map[string]struct {
		events   string
		change   func(w *model.Webhook)
		replaced bool
	}{
		"the same":                      {"*", nil, true},
		"for some of its events":        {"task.*", func(w *model.Webhook) { w.Events = `["task.created","pano.*"]` }, true},
		"off since":                     {"*", func(w *model.Webhook) { w.Enabled = false }, true},
		"for other events":              {"task.*", func(w *model.Webhook) { w.Events = `["pano.*"]` }, false},
		"for another address":           {"*", func(w *model.Webhook) { w.URL = "https://b.io" }, false},
		"for no event the server sends": {"*", func(w *model.Webhook) { w.Events = `["webhook.*"]` }, false},
		"brought in, never on yet":      {"*", func(w *model.Webhook) { w.Enabled, w.DisabledReason = false, DisabledImported }, false},
	} {
		f, ctx := setup(t), context.Background()
		former := f.create(t, "https://a.io", c.events)
		f.host.set(func(h *host) { reset(h, wsID, newWS) })
		newer := f.again(t, former, c.change)
		if err := f.c.followResets(ctx); err != nil {
			t.Fatal(err)
		}
		got, reason := f.webhook(t, former.ID), ""
		if c.replaced {
			reason = DisabledReplaced
		}
		if got.WorkspaceID != newWS || got.Enabled == c.replaced || got.DisabledReason != reason {
			t.Errorf("%s: the former is in %d, on %v, %q", name, got.WorkspaceID, got.Enabled, got.DisabledReason)
		}
		if after := f.webhook(t, newer.ID); after.Enabled != newer.Enabled || after.DisabledReason != newer.DisabledReason {
			t.Errorf("%s: the newer is on %v, %q", name, after.Enabled, after.DisabledReason)
		}
		// Turned on again by its owner, it stays on.
		if c.replaced {
			if _, err := f.c.Update(ctx, owner, newWS, former.ID, entity.WebhookRequest{Enabled: ptr(true)}); err != nil {
				t.Fatal(err)
			}
			if err := f.c.followResets(ctx); err != nil || !f.webhook(t, former.ID).Enabled {
				t.Errorf("%s: turned on again, it is off (%v)", name, err)
			}
		}
	}
}

// Reset twice with a webhook made after the first, the one made last stays on.
func TestTheWebhookMadeLastStaysOn(t *testing.T) {
	f, ctx := setup(t), context.Background()
	former := f.create(t, "https://a.io", "*")
	f.host.set(func(h *host) { reset(h, wsID, newWS); reset(h, newWS, newerWS) })
	newer := f.again(t, former, nil)
	if err := f.c.followResets(ctx); err != nil {
		t.Fatal(err)
	}
	if a, b := f.webhook(t, former.ID), f.webhook(t, newer.ID); a.WorkspaceID != newerWS || a.Enabled || b.WorkspaceID != newerWS || !b.Enabled {
		t.Errorf("the former is in %d, on %v; the newer in %d, on %v", a.WorkspaceID, a.Enabled, b.WorkspaceID, b.Enabled)
	}
}

// Its endpoint gets each event once: one that waited on the former webhook,
// which the newer was not there for, and one after both.
func TestAnEndpointGetsEachEventOnceAfterAReset(t *testing.T) {
	f, ctx := setup(t), context.Background()
	rcv := newReceiver(t, 200)
	former := f.create(t, rcv.URL, "*")
	if err := f.dispatch(ctx, addon.Event{Type: "task.created", WorkspaceID: wsID}); err != nil {
		t.Fatal(err)
	}
	f.host.set(func(h *host) { reset(h, wsID, newWS) })
	f.again(t, former, nil)
	if err := f.c.followResets(ctx); err != nil {
		t.Fatal(err)
	}
	if err := f.dispatch(ctx, addon.Event{Type: "task.deleted", WorkspaceID: newWS}); err != nil {
		t.Fatal(err)
	}
	f.run(t)
	var got []string
	for _, b := range rcv.bodies {
		var m struct{ Type string }
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		got = append(got, m.Type)
	}
	slices.Sort(got)
	if !slices.Equal(got, []string{"task.created", "task.deleted"}) {
		t.Errorf("the endpoint got %v", got)
	}
}

// One made as the former moves, after its webhooks were read, is seen.
func TestAWebhookMadeAgainAsTheFormerMovesReplacesIt(t *testing.T) {
	f := setup(t)
	former := f.create(t, "https://a.io", "*")
	f.host.set(func(h *host) { reset(h, wsID, newWS) })
	f.repo.listed = func() { f.again(t, former, nil) }
	if err := f.c.followResets(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := f.webhook(t, former.ID); got.WorkspaceID != newWS || got.Enabled {
		t.Errorf("the former is in %d, on %v", got.WorkspaceID, got.Enabled)
	}
}

// A webhook its owner adds beside an older one for the same address, while
// the workspace is reset, is the newer of the two, and stays on.
func TestAWebhookAddedDuringAResetIsNotReplaced(t *testing.T) {
	f, ctx := setup(t), context.Background()
	older := f.create(t, "https://a.io", "*")
	f.host.set(func(h *host) {
		h.next = func(h *host) {
			reset(h, wsID, newWS)
			if err := repository.MoveWorkspaceID(f.repo.db, owner, wsID, newWS); err != nil {
				t.Error(err)
			}
		}
	})
	w, err := f.c.Create(ctx, owner, wsID, entity.WebhookRequest{URL: ptr("https://a.io"), Events: &[]string{"task.*"}})
	if err != nil {
		t.Fatal(err)
	}
	if a, b := f.webhook(t, older.ID), f.webhook(t, w.ID); w.WorkspaceID != newWS || !a.Enabled || !b.Enabled || b.WorkspaceID != newWS {
		t.Errorf("the older is on %v, the one added is in %d, on %v", a.Enabled, b.WorkspaceID, b.Enabled)
	}
}

// Webhooks that cannot be read, or turned off, are not moved: the endpoint
// would get events twice.
func TestWebhooksThatCannotBeReadDoNotMove(t *testing.T) {
	for name, fail := range map[string]func(f fixture){
		"the former": func(f fixture) { f.repo.failOn("ListWebhooks", errDown) },
		"the newer":  func(f fixture) { f.repo.listed = func() { f.repo.failOn("ListWebhooks", errDown) } },
		"the change": func(f fixture) { f.repo.failOn("UpdateWebhook", errDown) },
	} {
		f := setup(t)
		w := f.create(t, "https://a.io", "*")
		f.host.set(func(h *host) { reset(h, wsID, newWS) })
		f.again(t, w, nil)
		fail(f)
		if err := f.c.followResets(context.Background()); !errors.Is(err, errDown) || f.workspaceOf(t, w.ID) != wsID {
			t.Errorf("%s: err = %v, the webhook is in %d", name, err, f.workspaceOf(t, w.ID))
		}
	}
}
