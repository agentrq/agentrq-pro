// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package authn

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq-pro/authn/internal/license"
	"github.com/agentrq/agentrq-pro/internal/accountid/accountidtest"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/addon/servertest"
)

// These tests sign people in on the released server (addon/servertest), its
// states, cookies, accounts and sessions its own, at pretend providers.

const (
	origin   = servertest.Origin
	authPath = "/api/v1/auth/"
)

// providersYAML sets up every provider of the world's, in the server's own auth
// block: the add-on takes them over from there.
const providersYAML = `
google: {clientId: google-id, clientSecret: google-secret}
github: {clientId: github-id, clientSecret: github-secret}
oauth2Providers:
  - {id: idp, name: Example ID, clientId: idp-id, clientSecret: idp-secret, authUrl: "https://idp.example/authorize", tokenUrl: "https://idp.example/token", userInfoUrl: "https://idp.example/userinfo", scopes: [openid, email, profile], iconUrl: "https://cdn.example/idp.png"}
  - {id: google, name: Not Google, clientId: other-id, clientSecret: other-secret, authUrl: "https://other.example/authorize", tokenUrl: "https://other.example/token", userInfoUrl: "https://other.example/userinfo", scopes: [email]}
`

var ada = person{email: "ada@example.com", name: "Ada"}

// ways are the ways to sign in, by the path of each, as the server's audit
// line names them: method, then provider.
var ways = map[string]string{
	"google": "google", "github": "github", "oauth2/idp": "oauth2 idp",
	// An admin's provider that is named google is not Google.
	"oauth2/google": "oauth2 google",
}

// site is a server with the add-on on.
type site struct {
	*servertest.Server
	t *testing.T
	*world
	// at is the web app's address.
	at string
}

// serve starts a server with blocks laid over its config. host, if any,
// changes what the add-on is built on, and more are add-ons beside it.
func serve(t *testing.T, blocks map[string]string, host func(h *addon.Host), more ...addon.AddOn) *site {
	t.Helper()
	fakeCover(t, nil)
	a := AddOn
	if host != nil {
		a.Build = func(h addon.Host) (addon.Parts, error) { host(&h); return AddOn.Build(h) }
	}
	// Any add-on's key does.
	config := map[string]string{
		"auth": providersYAML, "webhooks": "{enabled: false, licenseKey: a-key}",
		// The address servertest's browsers come from, which may name another.
		"network": "trustedProxies: 192.0.2.1",
	}
	for name, block := range blocks {
		config[name] = block
	}
	s := &site{t: t, world: newWorld(), at: origin}
	s.Server = servertest.Start(t, servertest.Options{AddOns: append([]addon.AddOn{a}, more...), Config: config, Hosts: s.hosts()})
	return s
}

// browser is a person's, at an address of its own: the server writes only so
// many audit lines for one. It keeps all the server sent it.
type browser struct {
	*http.Client
	s    *site
	ip   string
	seen bytes.Buffer
}

var browsers int

func (s *site) browser() *browser {
	browsers++
	b := &browser{Client: s.Browser(), s: s, ip: fmt.Sprintf("198.51.%d.%d", browsers/256, browsers%256)}
	b.Transport = watched{b, b.Transport}
	return b
}

type watched struct {
	b    *browser
	next http.RoundTripper
}

func (w watched) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("X-Real-IP", w.b.ip)
	res, err := w.next.RoundTrip(r)
	if err != nil || !strings.HasPrefix(r.URL.String(), w.b.s.at) {
		return res, err
	}
	body, err := io.ReadAll(res.Body)
	res.Body = io.NopCloser(bytes.NewReader(body))
	_ = res.Header.Write(&w.b.seen)
	w.b.seen.Write(body)
	return res, err
}

// open goes to an address, and answers the status and body of where it ends,
// and that address, without the web app's.
func (b *browser) open(address string) (status int, body, end string) {
	b.s.t.Helper()
	res, err := b.Get(address)
	if err != nil {
		b.s.t.Fatal(err)
	}
	defer res.Body.Close()
	text, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(text), strings.TrimPrefix(res.Request.URL.String(), b.s.at)
}

// signIn signs in a way, and answers where it ends.
func (b *browser) signIn(way, query string) string {
	b.s.t.Helper()
	_, _, end := b.open(b.s.at + authPath + way + "/login" + query)
	return end
}

// leave signs in a way up to the callback, and answers its address, which the
// browser has yet to open.
func (b *browser) leave(way string) string {
	b.s.t.Helper()
	b.CheckRedirect = func(r *http.Request, _ []*http.Request) error {
		if strings.HasSuffix(r.URL.Path, "/callback") {
			return http.ErrUseLastResponse
		}
		return nil
	}
	defer func() { b.CheckRedirect = nil }()
	res, err := b.Get(b.s.at + authPath + way + "/login")
	if err != nil {
		b.s.t.Fatal(err)
	}
	callback := res.Header.Get("Location")
	if !strings.HasPrefix(callback, b.s.at+authPath+way+"/callback?") {
		b.s.t.Fatalf("%s sent back to %q", way, callback)
	}
	return callback
}

// me is who the browser is signed in as; a zero user for nobody.
func (b *browser) me() (u struct{ ID, Email, Name string }) {
	b.s.t.Helper()
	status, body, _ := b.open(b.s.at + authPath + "user")
	if status == http.StatusOK {
		if err := json.Unmarshal([]byte(body), &u); err != nil {
			b.s.t.Fatal(err)
		}
	}
	return u
}

// accounts are the addresses of the add-on's accounts, root's never among them.
func (s *site) accounts() []string {
	s.t.Helper()
	var emails []string
	if err := s.DB().Raw("SELECT email FROM addon_authn_users ORDER BY id").Scan(&emails).Error; err != nil {
		s.t.Fatal(err)
	}
	return emails
}

// audited are the server's audit lines of sign-ins.
func (s *site) audited() []string {
	var out []string
	for _, l := range s.Log() {
		if l["audit"] == nil || l["action"] != "auth.login" {
			continue
		}
		var parts []string
		for _, k := range []string{"outcome", "method", "provider", "reason"} {
			if v, _ := l[k].(string); v != "" {
				parts = append(parts, v)
			}
		}
		out = append(out, strings.Join(parts, " "))
	}
	return out
}

// checkNoSecrets fails when a client secret, a code or a token of a
// provider's is in what the server logged or sent the browsers.
func (s *site) checkNoSecrets(browsers ...*browser) {
	s.t.Helper()
	log, _ := json.Marshal(s.Log())
	out := map[string]string{"the log": string(log)}
	for _, b := range browsers {
		out["an answer"] += b.seen.String()
	}
	for where, text := range out {
		for _, secret := range []string{"google-secret", "github-secret", "idp-secret", "other-secret", "access-", "code-"} {
			if i := strings.Index(text, secret); i >= 0 {
				s.t.Errorf("%s has %q: …%s…", where, secret, text[max(0, i-200):min(len(text), i+100)])
			}
		}
	}
}

// refused checks that a sign-in ended at the login page, saying code, with
// nobody signed in, no account made, and reason in the audit line.
func (b *browser) refused(way, end, code, reason string) {
	b.s.t.Helper()
	u, _ := url.Parse(end)
	if u.Path != "/login" || u.Query().Get("error") != code {
		b.s.t.Errorf("%s: ends at %q, want the login page saying %s", way, end, code)
	}
	if who := b.me(); who.ID != "" || len(b.s.accounts()) != 0 {
		b.s.t.Errorf("%s: signed in as %+v, with accounts %v", way, who, b.s.accounts())
	}
	if got := b.s.audited(); len(got) == 0 || got[len(got)-1] != "failure "+ways[way]+" "+reason {
		b.s.t.Errorf("%s: audit lines %q, want the last to be of %s", way, got, reason)
	}
	b.s.checkNoSecrets(b)
}

func TestSignIn(t *testing.T) {
	for way, named := range ways {
		t.Run(way, func(t *testing.T) {
			s := serve(t, nil, nil)
			first := s.browser()
			if end := first.signIn(way, "?redirect_url=%2Fworkspaces%3Ftab%3D1"); end != "/workspaces?tab=1" {
				t.Fatalf("a first sign-in ends at %q", end)
			}
			who := first.me()
			if who.ID == "" || who.Email != ada.email || who.Name != ada.name {
				t.Errorf("signed in as %+v", who)
			}
			// They come back, in another browser: the same account.
			back := s.browser()
			if end := back.signIn(way, ""); end != "/" || back.me() != who {
				t.Errorf("a returning person ends at %q as %+v, want %+v", end, back.me(), who)
			}
			if got := s.accounts(); !slices.Equal(got, []string{ada.email}) {
				t.Errorf("accounts %v", got)
			}
			if got := s.audited(); !slices.Equal(got, []string{"success " + named, "success " + named}) {
				t.Errorf("audit lines %q", got)
			}
			s.checkNoSecrets(first, back)
		})
	}
}

// Every way leads to the account with the address, whichever made it.
func TestEveryWayLeadsToOneAccount(t *testing.T) {
	s := serve(t, nil, nil)
	const id = 482467435371298817
	s.AddUser(id, "Ada")
	for way := range ways {
		b := s.browser()
		b.signIn(way, "")
		if got := b.me().ID; got != monoflake.ID(id).String() {
			t.Errorf("%s: signed in to %q", way, got)
		}
	}
	if got := s.accounts(); len(got) != 1 {
		t.Errorf("accounts %v", got)
	}
}

// A person the server signed in itself, before the add-on was on, stays signed
// in, and signs out as ever.
func TestASessionFromBeforeStays(t *testing.T) {
	s := serve(t, nil, nil)
	s.AddUser(7, "Ada")
	if status, body := s.Call(7, http.MethodGet, "/auth/user", ""); status != http.StatusOK {
		t.Errorf("the session answers %d %s", status, body)
	}
	if status, _ := s.Call(7, http.MethodPost, "/auth/logout", ""); status != http.StatusNoContent {
		t.Errorf("signing out answers %d", status)
	}
}

func TestSignUpRegion(t *testing.T) {
	regions := map[string]string{
		"app":     "domain: example.com",
		"regions": "{current: eu, home: true, list: [{id: eu, name: Europe}, {id: us, name: America}]}",
	}
	for way := range ways {
		s := serve(t, regions, nil)
		s.at = "http://eu.app.example.com"
		b := s.browser()
		b.refused(way, b.signIn(way, "?redirect_url=/pano"), "noAccountInRegion", "no_account_in_region")
		if end := b.signIn(way, "?region=us&redirect_url=/pano"); end != "/login?error=noAccountInRegion&redirect_url=%2Fpano" {
			t.Errorf("%s: a sign-up in another region ends at %q", way, end)
		}
		if end := b.signIn(way, "?region=eu"); end != "/" || b.me().Email != ada.email {
			t.Errorf("%s: a sign-up here ends at %q", way, end)
		}
		if end := s.browser().signIn(way, ""); end != "/" {
			t.Errorf("%s: a sign-in after it ends at %q", way, end)
		}
	}
}

func TestSignUpsOff(t *testing.T) {
	for way := range ways {
		s := serve(t, map[string]string{"account": "signUpsOff: true"}, nil)
		b := s.browser()
		b.refused(way, b.signIn(way, "?redirect_url=/pano"), "signUpsOff", "sign_ups_off")
	}
}

func TestSeatLimit(t *testing.T) {
	for way := range ways {
		s := serve(t, nil, func(h *addon.Host) {
			h.SignIn.Account = func(context.Context, addon.Person) (addon.User, error) {
				return addon.User{}, addon.ErrLicenseUserLimit
			}
		})
		b := s.browser()
		b.refused(way, b.signIn(way, ""), "licenseUserLimit", "license_user_limit")
	}
}

func TestAnUnverifiedAddressIsRefused(t *testing.T) {
	s := serve(t, nil, nil)
	s.who.unverified = true
	for way, named := range ways {
		b := s.browser()
		b.refused(way, b.signIn(way, ""), strings.Fields(named)[0]+"EmailUnverified", "email_unverified")
	}
}

// A provider that redirects a token or a code from https to plain http is not
// followed there. The person is told the sign-in failed, and the log says why.
func TestARedirectToPlainHTTPIsRefused(t *testing.T) {
	for name, moved := range map[string]map[string]string{
		"token":                  {"idp.example/token": "http://idp.example/token2?client_secret=idp-secret"},
		"token, in two steps":    {"idp.example/token": "https://sso.example/t", "sso.example/t": "http://idp.example/token2?client_secret=idp-secret"},
		"userinfo":               {"idp.example/userinfo": "http://idp.example/me?token=access-1"},
		"userinfo, in two steps": {"idp.example/userinfo": "https://sso.example/u", "sso.example/u": "http://idp.example/me?token=access-1"},
	} {
		s := serve(t, nil, nil)
		s.moved = moved
		b := s.browser()
		b.refused("oauth2/idp", b.signIn("oauth2/idp", ""), "signInFailed", "exchange_failed")
		if s.plain != 0 {
			t.Errorf("%s: %d requests went out over plain http", name, s.plain)
		}
		log, _ := json.Marshal(s.Log())
		if !strings.Contains(string(log), "the provider redirects to plain http and must be set to its https address") {
			t.Errorf("%s: the log does not say why: %s", name, log)
		}
	}
}

// Root's account is reached with the root access token alone.
func TestRootsAddressIsRefused(t *testing.T) {
	s := serve(t, nil, nil)
	s.who.email = "Root@AgentRQ.local"
	for way := range ways {
		b := s.browser()
		b.refused(way, b.signIn(way, ""), "signInFailed", "root_account")
	}
}

// expired is a callback whose state ran out, but is otherwise right.
func expired(t *testing.T, callback string) string {
	t.Helper()
	u, _ := url.Parse(callback)
	q := u.Query()
	claims := jwt.MapClaims{}
	if _, _, err := jwt.NewParser().ParseUnverified(q.Get("state"), claims); err != nil {
		t.Fatal(err)
	}
	sign := func() string {
		state, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte("servertest-api"))
		if err != nil {
			t.Fatal(err)
		}
		return state
	}
	claims["exp"] = time.Now().Add(-time.Second).Unix()
	q.Set("state", sign())
	u.RawQuery = q.Encode()
	return u.String()
}

// A sign-in finishes only in the browser that started it, with the provider it
// was started with, once and in time.
func TestASignInNotStartedHereIsRefused(t *testing.T) {
	// The callback of another provider, with this one's code and state.
	elsewhere := map[string]string{"google": "oauth2/google", "oauth2/google": "google", "github": "google", "oauth2/idp": "oauth2/google"}
	s := serve(t, nil, nil)
	for way := range ways {
		for name, change := range map[string]func(s *site, b *browser, callback string) (*browser, string, string){
			"no state": func(_ *site, b *browser, c string) (*browser, string, string) {
				return b, way, strings.Split(c, "&state=")[0]
			},
			"another state":   func(_ *site, b *browser, c string) (*browser, string, string) { return b, way, c + "x" },
			"another browser": func(s *site, _ *browser, c string) (*browser, string, string) { return s.browser(), way, c },
			"too late":        func(_ *site, b *browser, c string) (*browser, string, string) { return b, way, expired(t, c) },
			"another provider": func(_ *site, b *browser, c string) (*browser, string, string) {
				to := elsewhere[way]
				return b, to, strings.Replace(c, authPath+way+"/", authPath+to+"/", 1)
			},
		} {
			b := s.browser()
			b, at, callback := change(s, b, b.leave(way))
			_, _, end := b.open(callback)
			b.refused(at, end, "signInExpired", "state_expired")
			if s.redeemed != 0 {
				t.Errorf("%s, %s: the provider was asked all the same", way, name)
			}
		}
	}
}

func TestAReplayedCallbackIsRefused(t *testing.T) {
	s := serve(t, nil, nil)
	for way := range ways {
		b := s.browser()
		callback := b.leave(way)
		at, _ := url.Parse(callback)
		cookies := b.Jar.Cookies(at)
		if _, _, end := b.open(callback); end != "/" {
			t.Fatalf("%s: ends at %q", way, end)
		}
		// In the browser that finished it, the sign-in is over.
		if _, _, end := b.open(callback); end != "/login?error=signInExpired" {
			t.Errorf("%s: a replay ends at %q", way, end)
		}
		// With the cookies it had then, the provider refuses the code.
		thief := s.browser()
		thief.Jar.SetCookies(at, cookies)
		if _, _, end := thief.open(callback); end != "/login?error=signInFailed" || thief.me().ID != "" {
			t.Errorf("%s: a replay with its cookies ends at %q", way, end)
		}
		s.checkNoSecrets(b, thief)
	}
}

func TestAnOpenRedirectGoesNowhere(t *testing.T) {
	s := serve(t, nil, nil)
	for way := range ways {
		for _, target := range []string{"https://evil.example/", "//evil.example", "%5C%5Cevil.example", "/%09/evil.example", "javascript:alert(1)", "https://localhost:3000@evil.example/"} {
			if end := s.browser().signIn(way, "?redirect_url="+target); end != "/" {
				t.Errorf("%s: %s ends at %q", way, target, end)
			}
		}
	}
}

// A provider that is not set up answers as the server's own sign-in did,
// whether it is asked to sign in or called back.
func TestAProviderNotSetUp(t *testing.T) {
	s := serve(t, map[string]string{"auth": "google: {clientId: '', clientSecret: left-over}"}, nil)
	for way, want := range map[string]struct {
		status int
		body   string
	}{
		"google":      {http.StatusForbidden, `{"error":"google login disabled"}`},
		"github":      {http.StatusForbidden, `{"error":"github login disabled"}`},
		"oauth2/okta": {http.StatusNotFound, `{"error":"no such sign-in provider"}`},
	} {
		for _, end := range []string{"/login", "/callback?code=c&state=s"} {
			if status, body, _ := s.browser().open(origin + authPath + way + end); status != want.status || body != want.body {
				t.Errorf("%s%s: %d %s", way, end, status, body)
			}
		}
	}
}

// The login page is told of the add-on's providers, and nothing secret.
func TestTheLoginPageOffersTheProviders(t *testing.T) {
	type provider struct{ ID, Name, IconURL string }
	type page struct {
		AddOn     bool       `json:"addOnSignIn"`
		Google    bool       `json:"googleLoginEnabled"`
		GitHub    bool       `json:"githubLoginEnabled"`
		Providers []provider `json:"oauth2Providers"`
	}
	for block, want := range map[string]page{
		providersYAML:            {true, true, true, []provider{{"idp", "Example ID", "https://cdn.example/idp.png"}, {ID: "google", Name: "Not Google"}}},
		"google: {clientId: ''}": {AddOn: true},
	} {
		s := serve(t, map[string]string{"auth": block}, nil)
		b := s.browser()
		_, body, _ := b.open(origin + authPath + "config")
		var got page
		if err := json.Unmarshal([]byte(body), &got); err != nil {
			t.Fatal(err)
		}
		// AddOn keeps the Google button there beside root's form.
		if got.AddOn != want.AddOn || got.Google != want.Google || got.GitHub != want.GitHub || !slices.Equal(got.Providers, want.Providers) {
			t.Errorf("the login page is told %s", body)
		}
		s.checkNoSecrets(b)
	}
}

// Root signs in with its token whether the add-on is on, off or not licensed.
// Off or with no license nobody else gets in, neither by a provider nor with a
// session from before; with no license the server's log says so.
func TestRootAlwaysSignsIn(t *testing.T) {
	for name, c := range map[string]struct {
		block    string
		licensed bool
	}{
		"on": {"enabled: true", true}, "off": {"enabled: false", true}, "not licensed": {"enabled: true", false},
	} {
		s := &site{t: t, world: newWorld(), at: origin}
		fakeCover(t, nil)
		if !c.licensed {
			fakeCover(t, map[string]license.License{})
		}
		s.Server = servertest.Start(t, servertest.Options{AddOns: []addon.AddOn{AddOn}, Hosts: s.hosts(), Config: map[string]string{
			"authn": c.block, "auth": providersYAML + "rootAccessToken: root-token\nrootLoginEnabled: true\n", "webhooks": "{enabled: false, licenseKey: a-key}",
		}})
		b := s.browser()
		res, err := b.Post(origin+authPath+"root/login", "application/json", strings.NewReader(`{"rootToken":"root-token"}`))
		if err != nil || res.StatusCode != http.StatusOK || b.me().Email != "root@agentrq.local" {
			t.Errorf("%s: root's sign-in: %v %v", name, res, err)
		}
		letIn := name == "on"
		// Where the add-on does not run, Ada is one of an earlier release's.
		if letIn {
			s.AddUser(7, "Ada")
		} else {
			accountidtest.AddUser(t, s.Server, 7, "Ada")
		}
		if status, body := s.Call(7, http.MethodGet, "/auth/user", ""); (status == http.StatusOK) != letIn {
			t.Errorf("%s: a session from before answers %d %s", name, status, body)
		}
		other := s.browser()
		if end, in := other.signIn("google", ""), other.me().ID != ""; in != letIn {
			t.Errorf("%s: google ends at %q, signed in %v", name, end, in)
		}
		log, _ := json.Marshal(s.Log())
		if got := strings.Contains(string(log), license.ErrNotThisServer.Error()); got == c.licensed {
			t.Errorf("%s: the log gives a license as the reason: %v", name, got)
		}
	}
}
