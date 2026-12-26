// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"

	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/authn/internal/mapper"
	"github.com/agentrq/agentrq/backend/addon"
)

// ServerAccounts are the server's accounts, by its own sign-up rules: the
// Accounts and the People of this package. The rows are repository.Accounts';
// this is the one place the add-on asks for one.
type ServerAccounts struct {
	// Find is the server's SignIn.Account, and Users its Host.Users.
	Find  func(ctx context.Context, p addon.Person) (addon.User, error)
	Users func(ctx context.Context, ids []int64) (map[int64]addon.User, error)
}

func (a ServerAccounts) Account(ctx context.Context, p entity.Person) (entity.Account, error) {
	u, err := a.Find(ctx, mapper.PersonToServer(p))
	if err != nil {
		return entity.Account{}, err
	}
	return mapper.AccountToEntity(u), nil
}

// People are the accounts with ids; one that is not there is left out.
func (a ServerAccounts) People(ctx context.Context, ids []int64) (map[int64]entity.Account, error) {
	users, err := a.Users(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[int64]entity.Account, len(users))
	for id, u := range users {
		out[id] = mapper.AccountToEntity(u)
	}
	return out, nil
}
