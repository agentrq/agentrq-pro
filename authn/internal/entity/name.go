// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package entity

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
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

// alike are letters of other scripts drawn as Latin ones, those most used to
// pass for another name.
var alike = map[rune]rune{
	'А': 'a', 'а': 'a', 'Α': 'a', 'α': 'a', 'ɑ': 'a', 'Е': 'e', 'е': 'e', 'Ε': 'e',
	'ɡ': 'g', 'ց': 'g', 'Ԍ': 'g', 'ԍ': 'g', 'Ν': 'n', 'ո': 'n', 'Т': 't', 'т': 't', 'Τ': 't', 'τ': 't',
	'г': 'r', 'ʀ': 'r', 'Ԛ': 'q', 'ԛ': 'q', 'զ': 'q', 'Р': 'p', 'р': 'p', 'Ρ': 'p', 'ρ': 'p',
	'Ѕ': 's', 'ѕ': 's', 'О': 'o', 'о': 'o', 'Ο': 'o', 'ο': 'o', 'օ': 'o', 'Ӏ': 'l', 'ӏ': 'l',
}

// readsAs is name as a person reads it: its letters and digits alone, small,
// without accents, a look-alike as the letter it passes for.
func readsAs(name string) string {
	return strings.Map(func(r rune) rune {
		if l, ok := alike[r]; ok {
			return l
		}
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			r = unicode.ToLower(r)
			if l, ok := alike[r]; ok {
				return l
			}
			return r
		}
		return -1
	}, norm.NFKD.String(name))
}

// CleanName is typed as the name of an organization, without the space around
// it: 1 to MaxName characters. Not ok for one that would send a link, hides or
// turns text, shows nothing, or reads as what every organization begins as or
// as our own name: an invitation would seem to be to theirs, or from us.
func CleanName(typed string) (name string, ok bool) {
	// One kind of space, as an email shows it.
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Zs, r) {
			return ' '
		}
		return r
	}, typed))
	reads := readsAs(name)
	if utf8.RuneCountInString(name) > MaxName || strings.ReplaceAll(reads, "i", "l") == readsAs(PersonalName) || strings.Contains(reads, "agentrq") || HasAddress(name) {
		return "", false
	}
	seen := false
	for _, r := range name {
		// U+2800, the empty braille cell, is a symbol that shows nothing.
		if r == '\u2800' || unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Co, unicode.Zl, unicode.Zp, unicode.Other_Default_Ignorable_Code_Point) {
			return "", false
		}
		seen = seen || unicode.In(r, unicode.L, unicode.N, unicode.P, unicode.S)
	}
	return name, seen
}
