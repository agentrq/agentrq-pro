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
		" Ada@Example.com ": "ada@example.com", "Ada <ada@example.com>": "", "ada": "", "": "", "a@b, c@d": "",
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
