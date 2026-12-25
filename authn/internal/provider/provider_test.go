// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package provider

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"
)

const (
	callback = "https://app.example/api/v1/auth/x/callback"
	secret   = "client-secret-value"
	bearer   = "access-token-value"
)

// answer is what a fake provider sends back at one address.
type answer struct {
	status int
	body   string
}

// world answers for the providers' hosts by URL, and keeps the last token
// request.
type world struct {
	answers map[string]answer
	form    url.Values
	bearers []string
	// unbounded are the requests sent with no deadline of the sign-in's.
	unbounded []string
}

func (w *world) RoundTrip(r *http.Request) (*http.Response, error) {
	if d, ok := r.Context().Deadline(); !ok || time.Until(d) > timeout {
		w.unbounded = append(w.unbounded, r.URL.String())
	}
	a, ok := w.answers[r.URL.String()]
	if !ok {
		return nil, errors.New("no route to " + r.URL.Host)
	}
	if r.Method == http.MethodPost {
		b, _ := io.ReadAll(r.Body)
		w.form, _ = url.ParseQuery(string(b))
	} else {
		w.bearers = append(w.bearers, r.Header.Get("Authorization"))
	}
	if a.status == 0 {
		a.status = http.StatusOK
	}
	return &http.Response{StatusCode: a.status, Header: http.Header{"Content-Type": {"application/json"}},
		Body: io.NopCloser(strings.NewReader(a.body)), Request: r}, nil
}

func (w *world) context() context.Context {
	return context.WithValue(context.Background(), oauth2.HTTPClient, &http.Client{Transport: w})
}

func tokenAnswer() answer {
	b, _ := json.Marshal(map[string]any{"access_token": bearer, "token_type": "Bearer"})
	return answer{body: string(b)}
}

func gitlab() OAuth2 {
	return OAuth2{ID: "gitlab", Name: "GitLab", Client: Client{ID: "cid", Secret: secret},
		AuthURL: "https://gitlab.example/authorize", TokenURL: "https://gitlab.example/token", UserInfoURL: "https://gitlab.example/userinfo",
		Scopes: []string{"openid", "email"}, IconURL: "https://cdn.example/icon"}
}

const ada = `{"sub":"1","email":"ada@example.com","email_verified":true,"name":"Ada","picture":"https://p/ada.png"}`

func gitlabWorld() *world {
	return &world{answers: map[string]answer{"https://gitlab.example/token": tokenAnswer(), "https://gitlab.example/userinfo": {body: ada}}}
}

func query(t *testing.T, raw string) (*url.URL, url.Values) {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u, u.Query()
}

func TestAuthURL(t *testing.T) {
	client := Client{ID: "cid", Secret: secret}
	for name, c := range map[string]struct {
		p     Provider
		at    string
		scope string
		more  map[string]string
	}{
		"google": {NewGoogle(client), "accounts.google.com/o/oauth2/auth",
			"https://www.googleapis.com/auth/userinfo.email https://www.googleapis.com/auth/userinfo.profile", map[string]string{"access_type": "offline"}},
		"github": {NewGitHub(client), "github.com/login/oauth/authorize", "user:email read:user", nil},
		"oauth2": {NewOAuth2(gitlab()), "gitlab.example/authorize", "openid email", nil},
	} {
		raw := c.p.AuthURL("state-1", callback)
		u, q := query(t, raw)
		if u.Host+u.Path != c.at || q.Get("client_id") != "cid" || q.Get("state") != "state-1" || q.Get("redirect_uri") != callback ||
			q.Get("response_type") != "code" || q.Get("scope") != c.scope {
			t.Errorf("%s: sent to %s", name, raw)
		}
		for k, v := range c.more {
			if q.Get(k) != v {
				t.Errorf("%s: %s = %q, want %q", name, k, q.Get(k), v)
			}
		}
		if strings.Contains(raw, secret) {
			t.Errorf("%s: the client secret is in %s", name, raw)
		}
	}
}

// The code is redeemed at the address it was sent to, and who signs in is read
// with the token it buys.
func TestExchange(t *testing.T) {
	w := gitlabWorld()
	if _, err := NewOAuth2(gitlab()).Exchange(w.context(), "code-1", callback); err != nil {
		t.Fatal(err)
	}
	if w.form.Get("code") != "code-1" || w.form.Get("redirect_uri") != callback {
		t.Errorf("token request = %v", w.form)
	}
	if len(w.bearers) != 1 || w.bearers[0] != "Bearer "+bearer {
		t.Errorf("userinfo was read with %v", w.bearers)
	}
}

// A provider that takes a request and never answers ends no sign-in later than
// timeout: each request of one carries its deadline.
func TestEveryRequestHasADeadline(t *testing.T) {
	c := Client{ID: "cid", Secret: secret}
	for name, p := range map[string]Provider{"google": NewGoogle(c), "github": NewGitHub(c), "oauth2": NewOAuth2(gitlab())} {
		w := gitlabWorld()
		w.answers["https://oauth2.googleapis.com/token"], w.answers["https://github.com/login/oauth/access_token"] = tokenAnswer(), tokenAnswer()
		w.answers[googleUserInfoURL] = answer{body: `{"email":"a@b.com","verified_email":true}`}
		w.answers[githubUserURL], w.answers[githubEmailsURL] = answer{body: `{}`}, answer{body: `[{"email":"a@b.com","verified":true}]`}
		if _, err := p.Exchange(w.context(), "code-1", callback); err != nil || len(w.unbounded) != 0 {
			t.Errorf("%s: %v; with no deadline: %v", name, err, w.unbounded)
		}
	}
}

func TestExchangeFails(t *testing.T) {
	for name, c := range map[string]struct {
		url  string
		a    *answer
		is   error
		want string
	}{
		"a refused code":            {"https://gitlab.example/token", &answer{400, `{"error":"invalid_grant","error_description":"leaky"}`}, ErrExchange, `gitlab oauth exchange: could not be read: status 400, "invalid_grant"`},
		"a failure that says more":  {"https://gitlab.example/token", &answer{500, `leaky`}, ErrExchange, "gitlab oauth exchange: could not be read: status 500"},
		"no token endpoint":         {"https://gitlab.example/token", nil, ErrExchange, "no route to gitlab.example"},
		"userinfo failing":          {"https://gitlab.example/userinfo", &answer{503, `leaky`}, ErrRead, "gitlab userinfo could not be read: status 503"},
		"garbled userinfo":          {"https://gitlab.example/userinfo", &answer{200, `not json`}, ErrRead, "gitlab userinfo could not be read"},
		"userinfo out of reach":     {"https://gitlab.example/userinfo", nil, ErrRead, "gitlab userinfo could not be read"},
		"userinfo that never stops": {"https://gitlab.example/userinfo", &answer{200, `{"name":"` + strings.Repeat("a", maxAnswer) + `"}`}, ErrRead, "gitlab userinfo could not be read"},
	} {
		w := gitlabWorld()
		delete(w.answers, c.url)
		if c.a != nil {
			w.answers[c.url] = *c.a
		}
		_, err := NewOAuth2(gitlab()).Exchange(w.context(), "code-1", callback)
		if !errors.Is(err, c.is) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v", name, err)
			continue
		}
		for _, leak := range []string{"leaky", secret, bearer, "code-1"} {
			if strings.Contains(err.Error(), leak) {
				t.Errorf("%s: %q is in %v", name, leak, err)
			}
		}
	}
}

// endingToken is a provider whose token has all but ended when it is given, so
// that userinfo is read only after another, which the provider refuses.
type endingToken struct{ asked int }

func (e *endingToken) RoundTrip(r *http.Request) (*http.Response, error) {
	e.asked++
	status, body := http.StatusOK, `{"access_token":"`+bearer+`","token_type":"Bearer","refresh_token":"refresh-token-value","expires_in":1}`
	if e.asked > 1 {
		status, body = http.StatusBadRequest, `{"error":"invalid_grant","error_description":"leaky refresh-token-value"}`
	}
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}},
		Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

// A token that has to be renewed first fails as a code does: with nothing of
// the provider's answer in the error, which goes to the log.
func TestARefusedRenewalKeepsTheAnswerOutOfTheError(t *testing.T) {
	e := &endingToken{}
	ctx := context.WithValue(context.Background(), oauth2.HTTPClient, &http.Client{Transport: e})
	_, err := NewOAuth2(gitlab()).Exchange(ctx, "code-1", callback)
	if !errors.Is(err, ErrRead) || e.asked != 2 || !strings.Contains(err.Error(), `status 400, "invalid_grant"`) {
		t.Fatalf("asked %d times: %v", e.asked, err)
	}
	for _, leak := range []string{"leaky", "refresh-token-value", secret, bearer} {
		if strings.Contains(err.Error(), leak) {
			t.Errorf("%q is in %v", leak, err)
		}
	}
}

// An address no request can be made to fails as one that does not answer.
func TestAnAddressThatCannotBeRead(t *testing.T) {
	p := gitlab()
	p.UserInfoURL = "https://%zz"
	if _, err := NewOAuth2(p).Exchange(gitlabWorld().context(), "code-1", callback); !errors.Is(err, ErrRead) {
		t.Errorf("err = %v", err)
	}
}

func TestOAuth2Person(t *testing.T) {
	for body, want := range map[string]Person{
		ada: {Email: "ada@example.com", Name: "Ada", Picture: "https://p/ada.png"},
		`{"email":"a@b.com","email_verified":"true","preferred_username":"ada"}`: {Email: "a@b.com", Name: "ada"},
		`{"email":"a@b.com","email_verified":true}`:                              {Email: "a@b.com", Name: "a@b.com"},
		`{"email":"a@b.com","email_verified":false}`:                             {},
		`{"email":"a@b.com","email_verified":"false"}`:                           {},
		`{"email":"a@b.com","email_verified":1}`:                                 {},
		`{"email":"a@b.com"}`:                                                    {},
		`{"email_verified":true}`:                                                {},
	} {
		w := gitlabWorld()
		w.answers["https://gitlab.example/userinfo"] = answer{body: body}
		got, err := NewOAuth2(gitlab()).Exchange(w.context(), "code-1", callback)
		checkPerson(t, body, got, err, want)
	}
}

// checkPerson checks who signed in; nobody, for want's zero value.
func checkPerson(t *testing.T, name string, got Person, err error, want Person) {
	t.Helper()
	if got != want {
		t.Errorf("%s: signed in %+v, want %+v", name, got, want)
	}
	if want == (Person{}) && !errors.Is(err, ErrEmailNotVerified) || want != (Person{}) && err != nil {
		t.Errorf("%s: err = %v", name, err)
	}
}

func TestGooglePerson(t *testing.T) {
	for body, want := range map[string]Person{
		`{"id":"7","email":"ada@gmail.com","verified_email":true,"name":"Ada","picture":"https://p/a"}`: {Email: "ada@gmail.com", Name: "Ada", Picture: "https://p/a"},
		`{"email":"ada@gmail.com","verified_email":false}`:                                              {},
		`{"email":"ada@gmail.com"}`:                                                                     {},
		`{"verified_email":true}`:                                                                       {},
	} {
		w := &world{answers: map[string]answer{"https://oauth2.googleapis.com/token": tokenAnswer(), googleUserInfoURL: {body: body}}}
		got, err := NewGoogle(Client{ID: "cid", Secret: secret}).Exchange(w.context(), "code-1", callback)
		checkPerson(t, body, got, err, want)
	}
	w := &world{answers: map[string]answer{"https://oauth2.googleapis.com/token": tokenAnswer()}}
	if _, err := NewGoogle(Client{ID: "cid", Secret: secret}).Exchange(w.context(), "c", callback); !errors.Is(err, ErrRead) {
		t.Errorf("userinfo out of reach: %v", err)
	}
}

func TestGitHubPerson(t *testing.T) {
	user := `{"id":7,"login":"ada","name":"Ada L","email":"Ada@work.com","avatar_url":"https://p/a"}`
	for name, c := range map[string]struct {
		user, emails string
		want         Person
	}{
		"the profile's address, verified": {user, `[{"email":"p@x.com","primary":true,"verified":true},{"email":"ada@work.com","verified":true}]`,
			Person{Email: "ada@work.com", Name: "Ada L", Picture: "https://p/a"}},
		"the primary, when the profile's is not": {user, `[{"email":"ada@work.com","verified":false},{"email":"o@x.com","verified":true},{"email":"p@x.com","primary":true,"verified":true}]`,
			Person{Email: "p@x.com", Name: "Ada L", Picture: "https://p/a"}},
		"any verified one, and the login for a name": {`{"login":"ada"}`, `[{"email":"p@x.com","primary":true},{"email":"o@x.com","verified":true},{"email":"q@x.com","verified":true}]`,
			Person{Email: "o@x.com", Name: "ada"}},
		"none verified": {user, `[{"email":"ada@work.com","primary":true,"verified":false}]`, Person{}},
	} {
		w := &world{answers: map[string]answer{"https://github.com/login/oauth/access_token": tokenAnswer(), githubUserURL: {body: c.user}, githubEmailsURL: {body: c.emails}}}
		got, err := NewGitHub(Client{ID: "cid", Secret: secret}).Exchange(w.context(), "code-1", callback)
		checkPerson(t, name, got, err, c.want)
	}
	for _, url := range []string{githubUserURL, githubEmailsURL} {
		w := &world{answers: map[string]answer{"https://github.com/login/oauth/access_token": tokenAnswer(), githubUserURL: {body: user}, githubEmailsURL: {body: `[]`}}}
		w.answers[url] = answer{status: http.StatusForbidden}
		if _, err := NewGitHub(Client{ID: "cid", Secret: secret}).Exchange(w.context(), "c", callback); !errors.Is(err, ErrRead) {
			t.Errorf("%s refused: %v", url, err)
		}
	}
}

func TestCheckOAuth2(t *testing.T) {
	local := gitlab()
	local.ID, local.AuthURL, local.TokenURL, local.UserInfoURL, local.IconURL = "local-1", "http://localhost:9000/a", "http://127.0.0.1:9000/t", "http://[::1]:9000/u", ""
	if err := CheckOAuth2([]OAuth2{gitlab(), local}); err != nil {
		t.Fatal(err)
	}
	for want, edit := range map[string]func(p *OAuth2){
		`[1].id: "" `:                            func(p *OAuth2) { p.ID = "" },
		`[1].id: "GitLab" `:                      func(p *OAuth2) { p.ID = "GitLab" },
		`[1].id: "a/b" `:                         func(p *OAuth2) { p.ID = "a/b" },
		`[1].id: "` + strings.Repeat("a", 33):    func(p *OAuth2) { p.ID = strings.Repeat("a", 33) },
		`[1].id: "gitlab" is not valid: another`: func(p *OAuth2) { p.ID = "gitlab" },
		`[1].name: `:                             func(p *OAuth2) { p.Name = "" },
		`[1].clientId: `:                         func(p *OAuth2) { p.Client.ID = "" },
		`[1].clientSecret: `:                     func(p *OAuth2) { p.Client.Secret = "" },
		`[1].authUrl: "http://gitlab.example/`:   func(p *OAuth2) { p.AuthURL = "http://gitlab.example/a" },
		`[1].tokenUrl: "/token" `:                func(p *OAuth2) { p.TokenURL = "/token" },
		`[1].userInfoUrl: "ftp://`:               func(p *OAuth2) { p.UserInfoURL = "ftp://gitlab.example/u" },
		`[1].userInfoUrl: "https://%zz" `:        func(p *OAuth2) { p.UserInfoURL = "https://%zz" },
		`[1].iconUrl: "javascript:`:              func(p *OAuth2) { p.IconURL = "javascript:alert(1)" },
		`[1].iconUrl: "/storage/x" `:             func(p *OAuth2) { p.IconURL = "/storage/x" },
	} {
		p := gitlab()
		p.ID = "other"
		edit(&p)
		if err := CheckOAuth2([]OAuth2{gitlab(), p}); !errors.Is(err, ErrSettings) || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("want an error starting %s, got %v", want, err)
		}
	}
}
