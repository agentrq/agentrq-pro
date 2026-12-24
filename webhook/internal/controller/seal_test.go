// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	entity "github.com/agentrq/agentrq-pro/webhook/internal/entity"
	"github.com/agentrq/agentrq-pro/webhook/internal/model"
	"github.com/agentrq/agentrq/backend/addon"
)

// A message waiting on disk, queued or held, is not readable there, and is
// sent as it was written; once its webhook is deleted, no key opens it.
func TestAMessageWaitingOnDiskIsEncrypted(t *testing.T) {
	f, ctx := setup(t), context.Background()
	rcv := newReceiver(t, 500, 204)
	w := f.create(t, rcv.URL, "*")
	if _, err := f.c.Test(ctx, owner, wsID, w.ID); err != nil {
		t.Fatal(err)
	}
	j, _ := f.pop(t, 0)
	if !f.c.held.hold(j) {
		t.Fatal("not held")
	}
	plain := []byte("A test event from AgentRQ")
	files := 0
	for _, dir := range []string{f.c.held.dir, f.queueDir} {
		if err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			b, err := os.ReadFile(p)
			files++
			if bytes.Contains(b, plain) {
				t.Errorf("%s holds the message", p)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	if files < 2 {
		t.Errorf("only %d files were read", files)
	}

	// Its retry is the same message, and encrypted still.
	f.c.attempt(ctx, j)
	f.run(t)
	if rcv.count() != 2 || !bytes.Contains(rcv.bodies[0], plain) || !bytes.Equal(rcv.bodies[0], rcv.bodies[1]) {
		t.Fatalf("sent %q", rcv.bodies)
	}
	if _, err := openPayload(newPayloadKey(), j.payload); !errors.Is(err, errSealed) {
		t.Errorf("another key opens it: %v", err)
	}
}

// A webhook made before messages were encrypted is given a key by its next
// event, the same one on every instance, and what it had queued is sent.
func TestAWebhookWithNoPayloadKeyIsGivenOne(t *testing.T) {
	f, ctx := setup(t), context.Background()
	rcv := newReceiver(t, 204)
	w := f.create(t, rcv.URL, "*")
	unkeyed := func() { f.repo.db.Model(&model.Webhook{}).Where("id = ?", w.ID).Update("payload_key", "") }
	unkeyed()
	if !f.c.push(ctx, 0, job{message: message{id: 1, webhookID: w.ID, payload: []byte(`{"old":1}`)}, due: f.clock.now()}) {
		t.Fatal("not queued")
	}
	ev := addon.Event{Type: "task.created", WorkspaceID: wsID, Resource: "task", ResourceID: 1}
	if err := f.c.dispatch(ctx, ev); err != nil {
		t.Fatal(err)
	}
	key := f.webhook(t, w.ID).PayloadKey
	if len(key) != 64 {
		t.Fatalf("the key is %q", key)
	}
	if got, err := f.c.repo.SetWebhookPayloadKey(ctx, w.ID, newPayloadKey()); err != nil || got != key {
		t.Errorf("another instance gave it %q, %v, want %q", got, err, key)
	}
	f.run(t)
	if rcv.count() != 2 || string(rcv.bodies[0]) != `{"old":1}` {
		t.Errorf("sent %q", rcv.bodies)
	}

	// With no key to be had, nothing is queued.
	unkeyed()
	f.repo.failOn("SetWebhookPayloadKey", errDown)
	f.c.cache.forget(wsID)
	if err := f.c.dispatch(ctx, ev); !errors.Is(err, errDown) {
		t.Errorf("dispatch = %v", err)
	}
	if _, err := f.c.Test(ctx, owner, wsID, w.ID); !errors.Is(err, errDown) {
		t.Errorf("Test = %v", err)
	}
	// Deleted since it was listed: the event goes to the others.
	f.repo.failOn("SetWebhookPayloadKey", entity.ErrNotFound)
	if err := f.c.dispatch(ctx, ev); err != nil {
		t.Errorf("a webhook deleted meanwhile = %v", err)
	}
	if _, ok := f.pop(t, 0); ok {
		t.Error("something was queued")
	}
}

// A message that cannot be encrypted is not queued, and one that cannot be
// decrypted is not sent or tried again: both were never answered.
func TestAMessageItsKeyCannotSeal(t *testing.T) {
	f, ctx := setup(t), context.Background()
	rcv := newReceiver(t, 204)
	w := f.create(t, rcv.URL, "*")
	m := message{id: 77, webhookID: w.ID, event: codes[TestEventType], payload: []byte(`{}`)}
	if err := f.c.enqueue(ctx, []message{m}, nil, f.clock.now()); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.pop(t, 0); ok || f.delivery(t, 77).Status != model.WebhookDeliveryNoAnswer {
		t.Errorf("queued %v, delivery %+v", ok, f.delivery(t, 77))
	}

	d, err := f.c.Test(ctx, owner, wsID, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	j, _ := f.pop(t, 0)
	for _, key := range []string{newPayloadKey(), "not hex"} {
		f.repo.db.Model(&model.Webhook{}).Where("id = ?", w.ID).Update("payload_key", key)
		if !f.c.attempt(ctx, j) {
			t.Errorf("key %q: not done with", key)
		}
		if _, ok := f.pop(t, 1); ok || rcv.count() != 0 || f.delivery(t, d.ID).Status != model.WebhookDeliveryNoAnswer {
			t.Errorf("key %q: retried %v, sent %d, delivery %+v", key, ok, rcv.count(), f.delivery(t, d.ID))
		}
	}
}
