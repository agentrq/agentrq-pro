// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

//go:build agentrq_qa

package peopleproof

import (
	"context"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"

	_ "github.com/agentrq/agentrq-pro/authn"
	_ "github.com/agentrq/agentrq-pro/authz"
	_ "github.com/agentrq/agentrq-pro/limits"
	_ "github.com/agentrq/agentrq-pro/projects"
	_ "github.com/agentrq/agentrq-pro/stripe"
	_ "github.com/agentrq/agentrq-pro/teams"
	_ "github.com/agentrq/agentrq-pro/webhook"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/addon/servertest"
)

// The server is the released one with every add-on here on, each licensed as
// on an operator's server: by a key, here the QA key's, which only a build
// with -tags agentrq_qa takes.

// licenseKey is a key for this server, signed with the published QA key.
func licenseKey(t testing.TB) string {
	t.Helper()
	text, err := os.ReadFile(filepath.Join("..", "..", "qa", "license-qa.key"))
	must(t, err)
	block, _ := pem.Decode(text)
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	must(t, err)
	part := func(v any) string {
		b, err := json.Marshal(v)
		must(t, err)
		return base64.RawURLEncoding.EncodeToString(b)
	}
	body := part(map[string]string{"alg": "EdDSA", "typ": "JWT"}) + "." + part(map[string]any{
		"license": map[string]any{"type": "polyform-noncommercial", "serverName": "localhost", "addons": []string{"projects", "webhook"}},
	})
	return body + "." + base64.RawURLEncoding.EncodeToString(ed25519.Sign(parsed.(ed25519.PrivateKey), []byte(body)))
}

// site is the server, listening, and the routes it says it has.
type site struct {
	*servertest.Server
	t      *testing.T
	url    string
	routes []fiber.Route
	idp    *provider
	mates  map[int64]*person
	// founded are the accounts people have in an organization they made beside
	// their own.
	founded map[int64]bool
}

// lister is an add-on of one route, which keeps the list of every route the
// server has, those of the add-ons among them.
func lister(s *site) addon.AddOn {
	return addon.AddOn{Name: "lister", Block: "lister", Build: func(addon.Host) (addon.Parts, error) {
		return addon.Parts{PublicRoutes: func(r fiber.Router) {
			r.Get("/routes", func(c fiber.Ctx) error {
				s.routes = c.App().GetRoutes(true)
				return c.SendStatus(http.StatusNoContent)
			})
		}}, nil
	}}
}

// addOns are every add-on of this repository, one that others build on before
// them. Stripe is given an account of a test mode's shape.
func addOns(t *testing.T) []addon.AddOn {
	// Not the lister of a server before in the same test: each has its own.
	all := slices.DeleteFunc(slices.Clone(addon.Registered()), func(a addon.AddOn) bool { return a.Name == "lister" })
	order := []string{"webhook", "teams", "authn", "authz", "limits", "projects", "stripe"}
	slices.SortStableFunc(all, func(a, b addon.AddOn) int { return slices.Index(order, a.Name) - slices.Index(order, b.Name) })
	if len(all) != len(order) {
		t.Fatalf("%d add-ons are linked, and this test orders %d: add the new one", len(all), len(order))
	}
	for i, a := range all {
		if a.Name == "stripe" {
			build := a.Build
			all[i].Build = func(h addon.Host) (addon.Parts, error) {
				t.Setenv("AGENTRQ_STRIPE_ACCOUNT_ID", "acct_peopleproof")
				t.Setenv("AGENTRQ_STRIPE_ACCOUNT_SECRET", "sk_test_peopleproof")
				t.Setenv("AGENTRQ_STRIPE_WEBHOOK_SECRET", "whsec_peopleproof")
				return build(h)
			}
		}
	}
	return all
}

// provider is a pretend OAuth provider, which says that whoever comes is who
// is set.
type provider struct{ who string }

func (p *provider) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	answer := func(v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	switch r.URL.Path {
	case "/authorize":
		q := r.URL.Query()
		http.Redirect(w, r, q.Get("redirect_uri")+"?"+url.Values{"code": {p.who}, "state": {q.Get("state")}}.Encode(), http.StatusFound)
	case "/token":
		_ = r.ParseForm()
		answer(map[string]any{"access_token": r.PostForm.Get("code"), "token_type": "Bearer"})
	default:
		email := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		name, _, _ := strings.Cut(email, "@")
		answer(map[string]any{"sub": email, "email": email, "email_verified": true, "name": name})
	}
}

const providers = `
oauth2Providers:
  - {id: idp, name: Example ID, clientId: idp-id, clientSecret: idp-secret, authUrl: "https://idp.example/authorize", tokenUrl: "https://idp.example/token", userInfoUrl: "https://idp.example/userinfo", scopes: [openid, email, profile]}
`

// serve starts the server, on SQLite, or with PEOPLEPROOF_POSTGRES set on a
// database of its own on the Postgres of AGENTRQ_TEST_POSTGRES_DSN.
func serve(t *testing.T, blocks ...map[string]string) *site {
	t.Helper()
	s := &site{t: t, idp: &provider{}, mates: map[int64]*person{}, founded: map[int64]bool{}}
	nothing := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"error":{"type":"invalid_request_error","code":"resource_missing"}}`)
	})
	config := map[string]string{"license": "{edition: polyform-noncommercial, key: " + licenseKey(t) + "}", "auth": providers, "authn": "{enabled: true, invitePeople: true}", "projects": "maxCreatesPerMinute: 0",
		"teams": "{maxInvitesPerDay: 100000, maxInvitesPerUserPerDay: 100000}", "hooks": "allowUserHooks: true", "stripe": "followUp: true"}
	for _, b := range blocks {
		maps.Copy(config, b)
	}
	s.Server = servertest.Start(t, servertest.Options{
		AddOns: append(addOns(t), lister(s)),
		Config: config,
		Hosts: map[string]http.Handler{"idp.example": s.idp, "api.stripe.com": nothing, "hooks.example": nothing,
			"cdn.agentclientprotocol.com": nothing},
		Postgres: os.Getenv("PEOPLEPROOF_POSTGRES") != "",
	})
	listening := httptest.NewServer(s.Server)
	t.Cleanup(listening.Close)
	s.url = listening.URL
	if got := s.send(nil, request{method: http.MethodGet, path: "/api/v1/public/addons/lister/routes"}); len(s.routes) == 0 {
		t.Fatalf("the server listed no routes: %d %s", got.status, got.body)
	}
	return s
}

// request is one a page, or a program, sends.
type request struct {
	method, path, body, contentType string
	header                          map[string]string
}

// answer is what the server said.
type answer struct {
	status int
	header http.Header
	body   string
}

// streams are the paths whose answer does not end.
func streams(path string) bool {
	path, _, _ = strings.Cut(path, "?")
	return strings.HasSuffix(path, "/events/stream") ||
		strings.HasPrefix(path, "/api/v1/workspaces/") && strings.HasSuffix(path, "/events") && strings.Count(path, "/") == 5
}

// direct reaches the listening server itself: the test's default transport
// reaches only pretend hosts.
var direct = &http.Client{
	Transport:     &http.Transport{},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// send sends r as p, or as nobody when p is nil.
func (s *site) send(p *person, r request) answer {
	s.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	late := time.AfterFunc(30*time.Second, cancel)
	defer late.Stop()
	rq, err := http.NewRequestWithContext(ctx, r.method, s.url+r.path, strings.NewReader(r.body))
	must(s.t, err)
	rq.Host = "localhost:3000"
	if r.method != http.MethodGet {
		rq.Header.Set("Origin", servertest.Origin)
		rq.Header.Set("Sec-Fetch-Site", "same-origin")
	}
	if r.body != "" {
		if r.contentType == "" {
			r.contentType = "application/json"
		}
		rq.Header.Set("Content-Type", r.contentType)
	}
	if p != nil {
		rq.Header.Set("Cookie", p.cookie)
		if p.page != "" {
			rq.Header.Set("X-AgentRQ-Page-Account", p.page)
		}
	}
	for k, v := range r.header {
		rq.Header.Set(k, v)
	}
	res, err := direct.Do(rq)
	must(s.t, err)
	defer res.Body.Close()
	if streams(r.path) {
		late.Reset(500 * time.Millisecond)
	}
	// A stream's body is what it said before the wait ran out.
	body, err := io.ReadAll(res.Body)
	if !streams(r.path) || res.StatusCode != http.StatusOK {
		must(s.t, err)
	}
	return answer{res.StatusCode, res.Header, string(body)}
}

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
