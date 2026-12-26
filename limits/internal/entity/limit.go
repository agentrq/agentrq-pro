// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package entity is what the limits add-on's controller works on.
package entity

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
	Category         Category
}

// Limit is the system default for a kind.
type Limit struct {
	Kind  Kind
	Value Value
}

// Change is a system default to set, Unlimited to remove it.
type Change struct {
	Kind  string
	Value Value
	// Was is the value it is set over, as whoever sets it saw it, and nil to
	// set it whatever it is now.
	Was *Value
}

// Limits are the system defaults that are set, and every kind there is.
type Limits struct {
	Set   []Limit
	Kinds []Kind
}
