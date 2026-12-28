// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package handler

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/agentrq/agentrq-pro/authn/internal/controller"
	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq/backend/addon"
)

// fakeIDs answers id and err for everyone.
type fakeIDs struct {
	controller.Organizations
	id  int64
	err error
}

func (f fakeIDs) IDOf(context.Context, int64) (int64, error) { return f.id, f.err }

// A session the server refuses is refused as it does, and so is a person whose
// organization is not known: they are signed out only when their account is
// gone.
func TestAuthenticate(t *testing.T) {
	down := errors.New("down")
	for name, c := range map[string]struct {
		own  error
		orgs fakeIDs
		want error
	}{
		"in": {nil, fakeIDs{id: 70}, nil}, "refused by the server": {down, fakeIDs{id: 70}, down},
		"a guest":    {nil, fakeIDs{err: controller.ErrNoOrganization}, nil},
		"no account": {nil, fakeIDs{err: controller.ErrNoAccount}, addon.ErrNotSignedIn}, "not read": {nil, fakeIDs{err: down}, down},
	} {
		own := func(_ context.Context, token string) (addon.Identity, error) {
			return addon.Identity{UserID: 7, Email: token}, c.own
		}
		want := addon.Identity{UserID: 7, Email: "a-token", OrganizationID: 70}
		if name == "a guest" {
			want.OrganizationID = 0
		}
		if c.want != nil {
			want = addon.Identity{}
		}
		if got, err := Authenticate(own, c.orgs)(context.Background(), "a-token"); got != want || !errors.Is(err, c.want) || errors.Is(err, addon.ErrNotSignedIn) != (name == "no account") {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
}

type fakeOffer struct {
	controller.Controller
	offer entity.Offer
}

func (f fakeOffer) Offer(context.Context) entity.Offer { return f.offer }

func TestLoginPage(t *testing.T) {
	got := LoginPage(fakeOffer{offer: entity.Offer{Google: true, OAuth2: []entity.OAuth2Offer{{ID: "idp", Name: "Example ID", IconURL: "/i"}}}})(context.Background())
	if want := (addon.LoginPage{Google: true, Providers: []addon.LoginProvider{{ID: "idp", Name: "Example ID", IconURL: "/i"}}}); !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, want %+v", got, want)
	}
}
