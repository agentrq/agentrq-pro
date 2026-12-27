// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package model

import "testing"

// Every type has a table of its own, and no other number has one.
func TestTable(t *testing.T) {
	seen := map[string]bool{}
	for _, of := range []ObjectType{
		ObjectWorkspace, ObjectMachine, ObjectPano, ObjectSkill, ObjectEvent, ObjectWorkflow, ObjectHook, ObjectHookRegistration,
	} {
		if name := of.Table(); name == "" || seen[name] {
			t.Errorf("%d is in %q", of, name)
		} else {
			seen[name] = true
		}
	}
	if name := ObjectType(0).Table(); name != "" || len(seen) != 8 {
		t.Errorf("%q, %d tables", name, len(seen))
	}
}
