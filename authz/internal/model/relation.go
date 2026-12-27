// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package model is how the authorization add-on's table holds its rows.
package model

import "time"

// ObjectType is the kind of an object, as stored: appended, never renumbered.
type ObjectType int16

const (
	ObjectWorkspace        ObjectType = 1
	ObjectMachine          ObjectType = 2
	ObjectPano             ObjectType = 3
	ObjectSkill            ObjectType = 4
	ObjectEvent            ObjectType = 5
	ObjectWorkflow         ObjectType = 6
	ObjectHook             ObjectType = 7
	ObjectHookRegistration ObjectType = 8
)

// Relation says which organization an object belongs to. An object has one.
//
// Only what an account has at its top level has one: a task, a message and a
// file follow their workspace.
type Relation struct {
	// ID is the database's own: a hook writes rows while the add-on is off,
	// when it has no Host to ask for one.
	ID             int64      `gorm:"primaryKey;autoIncrement"`
	CreatedAt      time.Time  `gorm:"not null"`
	OrganizationID int64      `gorm:"not null;index:idx_addon_authz_relations_organization_id"`
	ObjectType     ObjectType `gorm:"not null;uniqueIndex:uk_addon_authz_relations_object_type_object_id,priority:1"`
	ObjectID       int64      `gorm:"not null;uniqueIndex:uk_addon_authz_relations_object_type_object_id,priority:2"`
}

// FillID is the id of the one Fill row.
const FillID = 1

// Fill is there once every object was given its organization, by the first
// start that did. The relations do not say it: the hooks write some before.
type Fill struct {
	ID        int64     `gorm:"primaryKey;autoIncrement:false"`
	CreatedAt time.Time `gorm:"not null"`
}

// Counts are the objects a RelateAll of the controller's compared, those with a
// relation, and the relations it Created and Deleted.
type Counts struct {
	Objects, Related, Created, Deleted int64
	// First is whether no RelateAll was ever completed before this one.
	First bool
}

// TableName is the fill's table.
func (Fill) TableName() string { return "addon_authz_fills" }

// TableName is the relations' table: an add-on's are addon_<add-on>_<table>.
func (Relation) TableName() string { return "addon_authz_relations" }
