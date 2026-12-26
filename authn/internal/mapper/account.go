// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mapper

import (
	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/authn/internal/model"
	"github.com/agentrq/agentrq-pro/authn/internal/provider"
	"github.com/agentrq/agentrq/backend/addon"
)

// PersonToEntity is who a provider says signs in, signing up in signUpRegion
// if at all.
func PersonToEntity(p provider.Person, signUpRegion string) entity.Person {
	return entity.Person{Email: p.Email, Name: p.Name, Picture: p.Picture, SignUpRegion: signUpRegion}
}

// PersonToServer is a person as the server looks for their account.
func PersonToServer(p entity.Person) addon.Person {
	return addon.Person{Email: p.Email, Name: p.Name, Picture: p.Picture, SignUpRegion: p.SignUpRegion}
}

// AccountToEntity is an account of the server's.
func AccountToEntity(u addon.User) entity.Account {
	return entity.Account{ID: u.ID, Email: u.Email, Name: u.Name, Picture: u.Picture}
}

// AccountToServer is an account as the server starts a session for it.
func AccountToServer(a entity.Account) addon.User {
	return addon.User{ID: a.ID, Email: a.Email, Name: a.Name, Picture: a.Picture}
}

// ResetsToModel are the accounts that got another id, in the order they did.
func ResetsToModel(resets []addon.AccountIDReset) []model.Move {
	out := make([]model.Move, len(resets))
	for i, r := range resets {
		out[i] = model.Move{OldID: r.OldID, NewID: r.NewID}
	}
	return out
}
