// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package worksontest lets an add-on's test send a request of somebody who
// works in another account than their own, to a real server.
package worksontest

import (
	"context"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/golang-jwt/jwt/v5"
	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/addon/servertest"
)

// AddOn signs people in, in place of addontest.SignInAddOn, and lets each
// person who is a key of members work on the account named for them.
func AddOn(members map[int64]int64) addon.AddOn {
	return addon.AddOn{
		Name: "worksontest", Block: "worksontest", SignsIn: true, Defaults: []byte("enabled: false\n"),
		Build: func(h addon.Host) (addon.Parts, error) {
			return addon.Parts{Authn: &addon.Authn{
				Routes:       func(fiber.Router) {},
				Authenticate: h.SignIn.Authenticate,
				WorksOn: func(_ context.Context, person, account int64) (bool, error) {
					return members[person] == account, nil
				},
				Shared: func(_ context.Context, account int64) (bool, error) {
					return slices.Contains(slices.Collect(maps.Values(members)), account), nil
				},
				LoginPage: func(context.Context) addon.LoginPage { return addon.LoginPage{} },
			}}, nil
		},
	}
}

// Call sends a request to the REST API as person, working on account, as
// their page sends it, and answers its status and body. path is the one under
// /api/v1; body, when there is one, is JSON.
func Call(t testing.TB, s *servertest.Server, person, account int64, method, path, body string) (int, string) {
	t.Helper()
	r := httptest.NewRequest(method, "http://localhost/api/v1"+path, strings.NewReader(body))
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	w := Send(s, person, account, r)
	got, _ := io.ReadAll(w.Result().Body)
	return w.Code, string(got)
}

// Send sends r to the server in the session of person, working on account.
func Send(s *servertest.Server, person, account int64, r *http.Request) *httptest.ResponseRecorder {
	p, a := monoflake.ID(person).String(), monoflake.ID(account).String()
	// The session a server on the test config issues for one who has switched.
	// Signing with a secret of bytes does not fail.
	token, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": p, "acc": a, "aud": "actor:human:account", "exp": time.Now().Add(time.Hour).Unix(),
	}).SignedString([]byte("servertest-api"))
	r.Header.Set("X-AgentRQ-Page-Account", a)
	r.AddCookie(&http.Cookie{Name: "at", Value: token})
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}
