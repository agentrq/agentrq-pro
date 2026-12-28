// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mapper

import (
	"github.com/gofiber/fiber/v3"

	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/authn/internal/provider"
	"github.com/agentrq/agentrq-pro/authn/internal/view"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/storedlink"
)

// RequestToSignInView is what a request to one of method's routes brings.
func RequestToSignInView(c fiber.Ctx, method string) view.SignInRequest {
	return view.SignInRequest{Method: method, ID: c.Params("id"), Code: c.Query("code")}
}

// SignInViewToProvider is the provider a request names.
func SignInViewToProvider(v view.SignInRequest) entity.Provider {
	return entity.Provider{Method: v.Method, ID: v.ID}
}

// SignInViewToEntity is the sign-in a provider's callback brings, sent with
// callbackURL and started as started, with the tokens of the invitation it says
// yes to.
func SignInViewToEntity(v view.SignInRequest, callbackURL string, started addon.StartedSignIn, invitation []string) entity.SignInRequest {
	return entity.SignInRequest{Provider: SignInViewToProvider(v), Code: v.Code, CallbackURL: callbackURL, SignUpRegion: started.SignUpRegion, Invitation: invitation}
}

// OAuth2ToOffer is the button of a provider an admin added. An icon saved at a
// bucket that is private now reads at the server.
func OAuth2ToOffer(p provider.OAuth2) entity.OAuth2Offer {
	return entity.OAuth2Offer{ID: p.ID, Name: p.Name, IconURL: storedlink.Read(p.IconURL)}
}

// OfferToServer is what the server's login page draws a button for.
func OfferToServer(o entity.Offer) addon.LoginPage {
	page := addon.LoginPage{Google: o.Google, GitHub: o.GitHub}
	for _, p := range o.OAuth2 {
		page.Providers = append(page.Providers, addon.LoginProvider{ID: p.ID, Name: p.Name, IconURL: p.IconURL})
	}
	return page
}
