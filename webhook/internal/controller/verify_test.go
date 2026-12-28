// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	entity "github.com/agentrq/agentrq-pro/webhook/internal/entity"
	"github.com/agentrq/agentrq-pro/webhook/internal/mapper"
)

// endpoint answers a check as answer says, with the challenge it was sent.
type endpoint func(challenge string) (int, string)

func (e endpoint) RoundTrip(req *http.Request) (*http.Response, error) {
	var body struct {
		Data map[string]string `json:"data"`
	}
	b, _ := io.ReadAll(req.Body)
	_ = json.Unmarshal(b, &body)
	status, text := e(body.Data["challenge"])
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(text)), Header: http.Header{}, Request: req}, nil
}

func (f fixture) answer(e endpoint) { f.c.client = &http.Client{Transport: e} }

func TestAnEndpointMustEchoTheChallenge(t *testing.T) {
	req := entity.WebhookRequest{URL: ptr("https://x.io"), Events: ptr([]string{"*"})}
	for name, tc := range map[string]struct {
		e    endpoint
		want string
	}{
		"plain echo":   {func(c string) (int, string) { return 200, " " + c + "\n" }, ""},
		"JSON echo":    {func(c string) (int, string) { return 201, `{"challenge":"` + c + `"}` }, ""},
		"no echo":      {func(string) (int, string) { return 200, "ok" }, "answered 200 without the challenge"},
		"wrong echo":   {func(string) (int, string) { return 204, `{"challenge":"nope"}` }, "answered 204 without the challenge"},
		"server error": {func(string) (int, string) { return 500, "boom" }, "did not verify: the endpoint answered 500"},
	} {
		f := setup(t)
		f.answer(tc.e)
		_, err := f.c.Create(context.Background(), owner, wsID, req)
		if tc.want == "" {
			if err != nil {
				t.Errorf("%s: %v", name, err)
			}
			continue
		}
		wantWebhookError(t, err, tc.want)
		if n, _ := f.repo.CountWebhooks(context.Background(), wsID); n != 0 {
			t.Errorf("%s: a webhook was saved", name)
		}
	}
}

func TestTurningOnOrMovingAWebhookChecksItsEndpoint(t *testing.T) {
	f, ctx := setup(t), context.Background()
	w := f.create(t, "https://x.io", "*")
	if _, err := f.c.Update(ctx, owner, wsID, w.ID, entity.WebhookRequest{Enabled: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	f.answer(func(string) (int, string) { return 404, "" })
	_, err := f.c.Update(ctx, owner, wsID, w.ID, entity.WebhookRequest{Enabled: ptr(true)})
	wantWebhookError(t, err, "did not verify")
	if row := f.webhook(t, w.ID); row.Enabled {
		t.Error("turned on without a check")
	}
	// Off, it may be moved unchecked; on, it may change all but its URL.
	if _, err := f.c.Update(ctx, owner, wsID, w.ID, entity.WebhookRequest{URL: ptr("https://y.io")}); err != nil {
		t.Errorf("moved while off: %v", err)
	}
	f.answer(func(c string) (int, string) { return 200, c })
	if _, err := f.c.Update(ctx, owner, wsID, w.ID, entity.WebhookRequest{Enabled: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	f.answer(func(string) (int, string) { return 200, "" })
	if _, err := f.c.Update(ctx, owner, wsID, w.ID, entity.WebhookRequest{Description: ptr("d"), URL: ptr("https://y.io")}); err != nil {
		t.Errorf("unchanged URL: %v", err)
	}
	_, err = f.c.Update(ctx, owner, wsID, w.ID, entity.WebhookRequest{URL: ptr("https://z.io")})
	wantWebhookError(t, err, "without the challenge")
}

type unreachable struct{}

func (unreachable) RoundTrip(r *http.Request) (*http.Response, error) {
	return nil, &net.DNSError{Err: "no such host", Name: mapper.ASCIIHost(r.URL.Hostname()), IsNotFound: true}
}

// An agent turns a webhook on without having been shown its whole host.
func TestAFailedCheckDoesNotNameTheWholeHost(t *testing.T) {
	f, ctx := setup(t), context.Background()
	verifies := f.c.client
	w := f.create(t, "https://s3cret.m.example.net/in", "*")
	if _, err := f.c.Update(ctx, owner, wsID, w.ID, entity.WebhookRequest{Enabled: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	f.c.client = &http.Client{Transport: unreachable{}}
	_, err := f.c.Update(ctx, owner, wsID, w.ID, entity.WebhookRequest{Enabled: ptr(true)})
	wantWebhookError(t, err, "did not verify: lookup ….example.net: no such host")

	// A name in other letters is looked up, and named, in ASCII.
	f.c.client = verifies
	w = f.create(t, "https://s3cret.bücher.example/in", "*")
	if _, err := f.c.Update(ctx, owner, wsID, w.ID, entity.WebhookRequest{Enabled: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	f.c.client = &http.Client{Transport: unreachable{}}
	_, err = f.c.Update(ctx, owner, wsID, w.ID, entity.WebhookRequest{Enabled: ptr(true)})
	wantWebhookError(t, err, "did not verify: lookup ….bücher.example: no such host")
}

func TestChecksAreRateLimited(t *testing.T) {
	f, ctx := setup(t), context.Background()
	req := entity.WebhookRequest{URL: ptr("https://x.io"), Events: ptr([]string{"*"})}
	f.c.limiter = limiter{allow: false}
	_, err := f.c.Create(ctx, owner, wsID, req)
	var we *entity.WebhookError
	if !errors.As(err, &we) || !we.Throttled {
		t.Fatalf("account limit: err = %v", err)
	}
	f.c.limiter = limiter{allow: true}
	f.answer(func(string) (int, string) { return 500, "" })
	for range maxChecksPerHour {
		_, err := f.c.Create(ctx, owner, wsID, req)
		wantWebhookError(t, err, "did not verify")
	}
	_, err = f.c.Create(ctx, owner, wsID, req)
	if !errors.As(err, &we) || !we.Throttled {
		t.Fatalf("workspace limit: err = %v", err)
	}
	// A fork counts against its parent; an hour on, there is a new budget.
	if _, err := f.c.Create(ctx, owner, forkID, req); !errors.As(err, &we) || !we.Throttled {
		t.Errorf("a fork's check: err = %v", err)
	}
	f.clock.add(time.Hour)
	f.c.checks.sweep(f.clock.now())
	if len(f.c.checks.m) != 0 {
		t.Errorf("sweep left %d", len(f.c.checks.m))
	}
	_, err = f.c.Create(ctx, owner, wsID, req)
	wantWebhookError(t, err, "did not verify")
	f.c.checks.sweep(f.clock.now())
	if len(f.c.checks.m) != 1 {
		t.Errorf("sweep dropped a live window")
	}
}

func TestAnAccountMayCheckOnceASecondAndFiveTimesAMinute(t *testing.T) {
	clk := &clock{t: time.Unix(1_000_000, 0)}
	l := newAccountLimiter(clk.now)
	if !l.AllowWebhookVerification(owner) || l.AllowWebhookVerification(owner) {
		t.Fatal("not once a second")
	}
	if !l.AllowWebhookVerification(stranger) {
		t.Error("another account shares the limit")
	}
	for i := range perMinute - 1 {
		clk.add(time.Second)
		if !l.AllowWebhookVerification(owner) {
			t.Fatalf("check %d refused", i+2)
		}
	}
	clk.add(time.Second)
	if l.AllowWebhookVerification(owner) {
		t.Fatal("a sixth check in a minute")
	}
	// A minute after the first, one more.
	clk.add(time.Minute - perMinute*time.Second)
	if !l.AllowWebhookVerification(owner) || len(l.m[owner]) != perMinute {
		t.Errorf("a minute on: %v", l.m[owner])
	}
	// The sweep drops an account idle for a minute, and keeps the rest.
	l.sweep(clk.now())
	if len(l.m) != 1 {
		t.Errorf("sweep left %d accounts", len(l.m))
	}
	clk.add(time.Minute)
	l.sweep(clk.now())
	if len(l.m) != 0 {
		t.Errorf("sweep left %d accounts", len(l.m))
	}
}
