// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"sync"
	"testing"

	"github.com/rs/zerolog"
	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq/backend/audit"

	"github.com/agentrq/agentrq-pro/webhook/internal/entity"
)

// syncBuffer is a log written from the delivery workers and read by a test.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

// audit reads back the audit lines written so far.
func (b *syncBuffer) audit() []map[string]any {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []map[string]any
	sc := bufio.NewScanner(bytes.NewReader(b.buf.Bytes()))
	for sc.Scan() {
		var l map[string]any
		if json.Unmarshal(sc.Bytes(), &l) == nil && l["audit"] == float64(1) {
			out = append(out, l)
		}
	}
	return out
}

// Every change is audited where it is made, by the client the request put in
// ctx: the app's person and the supervisor's agent alike.
func TestChangesAreAuditedAsTheirClients(t *testing.T) {
	f := setup(t)
	logged := &syncBuffer{}
	old := zlog.Logger
	zlog.Logger = zerolog.New(logged)
	t.Cleanup(func() { zlog.Logger = old })

	byUser := audit.ContextWithClient(context.Background(), audit.Client{Actor: audit.ActorUser, RequestSource: audit.RequestSourceAPI, UserID: idString(owner), IP: "203.0.113.9", UserAgent: "ua"})
	byAgent := audit.ContextWithClient(context.Background(), audit.Client{Actor: audit.ActorAgent, RequestSource: audit.RequestSourceCoreMCP, UserID: idString(owner)})
	url, events := "https://hooks.example/in", []string{"task.created"}
	w, err := f.c.Create(byUser, owner, wsID, entity.WebhookRequest{URL: &url, Events: &events})
	if err != nil {
		t.Fatal(err)
	}
	desc := "changed"
	if _, err := f.c.Update(byAgent, owner, wsID, w.ID, entity.WebhookRequest{Description: &desc}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.c.RevealSecret(byUser, owner, wsID, w.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.c.RotateSecret(byUser, owner, wsID, w.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.c.Delete(byAgent, owner, wsID, w.ID); err != nil {
		t.Fatal(err)
	}
	want := []struct{ action, actor, source string }{
		{"workspace.webhook.create", "user", "api"}, {"workspace.webhook.update", "agent", "coremcp"}, {"workspace.webhook.secret.reveal", "user", "api"},
		{"workspace.webhook.secret.rotate", "user", "api"}, {"workspace.webhook.delete", "agent", "coremcp"},
	}
	lines := logged.audit()
	if len(lines) != len(want) {
		t.Fatalf("%d audit lines, want %d: %v", len(lines), len(want), lines)
	}
	for i, w2 := range want {
		l := lines[i]
		if l["action"] != w2.action || l["actor"] != w2.actor || l["request_source"] != w2.source || l["user_id"] != idString(owner) ||
			l["workspace_id"] != idString(wsID) || l["webhook_id"] != idString(w.ID) {
			t.Errorf("line %d = %v, want %+v", i, l, w2)
		}
	}
	if lines[0]["ip"] != "203.0.113.9" || lines[0]["user_agent"] != "ua" {
		t.Errorf("the person's line names no client: %v", lines[0])
	}
}
