// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package provider

import (
	"cmp"
	"context"
	"net/http"
	"strings"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/github"
)

const (
	githubUserURL   = "https://api.github.com/user"
	githubEmailsURL = "https://api.github.com/user/emails"
)

// NewGitHub signs in with GitHub.
func NewGitHub(c Client) Provider {
	return &flow{
		name: "github",
		config: oauth2.Config{
			ClientID:     c.ID,
			ClientSecret: c.Secret,
			Scopes:       []string{"user:email", "read:user"},
			Endpoint:     github.Endpoint,
		},
		person: githubPerson,
	}
}

func githubPerson(ctx context.Context, client *http.Client) (Person, error) {
	var user struct {
		Login     string `json:"login"`
		Name      string `json:"name"`
		Email     string `json:"email"`
		AvatarURL string `json:"avatar_url"`
	}
	if err := read(ctx, client, "github user", githubUserURL, &user); err != nil {
		return Person{}, err
	}
	var emails []githubEmail
	if err := read(ctx, client, "github emails", githubEmailsURL, &emails); err != nil {
		return Person{}, err
	}
	email := verifiedEmail(emails, user.Email)
	if email == "" {
		return Person{}, ErrEmailNotVerified
	}
	return Person{Email: email, Name: cmp.Or(user.Name, user.Login), Picture: user.AvatarURL}, nil
}

// githubEmail is one of an account's addresses.
type githubEmail struct {
	Email    string `json:"email"`
	Primary  bool   `json:"primary"`
	Verified bool   `json:"verified"`
}

// verifiedEmail is the profile's address if it is a verified one, then the
// verified primary, then any verified one, or empty. An address GitHub has not
// verified is never taken, not even from the profile.
func verifiedEmail(emails []githubEmail, profile string) string {
	var primary, first string
	for _, e := range emails {
		if !e.Verified {
			continue
		}
		if profile != "" && strings.EqualFold(e.Email, profile) {
			return e.Email
		}
		if e.Primary {
			primary = cmp.Or(primary, e.Email)
		}
		first = cmp.Or(first, e.Email)
	}
	return cmp.Or(primary, first)
}
