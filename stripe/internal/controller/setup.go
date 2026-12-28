// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strings"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/service"
)

// webhookPath is where the server takes Stripe's webhooks.
const webhookPath = "/api/v1/public/addons/stripe/webhook"

// SetUp has Stripe send its webhooks to the server at p.Address, and keeps the
// secret that they are signed with. Done again it makes nothing twice: Stripe
// tells a secret once, so an endpoint whose secret is lost is replaced, and
// only if that is asked for. The one before stays, as the server still knows
// its secret alone. It goes when this is done again with the new one's place.
func SetUp(ctx context.Context, s service.Service, p entity.SetUp) (entity.WasSetUp, error) {
	address, err := webhookAddress(p.Address)
	if err != nil {
		return entity.WasSetUp{}, err
	}
	out := entity.WasSetUp{Address: address}
	there, err := s.Endpoints(ctx, address)
	if err != nil {
		return out, askedStripe(err)
	}
	if len(there) > 0 && !p.Replace {
		return tidyUp(ctx, s, p.Secret.Of(), there, out)
	}
	// Before anything is made whose secret then has no place.
	if err := p.Secret.Reserve(); err != nil {
		return out, err
	}
	made, secret, err := s.CreateEndpoint(ctx, address)
	if err != nil {
		return out, errors.Join(askedStripe(err), p.Secret.Drop())
	}
	if err := p.Secret.Keep(made.ID, secret); err != nil {
		return out, errors.Join(err, s.DeleteEndpoint(context.WithoutCancel(ctx), made.ID), p.Secret.Drop())
	}
	out.Made, out.Old = true, len(there)
	return out, nil
}

// tidyUp has the endpoint kept send what this release needs, and deletes the
// others of there: the server knows one secret, so theirs only fail.
func tidyUp(ctx context.Context, s service.Service, kept string, there []service.Endpoint, out entity.WasSetUp) (entity.WasSetUp, error) {
	if !slices.ContainsFunc(there, func(e service.Endpoint) bool { return e.ID == kept }) {
		return out, entity.ErrSecretTold
	}
	if err := s.SaveEndpoint(ctx, kept); err != nil {
		return out, askedStripe(err)
	}
	for _, e := range there {
		if e.ID == kept {
			continue
		}
		if err := s.DeleteEndpoint(ctx, e.ID); err != nil {
			return out, fmt.Errorf("%w: %w", entity.ErrOldEndpoint, err)
		}
		out.Removed++
	}
	return out, nil
}

// webhookAddress is where the server at address takes webhooks. Stripe refuses
// one that only this machine or network can reach.
func webhookAddress(address string) (string, error) {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return "", entity.ErrAddress
	}
	// Written in one way: another is another webhook to Stripe.
	host := strings.ToLower(u.Hostname())
	ip := net.ParseIP(host)
	if host == "localhost" || ip != nil && (ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified()) {
		return "", entity.ErrAddress
	}
	if port := u.Port(); port != "" && port != "443" {
		host = net.JoinHostPort(host, port)
	} else if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return "https://" + host + webhookPath, nil
}

// askedStripe is err as whoever sets it up reads it, with what Stripe said.
func askedStripe(err error) error { return fmt.Errorf("ask Stripe: %w", err) }
