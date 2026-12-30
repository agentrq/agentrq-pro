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
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mustafaturan/monoflake"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/internal/columns/columnstest"
	"github.com/agentrq/agentrq-pro/webhook/internal/model"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/addon/addontest"
	"github.com/agentrq/agentrq/backend/addon/servertest"
)

// resetEndpoint is an endpoint that passes its endpoint checks, and holds every
// other request until answer closes, then answers it 200.
type resetEndpoint struct {
	got    chan string
	answer chan struct{}
}

func (r resetEndpoint) RoundTrip(q *http.Request) (*http.Response, error) {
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
func (r resetEndpoint) next(t *testing.T) string {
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
// statement or after it, leaves every row as it was.
func TestServer_AWorkspaceKeepsItsWebhooksAtItsNewID(t *testing.T) {
	const alice, workspace, other = int64(482467435371298817), int64(482467435371298900), int64(482467435371298950)
	b62 := func(id int64) string { return monoflake.ID(id).String() }
	for _, onPostgres := range []bool{false, true} {
		t.Run(fmt.Sprintf("postgres=%v", onPostgres), func(t *testing.T) {
			fakeCover(t)
			to := resetEndpoint{got: make(chan string, 10), answer: make(chan struct{})}
			licensed := AddOn
			licensed.Build = func(h addon.Host) (addon.Parts, error) {
				h.LicenseEdition, h.LicenseKey, h.LicenseNames = "commercial", "good", []string{"agentrq.example"}
				h.HTTPClient = func(addon.HTTPOptions) *http.Client { return &http.Client{Transport: to} }
				return AddOn.Build(h)
			}
			s := servertest.Start(t, servertest.Options{AddOns: []addon.AddOn{addontest.AccountsAddOn(), licensed, addontest.SignInAddOn()}, Postgres: onPostgres})
			answered := false
			answer := func() {
				if !answered {
					answered = true
					close(to.answer)
				}
			}
			t.Cleanup(answer) // or the server waits for the sends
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
			var moved atomic.Bool // the injected failure is asked from any goroutine
			for name, fails := range map[string]func(op, table string) bool{
				"moving the webhooks": func(op, table string) bool { return op == "update" && table == "addon_webhook_webhooks" },
				"the server's, after it": func(op, table string) bool {
					if op == "update" && table == "addon_webhook_webhooks" {
						moved.Store(true)
					}
					return moved.Load() && table == "tasks"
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

// A workspace reset on a server without the add-on, which runs no hook of
// its, keeps its webhooks: the next server with it finds them at the new id,
// before it reads an event. One its owner made again meanwhile, on a version
// that did not follow resets, sends alone: the former one stays, off.
func TestServer_AResetMadeWithoutWebhooksIsFollowed(t *testing.T) {
	const alice, workspace = int64(482467435371298817), int64(482467435371298900)
	for _, c := range []struct{ onPostgres, again bool }{{false, false}, {true, false}, {false, true}, {true, true}} {
		t.Run(fmt.Sprintf("postgres=%v, made again=%v", c.onPostgres, c.again), func(t *testing.T) {
			fakeCover(t)
			to := resetEndpoint{got: make(chan string, 10), answer: make(chan struct{})}
			close(to.answer)
			licensed := AddOn
			licensed.Build = func(h addon.Host) (addon.Parts, error) {
				h.LicenseEdition, h.LicenseKey, h.LicenseNames = "commercial", "good", []string{"agentrq.example"}
				h.HTTPClient = func(addon.HTTPOptions) *http.Client { return &http.Client{Transport: to} }
				return AddOn.Build(h)
			}
			database := oneDatabase(t, c.onPostgres)
			start := func(t *testing.T, addOns ...addon.AddOn) *servertest.Server {
				return servertest.Start(t, servertest.Options{AddOns: append(addOns, addontest.AccountsAddOn(), addontest.SignInAddOn()), Config: database})
			}
			was := monoflake.ID(workspace).String()
			var reset struct{ ID string }
			t.Run("with it", func(t *testing.T) {
				s := start(t, licensed)
				s.AddUser(alice, "Alice")
				s.AddWorkspace(workspace, alice, "alpha")
				if code, body := s.Call(alice, "POST", "/workspaces/"+was+"/webhooks", `{"url":"https://receiver.test/hook","events":["task.created"]}`); code != http.StatusCreated {
					t.Fatalf("create answered %d %s", code, body)
				}
			})
			t.Run("without it", func(t *testing.T) {
				s := start(t)
				code, body := s.Call(alice, "POST", "/workspaces/"+was+"/reset-id", "")
				if err := json.Unmarshal([]byte(body), &reset); err != nil || code != http.StatusOK {
					t.Fatalf("reset answered %d %s", code, body)
				}
				if c.again {
					var w model.Webhook
					if err := s.DB().First(&w).Error; err != nil {
						t.Fatal(err)
					}
					w.ID, w.WorkspaceID = w.ID+1, monoflake.IDFromBase62(reset.ID).Int64()
					if err := s.DB().Create(&w).Error; err != nil {
						t.Fatal(err)
					}
				}
			})
			t.Run("with it again", func(t *testing.T) {
				s := start(t, licensed)
				if code, body := s.Call(alice, "POST", "/workspaces/"+reset.ID+"/tasks", `{"task":{"title":"one","createdBy":"human","assignee":"human"}}`); code != http.StatusCreated {
					t.Fatalf("task answered %d %s", code, body)
				}
				if got := to.next(t); !strings.Contains(got, `"workspaceId":"`+reset.ID+`"`) || strings.Contains(got, was) {
					t.Errorf("sent %s", got)
				}
				code, body := s.Call(alice, "GET", "/workspaces/"+reset.ID+"/webhooks", "")
				var list struct {
					Webhooks []struct {
						ID, DisabledReason string
						Enabled            bool
					}
				}
				if err := json.Unmarshal([]byte(body), &list); err != nil || code != http.StatusOK {
					t.Fatalf("list answered %d %s", code, body)
				}
				var on, off int
				for _, w := range list.Webhooks {
					if w.Enabled {
						on++
					} else if w.DisabledReason == "replaced" {
						off++
					}
					code, body := s.Call(alice, "GET", "/workspaces/"+reset.ID+"/webhooks/"+w.ID+"/deliveries", "")
					if n := strings.Count(body, `"eventType"`); code != http.StatusOK || w.Enabled != (n == 1) {
						t.Errorf("webhook %+v has the log %d %s", w, code, body)
					}
				}
				if on != 1 || c.again != (off == 1) {
					t.Errorf("the owner sees %s", body)
				}
			})
		})
	}
}

// oneDatabase is the config of a database, and a storage folder, that the
// servers a test starts one after another share.
func oneDatabase(t *testing.T, onPostgres bool) map[string]string {
	t.Helper()
	dir := t.TempDir()
	config := map[string]string{
		"storage": "dir: " + dir,
		"sqlite":  "dsn: \"file:" + filepath.Join(dir, "agentrq.db") + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_txlock=immediate\"",
	}
	if !onPostgres {
		return config
	}
	dsn := os.Getenv("AGENTRQ_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("AGENTRQ_TEST_POSTGRES_DSN is not set")
	}
	admin, err := columnstest.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("webhook_reset_%d", time.Now().UnixNano())
	if err := admin.Exec("CREATE DATABASE " + name).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		admin.Exec("DROP DATABASE " + name + " WITH (FORCE)")
		if db, err := admin.DB(); err == nil {
			_ = db.Close()
		}
	})
	config["postgres"] = "enabled: true\ndsn: " + dsn + " dbname=" + name
	return config
}
