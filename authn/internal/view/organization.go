// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package view is what the sign-in add-on's REST routes answer.
package view

import "time"

// Organization is an organization with its people.
type Organization struct {
	ID string `json:"id"`
	// Name is Personal for the one everyone has of their own.
	Name string `json:"name"`
	// Unnamed is one with no name of its own, which nobody is invited to.
	Unnamed bool `json:"unnamed,omitempty"`
	// Plan is licensed, or unknown where another add-on has the plans.
	Plan string `json:"plan"`
	// LicenseType is commercial or noncommercial, beside a licensed plan.
	LicenseType string `json:"licenseType,omitempty"`
	// InvitePeople is whether anybody can be invited on this server.
	InvitePeople bool `json:"invitePeople"`
	// People are those in the organization and those invited, Invited the
	// latter alone, all of one moment, and Seats how many may be; 0 is no
	// limit. SeatsUnknown is that nobody can say it now, and nobody joins.
	// PlansURL is the page of the web app where there are more, where there is a
	// limit.
	People       int64 `json:"people"`
	Invited      int64 `json:"invited"`
	Seats        int64 `json:"seats"`
	SeatsUnknown bool  `json:"seatsUnknown,omitempty"`
	// Ordered are the seats of an order that is not paid yet.
	Ordered  int64    `json:"ordered,omitempty"`
	PlansURL string   `json:"plansUrl,omitempty"`
	Members  []Member `json:"members"`
	// Deletable is whether the person who asks may delete it.
	Deletable bool `json:"deletable,omitempty"`
}

// DeleteRequest asks for the organization to be deleted, with its name as the
// person typed it.
type DeleteRequest struct {
	Name string `json:"name"`
}

// Member is a person in an organization.
type Member struct {
	UserID  string `json:"userId"`
	Name    string `json:"name"`
	Email   string `json:"email"`
	Picture string `json:"picture"`
	// Role is admin or member.
	Role string `json:"role"`
	// Founder is whose organization it is, who stays its admin.
	Founder bool `json:"founder,omitempty"`
	// JoinedAt is since when they are in it.
	JoinedAt time.Time `json:"joinedAt"`
}

// OrganizationResponse is one organization.
type OrganizationResponse struct {
	Organization Organization `json:"organization"`
	// AccountID is the person's account in an organization just made.
	AccountID string `json:"accountId,omitempty"`
}

// CreateRequest asks for an organization, with no name for one's own where
// there is none.
type CreateRequest struct {
	Name string `json:"name"`
}

// MoveAccountRequest asks for everything of the account worked on to go to
// another organization: AccountID is the person's account there, and Name that
// organization's name, typed to confirm it. Merges are those of the preview,
// as it gave them: if they are others by then, nothing moves.
type MoveAccountRequest struct {
	AccountID string  `json:"accountId"`
	Name      string  `json:"name"`
	Merges    []Merge `json:"merges"`
}

// MovePreviewResponse is what such a move would be like.
type MovePreviewResponse struct {
	Name     string    `json:"name"`
	Refusals []string  `json:"refusals"`
	Staying  []Staying `json:"staying"`
	// LosesGitLab is whether the GitLab connection here is removed, as the other
	// account has one.
	LosesGitLab bool    `json:"losesGitLab"`
	Merges      []Merge `json:"merges"`
	Apart       []Kept  `json:"apart"`
}

// Merge is two workspaces of one name that become one: WorkspaceID moves and
// takes in OtherID. ForkOfID is the WorkspaceID of the merge they are forks in,
// and Says what else comes of it.
type Merge struct {
	WorkspaceID string   `json:"workspaceId"`
	OtherID     string   `json:"otherId"`
	Name        string   `json:"name"`
	ForkOfID    string   `json:"forkOfId,omitempty"`
	AllowsAll   bool     `json:"allowsAll"`
	Says        []string `json:"says"`
}

// Kept is a workspace that stays beside one of the same name, and why.
// OtherName is what the one there is called then, if that changes.
type Kept struct {
	Name      string `json:"name"`
	Why       string `json:"why"`
	OtherName string `json:"otherName,omitempty"`
}

// Staying is one list of what stays with the organization that is left.
type Staying struct {
	Title string   `json:"title"`
	Names []string `json:"names"`
}

// MoveStatusResponse is how far the latest one is: State is "", "stopping",
// "moved" or "failed".
type MoveStatusResponse struct {
	State     string `json:"state"`
	AccountID string `json:"accountId,omitempty"`
	Why       string `json:"why,omitempty"`
}

// MoveWorkspaceRequest asks for a workspace to go to another organization:
// AccountID is the person's account there.
type MoveWorkspaceRequest struct {
	AccountID string `json:"accountId"`
}

// Workplace is an account the person can work on: theirs in one organization.
type Workplace struct {
	AccountID string `json:"accountId"`
	// Name is the organization's: Personal for the person's own, and the name
	// of its owner for another still called that.
	Name string `json:"name"`
	// Role is admin or member.
	Role string `json:"role"`
	// Founder is whether the organization is their own, and goes with their
	// account.
	Founder bool `json:"founder,omitempty"`
}

// WorkplacesResponse are the accounts the person can work on, their own first.
type WorkplacesResponse struct {
	Accounts []Workplace `json:"accounts"`
	// CanCreate is whether the person may make an organization.
	CanCreate bool `json:"canCreate"`
	// Unsubscribed is the organization of theirs without a subscription that
	// keeps them from making another; absent when none does.
	Unsubscribed *Unsubscribed `json:"unsubscribed,omitempty"`
}

// Unsubscribed is an organization of the person's own without a subscription,
// and where it gets one.
type Unsubscribed struct {
	AccountID string `json:"accountId"`
	Name      string `json:"name"`
	URL       string `json:"url"`
}

// ErrorResponse is a refused request's body, as the server's own routes
// write one.
type ErrorResponse struct {
	Error Error `json:"error"`
}

// Error says why a request was refused.
type Error struct {
	Message string `json:"message"`
	Code    int    `json:"code"`
	// Reason tells a page one refusal from others with its code, and URL is
	// the page of the web app where something can be done about it.
	Reason string `json:"reason,omitempty"`
	URL    string `json:"url,omitempty"`
}
