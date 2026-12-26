// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package webhook

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq-pro/internal/accountid/accountidtest"
	"github.com/agentrq/agentrq-pro/webhook/internal/model"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/addon/servertest"
)

func b62(id int64) string { return monoflake.ID(id).String() }

// taker answers every delivery 200, and passes its body on.
type taker chan string

func (r taker) RoundTrip(q *http.Request) (*http.Response, error) {
	b, err := io.ReadAll(q.Body)
	r <- string(b)
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(nil)), Request: q}, err
}

// Once the server resets root's id, root sees its webhooks and can change
// them, and a delivery that waited over the restart is sent, naming root by
// its new id, whatever Webhooks was at the reset: on, off, without a license
// or not linked. Bob's webhook and his waiting delivery stay as they are.
func TestServer_RootKeepsItsWebhooksAtItsNewID(t *testing.T) {
	const rootWas, root, bob = int64(482467435371298900), int64(1), int64(482467435371298818)
	message := func(user int64) string {
		return `{"type":"message.created","data":{"message":{"id":"` + b62(7) + `","userId":"` + b62(user) + `","text":"a \"userId\":\"` + b62(rootWas) + `\" in a text"},"workspaceId":"` + b62(100) + `"}}`
	}
	fakeCover(t)
	sent := make(taker, 10)
	licensed := AddOn
	licensed.Build = func(h addon.Host) (addon.Parts, error) {
		h.LicenseEdition, h.LicenseKey, h.LicenseNames = "commercial", "good", []string{"agentrq.example"}
		h.HTTPClient = func(addon.HTTPOptions) *http.Client { return &http.Client{Transport: sent} }
		// The secrets here are not sealed: no add-on may be on to seal them.
		h.Open = func(sealed string) (string, error) { return sealed, nil }
		return AddOn.Build(h)
	}
	accountidtest.Reset{
		AddOn: licensed, Root: rootWas,
		Before: func(t *testing.T, s *servertest.Server, dir string) {
			accountidtest.AddUser(t, s, rootWas, "Root")
			accountidtest.AddUser(t, s, bob, "Bob")
			s.AddWorkspace(100, rootWas, "roots")
			s.AddWorkspace(200, bob, "bobs")
			now := time.Now()
			held := filepath.Join(dir, "addons", "webhook", "held")
			if err := os.MkdirAll(held, 0o700); err != nil {
				t.Fatal(err)
			}
			for i, user := range []int64{rootWas, bob} {
				id := int64(i + 1)
				for _, row := range []any{
					&model.Webhook{ID: id, WorkspaceID: 100 * id, UserID: user, URL: "https://receiver.test/hook", Events: `["*"]`, Secret: "whsec_c2VjcmV0", Enabled: true, CreatedAt: now, UpdatedAt: now},
					&model.WebhookDelivery{ID: 10 * id, WebhookID: id, EventType: 11, Payload: []byte(message(user)), CreatedAt: now},
				} {
					if err := s.DB().Create(row).Error; err != nil {
						t.Fatal(err)
					}
				}
				// The delivery's job, as a stopped server leaves it held: its
				// id, webhook, event, attempts and due time.
				job := make([]byte, 28)
				binary.BigEndian.PutUint64(job, uint64(10*id))
				binary.BigEndian.PutUint64(job[8:], uint64(id))
				binary.BigEndian.PutUint16(job[16:], 11)
				// Held jobs are read at a start, so the next server sends it.
				due := now.UnixNano()
				binary.BigEndian.PutUint64(job[20:], uint64(due))
				if err := os.WriteFile(filepath.Join(held, fmt.Sprintf("%d-0-%d.job", 10*id, due)), job, 0o600); err != nil {
					t.Fatal(err)
				}
			}
		},
		After: func(t *testing.T, s *servertest.Server) {
			want := map[string]bool{message(root): true, message(bob): true}
			for range 2 {
				select {
				case got := <-sent:
					if !want[got] {
						t.Errorf("sent %s", got)
					}
					delete(want, got)
				case <-time.After(20 * time.Second):
					t.Fatalf("not sent: %v", want)
				}
			}
			path := "/workspaces/" + b62(100) + "/webhooks"
			for _, c := range []struct{ method, path, body, want string }{
				{"GET", path, "", `"id":"` + b62(1) + `"`},
				{"PATCH", path + "/" + b62(1), `{"description":"mine"}`, `"description":"mine"`},
				{"POST", path + "/" + b62(1) + "/secret/reveal", "", "whsec_c2VjcmV0"},
				{"GET", path + "/" + b62(1) + "/deliveries", "", "message.created"},
				{"DELETE", path + "/" + b62(1), "", ""},
			} {
				if code, body := s.Call(root, c.method, c.path, c.body); code >= 300 || !strings.Contains(body, c.want) {
					t.Errorf("%s %s answered %d %s, want %s", c.method, c.path, code, body, c.want)
				}
			}
			if code, body := s.Call(bob, "GET", path, ""); code < 400 {
				t.Errorf("Bob reads root's webhooks: %d %s", code, body)
			}
		},
	}.OnEveryServer(t)
}

// A build whose catch-up fails does not go on, so nothing is sent: a message
// would name root by the id it had.
func TestBuildSaysItsCatchUpFailed(t *testing.T) {
	down := errors.New("database unavailable")
	h := host(t, yamlConfig{yaml: "enabled: true"})
	h.AccountIDResets = func(context.Context, time.Time) ([]addon.AccountIDReset, error) { return nil, down }
	_, err := build(h)
	if _, made := os.Stat(filepath.Join(h.DataDir, "queue")); !errors.Is(err, down) || !os.IsNotExist(made) {
		t.Errorf("build = %v, and its queue is there: %v", err, made)
	}
}
