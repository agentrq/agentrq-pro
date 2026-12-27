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
// counted.
type Preview struct {
	Shorter bool
	Tasks   int64
	All     bool
}

// Limit is the system default for a kind.
type Limit struct {
	Kind  Kind
	Value Value
	// DeletesFrom is when it begins to delete, if it does and has not yet.
	DeletesFrom time.Time
}

// Change is a system default to set, Unlimited to remove it.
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

// Limits are the system defaults that are set, and every kind there is.
type Limits struct {
	Set   []Limit
	Kinds []Kind
}
