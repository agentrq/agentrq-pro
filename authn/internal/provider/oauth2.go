// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package provider

import (
	"cmp"
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"

	"golang.org/x/oauth2"
)

// OAuth2 is a provider an admin adds, besides Google and GitHub: any OAuth2
// server whose userinfo endpoint answers with the OpenID Connect claims.
type OAuth2 struct {
	// ID names the provider in its sign-in URLs: /auth/oauth2/<id>/login.
	ID          string
	Name        string
	Client      Client
	AuthURL     string
	TokenURL    string
	UserInfoURL string
	Scopes      []string
	// IconURL is shown on the sign-in button; empty shows a generic one.
	IconURL string
}

var oauth2ID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

// CheckOAuth2 refuses a list with a provider the server could not sign anyone
// in with. The error starts with the setting at fault, as in [1].tokenUrl.
func CheckOAuth2(providers []OAuth2) error {
	seen := map[string]bool{}
	for i, p := range providers {
		if !oauth2ID.MatchString(p.ID) {
			return fmt.Errorf("[%d].id: %q %w: it must be 1-32 lowercase letters, digits or '-'", i, p.ID, ErrSettings)
		}
		if seen[p.ID] {
			return fmt.Errorf("[%d].id: %q %w: another provider has it", i, p.ID, ErrSettings)
		}
		seen[p.ID] = true
		for _, f := range [][2]string{{"name", p.Name}, {"clientId", p.Client.ID}, {"clientSecret", p.Client.Secret}} {
			if f[1] == "" {
				return fmt.Errorf("[%d].%s: \"\" %w: it must be set", i, f[0], ErrSettings)
			}
		}
		for _, f := range [][2]string{{"authUrl", p.AuthURL}, {"tokenUrl", p.TokenURL}, {"userInfoUrl", p.UserInfoURL}} {
			if !secureURL(f[1]) {
				return fmt.Errorf("[%d].%s: %q %w: it must be an https URL (http only for localhost)", i, f[0], f[1], ErrSettings)
			}
		}
		if p.IconURL != "" && !webURL(p.IconURL) {
			return fmt.Errorf("[%d].iconUrl: %q %w: it must be an http(s) URL", i, p.IconURL, ErrSettings)
		}
	}
	return nil
}

func webURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
}

// secureURL is an https URL, or an http one on the loopback interface, where a
// provider under test runs. Codes and tokens cross these.
func secureURL(raw string) bool {
	if !webURL(raw) {
		return false
	}
	u, _ := url.Parse(raw) // webURL has parsed it
	return secure(u)
}

func secure(u *url.URL) bool {
	ip := net.ParseIP(u.Hostname())
	return u.Scheme == "https" || u.Hostname() == "localhost" || (ip != nil && ip.IsLoopback())
}

// NewOAuth2 signs in with p, which CheckOAuth2 has passed.
func NewOAuth2(p OAuth2) Provider {
	return &flow{
		name: p.ID,
		config: oauth2.Config{
			ClientID:     p.Client.ID,
			ClientSecret: p.Client.Secret,
			Scopes:       p.Scopes,
			Endpoint:     oauth2.Endpoint{AuthURL: p.AuthURL, TokenURL: p.TokenURL},
		},
		person: func(ctx context.Context, client *http.Client) (Person, error) { return oauth2Person(ctx, client, p) },
	}
}

func oauth2Person(ctx context.Context, client *http.Client, p OAuth2) (Person, error) {
	var info struct {
		Email             string `json:"email"`
		EmailVerified     any    `json:"email_verified"`
		Name              string `json:"name"`
		PreferredUsername string `json:"preferred_username"`
		Picture           string `json:"picture"`
	}
	if err := read(ctx, client, p.ID+" userinfo", p.UserInfoURL, &info); err != nil {
		return Person{}, err
	}
	// Some providers send the claim as a string.
	if info.Email == "" || (info.EmailVerified != true && info.EmailVerified != "true") {
		return Person{}, ErrEmailNotVerified
	}
	return Person{Email: info.Email, Name: cmp.Or(info.Name, info.PreferredUsername, info.Email), Picture: info.Picture}, nil
}
