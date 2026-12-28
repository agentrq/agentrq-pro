// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package authn

import (
	"slices"

	"github.com/agentrq/agentrq-pro/authn/internal/controller"
	"github.com/agentrq/agentrq/backend/addon"
)

// The accounts of deleted organizations are closed, so that nothing runs or is
// made in them again. The server takes one add-on's ClosedAccounts, so another
// add-on that closes accounts gives its own to this one, with AlsoClose.

// closing is this start's; nil while the add-on is not built.
var closing struct {
	accounts  *addon.ClosedAccounts
	deletions controller.Deletions
}

func closeDeleted(d controller.Deletions) *addon.ClosedAccounts {
	closing.deletions = d
	closing.accounts = &addon.ClosedAccounts{
		List:    d.ClosedAccounts,
		Message: "This organization was deleted. Nothing runs in it.",
		Pages:   []string{"/settings"},
		// To leave it for another, or to say yes to one that invites them.
		Open: append([]string{OrganizationList, OrganizationRead}, AnswerRoutes()...),
	}
	return closing.accounts
}

func forgetClosed() { closing.accounts, closing.deletions = nil, nil }

// AlsoClose closes the accounts c lists too, with its message and pages in
// place of those for deleted organizations, and its routes open beside theirs.
// To be called while the add-on that imports this one is built.
func AlsoClose(c addon.ClosedAccounts) {
	closing.deletions.AlsoClosed(c.List)
	closing.accounts.Message, closing.accounts.Pages = c.Message, c.Pages
	closing.accounts.Open = slices.Concat(c.Open, closing.accounts.Open)
}
