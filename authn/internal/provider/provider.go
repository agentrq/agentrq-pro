// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package provider signs people in with Google, GitHub and any OAuth2 server
// whose userinfo endpoint answers with the OpenID Connect claims.
package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"time"

	"golang.org/x/oauth2"
)

// Person is who a provider says signs in, at an address it has verified.
type Person struct {
	Email   string
	Name    string
	Picture string
}

// Provider signs people in with one provider.
type Provider interface {
	// AuthURL is where a person signs in, to come back to callbackURL with
	// state and a code.
	AuthURL(state, callbackURL string) string
	// Exchange reads who came back with code. callbackURL is the one AuthURL
	// was given.
	Exchange(ctx context.Context, code, callbackURL string) (Person, error)
}

// Client is the OAuth app the provider knows the server as.
type Client struct {
	ID     string
	Secret string
}

const (
	// maxAnswer caps what is read of a provider's answer.
	maxAnswer = 1 << 20
	// timeout ends a sign-in whose provider does not answer. No request's
	// context has a deadline, and it is longer than anybody waits.
	timeout = time.Minute
)

// flow is what every provider does alike.
type flow struct {
	name   string
	config oauth2.Config
	// options are added to the address a person signs in at.
	options []oauth2.AuthCodeOption
	// person reads who signed in, with a client that carries their token.
	person func(ctx context.Context, client *http.Client) (Person, error)
}

func (f *flow) AuthURL(state, callbackURL string) string {
	return f.config.AuthCodeURL(state, append(slices.Clone(f.options), redirectURI(callbackURL))...)
}

func (f *flow) Exchange(ctx context.Context, code, callbackURL string) (Person, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	token, err := f.config.Exchange(ctx, code, redirectURI(callbackURL))
	if err != nil {
		return Person{}, fmt.Errorf("%s %w: %w", f.name, ErrExchange, withoutBody(err))
	}
	return f.person(ctx, f.config.Client(ctx, token))
}

func redirectURI(callbackURL string) oauth2.AuthCodeOption {
	return oauth2.SetAuthURLParam("redirect_uri", callbackURL)
}

// withoutBody is the error of a code or a renewal the provider refused, without
// its answer, which could hold a token or the code, and goes to the log.
func withoutBody(err error) error {
	var refused *oauth2.RetrieveError
	if !errors.As(err, &refused) {
		return err
	}
	if refused.ErrorCode != "" {
		return fmt.Errorf("%w: status %d, %q", ErrRead, refused.Response.StatusCode, refused.ErrorCode)
	}
	return fmt.Errorf("%w: status %d", ErrRead, refused.Response.StatusCode)
}

// read reads the JSON at url into v. what names it in an error.
func read(ctx context.Context, client *http.Client, what, url string, v any) error {
	rq, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("%s %w: %w", what, ErrRead, err)
	}
	// The client renews a token that has all but ended first, at the token
	// endpoint, whose refusal holds its answer too.
	resp, err := client.Do(rq)
	if err != nil {
		return fmt.Errorf("%s %w: %w", what, ErrRead, withoutBody(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s %w: status %d", what, ErrRead, resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxAnswer)).Decode(v); err != nil {
		return fmt.Errorf("%s %w: %w", what, ErrRead, err)
	}
	return nil
}
