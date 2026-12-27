// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package columns

import (
	"fmt"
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

	"github.com/agentrq/agentrq-pro/internal/columns/columnstest"
)

// root is this module's, from this package.
const root = "../.."

// sources are the module's Go files: AgentRQ's own, in the submodule, are
// checked there.
func sources(t *testing.T) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path == filepath.Join(root, "agentrq") || d.Name() == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(path, ".go") {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// bareStar is a * on its own in a select list.
var bareStar = regexp.MustCompile(`(^|,)\s*\*\s*(,|$)`)

// starred reports, by line, what in f would have a statement answer *: in a
// file that makes SQL, text holding SELECT *, RETURNING * or table.*, a * in
// a Select or a Distinct, and a clause.Returning that names no column.
func starred(fset *token.FileSet, f *ast.File) []string {
	if !slices.ContainsFunc(f.Imports, func(i *ast.ImportSpec) bool { return strings.HasPrefix(i.Path.Value, `"gorm.io/`) }) {
		return nil
	}
	var found []string
	report := func(n ast.Node, what string) {
		found = append(found, fmt.Sprintf("%d: %s", fset.Position(n.Pos()).Line, what))
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.CompositeLit:
			if s, ok := x.Type.(*ast.SelectorExpr); ok && s.Sel.Name == "Returning" && len(x.Elts) == 0 {
				report(x, "a Returning that names no column")
			}
		case *ast.CallExpr:
			s, ok := x.Fun.(*ast.SelectorExpr)
			if ok && (s.Sel.Name == "Select" || s.Sel.Name == "Distinct") {
				for _, a := range x.Args {
					if text, ok := textOf(a); ok && bareStar.MatchString(text) {
						report(a, text)
					}
				}
			}
		case *ast.BinaryExpr, *ast.BasicLit:
			// A whole concatenation is one text: its parts are not read again.
			if text, ok := textOf(x.(ast.Expr)); ok {
				if columnstest.Starred(text) {
					report(x, text)
				}
				return false
			}
		}
		return true
	})
	return found
}

// textOf is the text of a string literal or of a concatenation holding one,
// with x for each part that is no literal.
func textOf(e ast.Expr) (string, bool) {
	switch x := e.(type) {
	case *ast.BasicLit:
		if x.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(x.Value)
		return s, err == nil
	case *ast.ParenExpr:
		return textOf(x.X)
	case *ast.BinaryExpr:
		if x.Op != token.ADD {
			return "", false
		}
		a, aok := textOf(x.X)
		b, bok := textOf(x.Y)
		if !aok {
			a = "x"
		}
		if !bok {
			b = "x"
		}
		return a + b, aok || bok
	}
	return "", false
}

// No statement an add-on makes answers *: see the package's comment. This
// reads the source; columnstest.Open also checks every statement the tests
// make, those GORM words itself among them.
func TestNoSourceAnswersEveryColumn(t *testing.T) {
	fset := token.NewFileSet()
	for _, path := range sources(t) {
		if strings.HasSuffix(path, "_test.go") || strings.HasSuffix(filepath.Dir(path), "columnstest") {
			continue
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range starred(fset, f) {
			t.Errorf("%s:%s: name the columns (columns.Of)", path, s)
		}
	}
}

// The statements the tests make are checked only on databases opened with
// columnstest.Open.
func TestEveryTestOpensItsDatabaseChecked(t *testing.T) {
	fset := token.NewFileSet()
	for _, path := range sources(t) {
		if filepath.Base(filepath.Dir(path)) == "columnstest" {
			continue
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if s, ok := n.(*ast.SelectorExpr); ok && s.Sel.Name == "Open" {
				if x, ok := s.X.(*ast.Ident); ok && x.Name == "gorm" {
					t.Errorf("%s: open it with columnstest.Open", fset.Position(n.Pos()))
				}
			}
			return true
		})
	}
}

func TestSourceCheckSeesEveryForm(t *testing.T) {
	const src = `package probe

import "gorm.io/gorm"

const columns = "things.*, other.name"

func probe(db *gorm.DB, table string) {
	db.Select("*")
	db.Select("id, *")
	db.Distinct("*")
	db.Raw("SELECT * FROM things")
	db.Raw("select distinct * from things")
	db.Raw("UPDATE things SET a = 1 " +
		"RETURNING *")
	db.Select(table + ".*")
	db.Select("tw.*, w.user_id AS owner_id")
	db.Clauses(clause.Returning{})
	db.Select("count(*)")
	db.Select("MAX(a) * 2")
	db.Where("name LIKE '%.*%'")
	db.Clauses(clause.Returning{Columns: named})
	db.Select("SELECT id FROM things WHERE a = " + table)
	db.Select("id", "*")
	db.Raw("SELECT id, * FROM things")
	db.Raw("DELETE FROM things RETURNING id, *")
}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "probe.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, s := range starred(fset, f) {
		line, _, _ := strings.Cut(s, ":")
		lines = append(lines, line)
	}
	slices.Sort(lines)
	lines = slices.Compact(lines)
	want := []string{"10", "11", "12", "13", "15", "16", "17", "23", "24", "25", "5", "8", "9"}
	if !slices.Equal(lines, want) {
		t.Errorf("reported lines %v, want %v", lines, want)
	}
}
