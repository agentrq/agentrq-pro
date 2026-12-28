// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package entity holds what the sign-in add-on's handler and controller pass
// each other.
package entity

// Provider names one of the ways to sign in.
type Provider struct {
	// Method is one of the Method constants.
	Method string
	// ID is an OAuth2 provider's id; empty for Google and GitHub.
	ID string
}

// The methods, which the server's audit lines name too.
const (
	MethodGoogle = "google"
	MethodGitHub = "github"
	MethodOAuth2 = "oauth2"
)

// Key is the provider's own name, which its sign-ins are started under. A
// provider an admin adds is never taken for Google or GitHub, whatever its id.
func (p Provider) Key() string {
	if p.Method == MethodOAuth2 {
		return p.Method + ":" + p.ID
	}
	return p.Method
}

// Offer is what the login page offers.
type Offer struct {
	Google bool
	GitHub bool
	// OAuth2 are the providers an admin added, in their order.
	OAuth2 []OAuth2Offer
}

// OAuth2Offer is the button of a provider an admin added.
type OAuth2Offer struct {
	ID      string
	Name    string
	IconURL string
}

// AuthURLRequest asks where to send a person to sign in with Provider. State
// comes back from it, at CallbackURL.
type AuthURLRequest struct {
	Provider    Provider
	State       string
	CallbackURL string
}

// SignInRequest is what a provider's callback brings. CallbackURL is the one
// the sign-in was sent with.
type SignInRequest struct {
	Provider    Provider
	Code        string
	CallbackURL string
	// SignUpRegion is the server's region when the person chose to sign up in
	// it.
	SignUpRegion string
	// Invitation are the tokens of the invitation the person says yes to by
	// signing in: the first that is one counts. None for any other sign-in.
	Invitation []string
}

// Wait is what a yes to an invitation waits for, as its page is told.
type Wait string

const (
	// WaitSeat is a free seat, and WaitChange that the seats were changed.
	WaitSeat   Wait = "seat"
	WaitChange Wait = "change"
)

// SignedIn is a sign-in that is done.
type SignedIn struct {
	Account Account
	// Joined is the account of the organization the person said yes to; 0
	// when they are not in it, as with another address than the invited one.
	Joined int64
	// Waits is why they said yes and are not in yet, with the invitation open.
	Waits Wait
	// Asks is whether they are to be asked about an invitation that they have
	// not answered.
	Asks bool
}

// Person is who a provider says signs in, at an address it has verified.
type Person struct {
	Email        string
	Name         string
	Picture      string
	SignUpRegion string
}

// Account is the account a person signs in to.
type Account struct {
	ID      int64
	Email   string
	Name    string
	Picture string
}
