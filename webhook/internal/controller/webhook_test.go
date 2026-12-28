// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq/backend/addon"

	entity "github.com/agentrq/agentrq-pro/webhook/internal/entity"
	"github.com/agentrq/agentrq-pro/webhook/internal/mapper"
	"github.com/agentrq/agentrq-pro/webhook/internal/model"
)

func wantWebhookError(t *testing.T, err error, text string) {
	t.Helper()
	var we *entity.WebhookError
	if !errors.As(err, &we) || !strings.Contains(we.Message, text) {
		t.Fatalf("err = %v, want a webhook error naming %q", err, text)
	}
}

func TestCreateReturnsTheSecretOnceAndKeepsItSealed(t *testing.T) {
	f, ctx := setup(t), context.Background()
	w, err := f.c.Create(ctx, owner, wsID, entity.WebhookRequest{
		URL: ptr(" https://example.com/hook "), Description: ptr(" CI "), Events: ptr([]string{"task.*", "task.created", "pano.created"}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if w.URL != "https://example.com/hook" || w.Description != "CI" || !slices.Equal(w.Events, []string{"task.*", "task.created", "pano.created"}) ||
		!w.Enabled || w.WorkspaceID != wsID || !strings.HasPrefix(w.Secret, secretPrefix) || w.CreatedAt.IsZero() {
		t.Fatalf("webhook = %+v", w)
	}
	row := f.webhook(t, w.ID)
	if strings.Contains(row.Secret, strings.TrimPrefix(w.Secret, secretPrefix)) || row.UserID != owner {
		t.Errorf("stored row = %+v", row)
	}
	got, err := f.c.Get(ctx, owner, wsID, w.ID)
	if err != nil || got.Secret != "" || got.URL != w.URL {
		t.Errorf("Get = %+v, %v", got, err)
	}
	shown, err := f.c.RevealSecret(ctx, owner, wsID, w.ID)
	if err != nil || shown.Secret != w.Secret {
		t.Errorf("RevealSecret = %q, %v", shown.Secret, err)
	}
	if f.host.counted(ActionCreate) != 1 || f.host.counts[0].UserID != owner || f.host.counts[0].WorkspaceID != wsID || f.host.counts[0].Actor != "human" {
		t.Errorf("counted %+v", f.host.counts)
	}
	if f.c.EventTypes()[0].Type != "task.created" {
		t.Errorf("EventTypes = %v", f.c.EventTypes()[:1])
	}
}

func TestCreateRefusesWhatCannotBeSent(t *testing.T) {
	f, ctx := setup(t), context.Background()
	f.c.settings.AllowPrivateNetworks = false
	events := []string{"task.created"}
	for _, tc := range []struct {
		req  entity.WebhookRequest
		text string
	}{
		{entity.WebhookRequest{Events: &events}, "required"},
		{entity.WebhookRequest{URL: ptr("https://x.io")}, "required"},
		{entity.WebhookRequest{URL: ptr(""), Events: &events}, "1 to"},
		{entity.WebhookRequest{URL: ptr("https://x.io/" + strings.Repeat("a", maxURLLength)), Events: &events}, "1 to"},
		{entity.WebhookRequest{URL: ptr("://nope"), Events: &events}, "not a valid URL"},
		{entity.WebhookRequest{URL: ptr("https:///path"), Events: &events}, "not a valid URL"},
		{entity.WebhookRequest{URL: ptr("https://….x.io/…"), Events: &events}, "shortened"},
		{entity.WebhookRequest{URL: ptr("https://....x.io/..."), Events: &events}, "shortened"},
		{entity.WebhookRequest{URL: ptr("https://x.io/..."), Events: &events}, "shortened"},
		{entity.WebhookRequest{URL: ptr("https://u:p@x.io"), Events: &events}, "user name"},
		{entity.WebhookRequest{URL: ptr("https://x.io/#frag"), Events: &events}, "fragment"},
		{entity.WebhookRequest{URL: ptr("http://x.io"), Events: &events}, "https://"},
		{entity.WebhookRequest{URL: ptr("ftp://x.io"), Events: &events}, "https://"},
		{entity.WebhookRequest{URL: ptr("https://x.io"), Description: ptr(strings.Repeat("é", maxDescription+1)), Events: &events}, "description"},
		{entity.WebhookRequest{URL: ptr("https://x.io"), Events: &[]string{}}, "at least one"},
		{entity.WebhookRequest{URL: ptr("https://x.io"), Events: &[]string{"task.nope"}}, `"task.nope"`},
		{entity.WebhookRequest{URL: ptr("https://x.io"), Events: &[]string{TestEventType}}, TestEventType},
	} {
		_, err := f.c.Create(ctx, owner, wsID, tc.req)
		wantWebhookError(t, err, tc.text)
	}
	f.c.settings.AllowPrivateNetworks = true
	if _, err := f.c.Create(ctx, owner, wsID, entity.WebhookRequest{URL: ptr("http://10.0.0.2/in"), Events: &events}); err != nil {
		t.Errorf("http on a private network: %v", err)
	}
	// The server's own machine, private networks allowed or not.
	for _, allowPrivate := range []bool{true, false} {
		f.c.settings.AllowPrivateNetworks = allowPrivate
		for _, u := range []string{"http://localhost:8080/in", "https://LOCALHOST./in", "https://app.localhost/in", "https://127.0.0.1/in", "https://[::1]:3000/in", "https://0.0.0.0/in"} {
			_, err := f.c.Create(ctx, owner, wsID, entity.WebhookRequest{URL: ptr(u), Events: &events})
			wantWebhookError(t, err, "localhost or a loopback address")
		}
	}
}

func TestCreateKeepsAWorkspaceToItsLimit(t *testing.T) {
	f, ctx := setup(t), context.Background()
	for range MaxPerWorkspace {
		f.create(t, "https://x.io", "*")
	}
	_, err := f.c.Create(ctx, owner, wsID, entity.WebhookRequest{URL: ptr("https://x.io"), Events: ptr([]string{"*"})})
	wantWebhookError(t, err, "up to 10")
}

func TestAWorkspaceThatIsNotTheCallersIsNotFound(t *testing.T) {
	f, ctx := setup(t), context.Background()
	w := f.create(t, "https://x.io", "*")
	req := entity.WebhookRequest{URL: ptr("https://x.io"), Events: ptr([]string{"*"})}
	for name, err := range map[string]error{
		"list another's":   func() error { _, err := f.c.List(ctx, owner, otherWS); return err }(),
		"create in none":   func() error { _, err := f.c.Create(ctx, owner, 4242, req); return err }(),
		"a stranger's get": func() error { _, err := f.c.Get(ctx, stranger, wsID, w.ID); return err }(),
		"no user":          func() error { _, err := f.c.List(ctx, 0, wsID); return err }(),
		"another webhook":  func() error { _, err := f.c.Get(ctx, owner, wsID, 999); return err }(),
	} {
		if !errors.Is(err, entity.ErrNotFound) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestAForkSharesItsParentsWebhooks(t *testing.T) {
	f, ctx := setup(t), context.Background()
	w := f.create(t, "https://x.io", "*")
	list, err := f.c.List(ctx, owner, forkID)
	if err != nil || len(list) != 1 || list[0].ID != w.ID {
		t.Fatalf("fork's list = %+v, %v", list, err)
	}
	made, err := f.c.Create(ctx, owner, forkID, entity.WebhookRequest{URL: ptr("https://y.io"), Events: ptr([]string{"*"})})
	if err != nil || made.WorkspaceID != wsID {
		t.Fatalf("created from a fork = %+v, %v", made, err)
	}
}

func TestUpdateChangesWhatItSets(t *testing.T) {
	f, ctx := setup(t), context.Background()
	w := f.create(t, "https://x.io", "*")
	got, err := f.c.Update(ctx, owner, wsID, w.ID, entity.WebhookRequest{Description: ptr("new")})
	if err != nil || got.Description != "new" || got.URL != "https://x.io" || !got.Enabled {
		t.Fatalf("Update = %+v, %v", got, err)
	}
	// Turned off by the server for failing, then on again by hand: afresh.
	since := f.clock.now()
	f.repo.db.Model(&model.Webhook{}).Where("id = ?", w.ID).
		Updates(map[string]any{"enabled": false, "disabled_reason": DisabledFailing, "failing_since": since})
	got, err = f.c.Update(ctx, owner, wsID, w.ID, entity.WebhookRequest{Enabled: ptr(true), Events: ptr([]string{"task.created"})})
	if err != nil || !got.Enabled || got.DisabledReason != "" || got.FailingSince != nil || !slices.Equal(got.Events, []string{"task.created"}) {
		t.Fatalf("re-enabled = %+v, %v", got, err)
	}
	if row := f.webhook(t, w.ID); row.FailingSince != nil || row.DisabledReason != "" {
		t.Errorf("row = %+v", row)
	}
	_, err = f.c.Update(ctx, owner, wsID, w.ID, entity.WebhookRequest{URL: ptr("nope")})
	wantWebhookError(t, err, "valid URL")
	if _, err := f.c.Update(ctx, owner, wsID, 999, entity.WebhookRequest{}); !errors.Is(err, entity.ErrNotFound) {
		t.Errorf("unknown: err = %v", err)
	}
	f.repo.failOn("UpdateWebhook", errDown)
	if _, err := f.c.Update(ctx, owner, wsID, w.ID, entity.WebhookRequest{}); !errors.Is(err, errDown) {
		t.Errorf("down: err = %v", err)
	}
	if f.host.counted(ActionUpdate) == 0 {
		t.Errorf("counted %v", f.host.counts)
	}
}

// A webhook that is off is not checked again, so nothing else would refuse
// the URL it was shown as, sent back.
func TestAShortenedURLSentBackDoesNotReplaceTheURL(t *testing.T) {
	f, ctx := setup(t), context.Background()
	const whole = "https://s3cret.hooks.example.com/s3cret"
	w := f.create(t, whole, "*")
	if _, err := f.c.Update(ctx, owner, wsID, w.ID, entity.WebhookRequest{Enabled: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	for _, shown := range []string{"https://….example.com/…", "https://....example.com/...", "https://....example.com/…"} {
		_, err := f.c.Update(ctx, owner, wsID, w.ID, entity.WebhookRequest{URL: ptr(shown)})
		wantWebhookError(t, err, "shortened")
	}
	if got := f.webhook(t, w.ID).URL; got != whole {
		t.Errorf("URL = %q", got)
	}
}

// A change made while the server turns the webhook off for failing keeps
// it off: it writes only what it changed.
func TestAnUpdateDoesNotTurnBackOnAWebhookTheServerTurnedOff(t *testing.T) {
	f, ctx := setup(t), context.Background()
	w := f.create(t, "https://x.io", "*")
	row := f.webhook(t, w.ID)
	f.repo.db.Model(&model.Webhook{}).Where("id = ?", w.ID).Updates(map[string]any{"enabled": false, "disabled_reason": DisabledFailing})
	f.repo.read(row) // the change read the webhook still on
	got, err := f.c.Update(ctx, owner, wsID, w.ID, entity.WebhookRequest{Description: ptr("renamed"), Enabled: ptr(true)})
	if err != nil || got.Description != "renamed" || got.Enabled || got.DisabledReason != DisabledFailing {
		t.Fatalf("update = %+v, %v", got, err)
	}
	if after := f.webhook(t, w.ID); after.Enabled || after.DisabledReason != DisabledFailing || after.Description != "renamed" {
		t.Errorf("after = %+v", after)
	}
	// Turned off by hand from the same stale read: the server came first.
	f.repo.read(row)
	if _, err := f.c.Update(ctx, owner, wsID, w.ID, entity.WebhookRequest{Enabled: ptr(false)}); !errors.Is(err, entity.ErrConflict) {
		t.Errorf("turning off a webhook already off = %v", err)
	}
}

// Two creates at once both pass the count. Once stored, the one past the
// cap, the newer, takes itself back, and the other stays.
func TestTwoCreatesAtOnceKeepTheCap(t *testing.T) {
	f, ctx := setup(t), context.Background()
	hook := func(id int64) {
		if err := f.repo.Repository.CreateWebhook(ctx, model.Webhook{ID: id, WorkspaceID: wsID, UserID: owner, URL: "https://x.io", Events: `["*"]`, Secret: "s"}); err != nil {
			t.Fatal(err)
		}
	}
	for id := range int64(9) {
		hook(id + 1)
	}
	hook(1 << 40) // the other create, stored with a newer id
	url, events := "https://x.io", []string{"*"}
	req := entity.WebhookRequest{URL: &url, Events: &events}
	f.repo.counts = []int64{MaxPerWorkspace - 1}
	if _, err := f.c.Create(ctx, owner, wsID, req); err != nil {
		t.Fatalf("the older of two = %v", err)
	}
	f.repo.db.Delete(&model.Webhook{}, 1<<40)
	hook(10)
	f.repo.counts = []int64{MaxPerWorkspace - 1}
	_, err := f.c.Create(ctx, owner, wsID, req)
	wantWebhookError(t, err, "up to 10 webhooks")
	var n int64
	f.repo.db.Model(&model.Webhook{}).Count(&n)
	if n != MaxPerWorkspace+1 { // 10 here, and the older one above
		t.Errorf("%d stored", n)
	}
	f.repo.counts = []int64{MaxPerWorkspace - 1}
	f.repo.failOn("DeleteWebhook", errDown)
	if _, err := f.c.Create(ctx, owner, wsID, req); !errors.Is(err, errDown) {
		t.Errorf("take back failing = %v", err)
	}
}

// An update says what the webhook is after it, read again.
func TestAnUpdateThatCannotBeReadBackIsAnError(t *testing.T) {
	f, ctx := setup(t), context.Background()
	w := f.create(t, "https://x.io", "*")
	f.repo.read(f.webhook(t, w.ID))
	f.repo.failOn("GetWebhook", errDown)
	if _, err := f.c.Update(ctx, owner, wsID, w.ID, entity.WebhookRequest{Description: ptr("d")}); !errors.Is(err, errDown) {
		t.Errorf("err = %v", err)
	}
}

func TestTwoRotationsAtOnceKeepOneSecret(t *testing.T) {
	f, ctx := setup(t), context.Background()
	w := f.create(t, "https://x.io", "*")
	row := f.webhook(t, w.ID)
	first, err := f.c.RotateSecret(ctx, owner, wsID, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	f.repo.read(row) // the second read the secret before the first wrote
	if _, err := f.c.RotateSecret(ctx, owner, wsID, w.ID); !errors.Is(err, entity.ErrConflict) {
		t.Fatalf("second rotation = %v", err)
	}
	if got, _ := f.c.RevealSecret(ctx, owner, wsID, w.ID); got.Secret != first.Secret {
		t.Errorf("secret = %q, want the first rotation's", got.Secret)
	}
}

func TestDeleteRemovesTheWebhookAndItsLog(t *testing.T) {
	f, ctx := setup(t), context.Background()
	w := f.create(t, "https://x.io", "*")
	if _, err := f.c.Test(ctx, owner, wsID, w.ID); err != nil {
		t.Fatal(err)
	}
	f.repo.failOn("DeleteWebhook", errDown)
	if err := f.c.Delete(ctx, owner, wsID, w.ID); !errors.Is(err, errDown) {
		t.Fatalf("down: err = %v", err)
	}
	f.repo.failOn("DeleteWebhook", nil)
	if err := f.c.Delete(ctx, owner, wsID, w.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.c.Delete(ctx, owner, wsID, w.ID); !errors.Is(err, entity.ErrNotFound) {
		t.Errorf("twice: err = %v", err)
	}
	var n int64
	f.repo.db.Model(&model.WebhookDelivery{}).Count(&n)
	if n != 0 || f.host.counted(ActionDelete) != 1 {
		t.Errorf("deliveries left %d, counted %v", n, f.host.counts)
	}
}

func TestRotateSecretKeepsTheOldOneSigningForADay(t *testing.T) {
	f, ctx := setup(t), context.Background()
	w := f.create(t, "https://x.io", "*")
	rot, err := f.c.RotateSecret(ctx, owner, wsID, w.ID)
	if err != nil || rot.Secret == w.Secret || !strings.HasPrefix(rot.Secret, secretPrefix) ||
		rot.PrevSecretUntil == nil || !rot.PrevSecretUntil.Equal(f.clock.now().Add(rotationOverlap)) {
		t.Fatalf("rotated = %+v, %v", rot, err)
	}
	row := mapper.FromWebhookModelToStoredEntity(f.webhook(t, w.ID))
	got, err := f.c.secrets(row)
	if err != nil || !slices.Equal(got, []string{rot.Secret, w.Secret}) {
		t.Fatalf("secrets = %v, %v", got, err)
	}
	f.clock.add(rotationOverlap)
	if got, _ := f.c.secrets(row); !slices.Equal(got, []string{rot.Secret}) {
		t.Errorf("after a day: secrets = %v", got)
	}
	row.PrevSecretUntil = ptr(f.clock.now().Add(time.Hour))
	row.SealedPrevSecret = "bad:seal"
	if _, err := f.c.secrets(row); err == nil {
		t.Error("an unreadable previous secret was read")
	}
	f.repo.failOn("RotateWebhookSecret", errDown)
	if _, err := f.c.RotateSecret(ctx, owner, wsID, w.ID); !errors.Is(err, errDown) {
		t.Errorf("down: err = %v", err)
	}
	if _, err := f.c.RotateSecret(ctx, owner, wsID, 999); !errors.Is(err, entity.ErrNotFound) {
		t.Errorf("unknown: err = %v", err)
	}
}

func TestAnUnreadableSecretIsAnError(t *testing.T) {
	f, ctx := setup(t), context.Background()
	w := f.create(t, "https://x.io", "*")
	f.repo.db.Model(&model.Webhook{}).Where("id = ?", w.ID).Update("secret", "zz:zz")
	if _, err := f.c.RevealSecret(ctx, owner, wsID, w.ID); err == nil {
		t.Error("revealed an unreadable secret")
	}
	if _, err := f.c.RevealSecret(ctx, owner, wsID, 999); !errors.Is(err, entity.ErrNotFound) {
		t.Errorf("unknown: err = %v", err)
	}
	f.host.set(func(h *host) { h.sealErr = errDown })
	if _, err := f.c.seal("x"); err == nil {
		t.Error("sealed with a bad key")
	}
	_, err := f.c.Create(ctx, owner, wsID, entity.WebhookRequest{URL: ptr("https://x.io"), Events: ptr([]string{"*"})})
	if err == nil {
		t.Error("created with a bad key")
	}
	if _, err := f.c.RotateSecret(ctx, owner, wsID, w.ID); err == nil {
		t.Error("rotated with a bad key")
	}
}

func TestCreateAndListPassOnRepositoryErrors(t *testing.T) {
	req := entity.WebhookRequest{URL: ptr("https://x.io"), Events: ptr([]string{"*"})}
	for _, name := range []string{"Workspace", "CountWebhooks", "CreateWebhook"} {
		f := setup(t)
		f.repo.failOn(name, errDown)
		if name == "Workspace" {
			f.host.set(func(h *host) { h.wsErr = errDown })
		}
		if _, err := f.c.Create(context.Background(), owner, wsID, req); !errors.Is(err, errDown) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	f := setup(t)
	f.repo.failOn("ListWebhooks", errDown)
	if _, err := f.c.List(context.Background(), owner, wsID); !errors.Is(err, errDown) {
		t.Errorf("list: err = %v", err)
	}
	f.host.set(func(h *host) { h.wsErr = errDown })
	if _, err := f.c.List(context.Background(), owner, wsID); !errors.Is(err, errDown) {
		t.Errorf("list, workspace: err = %v", err)
	}
}

func TestTestQueuesASignedTestEvent(t *testing.T) {
	f, ctx := setup(t), context.Background()
	w := f.create(t, "https://x.io", "task.created")
	d, err := f.c.Test(ctx, owner, wsID, w.ID)
	if err != nil || d.EventType != TestEventType || d.Status != 0 || d.MessageID != "msg_"+idString(d.ID) {
		t.Fatalf("Test = %+v, %v", d, err)
	}
	var body struct {
		Type string         `json:"type"`
		Data map[string]any `json:"data"`
	}
	j, ok := f.pop(t, 0)
	if !ok || j.id != d.ID || j.webhookID != w.ID || j.event != codes[TestEventType] || j.attempts != 0 {
		t.Fatalf("queued %+v, %v", j, ok)
	}
	payload := f.delivery(t, j.id).Payload
	if err := json.Unmarshal(payload, &body); err != nil || body.Type != TestEventType || body.Data["webhookId"] != idString(w.ID) {
		t.Fatalf("payload = %s, %v", payload, err)
	}
	if _, err := f.c.Update(ctx, owner, wsID, w.ID, entity.WebhookRequest{Enabled: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	_, err = f.c.Test(ctx, owner, wsID, w.ID)
	wantWebhookError(t, err, "turn the webhook on")
	if _, err := f.c.Test(ctx, owner, wsID, 999); !errors.Is(err, entity.ErrNotFound) {
		t.Errorf("unknown: err = %v", err)
	}
	if _, err := f.c.Update(ctx, owner, wsID, w.ID, entity.WebhookRequest{Enabled: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	f.repo.failOn("CreateWebhookDeliveries", errDown)
	if _, err := f.c.Test(ctx, owner, wsID, w.ID); !errors.Is(err, errDown) {
		t.Errorf("down: err = %v", err)
	}
}

func TestListDeliveriesPagesAWebhooksLog(t *testing.T) {
	f, ctx := setup(t), context.Background()
	w := f.create(t, "https://x.io", "*")
	d1, _ := f.c.Test(ctx, owner, wsID, w.ID)
	d2, _ := f.c.Test(ctx, owner, wsID, w.ID)
	f.repo.db.Model(&model.WebhookDelivery{}).Where("id = ?", d1.ID).Update("status", 500)
	list, err := f.c.ListDeliveries(ctx, owner, wsID, w.ID, 0, 10)
	if err != nil || len(list) != 2 || list[0].ID != d2.ID || list[1].Status != 500 || list[1].EventType != TestEventType ||
		list[1].MessageID != d1.MessageID {
		t.Fatalf("ListDeliveries = %+v, %v", list, err)
	}
	if page, _ := f.c.ListDeliveries(ctx, owner, wsID, w.ID, d2.ID, 10); len(page) != 1 || page[0].ID != d1.ID {
		t.Errorf("before: %+v", page)
	}
	f.repo.failOn("ListWebhookDeliveries", errDown)
	if _, err := f.c.ListDeliveries(ctx, owner, wsID, w.ID, 0, 10); !errors.Is(err, errDown) {
		t.Errorf("list down: err = %v", err)
	}
	if _, err := f.c.ListDeliveries(ctx, owner, wsID, 999, 0, 10); !errors.Is(err, entity.ErrNotFound) {
		t.Errorf("list unknown: err = %v", err)
	}
}

func TestToDeliveryEntityNamesItsEvent(t *testing.T) {
	at := time.Unix(100, 0)
	d := toDeliveryEntity(model.WebhookDelivery{ID: 7, EventType: codes[TestEventType], Status: -1, CreatedAt: at})
	if d.ID != 7 || d.MessageID != "msg_"+idString(7) || d.EventType != TestEventType || d.Status != -1 || !d.CreatedAt.Equal(at) {
		t.Errorf("delivery = %+v", d)
	}
	if d := toDeliveryEntity(model.WebhookDelivery{EventType: 999}); d.EventType != "" {
		t.Errorf("an unknown event = %q", d.EventType)
	}
}

// Off by hand is not failing: the failure the server noted is cleared.
func TestTurningAWebhookOffByHandClearsItsFailure(t *testing.T) {
	f := setup(t)
	w := f.create(t, "https://x.io", "*")
	if _, err := f.repo.Repository.RecordWebhookAttempt(context.Background(), w.ID, f.clock.now(), false, time.Unix(0, 0), time.Unix(0, 0), DisabledFailing); err != nil {
		t.Fatal(err)
	}
	if f.webhook(t, w.ID).FailingSince == nil {
		t.Fatal("the failure was not noted")
	}
	got, err := f.c.Update(context.Background(), owner, wsID, w.ID, entity.WebhookRequest{Enabled: new(bool)})
	if err != nil || got.Enabled || got.DisabledReason != "" || got.FailingSince != nil {
		t.Errorf("turned off = %+v, %v", got, err)
	}
}

func TestAPageOfTheLogHoldsFromOneToAHundredDeliveries(t *testing.T) {
	c := setup(t).c
	if limit, ok := c.DeliveryPageLimit(nil); limit != 25 || !ok {
		t.Errorf("none asked = %d, %v", limit, ok)
	}
	for asked, fits := range map[int]bool{-1: false, 0: false, 1: true, 100: true, 101: false} {
		if limit, ok := c.DeliveryPageLimit(&asked); ok != fits || limit != asked {
			t.Errorf("%d asked = %d, %v", asked, limit, ok)
		}
	}
}

func TestNewUsesTheRealClockAndAnAccountLimiterByDefault(t *testing.T) {
	h := newHost()
	c := New(Params{Host: h.addon(), Settings: Settings{AllowPrivateNetworks: true}}).(*controller)
	if c.now().IsZero() || c.client == nil {
		t.Error("no clock or client")
	}
	if _, ok := c.limiter.(*accountLimiter); !ok {
		t.Errorf("limiter = %T", c.limiter)
	}
	if len(h.options) != 1 || h.options[0] != (addon.HTTPOptions{Timeout: requestTimeout, AllowPrivateNetworks: true}) {
		t.Errorf("client options = %+v", h.options)
	}
}
