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
type noOrganizations struct {
	Organizations
	welcomed *[]string
	err      error
}

func (n noOrganizations) Welcome(_ context.Context, personID, invitationID int64) error {
	if n.welcomed != nil {
		*n.welcomed = append(*n.welcomed, fmt.Sprint(personID, " ", invitationID))
	}
	return n.err
}

// answersOf keeps what was asked about a person who signs in, and answers err.
type answersOf struct {
	Members
	asked []string
	err   error
	// asks is the invitation to answer, and unread why it is not known.
	asks   int64
	unread error
}

func (a *answersOf) AcceptSigningIn(_ context.Context, userID int64, email string, tokens []string) (int64, error) {
	a.asked = append(a.asked, fmt.Sprint("accept ", userID, " ", email, " ", tokens))
	if a.err != nil {
		return 0, a.err
	}
	return 70, nil
}

func (a *answersOf) Asks(_ context.Context, email string, tokens []string) (int64, error) {
	a.asked = append(a.asked, fmt.Sprint("asks ", email, " ", tokens))
	return a.asks, a.unread
}

func withAll(a Accounts) Controller {
	return New(Params{Accounts: a, Organizations: noOrganizations{}, Members: &answersOf{}, Google: provider.Client{ID: "g"}, GitHub: provider.Client{ID: "h"}, OAuth2: []provider.OAuth2{{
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
	if want := (entity.SignedIn{Account: entity.Account{ID: 7, Email: "ada@example.com", Name: "Ada", Picture: "/storage/ada"}}); err != nil || got != want {
		t.Errorf("signed in %+v, %v; want %+v", got, err, want)
	}
	if want := []entity.Person{{Email: "ada@example.com", Name: "Ada", Picture: "https://p/a", SignUpRegion: "eu"}}; !reflect.DeepEqual(a.asked, want) {
		t.Errorf("asked for %+v, want %+v", a.asked, want)
	}

	// With a yes they join, by the address the provider verified, and with none
	// they are asked; the sign-in goes on when joining fails.
	yes := rq
	yes.Invitation = []string{"t"}
	for _, c := range []struct {
		rq     entity.SignInRequest
		asks   int64
		err    error
		asked  []string
		joined int64
		in     bool
		waits  entity.Wait
	}{
		{yes, 5, nil, []string{"asks ada@example.com [t]", "accept 7 ada@example.com [t]"}, 70, false, ""},
		{yes, 0, ErrGone, []string{"asks ada@example.com [t]", "accept 7 ada@example.com [t]"}, 0, false, ""},
		{yes, 5, ErrFull, []string{"asks ada@example.com [t]", "accept 7 ada@example.com [t]"}, 0, false, "seat"},
		{yes, 5, ErrSeatsChange, []string{"asks ada@example.com [t]", "accept 7 ada@example.com [t]"}, 0, false, "change"},
		{yes, 5, errDown, []string{"asks ada@example.com [t]", "accept 7 ada@example.com [t]"}, 0, false, ""},
		{rq, 5, nil, []string{"asks ada@example.com []"}, 0, true, ""},
		{rq, 0, nil, []string{"asks ada@example.com []"}, 0, false, ""},
	} {
		a, welcomed := &answersOf{err: c.err, asks: c.asks}, []string{}
		all := withAll(&fakeAccounts{}).(*controller)
		all.members, all.orgs = a, noOrganizations{welcomed: &welcomed}
		if got, err := all.SignIn(verified.context(), c.rq); err != nil || got.Account.ID != 7 || got.Joined != c.joined || got.Asks != c.in || got.Waits != c.waits || !slices.Equal(a.asked, c.asked) {
			t.Errorf("%+v: %+v, %v, asked %q", c, got, err, a.asked)
		}
		if want := fmt.Sprint("7 ", c.asks); !slices.Equal(welcomed, []string{want}) {
			t.Errorf("%+v: welcomed %q", c, welcomed)
		}
	}
	// It does not when it is not known whether they are invited, or their own
	// organization is not made.
	for name, c := range map[string]struct{ unread, unmade error }{"not read": {errDown, nil}, "not made": {nil, errDown}} {
		a, welcomed := &answersOf{unread: c.unread}, []string{}
		all := withAll(&fakeAccounts{}).(*controller)
		all.members, all.orgs = a, noOrganizations{welcomed: &welcomed, err: c.unmade}
		if got, err := all.SignIn(verified.context(), yes); err != errDown || got != (entity.SignedIn{}) || len(a.asked) != 1 || len(welcomed) != 0 && c.unread != nil {
			t.Errorf("%s: %+v, %v, asked %q, welcomed %q", name, got, err, a.asked, welcomed)
		}
	}

	down := errors.New("down")
	if got, err := withAll(&fakeAccounts{err: down}).SignIn(verified.context(), rq); err != down || got != (entity.SignedIn{}) {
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
