// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package handler

import (
	"context"
	"errors"

	"github.com/agentrq/agentrq-pro/authn/internal/controller"
	"github.com/agentrq/agentrq-pro/authn/internal/mapper"
	"github.com/agentrq/agentrq/backend/addon"
)

// Authenticate is the server's own check of a session, own, with the
// organization the person works in. Without one the session is refused: as not
// signed in when the account is gone, and for this request alone when the
// organization cannot be read.
func Authenticate(own func(ctx context.Context, token string) (addon.Identity, error), orgs controller.Organizations) func(ctx context.Context, token string) (addon.Identity, error) {
	return func(ctx context.Context, token string) (addon.Identity, error) {
		id, err := own(ctx, token)
		if err != nil {
			return addon.Identity{}, err
		}
		id.OrganizationID, err = orgs.IDOf(ctx, id.UserID)
		if errors.Is(err, controller.ErrNoAccount) {
			return addon.Identity{}, addon.ErrNotSignedIn
		}
		// A guest has none: 0.
		if err != nil && !errors.Is(err, controller.ErrNoOrganization) {
			return addon.Identity{}, err
		}
		return id, nil
	}
}

// LoginPage is what the server's login page draws a button for.
func LoginPage(ctrl controller.Controller) func(ctx context.Context) addon.LoginPage {
	return func(ctx context.Context) addon.LoginPage { return mapper.OfferToServer(ctrl.Offer(ctx)) }
}
