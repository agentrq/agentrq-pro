// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mapper

import (
	"time"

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

// ResetsToEntity are the accounts that got another id, in the order they did.
func ResetsToEntity(resets []addon.AccountIDReset) []entity.Move {
	out := make([]entity.Move, len(resets))
	for i, r := range resets {
		out[i] = entity.Move{OldID: r.OldID, NewID: r.NewID}
	}
	return out
}

// CountsToEntity are the counts of a start, with no organization created yet.
func CountsToEntity(c model.Counts) entity.Counts {
	return entity.Counts{Accounts: c.Accounts, Members: c.Members, Organizations: c.Organizations}
}

// CopiedToEntity is a move of the accounts that are in c.
func CopiedToEntity(c model.Copied) entity.Moved {
	return entity.Moved{Accounts: c.Accounts, Deleted: c.Deleted, Done: true}
}

// RootToModel is root's row in the server's table, made at made.
func RootToModel(id int64, email, name string, made time.Time) model.ServerAccount {
	return model.ServerAccount{ID: id, CreatedAt: made, UpdatedAt: made, Email: email, Name: name}
}

// ViewsToEntity maps the views of a database.
func ViewsToEntity(views []model.View) []entity.View {
	out := make([]entity.View, len(views))
	for i, v := range views {
		out[i] = entity.View{Name: v.Name, Uses: v.Uses}
	}
	return out
}
