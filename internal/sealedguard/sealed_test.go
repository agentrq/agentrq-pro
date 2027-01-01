// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package sealedguard holds the checks that every add-on says what it keeps
// encrypted. A column the server's rekey command is not told of stays under
// the old key, and cannot be read once that key is gone.
package sealedguard

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"gorm.io/gorm/schema"

	"github.com/agentrq/agentrq/backend/addon"

	// Every add-on, as scripts/link.sh builds them into the server.
	_ "github.com/agentrq/agentrq-pro/authn"
	_ "github.com/agentrq/agentrq-pro/authz"
	_ "github.com/agentrq/agentrq-pro/limits"
	_ "github.com/agentrq/agentrq-pro/projects"
	_ "github.com/agentrq/agentrq-pro/stripe"
	_ "github.com/agentrq/agentrq-pro/teams"
	_ "github.com/agentrq/agentrq-pro/webhook"
)

const root = "../.."

// addOnFolders are the top folders scripts/link.sh builds in as add-ons.
func addOnFolders(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(root, "*", "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range files {
		name := filepath.Base(filepath.Dir(f))
		if name != "agentrq" && name != "scripts" && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}

// An add-on that seals nothing says so: with nothing said, the server cannot
// tell, and refuses to change its key.
func TestEveryAddOnSaysWhatItSeals(t *testing.T) {
	var registered []string
	for _, a := range addon.Registered() {
		registered = append(registered, a.Name)
		if a.Sealed == nil {
			t.Errorf("%s: set Sealed, to &addon.Sealed{} if it seals nothing", a.Name)
		}
		if _, err := addon.SealedTables(a); err != nil {
			t.Error(err)
		}
	}
	folders := addOnFolders(t)
	slices.Sort(folders)
	slices.Sort(registered)
	if !slices.Equal(folders, registered) {
		t.Errorf("the add-ons here are %v, and %v are checked: import the new one above", folders, registered)
	}
}

// secretColumn names a column that could hold a secret, as AgentRQ's own
// check of its columns has it.
var secretColumn = regexp.MustCompile(`(?i)nonce|secret|token|password|inputs|encrypted|sealed|credential|private|_key$`)

// plainColumns are the columns so named that hold nothing encrypted.
var plainColumns = map[string]string{
	"addon_authn_invitations.token_hash": "a hash",
	"addon_projects_issues.title_key":    "the title, lowercased",
	"addon_projects_projects.name_key":   "the name, lowercased",
	"addon_projects_team_keys.issue_key": "the letters a team's issue ids start with",
	"addon_teams_invitations.token_hash": "a hash",
	"addon_teams_workspaces.name_key":    "the name, lowercased",
}

func TestEveryColumnThatLooksSealedIsDeclared(t *testing.T) {
	cache := &sync.Map{}
	looked := map[string]bool{}
	for _, a := range addon.Registered() {
		tables, err := addon.SealedTables(a)
		if err != nil {
			t.Fatal(err)
		}
		declared := map[string]bool{}
		for _, c := range tables {
			declared[c.Table+"."+c.Column] = true
		}
		for _, m := range a.Models {
			s, err := schema.Parse(m, cache, schema.NamingStrategy{})
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range s.Fields {
				name := s.Table + "." + f.DBName
				if f.DBName == "" || f.GORMDataType != schema.String || !secretColumn.MatchString(f.DBName) {
					continue
				}
				looked[name] = true
				if !declared[name] && plainColumns[name] == "" {
					t.Errorf("%s looks like a secret: add it to %s's Sealed if it is encrypted, or to plainColumns with what it holds", name, a.Name)
				}
			}
		}
	}
	for name := range plainColumns {
		if !looked[name] {
			t.Errorf("%s is in plainColumns and no column there looks like a secret", name)
		}
	}
}

// sealing are the functions that reach Host.Seal, how often each does, and
// where what it seals is stored: each of those columns is in its add-on's
// Sealed.
var sealing = map[string]struct {
	times   int
	columns []string
}{
	"webhook/internal/controller/account_data.go:ImportAccountData": {1, []string{"addon_webhook_webhooks.secret"}},
	"webhook/internal/controller/webhook.go:Create":                 {1, []string{"addon_webhook_webhooks.secret"}},
	// The secret replaced moves to prev_secret as it is.
	"webhook/internal/controller/webhook.go:RotateSecret": {1, []string{"addon_webhook_webhooks.secret", "addon_webhook_webhooks.prev_secret"}},
	// What its callers store.
	"webhook/internal/controller/webhook.go:seal": {1, nil},
	// Once, for the key that hashes who unsubscribed; build only hands it on.
	"stripe/internal/controller/followup/unsubscribe.go:secretOf": {1, []string{"addon_stripe_mail_keys.secret"}},
	"stripe/stripe.go:build":                                    {1, []string{"addon_stripe_mail_keys.secret"}},
}

// A column is named whatever its author likes, so a new call that seals says
// here where it stores.
func TestEverySealIsKnown(t *testing.T) {
	found := map[string]int{}
	files := token.NewFileSet()
	for _, dir := range append(addOnFolders(t), "internal") {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			file, err := parser.ParseFile(files, path, src, 0)
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			for _, decl := range file.Decls {
				where := filepath.ToSlash(rel) + ":"
				if fn, ok := decl.(*ast.FuncDecl); ok {
					where += fn.Name.Name
				}
				ast.Inspect(decl, func(n ast.Node) bool {
					var name *ast.Ident
					switch n := n.(type) {
					case *ast.SelectorExpr: // a call, or Seal handed on to be called elsewhere
						name = n.Sel
					case *ast.CallExpr: // a function of the package
						name, _ = n.Fun.(*ast.Ident)
					}
					if name != nil && strings.EqualFold(name.Name, "seal") {
						found[where]++
					}
					return true
				})
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for where, times := range found {
		if times != sealing[where].times {
			t.Errorf("%s seals %d times, and sealing says %d: say there where each is stored, and add a new column to the add-on's Sealed", where, times, sealing[where].times)
		}
	}
	declared := map[string]bool{}
	for _, a := range addon.Registered() {
		tables, err := addon.SealedTables(a)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range tables {
			declared[c.Table+"."+c.Column] = true
		}
	}
	for where, s := range sealing {
		if found[where] == 0 {
			t.Errorf("%s no longer seals: take it out of sealing", where)
		}
		// Only the callers of a function named seal are counted above.
		if len(s.columns) == 0 && !strings.EqualFold(where[strings.LastIndex(where, ":")+1:], "seal") {
			t.Errorf("%s: name the columns it stores in, or call it seal so that its callers are counted", where)
		}
		for _, column := range s.columns {
			if !declared[column] {
				t.Errorf("%s stores what it seals in %s, which its add-on's Sealed does not name", where, column)
			}
		}
	}
}
