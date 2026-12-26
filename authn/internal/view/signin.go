// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package view

// SignInRequest is what a request to a sign-in route brings.
type SignInRequest struct {
	// Method is the route's: google, github or oauth2.
	Method string
	// ID is the oauth2 provider's, from the path; empty for the others.
	ID string
	// Code is what the provider sent the person back with.
	Code string
}

// SignInError is a sign-in route's refusal, as the server's own write one.
type SignInError struct {
	Error string `json:"error"`
}
