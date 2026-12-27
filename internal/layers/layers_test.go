// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package layers checks that every package of an add-on is held to a code
// layer: the rules of .golangci.yml name their packages by hand, and one that
// none names is not checked at all.
package layers

import (
	"bytes"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const root = "../.."

// notYet are the packages that no rule names so far. Teams and Projects are
// older than the rules; the list only ever gets shorter.
var notYet = []string{
	"projects",
	"projects/internal/coredb",
	"projects/internal/coremodel",
	"projects/internal/linkclass",
	"projects/internal/msglinks",
	"projects/internal/projectconfig",
	"projects/internal/projectevent",
	"projects/internal/projectlive",
	"projects/internal/projectmapper",
	"projects/internal/projectmcp",
	"projects/internal/ratelimit",
	"projects/internal/teamtools",
	"projects/internal/workspacetools",
	"teams",
	"teams/teamlive",
	"teams/teamparts",
}

// pattern is a file pattern of a rule as a regular expression: "**" is any
// number of folders, "*" any part of a name.
func pattern(glob string) *regexp.Regexp {
	var out strings.Builder
	out.WriteString("^")
	for _, part := range strings.SplitAfter(glob, "*") {
		out.WriteString(regexp.QuoteMeta(strings.TrimSuffix(part, "*")))
		if strings.HasSuffix(part, "*") {
			out.WriteString("*")
		}
	}
	s := strings.NewReplacer(`**/`, `(.*/)?`, `**`, `.*`, `*`, `[^/]*`).Replace(out.String())
	return regexp.MustCompile(s + "$")
}

// lintConfig is what .golangci.yml says of the layers.
type lintConfig struct {
	Linters struct {
		Settings struct {
			Depguard struct {
				Rules map[string]struct {
					Files []string `yaml:"files"`
				} `yaml:"rules"`
			} `yaml:"depguard"`
		} `yaml:"settings"`
		Exclusions struct {
			Rules []struct {
				Linters    []string `yaml:"linters"`
				PathExcept string   `yaml:"path-except"`
			} `yaml:"rules"`
		} `yaml:"exclusions"`
	} `yaml:"linters"`
}

func lint(t *testing.T) lintConfig {
	t.Helper()
	b, err := os.ReadFile(path.Join(root, ".golangci.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg lintConfig
	if err := yaml.NewDecoder(bytes.NewReader(b)).Decode(&cfg); err != nil {
		t.Fatal(err)
	}
	return cfg
}

// patterns are a rule's file patterns.
func patterns(files []string) []*regexp.Regexp {
	var out []*regexp.Regexp
	for _, f := range files {
		// "!..." narrows a rule, and "$test" is the tests.
		if !strings.HasPrefix(f, "!") {
			out = append(out, pattern(f))
		}
	}
	return out
}

// ruleFiles are the files the layer rules name.
func ruleFiles(t *testing.T) []*regexp.Regexp {
	t.Helper()
	var out []*regexp.Regexp
	for _, rule := range lint(t).Linters.Settings.Depguard.Rules {
		out = append(out, patterns(rule.Files)...)
	}
	return out
}

// addOns are the top folders that register an add-on.
func addOns(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob(root + "/*/*.go")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if name := filepath.Base(filepath.Dir(f)); bytes.Contains(b, []byte("addon.Register(")) && name != "agentrq" && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}

// helpers are the packages only tests import: no layer's.
var helpers = []string{"authn/authntest", "teams/teamtest"}

// packages are the folders of an add-on that hold code, its test helpers
// aside, each with its files.
func packages(t *testing.T, addOn string) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	err := fs.WalkDir(os.DirFS(root), addOn, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "node_modules" || d.Name() == "testdata" || slices.Contains(helpers, p) {
				return fs.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, "_test.go") {
			out[path.Dir(p)] = append(out[path.Dir(p)], p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestEveryPackageOfAnAddOnIsInALayerRule(t *testing.T) {
	rules := ruleFiles(t)
	named := func(file string) bool {
		return slices.ContainsFunc(rules, func(r *regexp.Regexp) bool { return r.MatchString(file) })
	}
	found := addOns(t)
	for _, want := range []string{"authn", "authz", "limits", "projects", "teams", "webhook"} {
		if !slices.Contains(found, want) {
			t.Errorf("the add-on in %s was not found: found %v", want, found)
		}
	}
	walked := map[string]bool{}
	for _, addOn := range found {
		for dir, files := range packages(t, addOn) {
			covered := !slices.ContainsFunc(files, func(f string) bool { return !named(f) })
			walked[dir] = true
			switch listed := slices.Contains(notYet, dir); {
			case !covered && !listed:
				t.Errorf("%s is in no layer rule: name it in a depguard rule of .golangci.yml", dir)
			case covered && listed:
				t.Errorf("%s is in a layer rule now: take it off notYet", dir)
			}
		}
	}
	for _, dir := range notYet {
		if !walked[dir] {
			t.Errorf("%s holds no code: take it off notYet", dir)
		}
	}
}

// The top files of an add-on are under a second rule, forbidigo's "no query",
// which names them in a path of its own.
func TestEveryRootInTheRootsRuleIsCheckedForQueries(t *testing.T) {
	cfg := lint(t)
	roots := patterns(cfg.Linters.Settings.Depguard.Rules["roots"].Files)
	var checked *regexp.Regexp
	for _, rule := range cfg.Linters.Exclusions.Rules {
		if slices.Contains(rule.Linters, "forbidigo") && rule.PathExcept != "" {
			checked = regexp.MustCompile(rule.PathExcept)
		}
	}
	if len(roots) == 0 || checked == nil {
		t.Fatalf("no roots rule (%d patterns) or no forbidigo path-except", len(roots))
	}
	for _, addOn := range addOns(t) {
		for _, file := range packages(t, addOn)[addOn] {
			if slices.ContainsFunc(roots, func(r *regexp.Regexp) bool { return r.MatchString(file) }) && !checked.MatchString(file) {
				t.Errorf("%s is in the roots rule but forbidigo leaves it out: add %s to its path-except", file, addOn)
			}
		}
	}
}

func TestAPatternReadsAsTheLinterReadsIt(t *testing.T) {
	for _, c := range []struct {
		glob, file string
		want       bool
	}{
		{"**/webhook/internal/model/**", "webhook/internal/model/webhook.go", true},
		{"**/webhook/internal/model/**", "webhook/internal/modelx/webhook.go", false},
		{"**/webhook/*.go", "webhook/webhook.go", true},
		{"**/webhook/*.go", "webhook/internal/model/webhook.go", false},
		{"**/internal/people/people.go", "internal/people/people.go", true},
	} {
		if got := pattern(c.glob).MatchString(c.file); got != c.want {
			t.Errorf("%s matches %s = %v", c.glob, c.file, got)
		}
	}
}
