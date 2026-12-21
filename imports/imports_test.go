// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package imports

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/imports/internal/license"
	"github.com/agentrq/agentrq-pro/imports/internal/model"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/glebarez/sqlite"
	"github.com/gofiber/fiber/v3"
	"github.com/mustafaturan/monoflake"
	"github.com/rs/zerolog"
	zlog "github.com/rs/zerolog/log"
	"gopkg.in/yaml.v3"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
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
	if block != "imports" {
		return errors.New("read the " + block + " block")
	}
	return yaml.Unmarshal([]byte(c.yaml), v)
}

func TestItRegisters(t *testing.T) {
	var got *addon.AddOn
	for _, a := range addon.Registered() {
		if a.Name == "imports" {
			got = &a
		}
	}
	if got == nil {
		t.Fatal("the imports add-on is not registered")
	}
	if got.Block != "imports" || got.License != "PolyForm Noncommercial License 1.0.0" || got.LicenseURL == "" || got.LicenseEmail != "hi@agentrq.com" ||
		got.LicenseSubject != "Commercial License for Imports Add-on" || len(got.Models) != 1 || got.Check == nil {
		t.Errorf("registered as %+v", *got)
	}
	var names []string
	for _, a := range got.Telemetry {
		if a.NotStored {
			t.Errorf("%s is not stored", a.Name)
		}
		names = append(names, a.Name)
	}
	if strings.Join(names, ",") != "queued,imported,refused,failed" {
		t.Errorf("telemetry = %v", names)
	}
	var def map[string]any
	// Off unless the environment says on, as the other add-ons': the
	// database wins after the first start, so only an admin turns it on then.
	if err := yaml.Unmarshal(got.Defaults, &def); err != nil || def["enabled"] != "${AGENTRQ_IMPORTS_ENABLED:false}" ||
		def["licenseKey"] != "${AGENTRQ_ADDONS_IMPORTS_LICENSE_KEY:}" || def["maxImportsPerDay"] != "${AGENTRQ_IMPORTS_MAX_IMPORTS_PER_DAY:2}" || len(def) != 3 {
		t.Errorf("defaults = %v, %v", def, err)
	}
}

// fakeLicense makes a key "good" a license for agentrq.example.com, and
// any other a refusal.
func fakeLicense(t *testing.T) {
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
		return license.License{Type: "commercial", ServerName: "agentrq.example.com", AddOns: []string{"imports"}}, nil
	}
}

func TestCheck(t *testing.T) {
	fakeLicense(t)
	for block, ok := range map[string]bool{
		"maxImportsPerDay: 0":  true,
		"maxImportsPerDay: 5":  true,
		"maxImportsPerDay: -1": false,
		"maxImportsPerDay: x":  false,
		"licenseKey: good":     true,
		"licenseKey: ended":    true,
		"licenseKey: '  '":     true,
		"licenseKey: forged":   false,
	} {
		if err := check(yamlConfig{yaml: block}); (err == nil) != ok {
			t.Errorf("%q: err = %v", block, err)
		}
	}
	if err := check(yamlConfig{yaml: "maxImportsPerDay: -1"}); err == nil || err.Error() != "imports.maxImportsPerDay: -1 is negative" {
		t.Errorf("a negative cap = %v", err)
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
		return license.License{Type: "commercial", ServerName: names[0], AddOns: []string{"imports"}}, nil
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
	if !errors.Is(err, addon.ErrNotLicensed) || !errors.Is(err, license.ErrEdition) || !strings.HasPrefix(err.Error(), "imports: ") {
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

// logs are what zlog writes until the test ends.
func logs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	real := zlog.Logger
	zlog.Logger = zerolog.New(&buf)
	t.Cleanup(func() { zlog.Logger = real })
	return &buf
}

// TestLicensedInARegion: a key names one of the names the server's own
// license accepts, as core lists them in Host.LicenseNames: its web app's
// host always; in a region also its app and MCP hosts, the home region's
// with no region among them, and the domain, which covers every region.
// Any other name, a look-alike included, leaves the add-on off with one line
// saying why.
func TestLicensedInARegion(t *testing.T) {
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
		buf := logs(t)
		c.h.LicenseKey = c.key
		if err := licensed(c.h, ""); err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
		if strings.Contains(buf.String(), "another server") {
			t.Errorf("%s: logged %s", c.name, buf)
		}
		// The licensed line names the key this build verifies with.
		if !strings.Contains(buf.String(), `"public_key":"`+license.PublicKey()+`"`) || !strings.Contains(buf.String(), "[imports] licensed") {
			t.Errorf("%s: no public key in %s", c.name, buf)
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
		buf := logs(t)
		c.h.LicenseKey = c.key
		err := licensed(c.h, "")
		if !errors.Is(err, addon.ErrNotLicensed) || !errors.Is(err, license.ErrNotThisServer) {
			t.Errorf("%s: err = %v", c.name, err)
		}
		lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
		if len(lines) != 1 || !strings.Contains(lines[0], `"level":"warn"`) || !strings.Contains(lines[0], "[imports] off: the license key names another server") ||
			!strings.Contains(lines[0], `it names \"`+c.key+`\"`) {
			t.Errorf("%s: logged %q", c.name, lines)
		}
	}
	// Two keys for other servers: still one line, naming both.
	buf := logs(t)
	eu.LicenseKey = "agentrq.example.com"
	if err := licensed(eu, "us.app.agentrq.com"); !errors.Is(err, license.ErrNotThisServer) {
		t.Errorf("two keys for other servers: %v", err)
	}
	if lines := strings.Split(strings.TrimSpace(buf.String()), "\n"); len(lines) != 1 || !strings.Contains(lines[0], "agentrq.example.com") || !strings.Contains(lines[0], "us.app.agentrq.com") ||
		!strings.Contains(lines[0], `"accepted":["eu.app.agentrq.com","eu.mcp.agentrq.com","agentrq.com"]`) {
		t.Errorf("two keys for other servers: logged %q", lines)
	}
	// A key that is not this server's own reason to refuse logs nothing here.
	buf = logs(t)
	eu.LicenseEdition = ""
	if err := licensed(eu, ""); !errors.Is(err, license.ErrEdition) || buf.Len() != 0 {
		t.Errorf("no edition: %v, logged %q", err, buf)
	}
}

func TestBuildNeedsALicense(t *testing.T) {
	h := host(t, yamlConfig{yaml: "enabled: true"})
	h.LicenseEdition = "agplv3"
	if _, err := build(h); !errors.Is(err, addon.ErrNotLicensed) {
		t.Fatalf("built without a license: %v", err)
	}
}

func TestBuildFails(t *testing.T) {
	if _, err := build(host(t, yamlConfig{err: errors.New("unreadable")})); err == nil {
		t.Error("an unreadable block built")
	}
	if _, err := build(host(t, yamlConfig{yaml: "maxImportsPerDay: -2"})); err == nil {
		t.Error("a negative cap built")
	}
}

// host is a licensed server's, with its license faked, on an SQLite
// database with the add-on's table, whose check and import take any file
// and count it.
func host(t *testing.T, c addon.Config) addon.Host {
	t.Helper()
	fakeCover(t)
	db, err := gorm.Open(sqlite.Open("file::memory:"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(AddOn.Models...); err != nil {
		t.Fatal(err)
	}
	ids := int64(100)
	counted := func([]byte) (addon.AccountImport, error) {
		return addon.AccountImport{Workspaces: 1, Tasks: 1}, nil
	}
	return addon.Host{
		LicenseEdition: "commercial", LicenseKey: "good", Origin: "https://agentrq.example.com", LicenseNames: []string{"agentrq.example.com"},
		Config: c,
		DB:     func(context.Context) *gorm.DB { return db },
		NextID: func() int64 { ids++; return ids },
		UserID: func(c fiber.Ctx) string { return monoflake.ID(7).String() },
		CheckAccountImport: func(_ context.Context, _ int64, f []byte) (addon.AccountImport, error) {
			return counted(f)
		},
		ImportAccount: func(_ context.Context, _ int64, _ string, f []byte) (addon.AccountImport, error) {
			return counted(f)
		},
		Email: func(context.Context, int64, string, string) error { return nil },
		Count: func(context.Context, addon.Count) {},
	}
}

// What it builds takes an upload on its route and imports it in the
// background, until stopped.
func TestBuild(t *testing.T) {
	h := host(t, yamlConfig{yaml: "enabled: true\nmaxImportsPerDay: 1"})
	parts, err := build(h)
	if err != nil {
		t.Fatal(err)
	}
	if parts.Routes == nil || parts.Start == nil || parts.Stop == nil || len(parts.WorkspaceTools) != 0 || len(parts.SupervisorTools) != 0 {
		t.Fatalf("parts = %+v", parts)
	}
	if err := parts.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	app := fiber.New()
	parts.Routes(app.Group("/api/v1"))

	var file bytes.Buffer
	zw := gzip.NewWriter(&file)
	_, _ = zw.Write([]byte(`{"version":1}`))
	_ = zw.Close()
	post := func(body []byte) (int, string) {
		resp, err := app.Test(httptest.NewRequest(http.MethodPost, "/api/v1/account/import?confirm=true", bytes.NewReader(body)))
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	if status, body := post(file.Bytes()); status != http.StatusAccepted || !strings.Contains(body, `"status":"queued"`) {
		t.Fatalf("upload = %d %s", status, body)
	}
	if status, body := post([]byte(`{"version":1}`)); status != http.StatusUnprocessableEntity || !strings.Contains(body, "Upload the .json.gz file") {
		t.Errorf("plain JSON = %d %s", status, body)
	}
	db := h.DB(context.Background())
	deadline := time.Now().Add(5 * time.Second)
	for {
		var j model.Job
		if err := db.Take(&j).Error; err != nil {
			t.Fatal(err)
		}
		if j.Status == model.JobDone {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("job = %+v", j)
		}
		time.Sleep(5 * time.Millisecond)
	}
	// The cap of one a day is reached.
	if status, _ := post(file.Bytes()); status != http.StatusTooManyRequests {
		t.Errorf("past the cap = %d", status)
	}
	if err := parts.Stop(context.Background()); err != nil {
		t.Errorf("stop = %v", err)
	}
}

func TestKeysForTriesItsOwnThenTheServers(t *testing.T) {
	for _, c := range []struct{ own, server, want string }{
		{"", " server ", "server"},
		{" mine ", "server", "mine,server"},
		{"same", " same ", "same"},
		{" ", "", ""},
	} {
		if got := strings.Join(keysFor(c.own, c.server), ","); got != c.want {
			t.Errorf("keysFor(%q, %q) = %q, want %q", c.own, c.server, got, c.want)
		}
	}
}
