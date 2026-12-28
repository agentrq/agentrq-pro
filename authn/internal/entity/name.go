// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package entity

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxName is the longest name an organization may be given.
const MaxName = 60

// address is what an email program makes a link of.
var address = regexp.MustCompile(`(?i)://|www\.|[\pL\pN-][.。．｡]\pL{2,}|\d+\.\d+\.\d+\.\d+`)

// HasAddress is whether an email that says name would have a link in it, read
// as it shows: a mark draws nothing of its own between the letters.
func HasAddress(name string) bool {
	return address.MatchString(strings.Map(func(r rune) rune {
		if unicode.Is(unicode.M, r) {
			return -1
		}
		return r
	}, name))
}

// CleanName is typed as the name of an organization, without the space around
// it: 1 to MaxName characters. Not ok for one that would send a link, hides or
// turns text, shows nothing, or is what every organization begins as.
func CleanName(typed string) (name string, ok bool) {
	name = strings.TrimSpace(typed)
	if utf8.RuneCountInString(name) > MaxName || strings.EqualFold(name, PersonalName) || HasAddress(name) {
		return "", false
	}
	seen := false
	for _, r := range name {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Co, unicode.Zl, unicode.Zp, unicode.Other_Default_Ignorable_Code_Point) {
			return "", false
		}
		// U+2800, the empty braille cell, is a symbol that shows nothing.
		seen = seen || r != '\u2800' && unicode.In(r, unicode.L, unicode.N, unicode.P, unicode.S)
	}
	return name, seen
}
