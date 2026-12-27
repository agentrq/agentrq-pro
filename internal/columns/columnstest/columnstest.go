// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package columnstest opens the databases of the add-ons' tests so that no
// statement an add-on makes may answer * (see package columns). Every test
// that opens a database opens it here; a check in package columns holds them
// to it. A test that starts the whole server does not: AgentRQ opens that one.
package columnstest

import (
	"errors"
	"regexp"
	"runtime"
	"strings"

	"gorm.io/gorm"
)

var (
	// quoted is a string literal, whose text is no part of the statement.
	quoted    = regexp.MustCompile(`'(?:[^']|'')*'`)
	everyKind = regexp.MustCompile(`(?i)\bselect\s+(?:distinct\s+)?\*|\breturning\s+\*|\.\*|,\s*\*\s*(?:,|\bfrom\b|$)`)
)

// Starred is whether a statement answers every column of a table: SELECT *,
// RETURNING *, table.* or a * among named columns. count(*) does not.
func Starred(sql string) bool {
	return everyKind.MatchString(quoted.ReplaceAllString(sql, "''"))
}

// Open is gorm.Open as the server opens its database, where GORM names a
// model's columns, and panics on a statement of an add-on's that answers *:
// one written so, or one GORM makes so, as a Scan with no Select or an empty
// clause.Returning. A test's own statements, and the server's, pass.
func Open(d gorm.Dialector, opts ...gorm.Option) (*gorm.DB, error) {
	return open(d, calledByAnAddOn, opts...)
}

func open(d gorm.Dialector, addOns func() bool, opts ...gorm.Option) (*gorm.DB, error) {
	db, err := gorm.Open(d, opts...)
	if err != nil {
		return nil, err
	}
	db.QueryFields = true
	check := func(tx *gorm.DB) {
		if sql := tx.Statement.SQL.String(); Starred(sql) && addOns() {
			panic("an add-on's statement answers every column; name them (package columns): " + sql)
		}
	}
	const name = "columns:check"
	c := db.Callback()
	return db, errors.Join(
		c.Create().After("gorm:create").Register(name, check),
		c.Query().After("gorm:query").Register(name, check),
		c.Update().After("gorm:update").Register(name, check),
		c.Delete().After("gorm:delete").Register(name, check),
		c.Row().After("gorm:row").Register(name, check),
		c.Raw().After("gorm:raw").Register(name, check),
	)
}

// calledByAnAddOn is whether the statement being made is an add-on's.
func calledByAnAddOn() bool {
	pcs := make([]uintptr, 64)
	frames := runtime.CallersFrames(pcs[:runtime.Callers(1, pcs)])
	var stack []runtime.Frame
	for {
		f, more := frames.Next()
		stack = append(stack, f)
		if !more {
			return ofAnAddOn(stack)
		}
	}
}

const (
	server = "github.com/agentrq/agentrq/"
	addOns = "github.com/agentrq/agentrq-pro/"
	guard  = addOns + "internal/columns/columnstest."
)

// ofAnAddOn is whether the nearest caller in stack that is AgentRQ's or ours,
// past GORM and this package, is an add-on's, and no test's.
func ofAnAddOn(stack []runtime.Frame) bool {
	for _, f := range stack {
		if strings.HasPrefix(f.Function, guard) {
			continue
		}
		if strings.HasPrefix(f.Function, server) || strings.HasPrefix(f.Function, addOns) {
			return strings.HasPrefix(f.Function, addOns) && !testCode(f.Function, f.File)
		}
	}
	return false
}

// testCode is whether a function is a test's: in a _test.go file, or in a
// package whose name ends in test.
func testCode(function, file string) bool {
	if strings.HasSuffix(file, "_test.go") {
		return true
	}
	pkg := function[strings.LastIndex(function, "/")+1:]
	pkg, _, _ = strings.Cut(pkg, ".")
	return strings.HasSuffix(pkg, "test")
}
