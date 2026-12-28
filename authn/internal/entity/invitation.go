// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package entity

import (
	"net/mail"
	"strings"
	"time"
)

type (
	// Acting is a person who works on an account: their own, or another's
	// whose organization they are in.
	Acting struct{ PersonID, AccountID int64 }

	// Invitation is a place an organization keeps for an address.
	Invitation struct {
		ID, OrganizationID int64
		Email              string
		Role               Role
		CreatedAt          time.Time
	}

	// Invitations are an organization's, the oldest first.
	Invitations struct {
		// On is whether anybody can be invited on this server now.
		On bool
		// People are how many are in the organization or invited to it, and
		// Seats how many may be; 0 is no limit.
		People, Seats int64
		Open          []Invitation
	}
)

// maxEmail is the longest address there can be.
const maxEmail = 320

// CleanEmail is a bare address as typed, "a@b.c" and never "Ada <a@b.c>", in
// lower case; false for anything else.
func CleanEmail(typed string) (string, bool) {
	typed = strings.TrimSpace(typed)
	a, err := mail.ParseAddress(typed)
	if err != nil || a.Address != typed || len(typed) > maxEmail {
		return "", false
	}
	return strings.ToLower(typed), true
}

// RoleOf is the role the API calls name, or RoleUnknown.
func RoleOf(name string) Role {
	for _, r := range []Role{RoleAdmin, RoleMember} {
		if name == r.String() {
			return r
		}
	}
	return RoleUnknown
}
