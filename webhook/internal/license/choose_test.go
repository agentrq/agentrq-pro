// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package license

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestDistinctKeepsOrderAndTakesEachKeyOnce(t *testing.T) {
	for _, c := range []struct{ own, server, want string }{
		{"", " server ", "server"},
		{" mine ", "server", "mine,server"},
		{"same", " same ", "same"},
		{" ", "", ""},
	} {
		if got := strings.Join(distinct([]string{c.own, c.server}), ","); got != c.want {
			t.Errorf("distinct(%q, %q) = %q, want %q", c.own, c.server, got, c.want)
		}
	}
}

func TestChooseTakesTheFirstKeyThatCovers(t *testing.T) {
	now := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	var tried []string
	covers := map[string]License{"forever": {}, "ended": {ExpiresAt: now.Add(-time.Hour)}, "later": {ExpiresAt: now.Add(time.Hour)}}
	cover := func(_, key string, _ []string, _ time.Time) (License, error) {
		tried = append(tried, key)
		if l, ok := covers[key]; ok {
			return l, nil
		}
		return License{}, ErrNotThisServer
	}
	for _, c := range []struct {
		keys  []string
		tried string
		want  error
	}{
		{[]string{"forged", "forever", "later"}, "forged,forever", nil},
		{[]string{"ended", "forever"}, "ended", nil},
		{[]string{"later"}, "later", nil},
		{[]string{"forged", "forged"}, "forged", ErrNotThisServer},
		{nil, "", ErrNoKey},
	} {
		tried = nil
		err := Choose(Choice{Keys: c.keys, Now: now, Cover: cover})
		if got := strings.Join(tried, ","); got != c.tried || !errors.Is(err, c.want) {
			t.Errorf("Choose(%q) tried %q and answered %v, want %q and %v", c.keys, got, err, c.tried, c.want)
		}
	}
}

func TestCheckSavedPassesNoKeyAndAnEndedOne(t *testing.T) {
	checked := 0
	check := func(key string, _ time.Time) (License, error) {
		checked++
		switch key {
		case "ended":
			return License{}, ErrNotCurrent
		case "good":
			return License{}, nil
		}
		return License{}, ErrNotThisAddOn
	}
	for key, want := range map[string]error{" ": nil, "good": nil, "ended": nil, "other": ErrNotThisAddOn} {
		if err := CheckSaved(key, time.Now(), check); !errors.Is(err, want) {
			t.Errorf("CheckSaved(%q) = %v, want %v", key, err, want)
		}
	}
	if checked != 3 {
		t.Errorf("checked %d keys: none is checked for no key", checked)
	}
}
