// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package handler

import (
	"cmp"
	"context"
	"errors"

	"github.com/agentrq/agentrq-pro/authn/internal/controller"
	"github.com/agentrq/agentrq-pro/authn/internal/mapper"
	"github.com/agentrq/agentrq/backend/addon"
)

// Authenticate is the server's own check of a session, own, with the
// organization of the account it is on, and that one's name where it is not the
// person's own, for the consent page. Without one the session is refused: as not
// signed in when the account is gone, and for this request alone when the
// organization cannot be read.
func Authenticate(own func(ctx context.Context, token string) (addon.Identity, error), orgs controller.Organizations) func(ctx context.Context, token string) (addon.Identity, error) {
	return func(ctx context.Context, token string) (addon.Identity, error) {
		id, err := own(ctx, token)
		if err != nil {
			return addon.Identity{}, err
		}
		account := cmp.Or(id.AccountID, id.UserID)
		id.OrganizationID, err = orgs.IDOf(ctx, account)
		if errors.Is(err, controller.ErrNoAccount) {
			// Another account of theirs that they are out of: the server asks
			// WorksOn next, which refuses it. They stay signed in.
			if account != id.UserID {
				return id, nil
			}
			return addon.Identity{}, addon.ErrNotSignedIn
		}
		// A guest has none: 0.
		if err != nil && !errors.Is(err, controller.ErrNoOrganization) {
			return addon.Identity{}, err
		}
		if account != id.UserID {
			places, err := orgs.Workplaces(ctx, id.UserID)
			if err != nil {
				return addon.Identity{}, err
			}
			for _, p := range places {
				if p.AccountID == account {
					id.OrganizationName = p.Name
				}
			}
		}
		return id, nil
	}
}

// LoginPage is what the server's login page draws a button for.
func LoginPage(ctrl controller.Controller) func(ctx context.Context) addon.LoginPage {
	return func(ctx context.Context) addon.LoginPage { return mapper.OfferToServer(ctrl.Offer(ctx)) }
}
