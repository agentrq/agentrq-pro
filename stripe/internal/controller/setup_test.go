// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"errors"
	"slices"
	"testing"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/service"
	"github.com/agentrq/agentrq-pro/stripe/internal/stripetest"
)

const hook = "https://app.example/api/v1/public/addons/stripe/webhook"

// place is where a test keeps the secret; refuses names what fails.
type place struct {
	of, secret, refuses string
	taken               bool
}

func (p *place) Of() string { return p.of }

func (p *place) Reserve() error {
	if p.taken {
		return entity.ErrPlaceTaken
	}
	p.taken = true
	return nil
}

func (p *place) Keep(id, secret string) error {
	if p.refuses == "keep" {
		return down
	}
	p.of, p.secret = id, secret
	return nil
}

func (p *place) Drop() error { *p = place{}; return nil }

func settingUp(t *testing.T) (*stripetest.Stripe, func(p entity.SetUp) (entity.WasSetUp, error)) {
	t.Helper()
	pretended := stripetest.New(t)
	s, err := service.New(service.Params{Account: stripetest.Account, Key: stripetest.Key, URL: pretended.URL})
	must(t, err)
	return pretended, func(p entity.SetUp) (entity.WasSetUp, error) {
		if p.Address == "" {
			p.Address = "https://app.example/"
		}
		return SetUp(ctx, s, p)
	}
}

func ids(s *stripetest.Stripe) (out []string) {
	for _, e := range s.Endpoints() {
		out = append(out, e.ID)
	}
	return out
}

func TestSetUp(t *testing.T) {
	stripe, setUp := settingUp(t)
	stripe.AddEndpoint(stripetest.Endpoint{ID: "we_other", URL: "https://other.example/hook"})
	kept := &place{}
	if did, err := setUp(entity.SetUp{Secret: kept}); err != nil || did != (entity.WasSetUp{Address: hook, Made: true}) || kept.secret != "whsec_1" {
		t.Fatalf("did %+v, %v", did, err)
	}
	// Again it makes nothing.
	if did, err := setUp(entity.SetUp{Secret: kept}); err != nil || did != (entity.WasSetUp{Address: hook}) || !slices.Equal(ids(stripe), []string{"we_other", "we_1"}) {
		t.Errorf("again: %+v, %v, with %v", did, err, ids(stripe))
	}
	// Without the secret there is no way but a new one, which is asked for.
	lost := &place{}
	if _, err := setUp(entity.SetUp{Secret: lost}); !errors.Is(err, entity.ErrSecretTold) || lost.taken {
		t.Errorf("a lost secret: %v", err)
	}
	if did, err := setUp(entity.SetUp{Secret: kept, Replace: true}); !errors.Is(err, entity.ErrPlaceTaken) || did.Made || len(ids(stripe)) != 2 {
		t.Errorf("over the old secret: %+v, %v", did, err)
	}
	// The server knows the old secret until it is restarted: both stay.
	if did, err := setUp(entity.SetUp{Secret: lost, Replace: true}); err != nil || did != (entity.WasSetUp{Address: hook, Made: true, Old: 1}) || lost.secret != "whsec_2" || !slices.Equal(ids(stripe), []string{"we_other", "we_1", "we_2"}) {
		t.Errorf("replaced: %+v, %v, with %v", did, err, ids(stripe))
	}
	if did, err := setUp(entity.SetUp{Secret: lost}); err != nil || did != (entity.WasSetUp{Address: hook, Removed: 1}) || !slices.Equal(ids(stripe), []string{"we_other", "we_2"}) {
		t.Errorf("tidied up: %+v, %v, with %v", did, err, ids(stripe))
	}
	// The place of the one that is gone is of none that is there.
	if _, err := setUp(entity.SetUp{Secret: kept}); !errors.Is(err, entity.ErrSecretTold) || len(ids(stripe)) != 2 {
		t.Errorf("the old secret: %v", err)
	}
	// The same server written in another way is the same.
	for _, address := range []string{"https://App.Example:443", "https://app.example:", "https://APP.example/"} {
		if did, err := setUp(entity.SetUp{Address: address, Secret: lost}); err != nil || did.Made || did.Address != hook {
			t.Errorf("%s: %+v, %v", address, did, err)
		}
	}
	for address, want := range map[string]string{"https://app.example:8443": "https://app.example:8443", "https://[2001:db8::1]": "https://[2001:db8::1]", "https://[2001:db8::1]:8443": "https://[2001:db8::1]:8443"} {
		if did, err := setUp(entity.SetUp{Address: address, Secret: &place{}}); err != nil || did.Address != want+webhookPath {
			t.Errorf("%s: %+v, %v", address, did, err)
		}
	}
}

func TestSetUpFails(t *testing.T) {
	stripe, setUp := settingUp(t)
	for _, address := range []string{"app.example", "http://app.example", "https://", "https://:443", "https://app.example/base", "https://app.example?a=1", "https://app.example#a", "https://me@app.example", "https://a b", "https://localhost", "https://127.0.0.1:8443", "https://10.0.0.4", "https://0.0.0.0"} {
		if _, err := setUp(entity.SetUp{Address: address, Secret: &place{}}); !errors.Is(err, entity.ErrAddress) {
			t.Errorf("%s: %v", address, err)
		}
	}
	// What is not kept is not left in Stripe, nor an empty file without one.
	kept := &place{refuses: "keep"}
	if _, err := setUp(entity.SetUp{Secret: kept}); !errors.Is(err, down) || kept.taken || len(ids(stripe)) != 0 {
		t.Errorf("not kept: %v, with %v", err, ids(stripe))
	}
	const path = "/v1/webhook_endpoints"
	stripe.Break(path, 400, false)
	if did, err := setUp(entity.SetUp{Secret: kept}); !errors.Is(err, service.ErrNoAnswer) || kept.taken || did.Made {
		t.Errorf("not made: %+v, %v", did, err)
	}
	if _, err := setUp(entity.SetUp{Secret: kept}); err != nil {
		t.Fatal(err)
	}
	stripe.Break(path, 400, false)
	if _, err := setUp(entity.SetUp{Secret: kept}); !errors.Is(err, service.ErrNoAnswer) {
		t.Errorf("not saved: %v", err)
	}
	next := &place{}
	if _, err := setUp(entity.SetUp{Secret: next, Replace: true}); err != nil {
		t.Fatal(err)
	}
	stripe.Break(path+"/"+kept.of, 400, false)
	if did, err := setUp(entity.SetUp{Secret: next}); !errors.Is(err, entity.ErrOldEndpoint) || did.Removed != 0 || len(ids(stripe)) != 2 {
		t.Errorf("the old one stays: %+v, %v", did, err)
	}
	if did, err := setUp(entity.SetUp{Secret: next}); err != nil || did.Removed != 1 {
		t.Errorf("and goes the next time: %+v, %v", did, err)
	}
	stripe.Fail(400)
	if _, err := setUp(entity.SetUp{Secret: kept}); !errors.Is(err, service.ErrNoAnswer) {
		t.Errorf("no answer: %v", err)
	}
}
