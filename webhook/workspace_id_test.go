// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package webhook

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mustafaturan/monoflake"
	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/webhook/internal/model"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/addon/servertest"
)

// replaceInJSON is a function that agentrq up to v0.28.8 calls in a reset on
// Postgres, which has none: every reset fails there without it. Remove it
// once the pinned release no longer calls it.
const replaceInJSON = `CREATE FUNCTION replace(jsonb, text, text) RETURNS jsonb LANGUAGE sql AS 'SELECT replace($1::text, $2, $3)::jsonb'`

// receiver is an endpoint that passes its endpoint checks, and holds every
// other request until answer closes, then answers it 200.
type receiver struct {
	got    chan string
	answer chan struct{}
}

func (r receiver) RoundTrip(q *http.Request) (*http.Response, error) {
	b, err := io.ReadAll(q.Body)
	if err != nil {
		return nil, err
	}
	var check struct{ Data struct{ Challenge string } }
	if err := json.Unmarshal(b, &check); err != nil {
		return nil, err
	}
	if check.Data.Challenge == "" {
		r.got <- string(b)
		<-r.answer
	}
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(check.Data.Challenge)), Request: q}, nil
}

// next is the next event the endpoint is sent.
func (r receiver) next(t *testing.T) string {
	t.Helper()
	select {
	case got := <-r.got:
		return got
	case <-time.After(30 * time.Second):
		t.Fatal("no event was sent")
		return ""
	}
}

// Through the server's own API, on each database: a workspace whose id is
// reset keeps its webhook, for its owner and for its events, and a message
// that waited is sent with the new id. A reset that fails, at the add-on's
// statements or after them, leaves every row as it was.
func TestServer_AWorkspaceKeepsItsWebhooksAtItsNewID(t *testing.T) {
	const alice, workspace, other = int64(482467435371298817), int64(482467435371298900), int64(482467435371298950)
	b62 := func(id int64) string { return monoflake.ID(id).String() }
	for _, onPostgres := range []bool{false, true} {
		t.Run(fmt.Sprintf("postgres=%v", onPostgres), func(t *testing.T) {
			fakeCover(t)
			to := receiver{got: make(chan string, 10), answer: make(chan struct{})}
			licensed := AddOn
			licensed.Build = func(h addon.Host) (addon.Parts, error) {
				h.LicenseEdition, h.LicenseKey, h.LicenseNames = "commercial", "good", []string{"agentrq.example"}
				h.HTTPClient = func(addon.HTTPOptions) *http.Client { return &http.Client{Transport: to} }
				return AddOn.Build(h)
			}
			s := servertest.Start(t, servertest.Options{AddOns: []addon.AddOn{licensed}, Postgres: onPostgres})
			answered := false
			answer := func() {
				if !answered {
					answered = true
					close(to.answer)
				}
			}
			t.Cleanup(answer) // or the server waits for the sends
			if onPostgres {
				if err := s.DB().Exec(replaceInJSON).Error; err != nil {
					t.Fatal(err)
				}
			}
			call := func(method, path, body string, into any) {
				t.Helper()
				code, got := s.Call(alice, method, path, body)
				if code < 200 || code > 299 {
					t.Fatalf("%s %s answered %d %s", method, path, code, got)
				}
				if into != nil {
					if err := json.Unmarshal([]byte(got), into); err != nil {
						t.Fatal(err)
					}
				}
			}
			addTask := func(workspace, title string) {
				t.Helper()
				call("POST", "/workspaces/"+workspace+"/tasks", `{"task":{"title":"`+title+`","createdBy":"human","assignee":"human"}}`, nil)
			}
			// rows are every webhook and delivery, as they are stored.
			rows := func() string {
				t.Helper()
				var ws []model.Webhook
				var ds []model.WebhookDelivery
				if err := errors.Join(s.DB().Order("id").Find(&ws).Error, s.DB().Order("id").Find(&ds).Error); err != nil {
					t.Fatal(err)
				}
				b, err := json.Marshal([]any{ws, ds})
				if err != nil {
					t.Fatal(err)
				}
				return string(b)
			}
			type list struct {
				Webhooks []struct{ ID, WorkspaceID string }
			}

			was := b62(workspace)
			s.AddUser(alice, "Alice")
			s.AddWorkspace(workspace, alice, "alpha")
			s.AddWorkspace(other, alice, "beta")
			var made struct{ Webhook struct{ ID string } }
			call("POST", "/workspaces/"+was+"/webhooks", `{"url":"https://receiver.test/hook","events":["task.created"]}`, &made)
			// Another workspace's, stored: an account's endpoint checks are a second apart.
			if err := s.DB().Create(&model.Webhook{ID: 1, WorkspaceID: other, UserID: alice, URL: "https://receiver.test/other", Events: `["task.created"]`, Enabled: true}).Error; err != nil {
				t.Fatal(err)
			}

			// A webhook is sent two at a time: with two held, the third waits.
			addTask(was, "one")
			addTask(was, "two")
			for range 2 {
				if got := to.next(t); !strings.Contains(got, `"workspaceId":"`+was+`"`) {
					t.Errorf("before the reset it was sent %s", got)
				}
			}
			addTask(was, "three")
			for stop := time.Now().Add(30 * time.Second); ; time.Sleep(20 * time.Millisecond) {
				var n int64
				if err := s.DB().Model(&model.WebhookDelivery{}).Where("payload IS NOT NULL").Count(&n).Error; err != nil {
					t.Fatal(err)
				}
				if n == 3 {
					break
				}
				if time.Now().After(stop) {
					t.Fatalf("%d messages wait, want 3", n)
				}
			}

			before := rows()
			moved := false
			for name, fails := range map[string]func(op, table string) bool{
				"moving the webhooks": func(op, table string) bool { return op == "update" && table == "addon_webhook_webhooks" },
				"moving a message":    func(op, table string) bool { return op == "update" && table == "addon_webhook_webhook_deliveries" },
				"the server's, after them": func(op, table string) bool {
					moved = moved || op == "update" && table == "addon_webhook_webhook_deliveries"
					return moved && table == "tasks"
				},
			} {
				s.FailDB(func(op string, tx *gorm.DB) error {
					if fails(op, tx.Statement.Table) {
						return errors.New("injected")
					}
					return nil
				})
				code, body := s.Call(alice, "POST", "/workspaces/"+was+"/reset-id", "")
				s.FailDB(nil)
				if code != http.StatusInternalServerError {
					t.Fatalf("%s: a reset that fails answered %d %s", name, code, body)
				}
				if after := rows(); after != before {
					t.Errorf("%s: a failed reset left %s, want %s", name, after, before)
				}
				var kept list
				call("GET", "/workspaces/"+was+"/webhooks", "", &kept)
				if len(kept.Webhooks) != 1 || kept.Webhooks[0].ID != made.Webhook.ID {
					t.Errorf("%s: after a failed reset the owner sees %+v", name, kept)
				}
			}

			var reset struct{ ID string }
			call("POST", "/workspaces/"+was+"/reset-id", "", &reset)
			if reset.ID == "" || reset.ID == was {
				t.Fatalf("the new id is %q", reset.ID)
			}
			for id, want := range map[string]string{reset.ID: made.Webhook.ID, b62(other): b62(1)} {
				var now list
				call("GET", "/workspaces/"+id+"/webhooks", "", &now)
				if len(now.Webhooks) != 1 || now.Webhooks[0].ID != want || now.Webhooks[0].WorkspaceID != id {
					t.Errorf("the owner sees %+v at %s, want webhook %s", now, id, want)
				}
			}
			if code, body := s.Call(alice, "GET", "/workspaces/"+was+"/webhooks", ""); code != http.StatusNotFound {
				t.Errorf("the old id answers %d %s", code, body)
			}

			answer()
			addTask(reset.ID, "four")
			var titles []string
			for range 2 {
				got := to.next(t)
				var event struct {
					Data struct {
						WorkspaceID string
						Task        struct{ Title, WorkspaceID string }
					}
				}
				if err := json.Unmarshal([]byte(got), &event); err != nil {
					t.Fatal(err)
				}
				if event.Data.WorkspaceID != reset.ID || event.Data.Task.WorkspaceID != reset.ID || strings.Contains(got, was) {
					t.Errorf("after the reset to %s it was sent %s", reset.ID, got)
				}
				titles = append(titles, event.Data.Task.Title)
			}
			if slices.Sort(titles); !slices.Equal(titles, []string{"four", "three"}) {
				t.Errorf("after the reset it was sent %v", titles)
			}
			var log struct{ Deliveries []struct{ EventType string } }
			call("GET", "/workspaces/"+reset.ID+"/webhooks/"+made.Webhook.ID+"/deliveries", "", &log)
			if len(log.Deliveries) != 4 {
				t.Errorf("its log has %+v, want 4 deliveries", log)
			}
		})
	}
}
