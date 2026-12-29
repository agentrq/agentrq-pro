// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package accountdata is what the add-ons share to write their section of an
// account's data export, and to read one back: the file is whatever somebody
// uploaded.
package accountdata

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/agentrq/agentrq/backend/addon"
	"github.com/mustafaturan/monoflake"
)

// maxProblems is how many problems a refused section names; the rest are
// counted in one more line.
const maxProblems = 50

// FormatID is id as a section writes it: "" for none.
func FormatID(id int64) string {
	if id == 0 {
		return ""
	}
	return monoflake.ID(id).String()
}

// ParseID is s as an id: 0 for "", and -1 for one no server writes.
func ParseID(s string) int64 {
	if s == "" {
		return 0
	}
	id := monoflake.IDFromBase62(s).Int64()
	if id > 0 && monoflake.ID(id).String() == s {
		return id
	}
	return -1
}

// Read reads a section's data, the one called name, into v. It refuses one
// that is not of v's shape, or has more than most items, before it makes any
// of them: a few bytes of the file can cost a hundred in memory.
func Read(name string, data json.RawMessage, most int, v any) error {
	if n := items(data); n > most {
		return refusal([]string{fmt.Sprintf("the %s section holds more than %d records, the most an import takes", name, most)})
	}
	if err := json.Unmarshal(data, v); err != nil {
		return refusal([]string{fmt.Sprintf("the %s section cannot be read", name)})
	}
	return nil
}

// items is at least how many objects, and elements of arrays, data holds, which
// is valid JSON.
func items(data []byte) (n int) {
	var arrays []bool // of what is open, whether it is an array
	quoted := false
	for i := 0; i < len(data); i++ {
		c := data[i]
		switch {
		case quoted && c == '\\':
			i++
		case c == '"':
			quoted = !quoted
		case quoted:
		case c == '[' || c == '{':
			arrays = append(arrays, c == '[')
			n++
		case (c == ']' || c == '}') && len(arrays) > 0:
			arrays = arrays[:len(arrays)-1]
		case c == ',' && len(arrays) > 0 && arrays[len(arrays)-1]:
			n++
		}
	}
	return n
}

// Old is whether something made at t is from before the cutoff, the export
// time of the file the account imported last, and so stays out; with a cutoff,
// so does one that does not say when it was made.
func Old(t, cutoff time.Time) bool { return !cutoff.IsZero() && !t.After(cutoff) }

// At is t, or now where the file leaves it out or names a time to come.
func At(t, now time.Time) time.Time {
	if t.IsZero() || t.After(now) {
		return now
	}
	return t.UTC()
}

// HasNUL is whether any of s holds a NUL, which Postgres refuses in text.
func HasNUL(s ...string) bool {
	return slices.ContainsFunc(s, func(v string) bool { return strings.ContainsRune(v, 0) })
}

// Names lists names for a person, the first few of many.
func Names(names []string) string {
	const most = 5
	if len(names) <= most {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(names[:most], ", "), len(names)-most)
}

// Some is n of a thing as a person reads it: "1 member", "2 members".
func Some(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// Problems are why a section is refused.
type Problems struct {
	all  []string
	more int
}

// Add adds a problem.
func (p *Problems) Add(format string, args ...any) {
	if len(p.all) == maxProblems {
		p.more++
		return
	}
	p.all = append(p.all, fmt.Sprintf(format, args...))
}

// Err is the refusal of a file with these problems, nil when there are none.
func (p *Problems) Err() error {
	if len(p.all) == 0 {
		return nil
	}
	all := p.all
	if p.more > 0 {
		all = append(slices.Clone(all), fmt.Sprintf("and %d more problems", p.more))
	}
	return refusal(all)
}

func refusal(reasons []string) error {
	return &addon.Refusal{Status: http.StatusUnprocessableEntity, Message: reasons[0], Reasons: reasons}
}
