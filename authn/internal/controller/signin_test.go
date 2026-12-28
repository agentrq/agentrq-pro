// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"

	"golang.org/x/oauth2"

	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/authn/internal/provider"
)

var (
	google = entity.Provider{Method: entity.MethodGoogle}
	github = entity.Provider{Method: entity.MethodGitHub}
	idp    = entity.Provider{Method: entity.MethodOAuth2, ID: "idp"}
)

// fakeAccounts answers one account, and keeps who it was asked for.
type fakeAccounts struct {
	asked []entity.Person
	err   error
}

func (f *fakeAccounts) Account(_ context.Context, p entity.Person) (entity.Account, error) {
	f.asked = append(f.asked, p)
	return entity.Account{ID: 7, Email: "old@example.com", Name: "Old", Picture: "/storage/ada"}, f.err
}

// answers sends each URL's body back.
type answers map[string]string

func (a answers) RoundTrip(r *http.Request) (*http.Response, error) {
	body, ok := a[r.URL.String()]
	if !ok {
		return nil, errors.New("no route")
	}
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

func (a answers) context() context.Context {
	return context.WithValue(context.Background(), oauth2.HTTPClient, &http.Client{Transport: a})
}

// noOrganizations makes nobody an organization.
type noOrganizations struct{ Organizations }

func (noOrganizations) IDOf(context.Context, int64) (int64, error) { return 0, errDown }

// joins keeps who joined, with their address, and fails.
type joins struct {
	Members
	joined []string
}

func (j *joins) Join(_ context.Context, userID int64, email string) error {
	j.joined = append(j.joined, fmt.Sprint(userID, " ", email))
	return errDown
}

func withAll(a Accounts) Controller {
	return New(Params{Accounts: a, Organizations: noOrganizations{}, Members: &joins{}, Google: provider.Client{ID: "g"}, GitHub: provider.Client{ID: "h"}, OAuth2: []provider.OAuth2{{
		ID: "idp", Name: "Example ID", Client: provider.Client{ID: "i", Secret: "s"},
		AuthURL: "https://idp.example/a", TokenURL: "https://idp.example/t", UserInfoURL: "https://idp.example/u", IconURL: "https://cdn.example/i",
	}}})
}

func TestOffer(t *testing.T) {
	want := entity.Offer{Google: true, GitHub: true, OAuth2: []entity.OAuth2Offer{{ID: "idp", Name: "Example ID", IconURL: "https://cdn.example/i"}}}
	if got := withAll(nil).Offer(context.Background()); !reflect.DeepEqual(got, want) {
		t.Errorf("offers %+v, want %+v", got, want)
	}
	none := New(Params{Google: provider.Client{Secret: "left over"}})
	if got := none.Offer(context.Background()); !reflect.DeepEqual(got, entity.Offer{}) {
		t.Errorf("with none set up it offers %+v", got)
	}
}

func TestAuthURL(t *testing.T) {
	c := withAll(nil)
	for p, host := range map[entity.Provider]string{google: "accounts.google.com", github: "github.com", idp: "idp.example"} {
		raw, err := c.AuthURL(context.Background(), entity.AuthURLRequest{Provider: p, State: "st", CallbackURL: "https://app/cb"})
		u, _ := url.Parse(raw)
		if err != nil || u.Host != host || u.Query().Get("state") != "st" || u.Query().Get("redirect_uri") != "https://app/cb" {
			t.Errorf("%s: %s, %v", p.Key(), raw, err)
		}
	}
	unknown := entity.Provider{Method: entity.MethodOAuth2, ID: "google"}
	if _, err := c.AuthURL(context.Background(), entity.AuthURLRequest{Provider: unknown}); err != ErrNoProvider || c.Has(unknown) {
		t.Errorf("a provider nobody added: %v", err)
	}
}

func TestSignIn(t *testing.T) {
	rq := entity.SignInRequest{Provider: idp, Code: "c", CallbackURL: "https://app/cb", SignUpRegion: "eu"}
	const token = `{"access_token":"at","token_type":"Bearer"}`
	verified := answers{"https://idp.example/t": token, "https://idp.example/u": `{"email":"ada@example.com","email_verified":true,"name":"Ada","picture":"https://p/a"}`}

	a := &fakeAccounts{}
	got, err := withAll(a).SignIn(verified.context(), rq)
	if want := (entity.Account{ID: 7, Email: "ada@example.com", Name: "Ada", Picture: "/storage/ada"}); err != nil || got != want {
		t.Errorf("signed in %+v, %v; want %+v", got, err, want)
	}
	if want := []entity.Person{{Email: "ada@example.com", Name: "Ada", Picture: "https://p/a", SignUpRegion: "eu"}}; !reflect.DeepEqual(a.asked, want) {
		t.Errorf("asked for %+v, want %+v", a.asked, want)
	}

	// They join by the address the provider verified; the sign-in goes on when
	// that fails.
	j := &joins{}
	c := withAll(&fakeAccounts{}).(*controller)
	c.members = j
	if _, err := c.SignIn(verified.context(), rq); err != nil || !slices.Equal(j.joined, []string{"7 ada@example.com"}) {
		t.Errorf("%v, joined %v", err, j.joined)
	}

	down := errors.New("down")
	if got, err := withAll(&fakeAccounts{err: down}).SignIn(verified.context(), rq); err != down || got != (entity.Account{}) {
		t.Errorf("no account to be had: %+v, %v", got, err)
	}
	for name, c := range map[string]struct {
		world answers
		p     entity.Provider
		want  error
	}{
		"not set up":  {verified, entity.Provider{Method: entity.MethodOAuth2, ID: "other"}, ErrNoProvider},
		"no answer":   {answers{}, idp, ErrNotIdentified},
		"no verified": {answers{"https://idp.example/t": token, "https://idp.example/u": `{"email":"ada@example.com"}`}, idp, ErrEmailNotVerified},
	} {
		a := &fakeAccounts{}
		rq := rq
		rq.Provider = c.p
		if _, err := withAll(a).SignIn(c.world.context(), rq); !errors.Is(err, c.want) || len(a.asked) != 0 {
			t.Errorf("%s: %v, accounts asked for %+v", name, err, a.asked)
		}
	}
}

func TestErrorsSayWhat(t *testing.T) {
	if ErrNoProvider.Error() != "no such sign-in provider" {
		t.Errorf("%v", ErrNoProvider)
	}
}
