// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package entity

// Move is an account that got NewID in place of OldID.
type Move struct {
	OldID, NewID int64
}

// Moved is what a move of the accounts between the two tables did.
type Moved struct {
	// Accounts is how many it moved, Deleted those among them that were
	// deleted.
	Accounts, Deleted int64
	// Done is whether it moved the accounts, if only none: false when they
	// were where they are to be.
	Done bool
	// DroppedEmpty is whether it dropped a server's table that had nobody in
	// it but root, beside the accounts in the add-on's.
	DroppedEmpty bool
}

// Counts are what a start compared, the accounts with their Personal
// organizations and the admins of those, and how many organizations it
// Created.
type Counts struct {
	Accounts, Members, Organizations, Created int64
}

// View is a view of the database: Uses is whether its text names the table
// that is to be dropped.
type View struct {
	Name string
	Uses bool
}
