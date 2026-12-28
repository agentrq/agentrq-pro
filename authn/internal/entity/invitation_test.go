// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package entity

import (
	"strings"
	"testing"
)

func TestCleanEmail(t *testing.T) {
	for typed, want := range map[string]string{
		" Ada@Example.com ": "ada@example.com", "\u212aai@example.com": "\u212aai@example.com", "ÉLAN@example.com": "Élan@example.com", "Ada <ada@example.com>": "", "ada": "", "": "", "a@b, c@d": "",
		strings.Repeat("a", 320) + "@example.com": "",
	} {
		if got, ok := CleanEmail(typed); got != want || ok != (want != "") {
			t.Errorf("%q is %q, %v", typed, got, ok)
		}
	}
}

func TestRoleOf(t *testing.T) {
	for name, want := range map[string]Role{"admin": RoleAdmin, "member": RoleMember, "unknown": RoleUnknown, "": RoleUnknown, "Admin": RoleUnknown} {
		if got := RoleOf(name); got != want {
			t.Errorf("%q is %v", name, got)
		}
	}
}

func TestTokens(t *testing.T) {
	a, b := NewToken(), NewToken()
	if a == b || len(a) != 43 || HashToken(a) == HashToken(b) || len(HashToken(a)) != 64 {
		t.Errorf("%s and %s", a, b)
	}
	if got := HashToken("abc"); got != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Errorf("the hash is %s", got)
	}
}

func TestMaskEmail(t *testing.T) {
	for email, want := range map[string]string{"ada@example.com": "a•••@example.com", "élan@example.com": "é•••@example.com", "@example.com": "•••", "": "•••"} {
		if got := MaskEmail(email); got != want {
			t.Errorf("%q is %q, want %q", email, got, want)
		}
	}
}
