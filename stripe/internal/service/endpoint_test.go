// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package service

import (
	"errors"
	"slices"
	"testing"

	"github.com/stripe/stripe-go/v87"

	"github.com/agentrq/agentrq-pro/stripe/internal/stripetest"
)

func TestEndpoints(t *testing.T) {
	const url = "https://app.example/hook"
	ctx := t.Context()
	pretended, s := pretend(t)
	pretended.AddEndpoint(stripetest.Endpoint{ID: "we_other", URL: "https://app.example/hook/else"})
	made, secret, err := s.CreateEndpoint(ctx, url)
	if err != nil || made != (Endpoint{ID: "we_1", URL: url}) || secret != "whsec_1" {
		t.Fatalf("made %+v, %v", made, err)
	}
	if e := pretended.Endpoints()[1]; e.Version != stripe.APIVersion || !slices.Contains(e.Events, "customer.subscription.updated") || slices.Contains(e.Events, "*") {
		t.Errorf("Stripe has %+v", e)
	}
	if got, err := s.Endpoints(ctx, url); err != nil || !slices.Equal(got, []Endpoint{made}) {
		t.Errorf("there are %+v, %v", got, err)
	}
	// One that sends too little, and was turned off.
	pretended.AddEndpoint(stripetest.Endpoint{ID: "we_old", URL: url, Disabled: true})
	if err := s.SaveEndpoint(ctx, "we_old"); err != nil || pretended.Endpoints()[2].Disabled || len(pretended.Endpoints()[2].Events) != len(events) {
		t.Errorf("saved as %+v, %v", pretended.Endpoints()[2], err)
	}
	if err := s.DeleteEndpoint(ctx, "we_old"); err != nil || len(pretended.Endpoints()) != 2 {
		t.Errorf("deleted: %v", err)
	}
	for _, err := range []error{s.SaveEndpoint(ctx, "we_old"), s.DeleteEndpoint(ctx, "we_old")} {
		if !errors.Is(err, ErrNoAnswer) {
			t.Errorf("one that is gone: %v", err)
		}
	}
}

func TestEndpointsOfAnother(t *testing.T) {
	pretended, s := pretend(t)
	fails := func(why error) {
		t.Helper()
		if _, err := s.Endpoints(t.Context(), ""); !errors.Is(err, why) {
			t.Errorf("listed with %v", err)
		}
		if _, _, err := s.CreateEndpoint(t.Context(), ""); !errors.Is(err, why) {
			t.Errorf("made with %v", err)
		}
	}
	pretended.OtherAccount(true)
	fails(ErrOtherAccount)
	pretended.OtherAccount(false)
	if _, err := s.Endpoints(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	pretended.Fail(400)
	fails(ErrNoAnswer)
}
