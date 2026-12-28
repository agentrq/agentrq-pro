// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package view is what the sign-in add-on's REST routes answer.
package view

// Organization is an organization with its people.
type Organization struct {
	ID string `json:"id"`
	// Name is Personal for the one everyone has of their own.
	Name string `json:"name"`
	// Plan is licensed, or unknown where another add-on has the plans.
	Plan string `json:"plan"`
	// LicenseType is commercial or noncommercial, beside a licensed plan.
	LicenseType string   `json:"licenseType,omitempty"`
	Members     []Member `json:"members"`
}

// Member is a person in an organization.
type Member struct {
	UserID  string `json:"userId"`
	Name    string `json:"name"`
	Email   string `json:"email"`
	Picture string `json:"picture"`
	// Role is admin or member.
	Role string `json:"role"`
}

// OrganizationResponse is one organization.
type OrganizationResponse struct {
	Organization Organization `json:"organization"`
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
}
