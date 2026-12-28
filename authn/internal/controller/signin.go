// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package controller signs people in: it knows the providers there are, and
// finds the account of whoever one of them says signs in.
package controller

import (
	"context"
	"errors"
	"fmt"

	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/authn/internal/mapper"
	"github.com/agentrq/agentrq-pro/authn/internal/provider"
)

type err string

func (e err) Error() string { return string(e) }

const (
	// ErrNoProvider is a provider that is not set up.
	ErrNoProvider err = "no such sign-in provider"
	// ErrEmailNotVerified is a person whose provider has verified no address
	// of theirs.
	ErrEmailNotVerified err = "the provider has verified no email address"
	// ErrNotIdentified is a sign-in whose provider did not say who it is.
	ErrNotIdentified err = "the provider did not say who signs in"
)

type (
	// Controller signs people in.
	Controller interface {
		// Offer is what the login page offers.
		Offer(ctx context.Context) entity.Offer
		// Has is whether a provider is set up.
		Has(p entity.Provider) bool
		// AuthURL is where a person signs in with a provider; ErrNoProvider
		// when it is not set up.
		AuthURL(ctx context.Context, rq entity.AuthURLRequest) (string, error)
		// SignIn is the account of whoever came back from a provider, with the
		// name and address the provider gives them: ErrNoProvider,
		// ErrNotIdentified, ErrEmailNotVerified, or what Accounts answers.
		// When the person says yes to an invitation by it, they are in the
		// organization, if it is to that address.
		SignIn(ctx context.Context, rq entity.SignInRequest) (entity.SignedIn, error)
	}

	// Accounts finds accounts.
	Accounts interface {
		// Account is the account with a person's address, made when there is
		// none and the server's rules allow one.
		Account(ctx context.Context, p entity.Person) (entity.Account, error)
	}

	// Params are what New makes a Controller from.
	Params struct {
		Accounts Accounts
		// Organizations gives a new account its Personal organization, unless
		// they are invited to another.
		Organizations Organizations
		// Members has a person join where they say yes to it.
		Members Members
		// Inviting is whether anybody is invited, and joins, on this server.
		Inviting bool
		// Google and GitHub are not set up with no client id.
		Google provider.Client
		GitHub provider.Client
		OAuth2 []provider.OAuth2
	}

	controller struct {
		accounts  Accounts
		orgs      Organizations
		members   Members
		inviting  bool
		providers map[entity.Provider]provider.Provider
		oauth2    []provider.OAuth2
	}
)

// New is a Controller for the providers in p.
func New(p Params) Controller {
	c := &controller{accounts: p.Accounts, orgs: p.Organizations, members: p.Members, inviting: p.Inviting, providers: map[entity.Provider]provider.Provider{}, oauth2: p.OAuth2}
	if p.Google.ID != "" {
		c.providers[entity.Provider{Method: entity.MethodGoogle}] = provider.NewGoogle(p.Google)
	}
	if p.GitHub.ID != "" {
		c.providers[entity.Provider{Method: entity.MethodGitHub}] = provider.NewGitHub(p.GitHub)
	}
	for _, o := range p.OAuth2 {
		c.providers[entity.Provider{Method: entity.MethodOAuth2, ID: o.ID}] = provider.NewOAuth2(o)
	}
	return c
}

func (c *controller) Offer(context.Context) entity.Offer {
	o := entity.Offer{
		Google: c.Has(entity.Provider{Method: entity.MethodGoogle}),
		GitHub: c.Has(entity.Provider{Method: entity.MethodGitHub}),
	}
	for _, p := range c.oauth2 {
		o.OAuth2 = append(o.OAuth2, mapper.OAuth2ToOffer(p))
	}
	return o
}

func (c *controller) Has(p entity.Provider) bool {
	_, ok := c.providers[p]
	return ok
}

func (c *controller) AuthURL(_ context.Context, rq entity.AuthURLRequest) (string, error) {
	p, ok := c.providers[rq.Provider]
	if !ok {
		return "", ErrNoProvider
	}
	return p.AuthURL(rq.State, rq.CallbackURL), nil
}

func (c *controller) SignIn(ctx context.Context, rq entity.SignInRequest) (entity.SignedIn, error) {
	p, ok := c.providers[rq.Provider]
	if !ok {
		return entity.SignedIn{}, ErrNoProvider
	}
	who, err := p.Exchange(ctx, rq.Code, rq.CallbackURL)
	if errors.Is(err, provider.ErrEmailNotVerified) {
		return entity.SignedIn{}, ErrEmailNotVerified
	}
	if err != nil {
		return entity.SignedIn{}, fmt.Errorf("%w: %w", ErrNotIdentified, err)
	}
	a, err := c.accounts.Account(ctx, mapper.PersonToEntity(who, rq.SignUpRegion))
	if err != nil {
		return entity.SignedIn{}, err
	}
	// The session shows the person as their provider does today; the picture
	// is the account's, which the server keeps a copy of.
	a.Email, a.Name = who.Email, who.Name
	in := entity.SignedIn{Account: a}
	yes := c.inviting && len(rq.Invitation) > 0
	if !yes {
		in.Asks, err = c.members.Asks(ctx, who.Email)
	}
	// Not made here, it is made as the server asks where they start, and the
	// sign-in is refused while it cannot be.
	// Not known to be invited is no no: the next sign-in tells.
	if err := c.orgs.Welcome(ctx, a.ID, yes || in.Asks || err != nil); err != nil {
		zlog.Warn().Err(err).Int64("user_id", a.ID).Msg("[authn] a person signs in without a Personal organization, which was not made")
	}
	// Without either of these too: the invitation stays, and its page asks.
	if yes {
		in.Joined, err = c.members.AcceptSigningIn(ctx, a.ID, who.Email, rq.Invitation)
	}
	if err != nil && !errors.Is(err, ErrGone) {
		zlog.Warn().Err(err).Int64("user_id", a.ID).Msg("[authn] a person signs in without their invitation, which could not be read or accepted")
	}
	return in, nil
}
