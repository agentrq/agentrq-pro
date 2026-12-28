// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teams

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/internal/logtest"
	"github.com/agentrq/agentrq-pro/teams/internal/license"
	"github.com/agentrq/agentrq/backend/addon"
)

// covered stands in for the check of a key: "good" covers a commercial
// server, "ending" until later, and "ended" is in its grace.
func covered(edition, key string, names []string, at time.Time) (license.License, error) {
	if edition != "commercial" {
		return license.License{}, license.ErrEdition
	}
	l := license.License{Type: "commercial", ServerName: "agentrq.example", AddOns: []string{"teams"}}
	switch key {
	case "good":
	case "ending":
		l.ExpiresAt = at.Add(time.Hour)
	case "ended":
		l.ExpiresAt = at.Add(-time.Hour)
	case "elsewhere":
		l.ServerName = "other.example"
	default:
		return license.License{}, license.ErrNotThisAddOn
	}
	return l, l.For(names...)
}

// Every test here runs on covered: license's own tests hold the real check.
func init() { cover = covered }

// Teams runs on its own key, the server's, or the one set for Projects
// alone, tried in that order: the first that covers it is enough.
func TestLicensed(t *testing.T) {
	var asked []string
	cover = func(edition, key string, names []string, at time.Time) (license.License, error) {
		asked = append(asked, key)
		return covered(edition, key, names, at)
	}
	t.Cleanup(func() { cover = covered })
	for _, c := range []struct {
		name, own, server, projects, asked string
		ok                                 bool
	}{
		{"its own", "good", "forged", "forged", "good", true},
		{"the server's", "", " good ", "", "good", true},
		{"Projects' own", "", "", "good", "good", true},
		{"the server's after its own", "forged", "good", "", "forged good", true},
		{"Projects' own after both", "forged", "elsewhere", "good", "forged elsewhere good", true},
		{"one key set everywhere", "good", "good", "good", "good", true},
		{"none that covers it", "forged", "forged", "forged2", "forged forged2", false},
		{"none at all", " ", "", "", "", false},
	} {
		asked = nil
		h := testHostOf(yamlConfig{yaml: fmt.Sprintf("projects:\n  licenseKey: %q\n", c.projects)})
		h.LicenseKey = c.server
		err := licensed(h, c.own)
		if (err == nil) != c.ok || strings.Join(asked, " ") != c.asked {
			t.Errorf("%s: %v, having tried %q, want %q", c.name, err, asked, c.asked)
		}
		if !c.ok && (!errors.Is(err, addon.ErrNotLicensed) || !strings.HasPrefix(err.Error(), "teams: ") || !strings.Contains(err.Error(), "license@agentrq.com")) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	if err := licensed(testHostOf(yamlConfig{err: errors.New("unreadable")}), "good"); err != nil {
		t.Errorf("with a Projects block that cannot be read: %v", err)
	}
	h := testHostOf(yamlConfig{})
	h.LicenseEdition = ""
	if err := licensed(h, ""); !errors.Is(err, license.ErrEdition) || !errors.Is(err, addon.ErrNotLicensed) {
		t.Errorf("on a server with no licensed edition: %v", err)
	}
}

// The start logs one line: the license, with the key this build verifies
// with, that it has ended, or that it names another server.
func TestTheStartLogsTheLicense(t *testing.T) {
	log := logtest.Of(t, "[teams]")
	for key, want := range map[string]string{
		"good": "[teams] licensed", "ending": `"until":`, "ended": "[teams] the license key has ended", "elsewhere": "[teams] off: the license key names another server",
	} {
		h := testHostOf(yamlConfig{})
		h.LicenseKey = ""
		if err := licensed(h, key); (err != nil) != (key == "elsewhere") || (err != nil && !errors.Is(err, license.ErrNotThisServer)) {
			t.Errorf("%s: %v", key, err)
		}
		line := log.Next()
		if strings.Contains(line, "\n") || !strings.Contains(line, want) {
			t.Errorf("%s: logged %q, want one line with %q", key, line, want)
		}
		if key != "elsewhere" && !strings.Contains(line, `"public_key":"`+license.PublicKey()+`"`) {
			t.Errorf("%s: no public key in %q", key, line)
		}
	}
}

// A key of its own that is forged, or for another add-on, is not saved; no
// key is, and so is one that has only ended.
func TestCheckRefusesAKeyThatDoesNotCoverTeams(t *testing.T) {
	real := checkLicense
	t.Cleanup(func() { checkLicense = real })
	checkLicense = func(key string, _ time.Time) (license.License, error) {
		switch key {
		case "good":
			return license.License{}, nil
		case "ended":
			return license.License{}, fmt.Errorf("license key: %w", license.ErrNotCurrent)
		}
		return license.License{}, license.ErrNotThisAddOn
	}
	for key, ok := range map[string]bool{"good": true, "ended": true, "": true, "  ": true, "forged": false} {
		if err := check(yamlConfig{yaml: fmt.Sprintf("teams:\n  licenseKey: %q\n", key)}); (err == nil) != ok {
			t.Errorf("saving %q: %v", key, err)
		}
	}
}

// Without a license that covers Teams the server starts, serves no team
// route, keeps its tables and says why.
func TestServer_WithoutALicenseTeamsStaysOff(t *testing.T) {
	s := serve(t, serving{empty: true, host: func(h *addon.Host) { h.LicenseKey = "" }})
	s.AddUser(alice, "Alice")
	if code, _ := s.Call(alice, http.MethodGet, "/teams", ""); code != http.StatusNotFound {
		t.Errorf("GET /teams answered %d, want no such route", code)
	}
	if code, _ := s.Call(alice, http.MethodGet, "/workspaces", ""); code != http.StatusOK {
		t.Errorf("GET /workspaces answered %d", code)
	}
	if !strings.Contains(quoted(s.Log()), "no license key") {
		t.Error("the log does not say why Teams is off")
	}
	if !slices.Contains(addonTables(s), "addon_teams_teams") {
		t.Error("Teams' tables are gone")
	}
}

// addonTables are the server's tables of Teams'.
func addonTables(s *served) []string {
	all, _ := s.db.Migrator().GetTables()
	return slices.DeleteFunc(all, func(n string) bool { return !strings.HasPrefix(n, "addon_teams_") })
}

// The config page is told of the server's license what the start finds of it,
// for a server with no other key; and it asks often, so nothing is logged.
func TestTheServersLicenseIsJudgedAsAtTheStart(t *testing.T) {
	log := logtest.Of(t, "[teams]")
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
		{"one in its grace", "commercial", "ended", "agentrq.example", true},
		{"another server's", "commercial", "good", "other.example", false},
	} {
		h := testHostOf(yamlConfig{})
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
