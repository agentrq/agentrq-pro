// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package authn

import (
	"context"

	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq/backend/addon"
)

// accounts are the server's accounts, by its own sign-up rules. It is the one
// place the add-on asks for an account.
type accounts struct {
	account func(ctx context.Context, p addon.Person) (addon.User, error)
}

func (a accounts) Account(ctx context.Context, p entity.Person) (entity.Account, error) {
	u, err := a.account(ctx, addon.Person{Email: p.Email, Name: p.Name, Picture: p.Picture, SignUpRegion: p.SignUpRegion})
	if err != nil {
		return entity.Account{}, err
	}
	return entity.Account{ID: u.ID, Email: u.Email, Name: u.Name, Picture: u.Picture}, nil
}
