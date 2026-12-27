// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package entity

// SetUp is what has Stripe tell a server what changes.
type SetUp struct {
	// Address is the server's, "https://agentrq.example.com".
	Address string
	Secret  SecretPlace
	// Replace makes a new webhook beside the one that is there, which goes
	// when this is done again.
	Replace bool
}

// SecretPlace is where the secret of the webhooks is kept.
type SecretPlace interface {
	// Of is the webhook whose secret is kept there, by Stripe's id; "" for none.
	Of() string
	// Reserve makes the place, and refuses one that is taken. Keep writes the
	// secret of the webhook id into it, and Drop has it be gone again.
	Reserve() error
	Keep(id, secret string) error
	Drop() error
}

// WasSetUp is what was done.
type WasSetUp struct {
	// Address is where Stripe sends the webhooks.
	Address string
	// Made is whether a webhook was made, Old how many others are there beside
	// it, and Removed how many of such are gone now.
	Made         bool
	Old, Removed int
}

const (
	// ErrAddress is none that Stripe can send to.
	ErrAddress err = "the server's address has to be like https://agentrq.example.com, with nothing after it, and reachable from the internet"
	// ErrSecretTold is a webhook whose secret is not kept where it was said.
	ErrSecretTold err = "Stripe has a webhook for this server already, and tells its secret only once. Name the file that this wrote its secret into, or make a new webhook with -replace and a new file"
	// ErrPlaceTaken is a file that is there already.
	ErrPlaceTaken err = "the file for the secret is there already, and is not overwritten: name another, or move it away"
	// ErrOldEndpoint is one that stays although it was replaced.
	ErrOldEndpoint err = "the old webhook could not be deleted; run this again, or delete it in Stripe"
)
