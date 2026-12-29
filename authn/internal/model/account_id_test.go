// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package model

import (
	"testing"

	"github.com/agentrq/agentrq-pro/internal/accountid/accountidtest"
)

// Every column that names an account moves when the account's id is reset
// (repository.MoveAccount): a new id or text fails here until it is called
// ...UserID or ...By, or says what it holds and what moves it.
func TestEveryAccountColumnMoves(t *testing.T) {
	for _, problem := range accountidtest.Problems([]any{&Account{}, &Organization{}, &Member{}, &Frozen{}, &Invitation{}, &InvitationEmails{}, &Guest{}}, accountidtest.Columns{
		Accounts: []string{"addon_authn_members.user_id", "addon_authn_frozen.user_id", "addon_authn_invitations.invited_by"},
		Unique:   []string{"addon_authn_members.user_id", "addon_authn_frozen.user_id"},
		Others: map[string]string{
			"addon_authn_users.id":                     "a person's account, never root's, the only one whose id is reset",
			"addon_authn_guests.id":                    "a person's account, never root's, the only one whose id is reset",
			"addon_authn_guests.invitation_id":         "an invitation",
			"addon_authn_users.email":                  "an address",
			"addon_authn_users.name":                   "a person's name",
			"addon_authn_users.picture":                "a link",
			"addon_authn_organizations.id":             "its own id",
			"addon_authn_organizations.name":           "a name",
			"addon_authn_members.id":                   "the account's id for its Personal organization, which repository.MoveAccount moves, and its own id for any other",
			"addon_authn_members.organization_id":      "an organization",
			"addon_authn_frozen.id":                    "an account of a membership that was not the person's Personal one, which no reset changes",
			"addon_authn_frozen.organization_id":       "an organization",
			"addon_authn_invitations.id":               "its own id",
			"addon_authn_invitations.organization_id":  "an organization",
			"addon_authn_invitations.email":            "an address",
			"addon_authn_invitations.token_hash":       "a hash",
			"addon_authn_organizations.sends":          "a count",
			"addon_authn_invitation_emails.email_hash": "a hash",
			"addon_authn_invitation_emails.sends":      "a count",
		},
	}) {
		t.Error(problem)
	}
}
