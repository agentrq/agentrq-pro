// Copyright 2027 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package entity

type (
	// Staying are things that stay with the organization an account's move
	// leaves, as one list.
	Staying struct {
		Title string
		Names []string
	}

	// MovePreview is what the move of everything of an account would be like.
	MovePreview struct {
		// Name is the organization's it goes to, which is typed to confirm it.
		Name string
		// Refusals are why it cannot be moved, none when it can.
		Refusals []string
		Staying  []Staying
		// LosesGitLab is whether its GitLab connection is removed: an account has
		// one, and the other has its own.
		LosesGitLab bool
	}

	// MoveStatus is how far the latest move from an account is.
	MoveStatus struct {
		// State is one of addon.AccountMoveNone and the ones beside it.
		State string
		// To is the account it goes to, and Why the sentence of one that failed.
		To  int64
		Why string
	}
)
