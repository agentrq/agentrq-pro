// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package webhook

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/agentrq/agentrq-pro/internal/accountdata"
	"github.com/agentrq/agentrq-pro/internal/accountdata/accountdatatest"
	webhookctrl "github.com/agentrq/agentrq-pro/webhook/internal/controller"
	"github.com/agentrq/agentrq-pro/webhook/internal/entity"
	"github.com/agentrq/agentrq-pro/webhook/internal/model"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/addon/addontest"
	"github.com/agentrq/agentrq/backend/addon/servertest"
)

const (
	alice = int64(482467435371298817)
	bob   = int64(482467435371298818)
	erin  = int64(482467435371298820)
)

// endpoints answer every check with its challenge, and count the calls.
type endpoints struct{ calls atomic.Int64 }

func (e *endpoints) RoundTrip(q *http.Request) (*http.Response, error) {
	e.calls.Add(1)
	var in struct{ Data struct{ Challenge string } }
	err := json.NewDecoder(q.Body).Decode(&in)
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(in.Data.Challenge)), Request: q}, err
}

type served struct {
	*servertest.Server
	t    *testing.T
	sent *endpoints
}

func serve(t *testing.T, config string) *served {
	t.Helper()
	fakeCover(t)
	s := &served{t: t, sent: &endpoints{}}
	licensed := AddOn
	licensed.Build = func(h addon.Host) (addon.Parts, error) {
		h.LicenseEdition, h.LicenseKey, h.LicenseNames = "commercial", "good", []string{"agentrq.example"}
		h.HTTPClient = func(addon.HTTPOptions) *http.Client { return &http.Client{Transport: s.sent} }
		return AddOn.Build(h)
	}
	s.Server = servertest.Start(t, servertest.Options{
		AddOns:   []addon.AddOn{licensed, addontest.SignInAddOn(), addontest.AccountsAddOn()},
		Config:   map[string]string{block: "enabled: true\n" + config},
		Postgres: os.Getenv("AGENTRQ_TEST_POSTGRES_DSN") != "",
	})
	return s
}

// ok reads the answer of a request that has to succeed into out.
func (s *served) ok(user int64, method, path, body string, out any) {
	s.t.Helper()
	code, answer := s.Call(user, method, path, body)
	if code >= http.StatusMultipleChoices {
		s.t.Fatalf("%s %s %s answered %d %s", method, path, body, code, answer)
	}
	if err := json.Unmarshal([]byte(answer), out); err != nil {
		s.t.Fatalf("%s %s answered %s", method, path, answer)
	}
}

func (s *served) workspace(user int64, name string) string {
	s.t.Helper()
	var out struct{ Workspace struct{ ID string } }
	s.ok(user, http.MethodPost, "/workspaces", `{"workspace":{"name":"`+name+`"}}`, &out)
	return out.Workspace.ID
}

type shown struct {
	ID, URL, Description, DisabledReason, Secret string
	Events                                       []string
	Enabled                                      bool
}

func (s *served) add(user int64, workspace, body string) shown {
	s.t.Helper()
	var out struct{ Webhook shown }
	s.ok(user, http.MethodPost, "/workspaces/"+workspace+"/webhooks", body, &out)
	return out.Webhook
}

func (s *served) list(user int64, workspace string) []shown {
	s.t.Helper()
	var out struct{ Webhooks []shown }
	s.ok(user, http.MethodGet, "/workspaces/"+workspace+"/webhooks", "", &out)
	return out.Webhooks
}

func (s *served) stored() (n int64) {
	s.t.Helper()
	if err := s.DB().Model(&model.Webhook{}).Count(&n).Error; err != nil {
		s.t.Fatal(err)
	}
	return n
}

// An account's webhooks go to another, empty server, without a secret and off,
// and are turned on there by hand.
func TestServer_WebhooksMoveWithTheirAccount(t *testing.T) {
	old := serve(t, "allowPrivateNetworks: true\n")
	old.AddUser(alice, "Alice")
	old.AddUser(bob, "Bob")
	site, lab := old.workspace(alice, "site"), old.workspace(alice, "lab")
	made := old.add(alice, site, `{"url":"https://hooks.example.com/x?token=hush","description":"Releases","events":["task.created","pano.*"]}`)
	// A second one at once is past the endpoint checks an account has.
	if err := old.DB().Create(&model.Webhook{ID: 7, WorkspaceID: accountdata.ParseID(lab), UserID: alice, URL: "http://hooks.internal/hush", Events: `["*"]`, Secret: "sealed", CreatedAt: old.DB().NowFunc()}).Error; err != nil {
		t.Fatal(err)
	}
	old.add(bob, old.workspace(bob, "shop"), `{"url":"https://bobs.example.com","events":["*"]}`)

	status, file := accountdatatest.Export(old.Server, alice)
	section := accountdatatest.Section(file, "webhook")
	if status != http.StatusOK || !strings.Contains(section, `"https://hooks.example.com/x?token=hush"`) {
		t.Fatalf("exported %d %s", status, file)
	}
	var sealed []string
	if err := old.DB().Model(&model.Webhook{}).Pluck("secret", &sealed).Error; err != nil || len(sealed) != 3 {
		t.Fatalf("%v, %v", sealed, err)
	}
	for _, secret := range append(sealed, made.Secret, "whsec_", "bobs.example.com", accountdata.FormatID(alice)) {
		if strings.Contains(section, secret) {
			t.Errorf("the section holds %q: %s", secret, section)
		}
	}

	s := serve(t, "")
	s.AddUser(erin, "Alice, moved")
	const label = `Webhooks, switched off until you give each receiver its new signing secret and switch it on (in "site")`
	status, checked := accountdatatest.Upload(s.Server, erin, file, false)
	if status != http.StatusOK || checked.Counts()[label] != 1 || s.stored() != 0 ||
		!slices.Contains(checked.Import.Counts.Skipped, `webhook 1 of the workspace "lab" is left out: url must start with https://`) {
		t.Fatalf("the check answered %d %+v", status, checked)
	}
	done := accountdatatest.Import(s.Server, erin, file)
	if done.Import.Status != "done" || done.Counts()[label] != 1 || s.stored() != 1 || s.sent.calls.Load() != 0 {
		t.Fatalf("imported: %+v, %d calls", done, s.sent.calls.Load())
	}
	var came struct {
		Workspaces []struct{ ID, Name string }
	}
	s.ok(erin, http.MethodGet, "/workspaces", "", &came)
	at := slices.IndexFunc(came.Workspaces, func(w struct{ ID, Name string }) bool { return w.Name == "site" })
	if at < 0 {
		t.Fatalf("workspaces %+v", came)
	}
	here := came.Workspaces[at].ID
	hooks := s.list(erin, here)
	if len(hooks) != 1 || hooks[0].URL != made.URL || hooks[0].Description != "Releases" || !slices.Equal(hooks[0].Events, made.Events) || hooks[0].Enabled || hooks[0].DisabledReason != "imported" {
		t.Fatalf("came in as %+v", hooks)
	}
	path := "/workspaces/" + here + "/webhooks/" + hooks[0].ID
	var revealed, on struct{ Webhook shown }
	s.ok(erin, http.MethodPost, path+"/secret/reveal", "", &revealed)
	if secret := revealed.Webhook.Secret; !strings.HasPrefix(secret, "whsec_") || secret == made.Secret {
		t.Errorf("the secret here is %q", secret)
	}
	s.ok(erin, http.MethodPatch, path, `{"enabled":true}`, &on)
	if !on.Webhook.Enabled || on.Webhook.DisabledReason != "" || s.sent.calls.Load() != 1 {
		t.Errorf("turned on: %+v, %d calls", on.Webhook, s.sent.calls.Load())
	}

	// The same file again brings in nothing.
	if status, again := accountdatatest.Upload(s.Server, erin, file, true); status != http.StatusUnprocessableEntity || s.stored() != 1 {
		t.Errorf("again: %d %+v, %d stored", status, again, s.stored())
	}
}

// failing is a controller whose export cannot be read.
type failing struct{ webhookctrl.Controller }

func (failing) ExportAccountData(context.Context, int64) ([]entity.AccountWebhook, error) {
	return nil, io.ErrUnexpectedEOF
}

func TestAnExportThatFails(t *testing.T) {
	if data, err := accountData(failing{}).Export(t.Context(), alice); data != nil || !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("exported %s, %v", data, err)
	}
}

// A section changed by hand reaches no workspace but the account's own, and
// one that is none is refused.
func TestServer_AChangedSection(t *testing.T) {
	s := serve(t, "")
	s.AddUser(alice, "Alice")
	s.AddUser(bob, "Bob")
	s.AddUser(erin, "Erin")
	bobs := s.workspace(bob, "shop")
	s.add(alice, s.workspace(alice, "site"), `{"url":"https://hooks.example.com","events":["*"]}`)
	_, file := accountdatatest.Export(s.Server, alice)
	if status, a := accountdatatest.Upload(s.Server, erin, accountdatatest.WithSection(file, "webhook", `{"webhooks":7}`), false); status != http.StatusUnprocessableEntity {
		t.Errorf("no section: %d %+v", status, a)
	}
	stolen := accountdatatest.WithSection(file, "webhook", `{"webhooks":[{"workspaceId":"`+bobs+`","url":"https://evil.example.com","events":["*"],"createdAt":"2026-12-01T00:00:00Z"}]}`)
	if a := accountdatatest.Import(s.Server, erin, stolen); a.Import.Status != "done" || !slices.Contains(a.Import.Counts.Skipped, "1 webhook is left out: the workspace did not come along") || len(s.list(bob, bobs)) != 0 {
		t.Errorf("into Bob's workspace: %+v", a)
	}
}
