// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package provider

import (
	"context"
	"net/http"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
)

const googleUserInfoURL = "https://www.googleapis.com/oauth2/v2/userinfo"

// NewGoogle signs in with Google.
func NewGoogle(c Client) Provider {
	return &flow{
		name: "google",
		config: oauth2.Config{
			ClientID:     c.ID,
			ClientSecret: c.Secret,
			Scopes: []string{
				"https://www.googleapis.com/auth/userinfo.email",
				"https://www.googleapis.com/auth/userinfo.profile",
			},
			Endpoint: google.Endpoint,
		},
		options: []oauth2.AuthCodeOption{oauth2.AccessTypeOffline},
		person:  googlePerson,
	}
}

func googlePerson(ctx context.Context, client *http.Client) (Person, error) {
	var info struct {
		Email         string `json:"email"`
		VerifiedEmail bool   `json:"verified_email"`
		Name          string `json:"name"`
		Picture       string `json:"picture"`
	}
	if err := read(ctx, client, "google userinfo", googleUserInfoURL, &info); err != nil {
		return Person{}, err
	}
	if info.Email == "" || !info.VerifiedEmail {
		return Person{}, ErrEmailNotVerified
	}
	return Person{Email: info.Email, Name: info.Name, Picture: info.Picture}, nil
}
