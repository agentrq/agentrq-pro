// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectconfig

import (
	"errors"
	"os"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// yamlConfig is a config whose projects block is yaml, or a failure.
type yamlConfig struct {
	yaml string
	err  error
}

func (c yamlConfig) Populate(block string, v any) error {
	if c.err != nil {
		return c.err
	}
	var all map[string]yaml.Node
	if err := yaml.Unmarshal([]byte(c.yaml), &all); err != nil {
		return err
	}
	n, ok := all[block]
	if !ok {
		return nil
	}
	return n.Decode(v)
}

// expanded is Defaults with each ${VAR:default} filled in from the env, as
// AgentRQ fills in an add-on's defaults: an unquoted value is typed by what
// it expands to.
func expanded(t *testing.T) string {
	t.Helper()
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(Defaults), &doc); err != nil {
		t.Fatal(err)
	}
	var expand func(n *yaml.Node)
	expand = func(n *yaml.Node) {
		for _, c := range n.Content {
			expand(c)
		}
		if n.Kind == yaml.ScalarNode && strings.Contains(n.Value, "$") {
			n.Value = os.Expand(n.Value, func(p string) string {
				name, def, _ := strings.Cut(p, ":")
				if v, ok := os.LookupEnv(name); ok {
					return v
				}
				return def
			})
			if n.Style == 0 {
				n.Tag = ""
			}
		}
	}
	expand(&doc)
	out, err := yaml.Marshal(map[string]*yaml.Node{Block: doc.Content[0]})
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// The env var of each setting, by its key.
var projectsEnv = map[string]string{
	"enabled":                 "AGENTRQ_PROJECTS_ENABLED",
	"maxPerTeam":              "AGENTRQ_PROJECTS_MAX_PER_TEAM",
	"maxActivePerTeam":        "AGENTRQ_PROJECTS_MAX_ACTIVE_PER_TEAM",
	"maxIssuesPerProject":     "AGENTRQ_PROJECTS_MAX_ISSUES_PER_PROJECT",
	"maxMilestonesPerProject": "AGENTRQ_PROJECTS_MAX_MILESTONES_PER_PROJECT",
	"maxLinksPerProject":      "AGENTRQ_PROJECTS_MAX_LINKS_PER_PROJECT",
	"maxWorkspacesPerProject": "AGENTRQ_PROJECTS_MAX_WORKSPACES_PER_PROJECT",
	"maxLinksPerIssue":        "AGENTRQ_PROJECTS_MAX_LINKS_PER_ISSUE",
	"maxBlockersPerIssue":     "AGENTRQ_PROJECTS_MAX_BLOCKERS_PER_ISSUE",
	"maxCreatesPerMinute":     "AGENTRQ_PROJECTS_MAX_CREATES_PER_MINUTE",
	"licenseKey":              "AGENTRQ_ADDONS_PROJECTS_LICENSE_KEY",
}

// unsetEnv unsets every setting's env var for the test.
func unsetEnv(t *testing.T) {
	for _, name := range projectsEnv {
		t.Setenv(name, "")
		os.Unsetenv(name) // t.Setenv restores it
	}
}

// enabled is the block's enabled, which AgentRQ reads, not the add-on.
func enabled(t *testing.T, y string) any {
	t.Helper()
	var b map[string]map[string]any
	if err := yaml.Unmarshal([]byte(y), &b); err != nil {
		t.Fatal(err)
	}
	return b[Block]["enabled"]
}

func TestDefaultsWithNoEnv(t *testing.T) {
	unsetEnv(t)
	y := expanded(t)
	got, err := Load(yamlConfig{yaml: y})
	if err != nil {
		t.Fatal(err)
	}
	want := ProjectsConfig{MaxPerTeam: 100, MaxActivePerTeam: 20, MaxIssuesPerProject: 2000, MaxMilestonesPerProject: 50,
		MaxLinksPerProject: 100, MaxWorkspacesPerProject: 50, MaxLinksPerIssue: 500, MaxBlockersPerIssue: 50, MaxCreatesPerMinute: 10}
	if got != want {
		t.Errorf("projects = %+v with no env, want %+v", got, want)
	}
	// Off until an admin turns it on.
	if e := enabled(t, y); e != false {
		t.Errorf("enabled = %v", e)
	}
	// Every key has its env var.
	var keys map[string]any
	if err := yaml.Unmarshal([]byte(Defaults), &keys); err != nil || len(keys) != len(projectsEnv) {
		t.Errorf("defaults name %d keys, want %d: %v", len(keys), len(projectsEnv), err)
	}
}

func TestDefaultsComeFromTheEnv(t *testing.T) {
	for key, name := range projectsEnv {
		switch key {
		case "enabled":
			t.Setenv(name, "true")
		case "licenseKey":
			t.Setenv(name, "a-key")
		default:
			t.Setenv(name, "7")
		}
	}
	y := expanded(t)
	got, err := Load(yamlConfig{yaml: y})
	if err != nil {
		t.Fatal(err)
	}
	want := ProjectsConfig{MaxPerTeam: 7, MaxActivePerTeam: 7, MaxIssuesPerProject: 7, MaxMilestonesPerProject: 7,
		MaxLinksPerProject: 7, MaxWorkspacesPerProject: 7, MaxLinksPerIssue: 7, MaxBlockersPerIssue: 7, MaxCreatesPerMinute: 7, LicenseKey: "a-key"}
	if got != want {
		t.Errorf("projects = %+v from the env, want %+v", got, want)
	}
	if e := enabled(t, y); e != true {
		t.Errorf("enabled = %v", e)
	}
}

func TestLoadRefusesANegativeCap(t *testing.T) {
	for _, key := range []string{"maxPerTeam", "maxActivePerTeam", "maxIssuesPerProject", "maxMilestonesPerProject", "maxLinksPerProject",
		"maxWorkspacesPerProject", "maxLinksPerIssue", "maxBlockersPerIssue", "maxCreatesPerMinute"} {
		t.Run(key, func(t *testing.T) {
			_, err := Load(yamlConfig{yaml: "projects:\n  " + key + ": -1\n"})
			if err == nil || !strings.Contains(err.Error(), "projects."+key+":") {
				t.Fatalf("Load = %v, want a projects.%s error", err, key)
			}
		})
	}
}

// A block that is not one refuses, naming it; a good one passes.
func TestLoadRefusesABlockThatIsNotOne(t *testing.T) {
	if _, err := Load(yamlConfig{yaml: "projects: [1]\n"}); err == nil || !strings.HasPrefix(err.Error(), "projects:") {
		t.Errorf("Load = %v", err)
	}
	if _, err := Load(yamlConfig{err: errors.New("unreadable")}); err == nil || err.Error() != "projects: unreadable" {
		t.Errorf("Load = %v", err)
	}
	if got, err := Load(yamlConfig{yaml: "projects:\n  maxPerTeam: 3\n"}); err != nil || got.MaxPerTeam != 3 {
		t.Errorf("Load = %+v, %v", got, err)
	}
}
