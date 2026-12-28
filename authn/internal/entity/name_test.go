// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package entity

import (
	"strings"
	"testing"
)

func TestAnOrganizationsName(t *testing.T) {
	sixty := strings.Repeat("é", 60)
	for typed, want := range map[string]string{
		"  Ada’s organization ":   "Ada’s organization",
		"A":                       "A",
		sixty:                     sixty,
		"Acme Inc.":               "Acme Inc.",
		"Müller & Söhne 2":        "Müller & Söhne 2",
		"Personal Finance":        "Personal Finance",
		"Agent Raccoon":           "Agent Raccoon",
		"Acme\u00a0Labs\u3000Two": "Acme Labs Two",
		"Café ☕\ufe0f":            "Café ☕\ufe0f",
	} {
		if got, ok := CleanName(typed); !ok || got != want {
			t.Errorf("%q: %q, %v, want %q", typed, got, ok, want)
		}
	}
	for why, typed := range map[string]string{
		"empty":                       "",
		"only spaces":                 " \u00a0 ",
		"one too long":                sixty + "e",
		"the name all begin with":     "Personal",
		"that name in capitals":       " PERSONAL ",
		"a link":                      "see https://evil",
		"a site":                      "evil.example",
		"www":                         "WWW.evil",
		"an address by numbers":       "at 10.0.0.1",
		"a full-width dot":            "evil．com",
		"two lines":                   "Acme\nOpen this",
		"a tab inside":                "Ac\tme",
		"a line separator":            "Ac\u2028me",
		"a paragraph separator":       "Ac\u2029me",
		"one that turns text":         "Ac\u202eme",
		"an unseen joiner":            "Ac\u200dme",
		"an unseen filler":            "\u3164",
		"a filler inside":             "Ac\u115fme",
		"private use":                 "Ac\ue000me",
		"only a mark":                 "\ufe0f",
		"a braille blank":             "\u2800\u2800",
		"one inside":                  "Ac\u2800me",
		"that name, a mark in it":     "Personal\ufe0f",
		"that name, a dot after":      "Personal.",
		"that name, in Cyrillic":      "Реrsonal",
		"that name, full width":       "Ｐｅｒｓｏｎａｌ",
		"ours":                        "AgentRQ",
		"ours inside another":         "The AgentRQ Team",
		"ours spelled apart":          "Agent-RQ Support",
		"ours, in other letters":      "Аgеnt RԚ",
		"ours, full width":            "ＡｇｅｎｔＲＱ",
		"ours, with accents":          "Ágént RQ",
		"ours, a capital of its own":  "Ɑgent RQ",
		"ours, another such capital":  "AgentƦQ",
		"that name, a capital i as l": "PersonaI",
		"a site, a mark in it":        "evil\ufe0f.com",
		"www, marks in it":            "www\ufe0f.evil\ufe0f.com",
	} {
		if got, ok := CleanName(typed); ok {
			t.Errorf("%s: %q is taken as %q", why, typed, got)
		}
	}
}
