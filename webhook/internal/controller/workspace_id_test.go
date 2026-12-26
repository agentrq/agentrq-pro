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
