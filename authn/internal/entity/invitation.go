// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package entity

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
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
		// InvitedBy is the admin who made it: it goes when they are no longer
		// one.
		InvitedBy            int64
		CreatedAt, ExpiresAt time.Time
		// TokenHash is HashToken of its link's token.
		TokenHash string
		// Unreserved is one that keeps no account of the server's license.
		Unreserved bool
	}

	// Sent is an invitation as it was sent. Link is its page, for the admin to
	// pass on; empty when an email took it there.
	Sent struct {
		Invitation Invitation
		Link       string
	}

	// Invited is an invitation as the person it is to sees it.
	Invited struct {
		ID, AccountID int64
		// OrganizationName and InvitedByName are as they are now.
		OrganizationName, InvitedByName string
		Role                            Role
		// Email is masked: whoever has the link reads it.
		Email     string
		ExpiresAt time.Time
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

const (
	// InvitationTTL is how long an invitation keeps a place, as in Teams.
	InvitationTTL = 7 * 24 * time.Hour
	// MaxOpen is how many open invitations an organization has at most where
	// no plan says how many may be in: each keeps an account of the server's
	// license, which one person could otherwise use up for everybody.
	MaxOpen = 20
	// MaxSends is how many an organization sends in a day at most, and
	// SendAgainAfter how long one waits to be sent again: the emails go to
	// people who did not ask for them.
	MaxSends       = 50
	SendAgainAfter = time.Minute
	// MaxEmails is how many are emailed to one address in a day at most, from
	// all organizations. The admin gets the link of any more.
	MaxEmails = 3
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
	return FoldEmail(typed), true
}

// FoldEmail is an address as invitations have it, which two are compared by.
// Letters beyond ASCII stay: some become an ASCII one in lower case, and
// another mailbox's address with them.
func FoldEmail(email string) string {
	return strings.Map(func(r rune) rune {
		if 'A' <= r && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, strings.TrimSpace(email))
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

// NewToken is a new link's token.
func NewToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // which never fails
	return base64.RawURLEncoding.EncodeToString(b)
}

// HashToken is how a token is stored: whoever reads the database has no link.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// MaskEmail keeps an address's first character and its domain.
func MaskEmail(email string) string {
	at := strings.LastIndex(email, "@")
	if at < 1 {
		return "•••"
	}
	first := []rune(email)[0]
	return string(first) + "•••" + email[at:]
}
