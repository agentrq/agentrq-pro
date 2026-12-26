// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package people

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// usersTable matches a string that names the accounts' table: the name alone
// or with an alias, as Table and TableName have it, one of its columns, or a
// statement on it. "max-users" and prose about users are neither.
var usersTable = regexp.MustCompile("(?i)" + strings.Join([]string{
	"^\\s*[\"`]?users[\"`]?(\\s+(as\\s+)?\\w+)?\\s*$",
	"(^|[^\\w./-])[\"`]?users[\"`]?\\.[\"`]?\\w",
	"\\b(from|join|update|into|table|using|only|references|exists)\\s+(\\w+\\.)?[\"`]?users\\b",
	"\\bfrom\\s[^()]*,\\s*[\"`]?users\\b",
}, "|"))

// namesUsers are the places in a Go file that name the accounts' table: a
// string that does, or a model gorm would name so.
func namesUsers(set *token.FileSet, f *ast.File) []string {
	var out []string
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.ImportSpec:
			return false
		case *ast.BasicLit:
			if s, err := strconv.Unquote(n.Value); n.Kind == token.STRING && err == nil && usersTable.MatchString(s) {
				out = append(out, set.Position(n.Pos()).String()+": "+n.Value)
			}
		case *ast.TypeSpec:
			if _, ok := n.Type.(*ast.StructType); ok && n.Name.Name == "User" {
				out = append(out, set.Position(n.Pos()).String()+": type User struct, whose table is users")
			}
		}
		return true
	})
	return out
}

// AgentRQ keeps its accounts where it likes: no statement of an add-on's
// names their table, and people come from addon.Host's Users and
// UserByEmail.
func TestNoSQLNamesTheAccountsTable(t *testing.T) {
	set, read := token.NewFileSet(), 0
	root := filepath.Join("..", "..")
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			// AgentRQ's own code, and the tests' helpers, which make its accounts.
			if path != root && (slices.Contains([]string{"agentrq", "node_modules"}, d.Name()) || strings.HasPrefix(d.Name(), ".") || strings.HasSuffix(d.Name(), "test")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(set, path, nil, 0)
		if err != nil {
			return err
		}
		read++
		for _, at := range namesUsers(set, f) {
			t.Errorf("%s\nread people through addon.Host's Users or UserByEmail", at)
		}
		return nil
	})
	if err != nil || read < 100 {
		t.Fatalf("read %d files, %v: want every add-on's", read, err)
	}
}

func TestNamesUsers(t *testing.T) {
	for src, want := range map[string]bool{
		"`SELECT name FROM users WHERE id = ?`":              true,
		"`LEFT JOIN users u ON u.id = m.user_id`":            true,
		"\"left join \\\"users\\\" on true\"":                true,
		"`update users set name = ''`":                       true,
		"`DELETE FROM public.users`":                         true,
		"`SELECT 1 FROM teams t, users u`":                   true,
		"\"users\"":                                          true,
		"\"users AS u\"":                                     true,
		"`users.name AS owner_name`":                         true,
		"`COALESCE(users.name, '')`":                         true,
		"\"max-users\"":                                      false,
		"\"/api/users/me\"":                                  false,
		"\"this server has too many users for its license\"": false,
		"`SELECT id FROM addon_teams_users`":                 false,
		"`SELECT users_count FROM stats`":                    false,
	} {
		set := token.NewFileSet()
		f, err := parser.ParseFile(set, "x.go", "package x\nvar s = "+src, 0)
		if err != nil {
			t.Fatal(err)
		}
		if got := len(namesUsers(set, f)) != 0; got != want {
			t.Errorf("%s names the table: %v, want %v", src, got, want)
		}
	}
	set := token.NewFileSet()
	f, _ := parser.ParseFile(set, "x.go", "package x\ntype User struct{ ID int64 }", 0)
	if len(namesUsers(set, f)) != 1 {
		t.Error("a gorm model named User passes")
	}
}
