// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package model

// ObjectTypes are every type there is, in the order they are worked through. A
// test fails on one of the server's left out.
var ObjectTypes = []ObjectType{
	ObjectWorkspace, ObjectMachine, ObjectPano, ObjectSkill, ObjectEvent, ObjectWorkflow, ObjectHook, ObjectHookRegistration,
}

// Table is the server's table the objects of type t are in, each with its
// owner in user_id; "" for a type that is none.
func (t ObjectType) Table() string {
	switch t {
	case ObjectWorkspace:
		return "workspaces"
	case ObjectMachine:
		return "machines"
	case ObjectPano:
		return "pano_docs"
	// A skill of before they were the account's, too: the server moves it
	// there under the id it has.
	case ObjectSkill:
		return "skills"
	case ObjectEvent:
		return "events"
	case ObjectWorkflow:
		return "workflows"
	case ObjectHook:
		return "hooks"
	case ObjectHookRegistration:
		return "hook_registrations"
	}
	return ""
}
