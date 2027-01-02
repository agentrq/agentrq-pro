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
		// Merges are the workspaces that become one with one of the same name
		// there, each before its forks, and Apart those that stay beside one.
		Merges []Merge
		Apart  []Kept
	}

	// Merge is two workspaces that become one: WorkspaceID moves and stays, and
	// takes in OtherID. What a person agrees to is all of it but Says.
	Merge struct {
		WorkspaceID, OtherID int64
		Name                 string
		// ForkOfID is the WorkspaceID of the merge the two are forks in, 0 for
		// none.
		ForkOfID int64
		// AllowsAll is whether the agent of the one that stays runs every command
		// without asking, which the other's did not.
		AllowsAll bool
		// Says are sentences on what else comes of it.
		Says []string
	}

	// Kept is a workspace that stays beside one of the same name, and why.
	// OtherName is what the one there is called from then on, if it is a
	// supervisor: an account has one. "" keeps its name.
	Kept struct{ Name, Why, OtherName string }

	// AccountMove is everything of the account From on its way to the account To.
	AccountMove struct {
		From, To int64
		// Supervisor is what a supervisor that was there, and is not merged, is
		// called from then on.
		Supervisor string
		// Merges are those the person agreed to: with any other, nothing moves.
		Merges []Merge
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
