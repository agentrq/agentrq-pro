// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package webhookmcp

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq-pro/webhook/internal/entity"
	"github.com/agentrq/agentrq/backend/addon"
)

const (
	user = int64(7)
	ws   = int64(41)
	hook = int64(42)
	dlv  = int64(43)
)

func id62(id int64) string { return monoflake.ID(id).String() }

// fakeWebhooks records the last call, and answers err.
type fakeWebhooks struct {
	err                  error
	user, ws, id, before int64
	limit                int
	req                  entity.WebhookRequest
	called               string
}

func (f *fakeWebhooks) record(name string, userID, workspaceID, id int64) {
	f.called, f.user, f.ws, f.id = name, userID, workspaceID, id
}

var created = time.Date(2026, 12, 13, 21, 0, 0, 0, time.UTC)

func (f *fakeWebhooks) webhook(secret string) entity.Webhook {
	return entity.Webhook{ID: hook, WorkspaceID: ws, URL: "https://s3cret.hooks.example.com/s3cret", Enabled: true,
		Events: []string{"task.created"}, CreatedAt: created, UpdatedAt: created, Secret: secret}
}

func (f *fakeWebhooks) EventTypes() []entity.WebhookEventType {
	f.called = "eventTypes"
	return []entity.WebhookEventType{{Type: "task.created", Description: "A task was created."}}
}

func (f *fakeWebhooks) List(_ context.Context, userID, workspaceID int64) ([]entity.Webhook, error) {
	f.record("list", userID, workspaceID, 0)
	return []entity.Webhook{f.webhook("")}, f.err
}

func (f *fakeWebhooks) Get(_ context.Context, userID, workspaceID, id int64) (entity.Webhook, error) {
	f.record("get", userID, workspaceID, id)
	return f.webhook(""), f.err
}

func (f *fakeWebhooks) Create(_ context.Context, userID, workspaceID int64, req entity.WebhookRequest) (entity.Webhook, error) {
	f.record("create", userID, workspaceID, 0)
	f.req = req
	return f.webhook("whsec_once"), f.err
}

func (f *fakeWebhooks) Update(_ context.Context, userID, workspaceID, id int64, req entity.WebhookRequest) (entity.Webhook, error) {
	f.record("update", userID, workspaceID, id)
	f.req = req
	return f.webhook(""), f.err
}

func (f *fakeWebhooks) Delete(_ context.Context, userID, workspaceID, id int64) error {
	f.record("delete", userID, workspaceID, id)
	return f.err
}

func (f *fakeWebhooks) Test(_ context.Context, userID, workspaceID, id int64) (entity.WebhookDelivery, error) {
	f.record("test", userID, workspaceID, id)
	return entity.WebhookDelivery{ID: dlv, MessageID: "msg_1", EventType: "webhook.tested", CreatedAt: created}, f.err
}

// DeliveryPageLimit answers as the controller does.
func (f *fakeWebhooks) DeliveryPageLimit(asked *int) (int, bool) {
	if asked == nil {
		return entity.DefaultDeliveryPage, true
	}
	return *asked, *asked >= 1 && *asked <= entity.MaxDeliveryPage
}

func (f *fakeWebhooks) ListDeliveries(_ context.Context, userID, workspaceID, id, beforeID int64, limit int) ([]entity.WebhookDelivery, error) {
	f.record("deliveries", userID, workspaceID, id)
	f.before, f.limit = beforeID, limit
	return []entity.WebhookDelivery{{ID: dlv, EventType: "task.created", Status: 200, CreatedAt: created}}, f.err
}

// run runs the tool's action name with payload, decoded from JSON as the
// server decodes it.
func run(t *testing.T, tool addon.Tool, name, payload string) (string, error) {
	t.Helper()
	for _, a := range tool.Actions {
		if a.Name != name {
			continue
		}
		p := reflect.New(a.Payload())
		if payload != "" {
			d := json.NewDecoder(strings.NewReader(payload))
			d.DisallowUnknownFields()
			if err := d.Decode(p.Interface()); err != nil {
				t.Fatalf("%s payload %s: %v", name, payload, err)
			}
		}
		return a.Run(context.Background(), addon.ToolCall{UserID: user, WorkspaceID: 99}, p.Elem().Interface())
	}
	t.Fatalf("no action %s", name)
	return "", nil
}

func TestTool(t *testing.T) {
	tool := Tool(&fakeWebhooks{})
	if tool.Name != "webhook" || !tool.Overwrites || tool.Setup == "" || !strings.Contains(tool.Reference, "# The webhook tool") {
		t.Errorf("tool = %+v", tool)
	}
	var names, reads []string
	for _, a := range tool.Actions {
		names = append(names, a.Name)
		// A change says where the workspace's events go, which is the own
		// person's alone to say: an endpoint outlasts whoever set it.
		if a.Reads == a.OwnAccountOnly {
			t.Errorf("%s: OwnAccountOnly is %v, and it reads: %v", a.Name, a.OwnAccountOnly, a.Reads)
		}
		if a.Reads {
			reads = append(reads, a.Name)
		}
		// help prints the example as a call: it must decode.
		if a.Example != "" {
			p := reflect.New(a.Payload()).Interface()
			d := json.NewDecoder(strings.NewReader(a.Example))
			d.DisallowUnknownFields()
			if err := d.Decode(p); err != nil {
				t.Errorf("%s example: %v", a.Name, err)
			}
		}
	}
	if got := strings.Join(names, ","); got != "eventTypes,list,get,create,update,delete,test,deliveries" {
		t.Errorf("actions = %s", got)
	}
	if got := strings.Join(reads, ","); got != "eventTypes,list,get,deliveries" {
		t.Errorf("reads = %s", got)
	}
	// Every action the description and the reference name is one the tool
	// has, and every one is named in both.
	for _, text := range []string{Description, tool.Reference} {
		for _, n := range names {
			if !strings.Contains(text, n) {
				t.Errorf("%q is not told of in %.40q", n, text)
			}
		}
	}
	for _, m := range regexp.MustCompile(`"action": "(\w+)"`).FindAllStringSubmatch(tool.Reference, -1) {
		if !strings.Contains(","+strings.Join(names, ",")+",", ","+m[1]+",") {
			t.Errorf("the reference's example calls %s", m[1])
		}
	}
	if !strings.HasPrefix(Instructions, "- `webhook`") || !strings.HasSuffix(Instructions, "\n") {
		t.Errorf("instructions = %q", Instructions)
	}
}

func TestActions(t *testing.T) {
	wsID, hookID := id62(ws), id62(hook)
	one := `{"workspaceId": "` + wsID + `", "webhookId": "` + hookID + `"}`
	for _, tc := range []struct {
		action, payload string
		id              int64
		want            []string
	}{
		{"eventTypes", "", 0, []string{`"type":"task.created"`}},
		{"list", `{"workspaceId": "` + wsID + `"}`, 0, []string{`"url":"https://….example.com/…"`}},
		{"get", one, hook, []string{`"id":"` + hookID + `"`}},
		{"create", `{"workspaceId": "` + wsID + `", "url": "https://hooks.example.com/a", "description": "CI", "events": ["task.created"]}`, 0,
			[]string{`"secret":"whsec_once"`}},
		{"update", `{"workspaceId": "` + wsID + `", "webhookId": "` + hookID + `", "enabled": true}`, hook, []string{`"enabled":true`}},
		{"delete", one, hook, []string{"Deleted webhook " + hookID + "."}},
		{"test", one, hook, []string{`"eventType":"webhook.tested"`}},
		{"deliveries", one, hook, []string{`"status":200`}},
	} {
		t.Run(tc.action, func(t *testing.T) {
			f := &fakeWebhooks{}
			out, err := run(t, Tool(f), tc.action, tc.payload)
			if err != nil {
				t.Fatal(err)
			}
			for _, w := range tc.want {
				if !strings.Contains(out, w) {
					t.Errorf("answer %s lacks %s", out, w)
				}
			}
			// The tool cannot tell who gave its agent the task.
			if strings.Contains(out, "s3cret") {
				t.Errorf("the whole url is answered: %s", out)
			}
			if f.called != tc.action {
				t.Errorf("called %s", f.called)
			}
			// The account is the call's; the workspace, the payload's.
			if tc.action != "eventTypes" && (f.user != user || f.ws != ws || f.id != tc.id) {
				t.Errorf("asked for user %d, workspace %d, webhook %d", f.user, f.ws, f.id)
			}
		})
	}
}

func TestSecretOnlyOnCreate(t *testing.T) {
	f := &fakeWebhooks{}
	tool := Tool(f)
	one := `{"workspaceId": "` + id62(ws) + `", "webhookId": "` + id62(hook) + `"}`
	for _, a := range []string{"list", "get", "update"} {
		payload := one
		if a == "list" {
			payload = `{"workspaceId": "` + id62(ws) + `"}`
		}
		out, err := run(t, tool, a, payload)
		if err != nil || strings.Contains(out, "secret") {
			t.Errorf("%s = %s, %v", a, out, err)
		}
	}
}

func TestRequests(t *testing.T) {
	f := &fakeWebhooks{}
	tool := Tool(f)
	wsID, hookID := id62(ws), id62(hook)

	// create: no description sends none; events and enabled pass as sent.
	if _, err := run(t, tool, "create", `{"workspaceId": "`+wsID+`", "url": "https://a.example", "events": ["*"], "enabled": false}`); err != nil {
		t.Fatal(err)
	}
	if *f.req.URL != "https://a.example" || f.req.Description != nil || f.req.Events == nil || strings.Join(*f.req.Events, ",") != "*" ||
		f.req.Enabled == nil || *f.req.Enabled {
		t.Errorf("create asked %+v", f.req)
	}
	// update: only the fields sent.
	if _, err := run(t, tool, "update", `{"workspaceId": "`+wsID+`", "webhookId": "`+hookID+`", "description": "", "events": []}`); err != nil {
		t.Fatal(err)
	}
	if f.req.URL != nil || f.req.Description == nil || *f.req.Description != "" || f.req.Events == nil || len(*f.req.Events) != 0 || f.req.Enabled != nil {
		t.Errorf("update asked %+v", f.req)
	}
	// deliveries: 25 by default, and the page before.
	if _, err := run(t, tool, "deliveries", `{"workspaceId": "`+wsID+`", "webhookId": "`+hookID+`"}`); err != nil || f.limit != 25 || f.before != 0 {
		t.Errorf("deliveries asked limit %d before %d: %v", f.limit, f.before, err)
	}
	if _, err := run(t, tool, "deliveries", `{"workspaceId": "`+wsID+`", "webhookId": "`+hookID+`", "limit": 100, "before": "`+id62(dlv)+`"}`); err != nil || f.limit != 100 || f.before != dlv {
		t.Errorf("deliveries asked limit %d before %d: %v", f.limit, f.before, err)
	}
}

func TestRefusals(t *testing.T) {
	wsID, hookID := id62(ws), id62(hook)
	for _, tc := range []struct{ action, payload, want string }{
		{"list", `{"workspaceId": "?"}`, `workspaceId "?" is not an id`},
		{"get", `{"workspaceId": "?", "webhookId": "` + hookID + `"}`, `workspaceId "?" is not an id`},
		{"get", `{"workspaceId": "` + wsID + `", "webhookId": ""}`, `webhookId "" is not an id`},
		{"create", `{"workspaceId": "", "url": "https://a.example", "events": ["*"]}`, `workspaceId "" is not an id`},
		{"update", `{"workspaceId": "` + wsID + `", "webhookId": "?"}`, `webhookId "?" is not an id`},
		{"delete", `{"workspaceId": "` + wsID + `", "webhookId": "?"}`, `webhookId "?" is not an id`},
		{"test", `{"workspaceId": "?", "webhookId": "` + hookID + `"}`, `workspaceId "?" is not an id`},
		{"deliveries", `{"workspaceId": "?", "webhookId": "` + hookID + `"}`, `workspaceId "?" is not an id`},
		{"deliveries", `{"workspaceId": "` + wsID + `", "webhookId": "` + hookID + `", "limit": 101}`, "limit is 1 to 100"},
		{"deliveries", `{"workspaceId": "` + wsID + `", "webhookId": "` + hookID + `", "limit": -1}`, "limit is 1 to 100"},
		{"deliveries", `{"workspaceId": "` + wsID + `", "webhookId": "` + hookID + `", "before": "?"}`, `before "?" is not an id`},
	} {
		f := &fakeWebhooks{}
		if _, err := run(t, Tool(f), tc.action, tc.payload); err == nil || err.Error() != tc.want {
			t.Errorf("%s %s = %v, want %s", tc.action, tc.payload, err, tc.want)
		}
		if f.called != "" {
			t.Errorf("%s %s still asked the controller", tc.action, tc.payload)
		}
	}
}

func TestControllerErrors(t *testing.T) {
	wsID, hookID := id62(ws), id62(hook)
	one := `{"workspaceId": "` + wsID + `", "webhookId": "` + hookID + `"}`
	boom := errors.New("boom")
	for action, payload := range map[string]string{
		"list": `{"workspaceId": "` + wsID + `"}`, "get": one, "update": one, "delete": one, "test": one, "deliveries": one,
		"create": `{"workspaceId": "` + wsID + `", "url": "https://a.example", "events": ["*"]}`,
	} {
		if out, err := run(t, Tool(&fakeWebhooks{err: boom}), action, payload); !errors.Is(err, boom) || out != "" {
			t.Errorf("%s = %q, %v", action, out, err)
		}
	}
	// Not the account's: the same not found the REST API answers.
	if _, err := run(t, Tool(&fakeWebhooks{err: entity.ErrNotFound}), "get", one); !errors.Is(err, addon.ErrNotFound) {
		t.Errorf("get = %v", err)
	}
}

// The supervisor skill's copies in the pinned agentrq: its plugins' and the
// server's own.
var supervisorSkills = []string{
	"plugins/claude/agentrq/skills/agentrq",
	"plugins/claude/agentrq-custom-supervisor/skills/agentrq",
	"plugins/cursor/agentrq/skills/agentrq",
	"backend/internal/handler/coremcp/skills/agentrq",
}

// The plugins agentrq publishes teach agents this tool from a copy of its
// reference, under references/pro/, which must stay the tool's own word for
// word. Before the pinned agentrq has any copy, there is nothing to hold.
func TestPluginsCopyTheReference(t *testing.T) {
	var found int
	for _, dir := range supervisorSkills {
		b, err := os.ReadFile(filepath.Join("../../../agentrq", dir, "references/pro/webhook.md"))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		found++
		if err != nil || string(b) != reference {
			t.Errorf("%s/references/pro/webhook.md is not the webhook tool's reference (%v): copy webhook/internal/webhookmcp/references/webhook.md there", dir, err)
		}
	}
	if found == 0 {
		t.Skip("the pinned agentrq's plugins have no copy of the reference yet")
	}
	if found != len(supervisorSkills) {
		t.Errorf("%d of the %d supervisor skill copies have references/pro/webhook.md", found, len(supervisorSkills))
	}
}

// A webhook goes on being sent events once a member has left, so an agent a
// member connected changes none. The tool has nothing to run them on here.
func TestAMembersAgentChangesNoWebhook(t *testing.T) {
	for _, a := range Tool(nil).Actions {
		if a.Reads {
			continue
		}
		payload := reflect.New(a.Payload()).Elem().Interface()
		call := addon.ToolCall{UserID: user, MemberID: user + 1}
		if _, err := a.Run(context.Background(), call, payload); !errors.Is(err, entity.ErrOwnAccountOnly) {
			t.Errorf("%s: %v", a.Name, err)
		}
	}
}
