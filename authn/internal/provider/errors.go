// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package provider

type err string

func (e err) Error() string { return string(e) }

const (
	// ErrEmailNotVerified is a person whose provider has no verified address
	// for them. Accounts are matched by address, so such a sign-in is refused.
	ErrEmailNotVerified err = "no verified email address"
	// ErrExchange is a code the provider did not take.
	ErrExchange err = "oauth exchange"
	// ErrRead is an answer of the provider's that could not be read.
	ErrRead err = "could not be read"
	// ErrPlainHTTP is a provider that redirects from https to plain http, where
	// anybody on the network could read a token.
	ErrPlainHTTP err = "the provider redirects to plain http and must be set to its https address"
	// ErrRedirects is a provider that redirects without end.
	ErrRedirects err = "too many redirects"
	// ErrGarbled is an answer that is not HTTP, or that redirects to no address.
	// What it holds is not said, as it could be a secret.
	ErrGarbled err = "the provider's answer is not valid"
	// ErrSettings is a provider nobody could sign in with.
	ErrSettings err = "is not valid"
)
