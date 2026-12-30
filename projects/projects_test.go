// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projects

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/gofiber/fiber/v3"
	"github.com/mustafaturan/monoflake"
	"gopkg.in/yaml.v3"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/agentrq/agentrq-pro/internal/columns/columnstest"
	"github.com/agentrq/agentrq-pro/internal/logtest"
	"github.com/agentrq/agentrq-pro/internal/people/peopletest"
	"github.com/agentrq/agentrq-pro/projects/internal/coremodel"
	"github.com/agentrq/agentrq-pro/projects/internal/license"
	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq-pro/projects/internal/projectrepo"
	"github.com/agentrq/agentrq-pro/projects/internal/projectview"
	"github.com/agentrq/agentrq-pro/projects/internal/ratelimit"
	"github.com/agentrq/agentrq-pro/teams"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq-pro/teams/teamtest"
	"github.com/agentrq/agentrq/backend/addon"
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
	if block != "projects" {
		return errors.New("read the " + block + " block")
	}
	return yaml.Unmarshal([]byte(c.yaml), v)
}

// TestMain builds the add-on as a start that built Teams does, unless a
// test says otherwise.
func TestMain(m *testing.M) {
	teamsBuilt = func() bool { return true }
	os.Exit(m.Run())
}

func TestItRegisters(t *testing.T) {
	var got *addon.AddOn
	for _, a := range addon.Registered() {
		if a.Name == "projects" {
			got = &a
		}
	}
	if got == nil {
		t.Fatal("the projects add-on is not registered")
	}
	if got.Block != "projects" || got.License != "PolyForm Noncommercial License 1.0.0" || got.LicenseURL == "" || got.LicenseEmail != "license@agentrq.com" ||
		got.LicenseSubject != "Commercial License for Projects Add-on" || len(got.Models) != 13 || len(got.Telemetry) == 0 ||
		got.Hooks.TaskChanged == nil || got.Hooks.PanoDocDeleted == nil || got.Hooks.AccountIDReset == nil || got.Hooks.AccountDeleted == nil {
		t.Errorf("registered as %+v", *got)
	}
	if !strings.Contains(string(got.Defaults), "enabled: ${AGENTRQ_PROJECTS_ENABLED:false}") ||
		!strings.Contains(string(got.Defaults), "licenseKey: ${AGENTRQ_ADDONS_PROJECTS_LICENSE_KEY:}") {
		t.Errorf("defaults = %s", got.Defaults)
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
		return license.License{Type: "commercial", ServerName: "agentrq.example.com", AddOns: []string{"projects"}, ExpiresAt: until}, nil
	}
}

func TestCheck(t *testing.T) {
	fakeLicense(t, time.Time{})
	for block, ok := range map[string]bool{
		"maxPerTeam: 3":      true,
		"licenseKey: good":   true,
		"licenseKey: ended":  true,
		"licenseKey: '  '":   true,
		"licenseKey: forged": false,
		"maxPerTeam: -1":     false,
		"maxPerTeam: [1]":    false,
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
		return license.License{Type: "commercial", ServerName: names[0], AddOns: []string{"projects"}}, nil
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
	if !errors.Is(err, addon.ErrNotLicensed) || !errors.Is(err, license.ErrEdition) || !strings.HasPrefix(err.Error(), "projects: ") {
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
	log := logtest.Of(t, "[projects]")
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
		if !strings.Contains(logged, `"public_key":"`+license.PublicKey()+`"`) || !strings.Contains(logged, "[projects] licensed") {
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
		if len(lines) != 1 || !strings.Contains(lines[0], `"level":"warn"`) || !strings.Contains(lines[0], "[projects] off: the license key names another server") ||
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
	h, _ := host(t, openDB(t))
	h.LicenseEdition = ""
	if _, err := build(h); !errors.Is(err, addon.ErrNotLicensed) {
		t.Fatalf("built without a license: %v", err)
	}
}

// In a start that did not build Teams, Build stands down before it reads
// anything, as an add-on whose dependency is off, and the server starts
// without it; Check, which runs at every start, still passes the block.
func TestBuildStandsDownWithoutTeams(t *testing.T) {
	t.Cleanup(func() { teamsBuilt = func() bool { return true } })
	teamsBuilt = teams.Built
	if teams.Built() {
		t.Fatal("Teams is built in a test that never built it")
	}
	_, err := build(addon.Host{})
	if !errors.Is(err, addon.ErrDependencyOff) || errors.Is(err, addon.ErrNotLicensed) || !strings.HasPrefix(err.Error(), "projects: ") ||
		!strings.Contains(err.Error(), "Teams") {
		t.Errorf("built without Teams: %v", err)
	}
	if err := check(yamlConfig{yaml: "enabled: true"}); err != nil {
		t.Errorf("Check refused a block while Teams is off: %v", err)
	}
}

func TestBuildRefusesABadBlock(t *testing.T) {
	if _, err := build(addon.Host{Config: yamlConfig{yaml: "maxPerTeam: -1"}}); err == nil {
		t.Error("a negative cap was built")
	}
}

// openDB is a SQLite database with AgentRQ's schema and the add-on's
// tables. Alice (1) is in team 10, whose key is ENG, with project 20;
// project 21 is archived; Dave (3) is in no team.
func openDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := columnstest.Open(sqlite.Open("file:"+filepath.Join(t.TempDir(), "p.db")+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)"),
		&gorm.Config{TranslateError: true, Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	if err := teamtest.Migrate(db); err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(AddOn.Models...); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, row := range []any{
		&teammodel.Team{ID: 10, Name: "core", Version: 1},
		&teammodel.TeamMember{ID: 1, TeamID: 10, UserID: 1},
		&projectmodel.TeamKey{TeamID: 10, IssueKey: "ENG"},
		&projectmodel.Project{ID: 20, TeamID: 10, Name: "Launch", NameKey: "launch", Status: projectmodel.ProjectStatusOngoing, CreatedAt: now, UpdatedAt: now, Version: 1},
		&projectmodel.Project{ID: 21, TeamID: 10, Name: "Old", NameKey: "old", Status: projectmodel.ProjectStatusArchived, CreatedAt: now, UpdatedAt: now, Version: 1},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	return db
}

// host is a licensed server's host over db, its license faked, with the
// live stream recorded.
func host(t *testing.T, db *gorm.DB) (addon.Host, *[]addon.LiveEvent) {
	fakeCover(t)
	var next atomic.Int64
	next.Store(5000)
	var live []addon.LiveEvent
	return addon.Host{
		Config:            yamlConfig{yaml: "enabled: true\nmaxCreatesPerMinute: 5"},
		LicenseEdition:    "commercial",
		LicenseKey:        "good",
		DB:                func(ctx context.Context) *gorm.DB { return db.WithContext(ctx) },
		NextID:            func() int64 { return next.Add(1) },
		AccountIDResets:   func(context.Context, time.Time) ([]addon.AccountIDReset, error) { return nil, nil },
		WorkspaceIDResets: func(context.Context, time.Time) ([]addon.WorkspaceIDReset, error) { return nil, nil },
		Origin:            "https://agentrq.example.com",
		LicenseNames:      []string{"agentrq.example.com"},
		// The two ids differ, so that a route that asks for the wrong one finds nothing.
		PersonID:     func(fiber.Ctx) string { return "person" },
		AccountID:    func(c fiber.Ctx) string { return c.Get("X-Test-User") },
		Request:      func(c fiber.Ctx) (context.Context, context.CancelFunc) { return context.WithCancel(c.Context()) },
		Users:        peopletest.Users(addon.User{ID: 1, Name: "Alice"}, addon.User{ID: 3, Name: "Dave"}),
		Caller:       func(context.Context) addon.Caller { return addon.Caller{Origin: "api"} },
		Count:        func(context.Context, addon.Count) {},
		Live:         func(_ int64, e addon.LiveEvent) { live = append(live, e) },
		Listening:    func(int64) bool { return true },
		AnyListening: func() bool { return true },
		Events: func(ctx context.Context) (<-chan addon.Event, error) {
			ch := make(chan addon.Event)
			go func() { <-ctx.Done(); close(ch) }()
			return ch, nil
		},
		CreateTask: func(context.Context, addon.NewTask, func(*gorm.DB, addon.Task) error) (addon.Task, error) {
			return addon.Task{}, errors.New("not here")
		},
	}, &live
}

// A deleted account leaves its projects to the team, no longer their lead,
// and the last member's take the team's projects along, with neither add-on
// built.
func TestADeletedAccountsProjectsAreItsTeams(t *testing.T) {
	db := openDB(t)
	if err := db.Create(&teammodel.TeamMember{ID: 2, TeamID: 10, UserID: 3}).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, row := range []any{
		&projectmodel.Issue{ID: 40, TeamID: 10, ProjectID: 20, Number: 1, Title: "Ship", Status: projectmodel.IssueStatusNotStarted, AssigneeUserID: 3, CreatorUserID: 3, CreatedAt: now, UpdatedAt: now, Version: 1},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Model(&projectmodel.Project{}).Where("id = 20").Update("lead_user_id", 3).Error; err != nil {
		t.Fatal(err)
	}
	remove := func(userID int64) {
		t.Helper()
		if err := db.Transaction(func(tx *gorm.DB) error { return teams.AddOn.Hooks.AccountDeleted(tx, userID, now) }); err != nil {
			t.Fatal(err)
		}
	}
	count := func(m any) (n int64) { db.Model(m).Count(&n); return n }

	remove(3)
	var p projectmodel.Project
	var i projectmodel.Issue
	if err := errors.Join(db.First(&p, 20).Error, db.First(&i, 40).Error); err != nil {
		t.Fatal(err)
	}
	if p.LeadUserID != 0 || i.AssigneeUserID != 0 || count(&projectmodel.Project{}) != 2 {
		t.Errorf("Dave gone, the project's lead is %d, the issue's assignee %d, and %d projects are left", p.LeadUserID, i.AssigneeUserID, count(&projectmodel.Project{}))
	}

	remove(1)
	if n := count(&projectmodel.Project{}) + count(&projectmodel.Issue{}) + count(&projectmodel.IssueActivity{}) + count(&projectmodel.TeamKey{}) + count(&teammodel.Team{}); n != 0 {
		t.Errorf("the last member gone, %d rows of the team are left", n)
	}
}

func TestBuild(t *testing.T) {
	fakeLicense(t, time.Time{})
	db := openDB(t)
	h, live := host(t, db)
	parts, err := build(h)
	if err != nil {
		t.Fatal(err)
	}
	if parts.Routes == nil || parts.Start == nil || parts.Stop == nil || parts.Messages == nil || parts.Triggers == nil ||
		len(parts.WorkspaceTools) != 2 || len(parts.SupervisorTools) != 2 || parts.SupervisorInstructions == "" || parts.WorkspaceGet.Text == nil {
		t.Fatalf("parts = %+v", parts)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := parts.Start(ctx); err != nil {
		t.Fatal(err)
	}

	// Built, the hooks tell the team's open pages of what they changed.
	if err := projectrepo.TeamHooks(hookSlot).MemberLeaving(db.WithContext(ctx), 10, 3, 3, time.Now()); err != nil {
		t.Fatal(err)
	}
	if len(*live) != 1 || (*live)[0].Type != "team.project.updated" || (*live)[0].Scope != 10 {
		t.Errorf("a member leaving told %+v", *live)
	}
	*live = nil

	app := fiber.New()
	parts.Routes(app)
	req := httptest.NewRequest(http.MethodGet, "/teams/"+monoflake.ID(10).String()+"/issue-key", nil)
	req.Header.Set("X-Test-User", monoflake.ID(1).String())
	resp, err := app.Test(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Errorf("the issue key answered %v, %v", resp, err)
	}

	// A trigger into a project creates its issues, which the event lists.
	tr := parts.Triggers
	if tr.Kind != "project" || tr.Key != "issues" {
		t.Errorf("the trigger target is %q %q", tr.Kind, tr.Key)
	}
	for what, c := range map[string]struct {
		trigger addon.Trigger
		want    error
	}{
		"Alice's into her team's project": {addon.Trigger{UserID: 1, TargetID: 20}, nil},
		"Dave's":                          {addon.Trigger{UserID: 3, TargetID: 20}, projectentity.ErrNotFound},
		"into no project":                 {addon.Trigger{UserID: 1, TargetID: 99}, projectentity.ErrNotFound},
		"into an archived one":            {addon.Trigger{UserID: 1, TargetID: 21}, errArchived},
	} {
		if err := tr.Check(ctx, c.trigger); !errors.Is(err, c.want) {
			t.Errorf("checking %s: %v, want %v", what, err, c.want)
		}
	}
	log := logtest.Of(t, "issue.trigger_create")
	err = tr.Fire(ctx, addon.Trigger{ID: 7, UserID: 1, EventID: 30, TargetID: 20}, "Deploy failed", "on main")
	if err != nil {
		t.Fatal(err)
	}
	trail := log.Next()
	// Its log line, not an audit line, names the trigger that fired and the
	// event it heard.
	for _, field := range []string{`"action":"issue.trigger_create"`, `"project_id":"` + monoflake.ID(20).String() + `"`,
		`"event_id":"` + monoflake.ID(30).String() + `"`, `"event_trigger_id":"` + monoflake.ID(7).String() + `"`} {
		if !strings.Contains(trail, field) {
			t.Errorf("the triggered issue's line has no %s: %s", field, trail)
		}
	}
	if strings.Contains(trail, `"audit":1`) {
		t.Errorf("a triggered issue was audited: %s", trail)
	}
	if err := tr.Fire(ctx, addon.Trigger{ID: 7, UserID: 1, EventID: 30, TargetID: 21}, "Deploy failed", ""); err == nil {
		t.Error("an archived project took a triggered issue")
	}
	// One into a project gone since it was checked, or of an owner no longer
	// in the team, is deleted as it fires; another kind's row is not touched.
	for _, row := range []coremodel.EventTrigger{
		{ID: 8, UserID: 1, EventID: 30, TargetKind: "project", TargetID: 99},
		{ID: 9, UserID: 3, EventID: 30, TargetKind: "project", TargetID: 20},
		{ID: 10, UserID: 1, EventID: 30, TargetKind: "board", TargetID: 99},
	} {
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, tg := range []addon.Trigger{{ID: 8, UserID: 1, EventID: 30, TargetID: 99}, {ID: 9, UserID: 3, EventID: 30, TargetID: 20}, {ID: 10, UserID: 1, EventID: 30, TargetID: 99}} {
		if err := tr.Fire(ctx, tg, "Deploy failed", ""); err != nil {
			t.Errorf("firing %d: %v", tg.ID, err)
		}
	}
	var left []int64
	db.Model(&coremodel.EventTrigger{}).Where("id IN ?", []int64{8, 9, 10}).Order("id").Pluck("id", &left)
	if len(left) != 1 || left[0] != 10 {
		t.Errorf("the triggers left are %v", left)
	}
	made, err := tr.Made(ctx, 1, 30)
	issues, _ := made.([]projectview.Issue)
	if err != nil || len(issues) != 1 {
		t.Fatalf("the event made %+v, %v", made, err)
	}
	// What the event's page reads of each, as AgentRQ sends it.
	raw, _ := json.Marshal(made)
	var rows []map[string]any
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatal(err)
	}
	if r := rows[0]; r["identifier"] != "ENG-1" || r["projectName"] != "Launch" || r["title"] != "Deploy failed" || r["status"] != "notstarted" ||
		r["createdAt"] == nil || r["createdAt"] == "" || r["triggerId"] != monoflake.ID(30).String() {
		t.Errorf("the event's issue is %v", r)
	}
	if made, err := tr.Made(ctx, 3, 30); err != nil || len(made.([]projectview.Issue)) != 0 {
		t.Errorf("Dave sees %+v, %v", made, err)
	}
	if len(*live) == 0 || (*live)[0].Type != "team.issue.created" {
		t.Errorf("the team was told %+v", *live)
	}

	sqlDB, _ := db.DB()
	_ = sqlDB.Close()
	if _, err := tr.Made(ctx, 1, 30); err == nil {
		t.Error("a failed read was not passed on")
	}
}

// Built, projects, issues and the links copied from a task's messages all
// take a link at the server's other origin as its own, and one at another
// region's as a page elsewhere.
func TestBuildReadsLinksAtEveryOwnOrigin(t *testing.T) {
	fakeLicense(t, time.Time{})
	db := openDB(t)
	h, _ := host(t, db)
	h.Origins = []string{h.Origin, "https://us.agentrq.example.com"}
	parts, err := build(h)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := parts.Triggers.Fire(ctx, addon.Trigger{ID: 7, UserID: 1, EventID: 30, TargetID: 20}, "Deploy failed", ""); err != nil {
		t.Fatal(err)
	}
	var iss projectmodel.Issue
	if err := db.Where("team_id = ?", 10).First(&iss).Error; err != nil {
		t.Fatal(err)
	}
	app := fiber.New()
	parts.Routes(app)
	team := "/teams/" + monoflake.ID(10).String()
	task := "https://us.agentrq.example.com/workspaces/w/tasks/"
	for _, path := range []string{team + "/projects/" + monoflake.ID(20).String() + "/links", team + "/issues/" + monoflake.ID(iss.ID).String() + "/links"} {
		for url, kind := range map[string]string{task + "a1": "task", "https://eu.agentrq.example.com/workspaces/w/tasks/a2": "external"} {
			req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"url":"`+url+`"}`))
			req.Header.Set("X-Test-User", monoflake.ID(1).String())
			req.Header.Set("Content-Type", "application/json")
			resp, err := app.Test(req)
			if err != nil {
				t.Fatal(err)
			}
			var got struct{ Kind string }
			_ = json.NewDecoder(resp.Body).Decode(&got)
			if resp.StatusCode != http.StatusCreated || got.Kind != kind {
				t.Errorf("%s at %s: %d %q, want %q", url, path, resp.StatusCode, got.Kind, kind)
			}
		}
	}

	// A link in a message of a task working on the issue is copied onto it.
	if err := db.Create(&projectmodel.IssueTask{TaskID: 900, IssueID: iss.ID}).Error; err != nil {
		t.Fatal(err)
	}
	parts.Messages(ctx, addon.Message{TaskID: 900, UserID: 1, Text: task + "a3"})
	var kinds []projectmodel.LinkKind
	db.Model(&projectmodel.IssueLink{}).Where("issue_id = ? AND url = ?", iss.ID, task+"a3").Pluck("kind", &kinds)
	if len(kinds) != 1 || kinds[0] != projectmodel.LinkKindTask {
		t.Errorf("the copied link's kinds are %v", kinds)
	}
}

func TestCreateLimits(t *testing.T) {
	l := createLimits{projects: ratelimit.NewBudget(1), issues: ratelimit.NewBudget(1)}
	if !l.AllowProject(1) || !l.AllowIssue(1) {
		t.Error("the first of each was held back")
	}
	if l.AllowProject(1) || l.AllowIssue(1) {
		t.Error("a second in the same second went through")
	}
}

// The issues name agents through the host, which knows a new agent before
// its table does, and pass its failure on.
func TestAgentNamesAskTheHost(t *testing.T) {
	failing := errors.New("down")
	names := agentNames(func(_ context.Context, ids []int64) (map[int64]string, error) {
		if len(ids) == 1 && ids[0] == 7 {
			return map[int64]string{7: "Claude Code"}, nil
		}
		return nil, failing
	})
	agents, models, err := names.Names(context.Background(), []int64{7}, []int64{9})
	if err != nil || agents[7] != "Claude Code" || models != nil {
		t.Errorf("named %v and %v, %v", agents, models, err)
	}
	if _, _, err := names.Names(context.Background(), []int64{8}, nil); !errors.Is(err, failing) {
		t.Errorf("the failure is %v", err)
	}
}

// The config page is told of the server's license what the start finds of it,
// for a server with no other key; and it asks often, so nothing is logged.
func TestTheServersLicenseIsJudgedAsAtTheStart(t *testing.T) {
	log := logtest.Of(t, "[projects]")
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
