// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package entity

// SetUp is what has Stripe tell a server what changes.
type SetUp struct {
	// Address is the server's, "https://agentrq.example.com".
	Address string
	Secret  SecretPlace
	// Replace makes a new webhook in place of one that is there.
	Replace bool
}

// SecretPlace is where the secret of the webhooks is kept.
type SecretPlace interface {
	// There is whether something is kept there.
	There() bool
	// Reserve makes the place, and refuses one that is taken. Keep writes the
	// secret into it, and Drop has it be gone again.
	Reserve() error
	Keep(secret string) error
	Drop() error
}

// WasSetUp is what was done.
type WasSetUp struct {
	// Address is where Stripe sends the webhooks.
	Address string
	// Made is whether a webhook was made, and Replaced how many went for it.
	Made     bool
	Replaced int
}

const (
	// ErrAddress is none that Stripe can send to.
	ErrAddress err = "the server's address has to be like https://agentrq.example.com, with nothing after it, and reachable from the internet"
	// ErrSecretTold is a webhook whose secret is not kept where it was said.
	ErrSecretTold err = "Stripe has a webhook for this server already, and tells its secret only once. Name the file that has it, or run this again with -replace to make a new webhook with a new secret"
	// ErrPlaceTaken is a file that is there already.
	ErrPlaceTaken err = "the file for the secret is there already, and is not overwritten: name another, or move it away"
	// ErrOldEndpoint is one that stays beside the new one.
	ErrOldEndpoint err = "the new webhook is made and its secret is in the file, but the old one could not be deleted: delete it in Stripe, under Developers, Webhooks"
)
