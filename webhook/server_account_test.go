// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package webhook

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/agentrq/agentrq-pro/internal/worksontest"
	"github.com/agentrq/agentrq-pro/webhook/internal/model"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/addon/addontest"
	"github.com/agentrq/agentrq/backend/addon/servertest"
	"github.com/mustafaturan/monoflake"
)

// Somebody who works in another account may look at its webhooks, and only
// its own person may change them: an endpoint or a secret would go on after
// the one who set it left.
func TestServer_OnlyItsOwnAccountChangesItsWebhooks(t *testing.T) {
	const alice, bob, workspace = int64(482467435371298817), int64(482467435371298818), int64(482467435371298900)
	for _, onPostgres := range []bool{false, true} {
		t.Run(fmt.Sprintf("postgres=%v", onPostgres), func(t *testing.T) {
			fakeCover(t)
			to := resetEndpoint{got: make(chan string, 10), answer: make(chan struct{})}
			close(to.answer)
			licensed := AddOn
			licensed.Build = func(h addon.Host) (addon.Parts, error) {
				h.LicenseEdition, h.LicenseKey, h.LicenseNames = "commercial", "good", []string{"agentrq.example"}
				h.HTTPClient = func(addon.HTTPOptions) *http.Client { return &http.Client{Transport: to} }
				return AddOn.Build(h)
			}
			s := servertest.Start(t, servertest.Options{
				AddOns:   []addon.AddOn{addontest.AccountsAddOn(), licensed, worksontest.AddOn(map[int64]int64{bob: alice})},
				Postgres: onPostgres,
			})
			s.AddUser(alice, "Alice")
			s.AddUser(bob, "Bob")
			s.AddWorkspace(workspace, alice, "Site")
			base := "/workspaces/" + monoflake.ID(workspace).String() + "/webhooks"

			code, body := s.Call(alice, "POST", base, `{"url":"https://s3cret.hooks.receiver.test/h/s3cret?token=s3cret","events":["task.created"]}`)
			if code != http.StatusCreated {
				t.Fatalf("alice's create answered %d %s", code, body)
			}
			var made struct{ Webhook struct{ ID string } }
			if err := json.Unmarshal([]byte(body), &made); err != nil {
				t.Fatal(err)
			}
			one := base + "/" + made.Webhook.ID
			stored := func() string {
				t.Helper()
				var ws []model.Webhook
				if err := s.DB().Order("id").Find(&ws).Error; err != nil {
					t.Fatal(err)
				}
				b, err := json.Marshal(ws)
				if err != nil {
					t.Fatal(err)
				}
				return string(b)
			}
			before := stored()

			const refused = `{"error":{"message":"only somebody working in their own account can change its webhooks","code":403}}`
			for _, c := range []struct{ method, path, body string }{
				{"POST", base, `{"url":"https://receiver.test/bob","events":["task.created"]}`},
				{"PATCH", one, `{"url":"https://receiver.test/bob"}`},
				{"DELETE", one, ""},
				{"POST", one + "/secret/reveal", ""},
				{"POST", one + "/secret/rotate", ""},
				{"POST", one + "/test", ""},
			} {
				if code, body := worksontest.Call(t, s, bob, alice, c.method, c.path, c.body); code != http.StatusForbidden || body != refused {
					t.Errorf("%s %s answered %d %s", c.method, c.path, code, body)
				}
			}
			if after := stored(); after != before {
				t.Errorf("the webhooks were changed:\n%s\n%s", before, after)
			}

			list := func(code int, body string) (n int, readOnly bool) {
				t.Helper()
				var out struct {
					Webhooks []struct{ ID string }
					ReadOnly bool
				}
				if err := json.Unmarshal([]byte(body), &out); err != nil || code != http.StatusOK {
					t.Fatalf("list answered %d %s", code, body)
				}
				return len(out.Webhooks), out.ReadOnly
			}
			code, body = worksontest.Call(t, s, bob, alice, "GET", base, "")
			if n, readOnly := list(code, body); n != 1 || !readOnly {
				t.Errorf("bob in alice's account reads %d webhooks, read only %v", n, readOnly)
			}
			// The rest of a URL can be a credential: only who may change it sees it.
			const host, whole = `"url":"https://….receiver.test/…"`, `"url":"https://s3cret.hooks.receiver.test/h/s3cret?token=s3cret"`
			if !strings.Contains(body, host) {
				t.Errorf("bob's list has another url: %s", body)
			}
			if n, readOnly := list(s.Call(alice, "GET", base, "")); n != 1 || readOnly {
				t.Errorf("alice reads %d webhooks, read only %v", n, readOnly)
			}
			for _, path := range []string{one, one + "/deliveries"} {
				if code, body := worksontest.Call(t, s, bob, alice, "GET", path, ""); code != http.StatusOK || strings.Contains(body, "s3cret") {
					t.Errorf("GET %s answered %d %s", path, code, body)
				}
			}
			for _, path := range []string{base, one} {
				if code, body := s.Call(alice, "GET", path, ""); code != http.StatusOK || !strings.Contains(body, whole) {
					t.Errorf("alice's GET %s answered %d %s", path, code, body)
				}
			}
			if code, body := s.Call(alice, "DELETE", one, ""); code != http.StatusNoContent {
				t.Errorf("alice's delete answered %d %s", code, body)
			}
		})
	}
}
