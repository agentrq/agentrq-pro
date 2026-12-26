// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

type err string

func (e err) Error() string { return string(e) }

const (
	// ErrNotFound is an organization or an account that is not there.
	ErrNotFound err = "not found"
	// ErrCounts is a start after which some account would have no Personal
	// organization of its own, or not be its admin.
	ErrCounts err = "the accounts and their Personal organizations do not match"
)
