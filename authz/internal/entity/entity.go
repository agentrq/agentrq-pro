// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package entity holds what the authorization add-on's handler and controller
// pass each other.
package entity

// ObjectType is the kind of an object, by the server's name for it.
type ObjectType string

const (
	ObjectWorkspace        ObjectType = "workspace"
	ObjectMachine          ObjectType = "machine"
	ObjectPano             ObjectType = "pano"
	ObjectSkill            ObjectType = "skill"
	ObjectEvent            ObjectType = "event"
	ObjectWorkflow         ObjectType = "workflow"
	ObjectHook             ObjectType = "hook"
	ObjectHookRegistration ObjectType = "hookRegistration"
)

// ObjectTypes are every type there is, in the order they are worked through. A
// test fails on one of the server's left out.
var ObjectTypes = []ObjectType{
	ObjectWorkspace, ObjectMachine, ObjectPano, ObjectSkill, ObjectEvent, ObjectWorkflow, ObjectHook, ObjectHookRegistration,
}

// Counts are the objects a RelateAll compared, those with a relation that
// counts, and the relations it Created and Deleted.
type Counts struct {
	Objects, Related, Created, Deleted int64
	// First is whether no RelateAll was ever completed before this one.
	First bool
}

// Request asks whether the person UserID may do what Scope, a route's name,
// says with an object. ObjectType is empty when it names none.
// OrganizationID is the one they work in.
type Request struct {
	UserID, OrganizationID int64
	// AccountID is the account the request works on, UserID's own when 0.
	AccountID  int64
	Scope      string
	ObjectType ObjectType
	ObjectID   int64
}
