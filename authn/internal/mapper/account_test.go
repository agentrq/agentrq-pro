// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mapper

import (
	"slices"
	"testing"

	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/authn/internal/model"
	"github.com/agentrq/agentrq-pro/authn/internal/provider"
	"github.com/agentrq/agentrq/backend/addon"
)

func TestPerson(t *testing.T) {
	p := PersonToEntity(provider.Person{Email: "ada@example.com", Name: "Ada", Picture: "/p"}, "eu")
	if p != (entity.Person{Email: "ada@example.com", Name: "Ada", Picture: "/p", SignUpRegion: "eu"}) {
		t.Errorf("%+v", p)
	}
	if got := PersonToServer(p); got != (addon.Person{Email: "ada@example.com", Name: "Ada", Picture: "/p", SignUpRegion: "eu"}) {
		t.Errorf("%+v", got)
	}
}

func TestAccount(t *testing.T) {
	u := addon.User{ID: 7, Email: "ada@example.com", Name: "Ada", Picture: "/p"}
	a := AccountToEntity(u)
	if a != (entity.Account{ID: 7, Email: "ada@example.com", Name: "Ada", Picture: "/p"}) || AccountToServer(a) != u {
		t.Errorf("%+v, and back %+v", a, AccountToServer(a))
	}
}

func TestResetsToModel(t *testing.T) {
	got := ResetsToModel([]addon.AccountIDReset{{OldID: 42, NewID: 43}, {OldID: 43, NewID: 1}})
	if !slices.Equal(got, []model.Move{{OldID: 42, NewID: 43}, {OldID: 43, NewID: 1}}) {
		t.Errorf("%+v", got)
	}
}
