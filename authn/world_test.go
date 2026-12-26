// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package authn

import (
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

// world is the providers: Google, GitHub and two an admin added. Each keeps to
// the standard: a code works once, for the client and the callback it was made
// for. A person who comes to sign in is sent straight
// back, as who.
type world struct {
	mu        sync.Mutex
	providers []*fakeProvider
	who       person
	// redeemed counts the codes the server asked to redeem.
	redeemed int
	// moved are the addresses that redirect, and where to.
	moved map[string]string
	// plain counts the requests that came over plain http.
	plain int
}

// person is who signs in at a provider.
type person struct {
	email, name string
	unverified  bool
}

type fakeProvider struct {
	name, authorize, token string
	codes                  map[string]grant
	tokens                 map[string]person
}

type grant struct {
	who      person
	redirect string
}

func newWorld() *world {
	w := &world{who: ada}
	for _, p := range [][3]string{
		{"google", "accounts.google.com/o/oauth2/auth", "oauth2.googleapis.com/token"},
		{"github", "github.com/login/oauth/authorize", "github.com/login/oauth/access_token"},
		{"idp", "idp.example/authorize", "idp.example/token"},
		{"other", "other.example/authorize", "other.example/token"},
	} {
		w.providers = append(w.providers, &fakeProvider{name: p[0], authorize: p[1], token: p[2], codes: map[string]grant{}, tokens: map[string]person{}})
	}
	return w
}

// hosts are the world's, by name.
func (w *world) hosts() map[string]http.Handler {
	hosts := map[string]http.Handler{}
	for _, h := range []string{"accounts.google.com", "oauth2.googleapis.com", "www.googleapis.com", "github.com", "api.github.com", "idp.example", "other.example", "sso.example"} {
		hosts[h] = w
	}
	return hosts
}

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (w *world) ServeHTTP(rw http.ResponseWriter, r *http.Request) {
	w.mu.Lock()
	defer w.mu.Unlock()
	at := r.URL.Host + r.URL.Path
	if r.URL.Scheme == "http" {
		w.plain++
	}
	if to := w.moved[at]; to != "" {
		http.Redirect(rw, r, to, http.StatusTemporaryRedirect)
		return
	}
	for _, p := range w.providers {
		switch who, known := p.tokens[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]; {
		case at == p.authorize:
			p.approve(rw, r, w.who)
			return
		case at == p.token:
			w.redeemed++
			p.redeem(rw, r)
			return
		case known:
			userInfo(rw, at, who)
			return
		}
	}
	http.Error(rw, "nothing at "+at, http.StatusUnauthorized)
}

// approve sends who came back to where the server asked for, with a code.
func (p *fakeProvider) approve(rw http.ResponseWriter, r *http.Request, who person) {
	q := r.URL.Query()
	if q.Get("client_id") != p.name+"-id" || q.Get("response_type") != "code" {
		http.Error(rw, "refused "+r.URL.String(), http.StatusBadRequest)
		return
	}
	code := "code-" + rand.Text()
	p.codes[code] = grant{who: who, redirect: q.Get("redirect_uri")}
	http.Redirect(rw, r, q.Get("redirect_uri")+"?"+url.Values{"code": {code}, "state": {q.Get("state")}}.Encode(), http.StatusFound)
}

// redeem answers a token request.
func (p *fakeProvider) redeem(rw http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	id, secret, basic := r.BasicAuth()
	if !basic {
		id, secret = r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
	}
	code := r.PostForm.Get("code")
	g, ok := p.codes[code]
	delete(p.codes, code)
	if !ok || id != p.name+"-id" || secret != p.name+"-secret" || r.PostForm.Get("redirect_uri") != g.redirect {
		send(rw, http.StatusBadRequest, map[string]any{"error": "invalid_grant", "error_description": "refused " + code + " of " + secret})
		return
	}
	access := "access-" + rand.Text()
	p.tokens[access] = g.who
	send(rw, http.StatusOK, map[string]any{"access_token": access, "token_type": "Bearer"})
}

// userInfo answers who a token is for, as each provider words it.
func userInfo(rw http.ResponseWriter, at string, who person) {
	verified := !who.unverified
	switch at {
	case "www.googleapis.com/oauth2/v2/userinfo":
		send(rw, http.StatusOK, map[string]any{"id": "1", "email": who.email, "verified_email": verified, "name": who.name})
	case "api.github.com/user":
		send(rw, http.StatusOK, map[string]any{"id": 1, "login": who.name, "email": who.email})
	case "api.github.com/user/emails":
		send(rw, http.StatusOK, []map[string]any{{"email": who.email, "primary": true, "verified": verified}})
	default:
		send(rw, http.StatusOK, map[string]any{"sub": "1", "email": who.email, "email_verified": verified, "name": who.name})
	}
}
