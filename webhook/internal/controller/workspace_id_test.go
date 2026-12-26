// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	entity "github.com/agentrq/agentrq-pro/webhook/internal/entity"
	"github.com/agentrq/agentrq-pro/webhook/internal/repository"
	"github.com/agentrq/agentrq/backend/addon"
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
			if err := f.c.dispatch(context.Background(), addon.Event{Type: "workspace.updated", WorkspaceID: c.in, Resource: "workspace", ResourceID: c.in}); err != nil {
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
	if err := f.c.dispatch(context.Background(), ev); !errors.Is(err, errDown) {
		t.Errorf("with the resets failing = %v", err)
	}
	f.host.set(func(h *host) { h.resetsErr = nil })
	if err := f.c.dispatch(context.Background(), ev); err != nil {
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
		if err := f.c.dispatch(ctx, quoting); err != nil {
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
// its webhooks: the sweep moves them, however long ago it was, and deletes
// none while it cannot.
func TestAResetNoHookSawIsFollowedBeforeTheSweepDeletes(t *testing.T) {
	f, ctx := setup(t), context.Background()
	w := f.create(t, "https://a.io", "*")
	f.host.set(func(h *host) { reset(h, wsID, newWS) })
	f.clock.add(disableAfter + 30*24*time.Hour)
	f.c.sleep = func(context.Context, time.Duration) bool { return false }
	for name, fail := range map[string]func(err error){
		"reading the resets":    func(err error) { f.host.set(func(h *host) { h.resetsErr = err }) },
		"reading the webhooks'": func(err error) { f.repo.failOn("WebhookWorkspaces", err) },
		"moving them":           func(err error) { f.repo.failOn("MoveWorkspaceWebhooks", err) },
	} {
		fail(errDown)
		f.c.sweep(ctx)
		if err := f.c.followResets(ctx); !errors.Is(err, errDown) {
			t.Errorf("%s: err = %v", name, err)
		}
		if got := f.workspaceOf(t, w.ID); got != wsID {
			t.Errorf("%s: the webhook is in %d", name, got)
		}
		fail(nil)
	}
	f.c.sweep(ctx)
	list, err := f.c.List(ctx, owner, newWS)
	if err != nil || len(list) != 1 || list[0].ID != w.ID {
		t.Errorf("after the sweep the owner sees %+v (%v)", list, err)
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
	if err := f.c.dispatch(ctx, addon.Event{Type: "workspace.updated", WorkspaceID: wsID}); err != nil {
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
// still its owner's to hear of; one that cannot be read again is not sent.
func TestAWebhookTurnedOffDuringAResetIsEmailed(t *testing.T) {
	for _, down := range []bool{false, true} {
		f, ctx := setup(t), context.Background()
		w := f.create(t, "https://a.io", "*")
		f.host.set(func(h *host) { reset(h, wsID, newWS) })
		old := f.webhook(t, w.ID)
		if err := repository.MoveWorkspaceID(f.repo.db, owner, wsID, newWS); err != nil {
			t.Fatal(err)
		}
		if down {
			f.repo.failOn("GetWebhookByID", errDown)
		}
		f.c.notifyDisabled(ctx, old, 500)
		sent := f.host.sent()
		if down && len(sent) != 0 || !down && (len(sent) != 1 || !strings.Contains(sent[0].body, "/workspaces/"+idString(newWS)+"/")) {
			t.Errorf("down %v: emailed %+v", down, sent)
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
