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
	"strings"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/service"
)

// webhookPath is where the server takes Stripe's webhooks.
const webhookPath = "/api/v1/public/addons/stripe/webhook"

// SetUp has Stripe send its webhooks to the server at p.Address, and keeps the
// secret that they are signed with. Done again it makes nothing twice: Stripe
// tells a secret once, so an endpoint whose secret is lost is replaced, and
// only if that is asked for.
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
		if !p.Secret.There() {
			return out, entity.ErrSecretTold
		}
		// As a release that needs another event has it.
		for _, e := range there {
			if err := s.SaveEndpoint(ctx, e.ID); err != nil {
				return out, askedStripe(err)
			}
		}
		return out, nil
	}
	// Before anything is made whose secret then has no place.
	if err := p.Secret.Reserve(); err != nil {
		return out, err
	}
	made, secret, err := s.CreateEndpoint(ctx, address)
	if err != nil {
		return out, errors.Join(askedStripe(err), p.Secret.Drop())
	}
	if err := p.Secret.Keep(secret); err != nil {
		return out, errors.Join(err, s.DeleteEndpoint(context.WithoutCancel(ctx), made.ID), p.Secret.Drop())
	}
	out.Made = true
	// The old ones last, so that no webhook is lost in between.
	for _, e := range there {
		if err := s.DeleteEndpoint(ctx, e.ID); err != nil {
			return out, fmt.Errorf("%w: %w", entity.ErrOldEndpoint, askedStripe(err))
		}
		out.Replaced++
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
	ip := net.ParseIP(u.Hostname())
	if u.Hostname() == "localhost" || ip != nil && (ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified()) {
		return "", entity.ErrAddress
	}
	return "https://" + u.Host + webhookPath, nil
}

// askedStripe is err as whoever sets it up reads it, with what Stripe said.
func askedStripe(err error) error { return fmt.Errorf("ask Stripe: %w", err) }
