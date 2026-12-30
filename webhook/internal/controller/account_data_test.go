// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq/backend/addon"

	entity "github.com/agentrq/agentrq-pro/webhook/internal/entity"
	"github.com/agentrq/agentrq-pro/webhook/internal/model"
)

// noCalls fails the test when an endpoint is called.
type noCalls struct{ t *testing.T }

func (n noCalls) RoundTrip(r *http.Request) (*http.Response, error) {
	n.t.Errorf("called %s", r.URL)
	return nil, errDown
}

// moving is a server the account owner has workspaces on, by the ids of a file:
// 1 is wsID, 2 its fork, 3 a second workspace, and 4 somebody else's.
func moving(t *testing.T) (fixture, entity.AccountDataImport) {
	t.Helper()
	f := setup(t)
	f.c.client = &http.Client{Transport: noCalls{t}}
	f.c.settings.AllowPrivateNetworks = false
	if err := f.repo.db.Exec("CREATE TABLE workspaces (id bigint, user_id bigint, name text, fork_of_id bigint)").Error; err != nil {
		t.Fatal(err)
	}
	if err := f.repo.db.Exec("INSERT INTO workspaces VALUES (?, ?, 'main', 0), (?, ?, 'fork', ?), (1003, ?, 'lab', 0), (?, ?, 'theirs', 0)",
		wsID, owner, forkID, owner, wsID, owner, otherWS, stranger).Error; err != nil {
		t.Fatal(err)
	}
	return f, entity.AccountDataImport{AccountID: owner, Workspaces: map[int64]int64{1: wsID, 2: forkID, 3: 1003, 4: otherWS}}
}

func typed(workspace int64, at time.Time) entity.AccountWebhook {
	return entity.AccountWebhook{WorkspaceID: workspace, URL: "https://example.com/hook?token=hush", Description: "Releases", Events: []string{"task.created"}, CreatedAt: at}
}

func said(r addon.AccountDataResult) string {
	var counts []string
	for _, c := range r.Counts {
		counts = append(counts, fmt.Sprintf("%s: %d", c.Label, c.N))
	}
	return strings.Join(append(counts, r.Skipped...), "\n")
}

func TestExportAccountData(t *testing.T) {
	f, _ := moving(t)
	ctx := context.Background()
	at := f.clock.now()
	if err := f.repo.CreateWebhook(ctx, model.Webhook{ID: 1, WorkspaceID: wsID, UserID: owner, URL: "https://example.com", Events: `["*"]`, Secret: "s", CreatedAt: at}); err != nil {
		t.Fatal(err)
	}
	got, err := f.c.ExportAccountData(ctx, owner)
	if err != nil || len(got) != 1 || got[0].WorkspaceID != wsID || got[0].URL != "https://example.com" || !slices.Equal(got[0].Events, []string{"*"}) || !got[0].CreatedAt.Equal(at) {
		t.Errorf("exported %+v, %v", got, err)
	}

	// Those still under the former id of a workspace of the account's come
	// too, in the list's order, and nobody else's.
	for id, workspace := range map[int64]int64{2: 900, 3: 800, 4: 700} {
		if err := f.repo.CreateWebhook(ctx, model.Webhook{ID: id, WorkspaceID: workspace, UserID: owner, URL: fmt.Sprintf("https://example.com/%d", id), Events: `["*"]`, Secret: "s", CreatedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	f.host.set(func(h *host) {
		h.resets = []addon.WorkspaceIDReset{{OldID: 900, NewID: 901}, {OldID: 901, NewID: wsID}, {OldID: 800, NewID: 1003}, {OldID: 700, NewID: otherWS}}
	})
	got, err = f.c.ExportAccountData(ctx, owner)
	var read []string
	for _, w := range got {
		read = append(read, fmt.Sprint(w.WorkspaceID, " ", w.URL))
	}
	if want := []string{"1000 https://example.com", "1000 https://example.com/2", "1003 https://example.com/3"}; err != nil || !slices.Equal(read, want) {
		t.Errorf("exported %v, %v, want %v", read, err, want)
	}

	for _, method := range []string{"AccountWebhooks", "OwnWorkspaces", "ListWebhooks"} {
		f.repo.failOn(method, errDown)
		if _, err := f.c.ExportAccountData(ctx, owner); !errors.Is(err, errDown) {
			t.Errorf("%s failed: %v", method, err)
		}
		f.repo.failOn(method, nil)
	}
	f.host.set(func(h *host) { h.resetsErr = errDown })
	if _, err := f.c.ExportAccountData(ctx, owner); !errors.Is(err, errDown) {
		t.Errorf("no resets: %v", err)
	}
}

// A webhook comes in off, with a secret of its own, under the parent of a
// fork; the check says so and writes nothing, and neither calls anybody.
func TestImportAccountData(t *testing.T) {
	f, in := moving(t)
	ctx := context.Background()
	at := f.clock.now().Add(-time.Hour)
	late := typed(3, f.clock.now().Add(time.Hour))
	late.Description = ""
	in.Webhooks = []entity.AccountWebhook{typed(1, at), typed(2, at.Add(time.Minute)), late}
	want := `Webhooks, switched off until you give each receiver its new signing secret and switch it on (in "main", "lab"): 3`
	if r, err := f.c.CheckAccountData(ctx, f.repo, in); err != nil || said(r) != want {
		t.Errorf("the check says %s, %v", said(r), err)
	}
	const label, text = "Webhooks, which your supervisor can read", "https://example.com/hook?token=hush\nReleases"
	texts := []addon.DataText{{Label: label, Title: `"main"`, Text: text}, {Label: label, Title: `"main"`, Text: text}, {Label: label, Title: `"lab"`, Text: "https://example.com/hook?token=hush"}}
	if r, _ := f.c.CheckAccountData(ctx, f.repo, in); !slices.Equal(r.Texts, texts) {
		t.Errorf("agents would read %q", r.Texts)
	}
	if n, _ := f.repo.CountWebhooks(ctx, wsID); n != 0 {
		t.Errorf("the check wrote %d", n)
	}
	if r, err := f.c.ImportAccountData(ctx, f.repo, in); err != nil || said(r) != want {
		t.Errorf("came in as %s, %v", said(r), err)
	}
	rows, err := f.repo.ListWebhooks(ctx, wsID)
	if err != nil || len(rows) != 2 || rows[0].Secret == rows[1].Secret {
		t.Fatalf("stored %+v, %v", rows, err)
	}
	w := rows[0]
	if secret, err := f.c.open(w.Secret); err != nil || !strings.HasPrefix(secret, secretPrefix) {
		t.Errorf("the secret is %q, %v", secret, err)
	}
	if w.Enabled || w.DisabledReason != DisabledImported || w.UserID != owner || w.URL != "https://example.com/hook?token=hush" || w.Description != "Releases" ||
		w.Events != `["task.created"]` || !w.CreatedAt.Equal(at) || !w.UpdatedAt.Equal(f.clock.now()) {
		t.Errorf("stored as %+v", w)
	}
	if rows, _ := f.repo.ListWebhooks(ctx, 1003); len(rows) != 1 || !rows[0].CreatedAt.Equal(f.clock.now()) {
		t.Errorf("one made in the time to come: %+v", rows)
	}

	// Turned on by hand, its endpoint is checked, and it says no more why it
	// was off.
	f.c.client = &http.Client{Transport: echoTransport{}}
	if on, err := f.c.Update(ctx, owner, wsID, w.ID, entity.WebhookRequest{Enabled: ptr(true)}); err != nil || !on.Enabled || on.DisabledReason != "" {
		t.Errorf("turned on: %+v, %v", on, err)
	}
}

// The same file brings nothing again, whether it is known by the time of the
// last one or, for one made while that was exported, by what is here.
func TestImportAccountDataAgain(t *testing.T) {
	f, in := moving(t)
	ctx := context.Background()
	at := f.clock.now().Add(-time.Hour)
	// Two of a file made at once are two.
	in.Webhooks = []entity.AccountWebhook{typed(1, at), typed(1, at)}
	if r, err := f.c.ImportAccountData(ctx, f.repo, in); err != nil || r.Counts[0].N != 2 || r.Unchanged != 0 {
		t.Fatalf("came in as %+v, %v", r, err)
	}
	for name, cutoff := range map[string]time.Time{"by the last file": at, "by what is here": at.Add(-time.Minute)} {
		in.Cutoff = cutoff
		if r, err := f.c.ImportAccountData(ctx, f.repo, in); err != nil || said(r) != "" || r.Unchanged != 2 || r.Texts != nil {
			t.Errorf("%s: %+v, %v", name, r, err)
		}
	}
	in.Webhooks = append(in.Webhooks, typed(1, at.Add(time.Minute)))
	if r, err := f.c.ImportAccountData(ctx, f.repo, in); err != nil || len(r.Counts) != 1 || r.Counts[0].N != 1 || r.Unchanged != 2 {
		t.Errorf("a new one: %+v, %v", r, err)
	}
}

// What the file says is held to the rules for a typed webhook, and no sentence
// shows a URL.
func TestImportAccountDataLeavesOut(t *testing.T) {
	f, in := moving(t)
	at := f.clock.now().Add(-time.Hour)
	for i, change := range []func(*entity.AccountWebhook){
		func(w *entity.AccountWebhook) { w.URL = "https://localhost/hush" },
		func(w *entity.AccountWebhook) { w.URL = "https://127.0.0.1/hush" },
		func(w *entity.AccountWebhook) { w.URL = "http://10.0.0.7/hush" },
		func(w *entity.AccountWebhook) { w.URL, w.Description = "https://hush:hush@example.com", "" },
		func(w *entity.AccountWebhook) { w.URL = "https://example.com/\x00hush" },
		func(w *entity.AccountWebhook) { w.Description = strings.Repeat("d", maxDescription+1) },
		func(w *entity.AccountWebhook) { w.Description = "a\x00" },
		func(w *entity.AccountWebhook) { w.Events = []string{"hush.made"} },
		func(w *entity.AccountWebhook) { w.Events = nil },
		func(w *entity.AccountWebhook) { w.WorkspaceID = 4 },
		func(w *entity.AccountWebhook) { w.WorkspaceID = -1 },
	} {
		w := typed(1, at.Add(time.Duration(i)*time.Minute))
		change(&w)
		in.Webhooks = append(in.Webhooks, w)
	}
	r, err := f.c.ImportAccountData(context.Background(), f.repo, in)
	want := []string{
		`webhook 1 ("Releases") of the workspace "main" is left out: url must not point at localhost or a loopback address: that is the server's own machine`,
		`webhook 2 ("Releases") of the workspace "main" is left out: url must not point at localhost or a loopback address: that is the server's own machine`,
		`webhook 3 ("Releases") of the workspace "main" is left out: url must start with https://`,
		`webhook 4 of the workspace "main" is left out: url must not carry a user name or password; check the signature instead`,
		`webhook 5 ("Releases") of the workspace "main" is left out: url is not a valid URL`,
		`webhook 6 ("` + strings.Repeat("d", 80) + `") of the workspace "main" is left out: description is longer than 255 characters`,
		`webhook 7 ("a\x00") of the workspace "main" is left out: its description is not a text`,
		`webhook 8 ("Releases") of the workspace "main" is left out: this server does not have the events it is for`,
		`webhook 9 ("Releases") of the workspace "main" is left out: this server does not have the events it is for`,
		`2 webhooks are left out: the workspace did not come along`,
	}
	if err != nil || said(r) != strings.Join(want, "\n") || strings.Contains(said(r), "hush") || r.Texts != nil {
		t.Errorf("left out %v\n%s", err, said(r))
	}

	// Past the most a workspace has, the newest stay out.
	in.Webhooks = nil
	for i := range MaxPerWorkspace + 1 {
		in.Webhooks = append(in.Webhooks, typed(1, at.Add(time.Duration(i)*time.Minute)))
	}
	r, err = f.c.ImportAccountData(context.Background(), f.repo, in)
	if err != nil || r.Counts[0].N != MaxPerWorkspace || !slices.Equal(r.Skipped, []string{`webhook 11 ("Releases") of the workspace "main" is left out: a workspace has up to 10 webhooks`}) {
		t.Errorf("too many: %s, %v", said(r), err)
	}
}

func TestImportAccountDataFails(t *testing.T) {
	f, in := moving(t)
	in.Webhooks = []entity.AccountWebhook{typed(1, f.clock.now())}
	for _, method := range []string{"OwnWorkspaces", "ListWebhooks", "CreateWebhook"} {
		f.repo.failOn(method, errDown)
		if _, err := f.c.ImportAccountData(context.Background(), f.repo, in); !errors.Is(err, errDown) {
			t.Errorf("%s failed: %v", method, err)
		}
		f.repo.failOn(method, nil)
	}
	f.host.set(func(h *host) { h.sealErr = errDown })
	if _, err := f.c.ImportAccountData(context.Background(), f.repo, in); !errors.Is(err, errDown) {
		t.Errorf("no seal: %v", err)
	}
}
