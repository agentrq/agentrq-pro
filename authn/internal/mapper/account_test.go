// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mapper

import (
	"slices"
	"testing"
	"time"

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

func TestResetsToEntity(t *testing.T) {
	got := ResetsToEntity([]addon.AccountIDReset{{OldID: 42, NewID: 43}, {OldID: 43, NewID: 1}})
	if !slices.Equal(got, []entity.Move{{OldID: 42, NewID: 43}, {OldID: 43, NewID: 1}}) {
		t.Errorf("%+v", got)
	}
}

func TestCountsCopiedAndRoot(t *testing.T) {
	if got := CountsToEntity(model.Counts{Accounts: 3, Members: 2, Organizations: 1}); got != (entity.Counts{Accounts: 3, Members: 2, Organizations: 1}) {
		t.Errorf("%+v", got)
	}
	if got := CopiedToEntity(model.Copied{Accounts: 3, Deleted: 1}); got != (entity.Moved{Accounts: 3, Deleted: 1, Done: true}) {
		t.Errorf("%+v", got)
	}
	at := time.Now()
	if got := RootToModel(1, "a@b", "Root", at); got != (model.ServerAccount{ID: 1, CreatedAt: at, UpdatedAt: at, Email: "a@b", Name: "Root"}) {
		t.Errorf("%+v", got)
	}
}

func TestViewsAndPersonals(t *testing.T) {
	if got := ViewsToEntity([]model.View{{Name: "people", Uses: true}, {Name: "other"}}); !slices.Equal(got, []entity.View{{Name: "people", Uses: true}, {Name: "other"}}) {
		t.Errorf("%+v", got)
	}
	a, b := entity.NewPersonal(70, 7, time.Now()), entity.NewPersonal(80, 8, time.Now())
	organizations, members := PersonalsToModel([]entity.Organization{a, b})
	if len(organizations) != 2 || organizations[1] != PersonalToModel(b).Organization || members[0] != PersonalToModel(a).Member {
		t.Errorf("%+v, %+v", organizations, members)
	}
}
