// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package accountidtest holds an add-on's tables to moving with an account
// whose id is reset: its tests name every column that could hold an account
// id, and a column added later fails them until it is named too.
package accountidtest

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm/schema"

	"github.com/agentrq/agentrq-pro/internal/accountid"
)

// Columns are what an add-on's columns hold, each named "table.column".
type Columns struct {
	// Accounts are those accountid.Columns moves, by their names.
	Accounts []string
	// Unique are the accounts in a unique index or a primary key, where a
	// reset may leave one row of two: the index must hold rows that say the
	// same of the same person, with a created_at.
	Unique []string
	// Others are the ids and the texts that name no account, or only in some
	// rows, each with what they hold or what moves them.
	Others map[string]string
}

// Problems are the models' columns want does not tell the truth of, one
// line each: none when it names every id and text among them.
func Problems(models []any, want Columns) []string {
	var problems, accounts, unique []string
	others := map[string]bool{}
	for _, m := range models {
		s, err := schema.Parse(m, &sync.Map{}, schema.NamingStrategy{})
		if err != nil {
			return []string{err.Error()}
		}
		for _, f := range s.Fields {
			name := s.Table + "." + f.DBName
			switch {
			case accountid.IsAccount(f):
				accounts = append(accounts, name)
				if len(accountid.UniqueWith(s, f)) > 0 {
					unique = append(unique, name)
				}
				if inPartialIndex(s, f) {
					problems = append(problems, name+" is in a unique index over some rows only: a move takes it for all of them, and would delete a row the index allows")
				}
			case f.DBName != "" && mayName(f):
				others[name] = true
				if want.Others[name] == "" {
					problems = append(problems, name+" may name an account: make it an int64 called ...UserID or ...By to have it moved, or say what it holds")
				}
			}
		}
	}
	for name := range want.Others {
		if !others[name] {
			problems = append(problems, name+" is no id or text of the models', or is moved by its name")
		}
	}
	for _, c := range []struct {
		what      string
		got, want []string
	}{{"accounts", accounts, want.Accounts}, {"accounts in a unique index", unique, want.Unique}} {
		slices.Sort(c.got)
		if sorted := slices.Sorted(slices.Values(c.want)); !slices.Equal(c.got, sorted) {
			problems = append(problems, fmt.Sprintf("the %s are %q, want %q", c.what, c.got, sorted))
		}
	}
	slices.Sort(problems)
	return problems
}

// inPartialIndex is whether f is in a unique index with a condition.
func inPartialIndex(s *schema.Schema, f *schema.Field) bool {
	return slices.ContainsFunc(s.ParseIndexes(), func(idx *schema.Index) bool {
		return idx.Class == "UNIQUE" && idx.Where != "" &&
			slices.ContainsFunc(idx.Fields, func(o schema.IndexOption) bool { return o.DBName == f.DBName })
	})
}

// mayName is whether a column could hold an account id: any called as an id
// is, whatever its type, and any other but a flag, a time, a count, an enum
// or a fraction.
func mayName(f *schema.Field) bool {
	if strings.HasSuffix(f.Name, "ID") || strings.HasSuffix(f.Name, "By") {
		return true
	}
	t := f.IndirectFieldType
	switch t.Kind() {
	case reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Uint8, reflect.Uint16, reflect.Float32, reflect.Float64:
		return false
	}
	return t != reflect.TypeFor[time.Time]()
}
