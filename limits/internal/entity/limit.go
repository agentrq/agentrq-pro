// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package entity is what the limits add-on's controller works on.
package entity

import "time"

// Value is how many of a thing there may be: a number from 0 to MaxValue, or
// one of the values below.
type Value int64

const (
	// Unlimited is no limit.
	Unlimited Value = -1
	// Default is the system default's value, for a plan's limit.
	Default Value = -2
	// Unknown is a value nobody can set.
	Unknown Value = -3

	// MaxValue is the largest number a limit can be.
	MaxValue Value = 1_000_000
)

// Category is the heading a kind is shown under.
type Category struct{ Title, Help string }

// Kind is a thing that can have a limit.
type Kind struct {
	Key, Label, Help string
	// Unit is what its number counts, "" where the label says it.
	Unit     string
	Category Category
	// Least is the smallest number it can be, and Deletes whether a lower one
	// deletes something.
	Least   Value
	Deletes bool
}

// Preview is what a number of days would delete: nothing unless it is Shorter
// than the time now, else Tasks finished tasks, or more unless All were
// counted. While the plans are away nothing goes, and nothing is counted.
type Preview struct {
	Shorter bool
	// Days is the number of days itself: a plan may follow the system default.
	Days  int64
	Tasks int64
	All   bool
	// PlansAway is as in Limits.
	PlansAway bool
}

// Limit is the system default for a kind, or a plan's own limit.
type Limit struct {
	Kind  Kind
	Value Value
	// DeletesFrom is when it begins to delete, if it does and has not yet.
	DeletesFrom time.Time
}

// Change is a limit to set. Unlimited removes a system default, and Default has
// a plan follow the system's.
type Change struct {
	Kind  string
	Value Value
	// Was is the value it is set over, as whoever sets it saw it, and nil to
	// set it whatever it is now.
	Was *Value
}

// Outcome is what a Change did: whether it wrote, and over which value.
type Outcome struct {
	Before  Value
	Written bool
}

// Limits are the system defaults that are set, or a plan's own limits, and every
// kind there is. With the system's come the Plans there are.
type Limits struct {
	Set   []Limit
	Kinds []Kind
	Plans []Plan
	// PlansAway is whether organizations have plans that nobody can be asked
	// for now: nothing is deleted then.
	PlansAway bool
}

// Plan is a plan, and its own limits. Agents are for each person, 0 for a plan
// that says no number.
type Plan struct {
	ID     int16
	Name   string
	Agents int64
	Set    []Limit
}

// Impact is what numbers mean for a plan: how many Organizations are on it, and
// how many of them have more than allowed then, by kind. All is whether
// everybody was counted.
type Impact struct {
	Organizations int64
	Over          map[string]int64
	All           bool
}

// Membership is an account that somebody works on, and the organization that it
// is in.
type Membership struct{ ID, OrganizationID int64 }
