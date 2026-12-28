// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mapper

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/gofiber/fiber/v3"

	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/authn/internal/provider"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/storedlink"
)

func TestSignInRequest(t *testing.T) {
	want := map[string]entity.SignInRequest{
		"/google":     {Provider: entity.Provider{Method: "google"}, Code: "c", CallbackURL: "https://app/cb", SignUpRegion: "eu", Invitation: []string{"a"}},
		"/oauth2/idp": {Provider: entity.Provider{Method: "oauth2", ID: "idp"}, Code: "c", CallbackURL: "https://app/cb", SignUpRegion: "eu", Invitation: []string{"a"}},
	}
	app, asked := fiber.New(), 0
	for route, method := range map[string]string{"/google": "google", "/oauth2/:id": "oauth2"} {
		app.Get(route, func(c fiber.Ctx) error {
			asked++
			got := SignInViewToEntity(RequestToSignInView(c, method), "https://app/cb", addon.StartedSignIn{RedirectURL: "/pano", SignUpRegion: "eu"}, []string{"a"})
			if !reflect.DeepEqual(got, want[c.Path()]) {
				t.Errorf("%s: %+v", c.Path(), got)
			}
			return nil
		})
	}
	for path := range want {
		if _, err := app.Test(httptest.NewRequest(http.MethodGet, path+"?code=c", nil)); err != nil {
			t.Fatal(err)
		}
	}
	if asked != len(want) {
		t.Errorf("%d requests were read", asked)
	}
}

// A provider's button is the login page's, its icon where the server reads it.
func TestOffer(t *testing.T) {
	storedlink.SetMoves(storedlink.Move{From: "https://s3/b", To: "https://app/storage"})
	defer storedlink.SetMoves()
	o := OAuth2ToOffer(provider.OAuth2{ID: "idp", Name: "Example ID", IconURL: "https://s3/b/i.png"})
	got := OfferToServer(entity.Offer{GitHub: true, OAuth2: []entity.OAuth2Offer{o}})
	if want := (addon.LoginPage{GitHub: true, Providers: []addon.LoginProvider{{ID: "idp", Name: "Example ID", IconURL: "https://app/storage/i.png"}}}); !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, want %+v", got, want)
	}
}
