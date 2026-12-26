// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package provider signs people in with Google, GitHub and any OAuth2 server
// whose userinfo endpoint answers with the OpenID Connect claims.
package provider

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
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
	// maxRedirects is how many Go's own client follows.
	maxRedirects = 10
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
	ctx, cancel := context.WithTimeout(refusingPlainHTTP(ctx), timeout)
	defer cancel()
	token, err := f.config.Exchange(ctx, code, redirectURI(callbackURL))
	if err != nil {
		return Person{}, fmt.Errorf("%s %w: %w", f.name, ErrExchange, withoutAnswer(err))
	}
	return f.person(ctx, f.config.Client(ctx, token))
}

func redirectURI(callbackURL string) oauth2.AuthCodeOption {
	return oauth2.SetAuthURLParam("redirect_uri", callbackURL)
}

// refusingPlainHTTP is ctx with a client that every request of a sign-in goes
// out with, its token's renewal too, and that checks each redirect.
func refusingPlainHTTP(ctx context.Context) context.Context {
	client := *oauth2.NewClient(ctx, nil) // ctx's own, or Go's default
	client.CheckRedirect = checkRedirect
	return context.WithValue(ctx, oauth2.HTTPClient, &client)
}

// checkRedirect refuses to go on to plain http, but on the loopback interface,
// once an address was https: the token, or the code and the client secret, go
// along to where a provider redirects. Any other redirect is followed, up to
// as many as Go's own client does.
func checkRedirect(rq *http.Request, via []*http.Request) error {
	wasSecure := slices.ContainsFunc(via, func(r *http.Request) bool { return r.URL.Scheme == "https" })
	if wasSecure && rq.URL.Scheme == "http" && !secure(rq.URL) {
		return fmt.Errorf("%w: %s redirected to %s", ErrPlainHTTP, set(via[0].URL), site(rq.URL))
	}
	if len(via) >= maxRedirects {
		return ErrRedirects
	}
	return nil
}

// set is the address an admin set, without what could hold a secret.
func set(u *url.URL) string {
	return (&url.URL{Scheme: u.Scheme, Host: u.Host, Path: u.Path}).String()
}

// site is the server at an address a provider redirected to, whose path and
// query are the provider's own words.
func site(u *url.URL) string {
	return (&url.URL{Scheme: u.Scheme, Host: u.Host}).String()
}

// errorCode is what a provider calls a refusal, as in invalid_grant.
var errorCode = regexp.MustCompile(`^[a-z_]{1,64}$`)

// withoutAnswer is the error of a request to a provider without what the
// provider answered, which could hold a token or the code, and goes to the log.
// Of a refusal it keeps the status and the code.
func withoutAnswer(err error) error {
	var refused *oauth2.RetrieveError
	if errors.As(err, &refused) {
		if errorCode.MatchString(refused.ErrorCode) {
			return fmt.Errorf("%w: status %d, %q", ErrRead, refused.Response.StatusCode, refused.ErrorCode)
		}
		return fmt.Errorf("%w: status %d", ErrRead, refused.Response.StatusCode)
	}
	var failed *url.Error
	if !errors.As(err, &failed) {
		if quotesNothing(err) {
			return err
		}
		return ErrGarbled
	}
	reason := withoutAnswer(failed.Err)
	if errors.Is(reason, ErrPlainHTTP) {
		return reason // it names the addresses
	}
	at := "an address that is not valid"
	if u, err := url.Parse(failed.URL); err == nil {
		at = site(u)
	}
	return fmt.Errorf("%s %s: %w", failed.Op, at, reason)
}

// quotesNothing is whether a request failed for a reason whose text is known to
// hold none of the answer: it did not connect, or was not let go on. Others
// can: Go quotes a redirect it can't parse, and pieces of a garbled answer.
func quotesNothing(err error) bool {
	for _, known := range []error{ErrPlainHTTP, ErrRedirects, http.ErrSchemeMismatch, context.Canceled, io.EOF, io.ErrUnexpectedEOF} {
		if errors.Is(err, known) {
			return true
		}
	}
	var network net.Error // a deadline too
	var certificate *tls.CertificateVerificationError
	var handshake tls.RecordHeaderError
	return errors.As(err, &network) || errors.As(err, &certificate) || errors.As(err, &handshake)
}

// read reads the JSON at address into v. what names it in an error.
func read(ctx context.Context, client *http.Client, what, address string, v any) error {
	rq, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return fmt.Errorf("%s %w: %w", what, ErrRead, err)
	}
	// The client renews a token that has all but ended first, at the token
	// endpoint, whose refusal holds its answer too.
	resp, err := client.Do(rq)
	if err != nil {
		return fmt.Errorf("%s %w: %w", what, ErrRead, withoutAnswer(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s %w: status %d", what, ErrRead, resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxAnswer)).Decode(v); err != nil {
		return fmt.Errorf("%s %w: %w", what, ErrRead, withoutAnswer(err))
	}
	return nil
}
