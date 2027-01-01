// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package webhook

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/internal/columns/columnstest"
	"github.com/agentrq/agentrq-pro/internal/logtest"
	webhookctrl "github.com/agentrq/agentrq-pro/webhook/internal/controller"
	"github.com/agentrq/agentrq-pro/webhook/internal/license"
	"github.com/agentrq/agentrq-pro/webhook/internal/model"
	"github.com/agentrq/agentrq-pro/webhook/internal/repository/slots"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/glebarez/sqlite"
	"github.com/gofiber/fiber/v3"
	"github.com/mustafaturan/fq"
	"gopkg.in/yaml.v3"
	"gorm.io/gorm"
	"slices"
)

// yamlConfig is a block read from YAML, or a failure.
type yamlConfig struct {
	yaml string
	err  error
}

func (c yamlConfig) Populate(block string, v any) error {
	if c.err != nil {
		return c.err
	}
	if block != "webhooks" {
		return errors.New("read the " + block + " block")
	}
	return yaml.Unmarshal([]byte(c.yaml), v)
}

func TestItRegisters(t *testing.T) {
	var got *addon.AddOn
	for _, a := range addon.Registered() {
		if a.Name == "webhook" {
			got = &a
		}
	}
	if got == nil {
		t.Fatal("the webhook add-on is not registered")
	}
	if got.Block != "webhooks" || got.License != "PolyForm Noncommercial License 1.0.0" || got.LicenseURL == "" || got.LicenseEmail != "license@agentrq.com" || got.LicenseSubject != "Commercial License for Webhooks Add-on" || len(got.Models) != 2 || got.Hooks.AccountDeleted == nil || got.Hooks.AccountEmptied == nil || got.Hooks.AccountIDReset == nil || got.Hooks.WorkspaceIDReset == nil {
		t.Errorf("registered as %+v", *got)
	}
	names := map[string]bool{}
	for _, a := range got.Telemetry {
		names[a.Name] = a.NotStored
	}
	if len(names) != 6 || names["create"] || !names["deliver_succeeded"] || !names["deliver_failed"] {
		t.Errorf("telemetry = %+v", got.Telemetry)
	}
	var def map[string]any
	// Off unless the environment says on, as Projects': the database wins
	// after the first start, so only an admin turns it on then.
	if err := yaml.Unmarshal(got.Defaults, &def); err != nil || def["enabled"] != "${AGENTRQ_WEBHOOKS_ENABLED:false}" {
		t.Errorf("defaults = %v, %v", def, err)
	}
}

// fakeLicense makes a key "good" a license for agentrq.example.com, and
// any other a refusal.
func fakeLicense(t *testing.T, until time.Time) {
	t.Helper()
	real := checkLicense
	t.Cleanup(func() { checkLicense = real })
	checkLicense = func(key string, _ time.Time) (license.License, error) {
		switch key {
		case "good":
		case "ended":
			return license.License{}, fmt.Errorf("license key: %w", license.ErrNotCurrent)
		default:
			return license.License{}, license.ErrNotThisAddOn
		}
		return license.License{Type: "commercial", ServerName: "agentrq.example.com", AddOns: []string{"webhook"}, ExpiresAt: until}, nil
	}
}

// A deleted or emptied account's webhooks go with their logs, though the
// add-on was never built; others' stay.
func TestAnAccountsWebhooksGoWithItsWork(t *testing.T) {
	for name, hook := range map[string]func(*gorm.DB, int64, time.Time) error{
		"deleted": AddOn.Hooks.AccountDeleted, "emptied": AddOn.Hooks.AccountEmptied,
	} {
		t.Run(name, func(t *testing.T) { testAccountsWebhooksGo(t, hook) })
	}
}

func testAccountsWebhooksGo(t *testing.T, hook func(*gorm.DB, int64, time.Time) error) {
	if hook == nil {
		t.Fatal("no hook")
	}
	db, err := columnstest.Open(sqlite.Open("file:"+filepath.Join(t.TempDir(), "w.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if sqlDB, err := db.DB(); err == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}
	if err := db.AutoMigrate(AddOn.Models...); err != nil {
		t.Fatal(err)
	}
	for _, row := range []any{
		&model.Webhook{ID: 1, WorkspaceID: 10, UserID: 1}, &model.Webhook{ID: 2, WorkspaceID: 11, UserID: 1}, &model.Webhook{ID: 3, WorkspaceID: 20, UserID: 2},
		&model.WebhookDelivery{ID: 1, WebhookID: 1}, &model.WebhookDelivery{ID: 2, WebhookID: 3},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	// Twice, as the server runs it again in the days after.
	for range 2 {
		if err := hook(db, 1, time.Now()); err != nil {
			t.Fatal(err)
		}
		var hooks, sent []int64
		db.Model(&model.Webhook{}).Pluck("id", &hooks)
		db.Model(&model.WebhookDelivery{}).Pluck("id", &sent)
		if !slices.Equal(hooks, []int64{3}) || !slices.Equal(sent, []int64{2}) {
			t.Errorf("left webhooks %v and deliveries %v, want 3 and 2", hooks, sent)
		}
	}
}

// An account's webhooks follow it to its new id, in the server's transaction,
// though the add-on was never built; others' stay. A start would move them
// too, so only this tells that the hook does.
func TestAnAccountsWebhooksFollowItsNewID(t *testing.T) {
	db, err := columnstest.Open(sqlite.Open("file:"+filepath.Join(t.TempDir(), "w.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if sqlDB, err := db.DB(); err == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}
	if err := db.AutoMigrate(AddOn.Models...); err != nil {
		t.Fatal(err)
	}
	for _, row := range []any{&model.Webhook{ID: 1, WorkspaceID: 10, UserID: 1}, &model.Webhook{ID: 2, WorkspaceID: 20, UserID: 2}} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Transaction(func(tx *gorm.DB) error { return AddOn.Hooks.AccountIDReset(tx, 1, 9) }); err != nil {
		t.Fatal(err)
	}
	var accounts []int64
	db.Model(&model.Webhook{}).Order("id").Pluck("user_id", &accounts)
	if !slices.Equal(accounts, []int64{9, 2}) {
		t.Errorf("accounts = %v, want 9 and 2", accounts)
	}
	var w model.Webhook
	if err := db.Where("user_id = 9").First(&w).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Transaction(func(tx *gorm.DB) error { return AddOn.Hooks.WorkspaceMoved(tx, w.WorkspaceID, 9, 4) }); err != nil {
		t.Fatal(err)
	}
	if err := db.First(&w, w.ID).Error; err != nil || w.UserID != 4 {
		t.Errorf("moved = account %d, %v", w.UserID, err)
	}
	if err := db.Transaction(func(tx *gorm.DB) error { return AddOn.Hooks.AccountMoved(tx, 4, 6) }); err != nil {
		t.Fatal(err)
	}
	if err := db.First(&w, w.ID).Error; err != nil || w.UserID != 6 {
		t.Errorf("moved with all = account %d, %v", w.UserID, err)
	}
	for id, want := range map[int64]bool{w.WorkspaceID: true, w.WorkspaceID + 1: false} {
		if used, err := usesWorkspace(db, id); err != nil || used != want {
			t.Errorf("workspace %d has a webhook: %v, %v", id, used, err)
		}
	}
}

func TestCheck(t *testing.T) {
	fakeLicense(t, time.Time{})
	for block, ok := range map[string]bool{
		"allowPrivateNetworks: true": true,
		"licenseKey: good":           true,
		"licenseKey: ended":          true,
		"licenseKey: '  '":           true,
		"licenseKey: forged":         false,
		"allowPrivateNetworks: [1]":  false,
	} {
		if err := check(yamlConfig{yaml: block}); (err == nil) != ok {
			t.Errorf("%q: err = %v", block, err)
		}
	}
}

// fakeCover covers a server only with the key "good" and the edition
// "commercial", and records what it was asked.
func fakeCover(t *testing.T) *[]string {
	t.Helper()
	real := cover
	t.Cleanup(func() { cover = real })
	var asked []string
	cover = func(edition, key string, names []string, _ time.Time) (license.License, error) {
		asked = append(asked, edition+" "+key+" "+strings.Join(names, "|"))
		if edition != "commercial" || key != "good" {
			return license.License{}, license.ErrEdition
		}
		return license.License{Type: "commercial", ServerName: names[0], AddOns: []string{"webhook"}}, nil
	}
	return &asked
}

func TestLicensed(t *testing.T) {
	asked := fakeCover(t)
	h := addon.Host{LicenseEdition: "commercial", LicenseKey: " good ", Origin: "https://agentrq.example.com:8443",
		LicenseNames: []string{"agentrq.example.com"}}
	if err := licensed(h, ""); err != nil {
		t.Errorf("the server's key: %v", err)
	}
	// Its own key first; when that does not cover, the server's.
	if err := licensed(h, "forged"); err != nil {
		t.Errorf("an own key that does not cover, and the server's that does: %v", err)
	}
	if want := "commercial good agentrq.example.com,commercial forged agentrq.example.com,commercial good agentrq.example.com"; strings.Join(*asked, ",") != want {
		t.Errorf("asked %q", *asked)
	}
	h.LicenseKey = ""
	err := licensed(h, "forged")
	if !errors.Is(err, addon.ErrNotLicensed) || !errors.Is(err, license.ErrEdition) || !strings.HasPrefix(err.Error(), "webhook: ") {
		t.Errorf("no key that covers = %v", err)
	}
	if err := licensed(h, " "); !errors.Is(err, addon.ErrNotLicensed) || !errors.Is(err, license.ErrNoKey) {
		t.Errorf("no key at all = %v", err)
	}
	h.LicenseKey = "good"
	real := cover
	for _, until := range []time.Time{now().Add(time.Hour), now().Add(-time.Hour)} { // ends later; ended, in its grace
		cover = func(string, string, []string, time.Time) (license.License, error) {
			return license.License{Type: "commercial", ServerName: "s", ExpiresAt: until}, nil
		}
		if err := licensed(h, ""); err != nil {
			t.Errorf("until %v: %v", until, err)
		}
	}
	cover = real
}

// TestLicensedInARegion: a key names one of the names the server's own
// license accepts, as core lists them in Host.LicenseNames: its web app's
// host always; in a region also its app and MCP hosts, the home region's
// with no region among them, and the domain, which covers every region.
// Any other name, a look-alike included, leaves the add-on off with one line
// saying why.
func TestLicensedInARegion(t *testing.T) {
	log := logtest.Of(t, "[webhook]")
	real := cover
	t.Cleanup(func() { cover = real })
	// The key is the name it gives the server; the real check compares it.
	cover = func(edition, key string, names []string, _ time.Time) (license.License, error) {
		if edition == "" {
			return license.License{}, license.ErrEdition
		}
		l := license.License{Type: "commercial", ServerName: key}
		return l, l.For(names...)
	}
	// Each Host carries what core fills in for that server: lowercase, each once. Domain and
	// Origins are set as core sets them too, so a check that read them
	// instead would be caught.
	eu := addon.Host{LicenseEdition: "commercial", Domain: "agentrq.com", Origin: "https://eu.app.agentrq.com",
		Origins:      []string{"https://eu.app.agentrq.com"},
		LicenseNames: []string{"eu.app.agentrq.com", "eu.mcp.agentrq.com", "agentrq.com"}}
	// No regions, at the app's host: only that host, never the domain.
	home := addon.Host{LicenseEdition: "commercial", Domain: "agentrq.com", Origin: "https://App.agentrq.com",
		Origins:      []string{"https://app.agentrq.com"},
		LicenseNames: []string{"app.agentrq.com"}}
	// No regions, at a host of the admin's own: only that host, never the
	// app's host under the domain.
	custom := addon.Host{LicenseEdition: "commercial", Domain: "example.com", Origin: "https://agentrq.example.com",
		Origins:      []string{"https://agentrq.example.com", "https://app.example.com"},
		LicenseNames: []string{"agentrq.example.com"}}
	// The home region at its own region's host, as a region whose app.baseUrl
	// is left as it comes is: it answers at the host with no region too.
	homeRegion := addon.Host{LicenseEdition: "commercial", Domain: "agentrq.com", Origin: "https://us.app.agentrq.com",
		Origins: []string{"https://us.app.agentrq.com", "https://app.agentrq.com"},
		LicenseNames: []string{"us.app.agentrq.com", "app.agentrq.com",
			"us.mcp.agentrq.com", "mcp.agentrq.com", "agentrq.com"}}
	local := addon.Host{LicenseEdition: "commercial", Origin: "http://localhost:8080", LicenseNames: []string{"localhost"}}
	for _, c := range []struct {
		name string
		h    addon.Host
		key  string
	}{
		{"the domain, in a region", eu, "agentrq.com"},
		{"the domain, in the home region at its own host", homeRegion, "AgentRQ.com"},
		{"this region's MCP host", eu, "eu.mcp.agentrq.com"},
		{"the home region's MCP host with no region", homeRegion, "mcp.agentrq.com"},
		{"a host of the admin's own", custom, "AGENTRQ.example.com"},
		{"this region's app host", eu, "eu.app.agentrq.com"},
		{"the app host of an existing key", home, "app.agentrq.com"},
		{"a local server's host", local, "localhost"},
		{"an existing key, in the home region at its own host", homeRegion, "app.agentrq.com"},
		{"the home region's own host", homeRegion, "US.app.agentrq.com"},
	} {
		c.h.LicenseKey = c.key
		if err := licensed(c.h, ""); err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
		logged := log.Next()
		if strings.Contains(logged, "another server") {
			t.Errorf("%s: logged %s", c.name, logged)
		}
		// The licensed line names the key this build verifies with.
		if !strings.Contains(logged, `"public_key":"`+license.PublicKey()+`"`) || !strings.Contains(logged, "[webhook] licensed") {
			t.Errorf("%s: no public key in %s", c.name, logged)
		}
	}
	for _, c := range []struct {
		name string
		h    addon.Host
		key  string
	}{
		{"another domain", eu, "agentrq.example.com"},
		{"the domain, with no regions", home, "agentrq.com"},
		{"the domain, with no regions at a host of the admin's own", custom, "example.com"},
		{"the app's host, with no regions at a host of the admin's own", custom, "app.example.com"},
		{"the MCP host, with no regions", home, "mcp.agentrq.com"},
		{"the home region's MCP host, in another region", eu, "mcp.agentrq.com"},
		{"another region's host", eu, "us.app.agentrq.com"},
		{"the home host, in another region", eu, "app.agentrq.com"},
		{"a domain, on a local server", local, "agentrq.com"},
		{"another region's host, in the home region", homeRegion, "eu.app.agentrq.com"},
		{"a look-alike domain", eu, "evilagentrq.com"},
		{"the domain inside another", eu, "agentrq.com.evil.com"},
		{"a domain the real one starts with", eu, "agentrq.co"},
		{"the domain with a trailing dot", eu, "agentrq.com."},
		{"the host with a port", eu, "eu.app.agentrq.com:443"},
		{"a host under this region's", eu, "x.eu.app.agentrq.com"},
	} {
		c.h.LicenseKey = c.key
		err := licensed(c.h, "")
		if !errors.Is(err, addon.ErrNotLicensed) || !errors.Is(err, license.ErrNotThisServer) {
			t.Errorf("%s: err = %v", c.name, err)
		}
		lines := strings.Split(log.Next(), "\n")
		if len(lines) != 1 || !strings.Contains(lines[0], `"level":"warn"`) || !strings.Contains(lines[0], "[webhook] off: the license key names another server") ||
			!strings.Contains(lines[0], `it names \"`+c.key+`\"`) {
			t.Errorf("%s: logged %q", c.name, lines)
		}
	}
	// Two keys for other servers: still one line, naming both.
	eu.LicenseKey = "agentrq.example.com"
	if err := licensed(eu, "us.app.agentrq.com"); !errors.Is(err, license.ErrNotThisServer) {
		t.Errorf("two keys for other servers: %v", err)
	}
	if lines := strings.Split(log.Next(), "\n"); len(lines) != 1 || !strings.Contains(lines[0], "agentrq.example.com") || !strings.Contains(lines[0], "us.app.agentrq.com") ||
		!strings.Contains(lines[0], `"accepted":["eu.app.agentrq.com","eu.mcp.agentrq.com","agentrq.com"]`) {
		t.Errorf("two keys for other servers: logged %q", lines)
	}
	// A key that is not this server's own reason to refuse logs nothing here.
	eu.LicenseEdition = ""
	err := licensed(eu, "")
	if logged := log.Next(); !errors.Is(err, license.ErrEdition) || logged != "" {
		t.Errorf("no edition: %v, logged %q", err, logged)
	}
}

func TestBuildNeedsALicense(t *testing.T) {
	fakeCover(t)
	h := host(t, yamlConfig{yaml: "enabled: true"})
	h.LicenseEdition = "agplv3"
	if _, err := build(h); !errors.Is(err, addon.ErrNotLicensed) {
		t.Fatalf("built without a license: %v", err)
	}
	// Nothing is made on disk for an add-on that stays off.
	if _, err := os.Stat(filepath.Join(h.DataDir, "queue")); !os.IsNotExist(err) {
		t.Errorf("queue folder: %v", err)
	}
}

// host is a licensed server's, with its license faked.
func host(t *testing.T, c addon.Config) addon.Host {
	fakeCover(t)
	return addon.Host{
		LicenseEdition: "commercial", LicenseKey: "good", Origin: "https://agentrq.example.com", LicenseNames: []string{"agentrq.example.com"},
		Config:          c,
		DataDir:         t.TempDir(),
		AccountID:       func(fiber.Ctx) string { return "" },
		HTTPClient:      func(addon.HTTPOptions) *http.Client { return http.DefaultClient },
		AccountIDResets: func(context.Context, time.Time) ([]addon.AccountIDReset, error) { return nil, nil },
	}
}

func TestBuild(t *testing.T) {
	h := host(t, yamlConfig{yaml: "enabled: true\nallowPrivateNetworks: true"})
	parts, err := build(h)
	if err != nil {
		t.Fatal(err)
	}
	if parts.Routes == nil || parts.Start == nil || parts.Stop == nil {
		t.Fatalf("parts = %+v", parts)
	}
	// The webhook tool is the supervisor's alone.
	if len(parts.WorkspaceTools) != 0 || len(parts.SupervisorTools) != 1 || parts.SupervisorTools[0].Name != "webhook" ||
		parts.SupervisorInstructions == "" {
		t.Errorf("tools = %+v, %+v, %q", parts.WorkspaceTools, parts.SupervisorTools, parts.SupervisorInstructions)
	}
	for _, dir := range []string{"queue", "held"} {
		if fi, err := os.Stat(filepath.Join(h.DataDir, dir)); err != nil || !fi.IsDir() || fi.Mode().Perm() != 0o700 {
			t.Errorf("%s folder = %v, %v", dir, fi, err)
		}
	}
	if err := parts.Stop(context.Background()); err != nil {
		t.Errorf("stop = %v", err)
	}
}

func TestBuildFails(t *testing.T) {
	if _, err := build(host(t, yamlConfig{err: errors.New("unreadable")})); err == nil {
		t.Error("an unreadable block built")
	}

	h := host(t, yamlConfig{})
	if err := os.WriteFile(filepath.Join(h.DataDir, "queue"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := build(h); err == nil {
		t.Error("built with no folder for the queue")
	}

	h = host(t, yamlConfig{})
	if err := os.WriteFile(filepath.Join(h.DataDir, "held"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := build(h); err == nil {
		t.Error("built with no folder for held deliveries")
	}

	h = host(t, yamlConfig{})
	h.DataDir = filepath.Join(h.DataDir, "file")
	if err := os.WriteFile(h.DataDir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := build(h); err == nil {
		t.Error("built with no place in the folder")
	}

	open := openQueue
	t.Cleanup(func() { openQueue = open })
	openQueue = func(string) (fq.FileQueue, error) { return nil, errors.New("no queue") }
	if _, err := build(host(t, yamlConfig{})); err == nil || err.Error() != "webhook queue: no queue" {
		t.Errorf("with the queue failing = %v", err)
	}
}

// waiter is a controller whose work ends when done is closed.
type waiter struct {
	webhookctrl.Controller
	done   chan struct{}
	handed *int
}

func (w waiter) Wait() { <-w.done }

func (w waiter) HandOver(context.Context) { *w.handed++ }

// closer is a queue that records its Close.
type closer struct {
	fq.FileQueue
	closed bool
}

func (c *closer) Close(context.Context) { c.closed = true }

func TestStopKeepsToItsDeadline(t *testing.T) {
	w := waiter{done: make(chan struct{}), handed: new(int)}
	q := &closer{}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := stop(ctx, w, q); !errors.Is(err, context.DeadlineExceeded) || !q.closed {
		t.Errorf("stop = %v, closed %v", err, q.closed)
	}
	if *w.handed != 0 {
		t.Error("handed over while a delivery may still be on its way")
	}
	close(w.done)
	q = &closer{}
	if err := stop(context.Background(), w, q); err != nil || !q.closed || *w.handed != 1 {
		t.Errorf("stop = %v, closed %v, handed over %d times", err, q.closed, *w.handed)
	}
}

// Two servers built on one folder have a place each, and a stopped one's is
// free for the next.
func TestBuildGivesEachServerAPlaceOfItsOwn(t *testing.T) {
	h := host(t, yamlConfig{yaml: "enabled: true"})
	first, err := build(h)
	if err != nil {
		t.Fatal(err)
	}
	second, err := build(h)
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"queue", "held"} {
		if _, err := os.Stat(filepath.Join(h.DataDir, "server-2", dir)); err != nil {
			t.Errorf("the second server's %s: %v", dir, err)
		}
	}
	for _, parts := range []addon.Parts{first, second} {
		if err := parts.Stop(context.Background()); err != nil {
			t.Errorf("stop = %v", err)
		}
	}
	// What a build that fails took is free again.
	open := openQueue
	t.Cleanup(func() { openQueue = open })
	openQueue = func(string) (fq.FileQueue, error) { return nil, errors.New("no queue") }
	if _, err := build(h); err == nil {
		t.Fatal("built without a queue")
	}
	openQueue = open
	s, err := slots.Take(h.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Release()
	if s.Dir() != h.DataDir {
		t.Errorf("the first place is still taken: %s", s.Dir())
	}
}

// The config page is told of the server's license what the start finds of it,
// for a server with no other key; and it asks often, so nothing is logged.
func TestTheServersLicenseIsJudgedAsAtTheStart(t *testing.T) {
	log := logtest.Of(t, "[webhook]")
	fakeCover(t)
	if AddOn.LicenseField != "licenseKey" {
		t.Errorf("its own key is in %q", AddOn.LicenseField)
	}
	for _, c := range []struct {
		name, edition, key, server string
		want                       bool
	}{
		{"a key that covers it", "commercial", "good", "agentrq.example", true},
		{"one for other add-ons", "commercial", "others", "agentrq.example", false},
		{"no key", "commercial", "", "agentrq.example", false},
		{"no licensed edition", "agplv3", "good", "agentrq.example", false},
	} {
		h := addon.Host{}
		h.LicenseEdition, h.LicenseKey, h.LicenseNames = c.edition, c.key, []string{c.server}
		log.Next()
		if got := AddOn.LicensedBy(c.edition, c.key, h.LicenseNames); got != c.want || log.Next() != "" {
			t.Errorf("%s: %t, or it logged", c.name, got)
		}
		if err := licensed(h, ""); (err == nil) != c.want {
			t.Errorf("%s: at the start: %v", c.name, err)
		}
	}
}
