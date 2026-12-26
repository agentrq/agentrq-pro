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

// Request asks whether the person UserID may do what Scope, a route's name,
// says with an object. ObjectType is empty when it names none.
type Request struct {
	UserID     int64
	Scope      string
	ObjectType ObjectType
	ObjectID   int64
}
