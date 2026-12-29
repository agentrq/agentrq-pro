// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package accountdata

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq/backend/addon"
)

func reasons(t *testing.T, err error) []string {
	t.Helper()
	var r *addon.Refusal
	if !errors.As(err, &r) || r.Status != http.StatusUnprocessableEntity || r.Message != r.Reasons[0] {
		t.Fatalf("not a refusal of the file: %v", err)
	}
	return r.Reasons
}

func TestIDs(t *testing.T) {
	const id = int64(482467435371298817)
	if got := ParseID(FormatID(id)); got != id {
		t.Errorf("read back as %d", got)
	}
	if FormatID(0) != "" || ParseID("") != 0 {
		t.Error("no id is not an empty text")
	}
	for _, s := range []string{"-", "../x", " " + FormatID(id), "0", "zzzzzzzzzzzzzzzzzzzz"} {
		if got := ParseID(s); got != -1 {
			t.Errorf("%q is read as %d", s, got)
		}
	}
}

func TestRead(t *testing.T) {
	var v struct{ Names []string }
	if err := Read("teams", json.RawMessage(`{"names":["a","b"]}`), 4, &v); err != nil || !slices.Equal(v.Names, []string{"a", "b"}) {
		t.Errorf("read %v, %v", v, err)
	}
	if got := reasons(t, Read("teams", json.RawMessage(`{"names":[null,null,null]}`), 3, &v)); got[0] != "the teams section holds more than 3 records, the most an import takes" {
		t.Errorf("too many: %v", got)
	}
	if got := reasons(t, Read("teams", json.RawMessage(`{"names":7}`), 3, &v)); got[0] != "the teams section cannot be read" {
		t.Errorf("another shape: %v", got)
	}
}

// What is in a text is no item, however it is escaped, and neither are an
// object's fields.
func TestItems(t *testing.T) {
	for data, want := range map[string]int{
		`null`: 0, `{}`: 1, `{"a":1,"b":2,"c":"[,,,]"}`: 1, `[1,2,3]`: 3, `[{},{"a":[]}]`: 5,
		`{"a":"\"[,","b":"\\"}`: 1, `]`: 0, `,`: 0,
	} {
		if got := items([]byte(data)); got != want {
			t.Errorf("%s has %d, want %d", data, got, want)
		}
	}
}

func TestTimes(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	hour := time.Hour
	if Old(now, time.Time{}) || !Old(now, now) || Old(now.Add(hour), now) || !Old(time.Time{}, now) {
		t.Error("what is from before the cutoff is told wrong")
	}
	if At(time.Time{}, now) != now || At(now.Add(hour), now) != now || At(now.Add(-hour), now) != now.Add(-hour) {
		t.Error("a time of the file is taken wrong")
	}
}

func TestTexts(t *testing.T) {
	if HasNUL("a", "b") || !HasNUL("a", "b\x00") {
		t.Error("a NUL is told wrong")
	}
	if got := Names([]string{"a", "b"}); got != "a, b" {
		t.Error(got)
	}
	if got := Names(strings.Split("abcdefg", "")); got != "a, b, c, d, e and 2 more" {
		t.Error(got)
	}
	if Some(1, "member", "members") != "1 member" || Some(0, "member", "members") != "0 members" {
		t.Error("a number is written wrong")
	}
}

func TestProblems(t *testing.T) {
	var p Problems
	if err := p.Err(); err != nil {
		t.Errorf("with none: %v", err)
	}
	for range maxProblems + 2 {
		p.Add("a %s", "problem")
	}
	if got := reasons(t, p.Err()); len(got) != maxProblems+1 || got[0] != "a problem" || got[maxProblems] != "and 2 more problems" {
		t.Errorf("%d: %v", len(got), got)
	}
}
