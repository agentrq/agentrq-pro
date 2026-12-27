// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package model

import (
	"slices"
	"strings"
	"sync"
	"testing"

	"gorm.io/gorm/schema"
)

// AccountColumns is written by hand, and the accounts are moved by it: a
// column a model has and the list lacks would be left behind.
func TestAccountColumnsAreTheModels(t *testing.T) {
	want := strings.Split(AccountColumns, ", ")
	slices.Sort(want)
	for _, m := range []any{&Account{}, &ServerAccount{}} {
		s, err := schema.Parse(m, &sync.Map{}, schema.NamingStrategy{})
		if err != nil {
			t.Fatal(err)
		}
		got := slices.Clone(s.DBNames)
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%T has the columns %v, AccountColumns %v", m, got, want)
		}
	}
}
