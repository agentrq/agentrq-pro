// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package accountdatatest

import (
	"errors"
	"maps"
	"slices"
	"testing"
)

// It writes what the server does, and refuses what the server does.
func TestFile(t *testing.T) {
	f := &File{}
	if err := errors.Join(f.Set("a", 1), f.Add("b"), f.Add("b", 1, 2), f.Add("b", 3), f.Add("c")); err != nil {
		t.Fatal(err)
	}
	if got := f.Data(); got != `{"a":1,"b":[1,2,3],"c":[]}` || f.Most != 2 || !maps.Equal(f.Records(), map[string]int{"b": 3, "c": 0}) || !slices.Equal(f.Names(), []string{"a", "b", "c"}) {
		t.Errorf("wrote %s, %d at a time, %v", got, f.Most, f.Records())
	}
	unwritable := func() {}
	if f.Add("b", 4) == nil || f.Set("a", 2) == nil || f.Add("d", unwritable) == nil || f.Set("e", unwritable) == nil {
		t.Error("wrote a name twice, or what is no JSON")
	}
	down := errors.New("down")
	if f := (&File{Failing: "x", Fails: down}); !errors.Is(f.Set("x", 1), down) || !errors.Is(f.Add("x"), down) {
		t.Error("the one to fail does not")
	}
}
