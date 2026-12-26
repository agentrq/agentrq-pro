// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package model is how the limits add-on's table holds its rows, and what it
// reads of the server's.
package model

import "time"

// SystemDefault is the plan of a limit that is no plan's: the system's own.
const SystemDefault int16 = 0

// What a limit's value says when it is no number, as stored: never changed.
const (
	// Unlimited is no limit.
	Unlimited int64 = -1
	// Default is the system default's value, for a plan's limit.
	Default int64 = -2
)

// Limit is how many of a kind an organization may have.
type Limit struct {
	ID        int64     `gorm:"primaryKey;autoIncrement:false"`
	CreatedAt time.Time `gorm:"not null"`
	UpdatedAt time.Time `gorm:"not null"`
	// Plan is SystemDefault, or the plan the limit is of. This release reads
	// and writes the system's alone, and leaves any other as it is.
	Plan int16 `gorm:"not null;uniqueIndex:uk_addon_limits_limits_plan_kind,priority:1"`
	// Kind is the key of a limit.Kind.
	Kind string `gorm:"type:varchar(32);not null;uniqueIndex:uk_addon_limits_limits_plan_kind,priority:2"`
	// Value is a number from 0 on, Unlimited or Default.
	Value int64 `gorm:"not null"`
	// PerPerson is whether a plan's number is for each person paid for.
	PerPerson bool `gorm:"not null;default:false"`
}

// TableName is the limits' table: an add-on's are addon_<add-on>_<table>.
func (Limit) TableName() string { return "addon_limits_limits" }

// Job is a job that one server at a time does. The times are seconds, which
// compare alike on every database.
type Job struct {
	Name      string    `gorm:"type:varchar(32);primaryKey"`
	CreatedAt time.Time `gorm:"not null"`
	// NextAt is from when on it is to be done again.
	NextAt int64 `gorm:"not null"`
	// Run is the id of the run that does it, until HeldUntil, unless it says
	// that it goes on.
	Run       int64 `gorm:"not null"`
	HeldUntil int64 `gorm:"not null"`
	// SeenAt is when a server last looked at it: none does while the add-on
	// is off.
	SeenAt int64 `gorm:"not null;default:0"`
}

// TableName is the jobs' table.
func (Job) TableName() string { return "addon_limits_jobs" }

// Change is a row to set, Value Unlimited to remove it, over Was: nil for
// whatever it holds.
type Change struct {
	Limit
	Was *int64
}

// Outcome is what a Change did: whether it wrote, and over which value.
type Outcome struct {
	Before  int64
	Written bool
}

// Session is what is read of the server's sessions, an agent's on a machine.
type Session struct {
	UserID       int64
	Kind, Status string
}

// TableName is the sessions' table.
func (Session) TableName() string { return "sessions" }

// SignInKind is the kind of a session that signs an agent in, and is no agent.
const SignInKind = "acp-login"

// ActiveStatuses are the statuses of an agent that runs, or is about to.
var ActiveStatuses = []string{"starting", "running"}

// Machine is what is read of the server's machines.
type Machine struct{ UserID int64 }

// TableName is the machines' table.
func (Machine) TableName() string { return "machines" }
