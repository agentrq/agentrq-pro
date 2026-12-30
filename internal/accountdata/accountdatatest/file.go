// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package accountdatatest

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/agentrq/agentrq/backend/addon"
)

// File is an addon.DataFileWriter that keeps what is written, and refuses what
// the server's does: a name used twice, or a list added to after another began.
type File struct {
	// Fails is the error of writing the list or value Failing.
	Failing string
	Fails   error
	// Most is how many records the largest Add had.
	Most int

	names  []string
	values map[string]json.RawMessage
	lists  map[string][]json.RawMessage
}

var _ addon.DataFileWriter = (*File)(nil)

func (f *File) begin(name string) error {
	if name == f.Failing {
		return f.Fails
	}
	for _, had := range f.names {
		if had == name {
			return fmt.Errorf("%q is written twice", name)
		}
	}
	f.names = append(f.names, name)
	return nil
}

// Add is addon.DataFileWriter's.
func (f *File) Add(list string, records ...any) error {
	if len(f.names) == 0 || f.names[len(f.names)-1] != list || f.lists[list] == nil {
		if err := f.begin(list); err != nil {
			return err
		}
		if f.lists == nil {
			f.lists = map[string][]json.RawMessage{}
		}
		f.lists[list] = []json.RawMessage{}
	}
	f.Most = max(f.Most, len(records))
	for _, r := range records {
		b, err := json.Marshal(r)
		if err != nil {
			return err
		}
		f.lists[list] = append(f.lists[list], b)
	}
	return nil
}

// Set is addon.DataFileWriter's.
func (f *File) Set(name string, value any) error {
	if err := f.begin(name); err != nil {
		return err
	}
	b, err := json.Marshal(value)
	if f.values == nil {
		f.values = map[string]json.RawMessage{}
	}
	f.values[name] = b
	return err
}

// Names are the lists and values, in the order they were written.
func (f *File) Names() []string { return f.names }

// Records are how many each list has.
func (f *File) Records() map[string]int {
	out := map[string]int{}
	for name, list := range f.lists {
		out[name] = len(list)
	}
	return out
}

// Data is the file's data, a JSON object.
func (f *File) Data() string {
	parts := make([]string, len(f.names))
	for i, name := range f.names {
		value := string(f.values[name])
		if list, is := f.lists[name]; is {
			b, _ := json.Marshal(list)
			value = string(b)
		}
		parts[i] = fmt.Sprintf("%q:%s", name, value)
	}
	return "{" + strings.Join(parts, ",") + "}"
}
