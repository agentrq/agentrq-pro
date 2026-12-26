// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package authn

import (
	"context"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq/backend/addon"
)

// accounts are the server's accounts, by its own sign-up rules. This file is
// the one place the add-on asks for an account.
type accounts struct {
	account func(ctx context.Context, p addon.Person) (addon.User, error)
	users   func(ctx context.Context, ids []int64) (map[int64]addon.User, error)
}

func (a accounts) Account(ctx context.Context, p entity.Person) (entity.Account, error) {
	u, err := a.account(ctx, addon.Person{Email: p.Email, Name: p.Name, Picture: p.Picture, SignUpRegion: p.SignUpRegion})
	if err != nil {
		return entity.Account{}, err
	}
	return entity.Account{ID: u.ID, Email: u.Email, Name: u.Name, Picture: u.Picture}, nil
}

// People are the accounts with ids; one that is not there is left out.
func (a accounts) People(ctx context.Context, ids []int64) (map[int64]entity.Account, error) {
	users, err := a.users(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[int64]entity.Account, len(users))
	for id, u := range users {
		out[id] = entity.Account{ID: u.ID, Email: u.Email, Name: u.Name, Picture: u.Picture}
	}
	return out, nil
}

// accountIDs selects the id of every account but the deleted ones, root's
// among them.
func accountIDs(tx *gorm.DB) *gorm.DB {
	return tx.Table("users").Select("id").Where("deleted_at IS NULL")
}
