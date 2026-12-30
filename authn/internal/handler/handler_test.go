// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package handler

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/gofiber/fiber/v3"

	"github.com/agentrq/agentrq-pro/authn/internal/controller"
	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq/backend/addon"
)

// fake is a controller and the server's part of a sign-in, each doing as told.
type fake struct {
	controller.Controller
	missing                        bool
	begin, authURL, finish, signIn error
	start                          error

	asked    entity.SignInRequest
	began    string
	finished string
	started  addon.NewSession
	refused  addon.SignInRefusal
	in       entity.SignedIn
	to       string
}

func (f *fake) Has(entity.Provider) bool { return !f.missing }

func (f *fake) AuthURL(_ context.Context, rq entity.AuthURLRequest) (string, error) {
	return "https://idp.example/a?state=" + rq.State + "&cb=" + rq.CallbackURL, f.authURL
}

func (f *fake) SignIn(_ context.Context, rq entity.SignInRequest) (entity.SignedIn, error) {
	f.asked = entity.SignInRequest{
		Provider: entity.Provider{Method: rq.Provider.Method, ID: fmt.Sprint(rq.Provider.ID)},
		Code:     fmt.Sprint(rq.Code), CallbackURL: rq.CallbackURL, SignUpRegion: rq.SignUpRegion, Invitation: rq.Invitation,
	}
	f.in.Account = entity.Account{ID: 7, Email: "ada@example.com", Name: "Ada", Picture: "/p"}
	return f.in, f.signIn
}

func (f *fake) app() *fiber.App {
	app := fiber.New()
	Routes(Params{
		Controller: f,
		Invitees:   fakeInvitees{},
		Request:    func(fiber.Ctx) (context.Context, context.CancelFunc) { return context.WithCancel(context.Background()) },
		SignIn: addon.SignIn{
			Begin: func(_ fiber.Ctx, p string) (string, error) { f.began = p; return "st", f.begin },
			Finish: func(_ fiber.Ctx, p string) (addon.StartedSignIn, error) {
				f.finished = p
				return addon.StartedSignIn{RedirectURL: cmp.Or(f.to, "/pano"), SignUpRegion: "eu"}, f.finish
			},
			RedirectURL: func(string) string { return "/base/" },
			CallbackURL: func(_ fiber.Ctx, path string) string { return "https://app" + path },
			Start:       func(_ fiber.Ctx, n addon.NewSession) error { f.started = n; return f.start },
			Refuse: func(c fiber.Ctx, r addon.SignInRefusal) error {
				r.Provider = fmt.Sprint(r.Provider)
				f.refused = r
				return c.Redirect().Status(fiber.StatusFound).To("/login?error=" + r.Code)
			},
		},
	})(app)
	return app
}

func (f *fake) get(t *testing.T, path string) string {
	t.Helper()
	resp, err := f.app().Test(httptest.NewRequest(http.MethodGet, path, nil))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return fmt.Sprintf("%d %s%s", resp.StatusCode, resp.Header.Get("Location"), body)
}

// paths are the routes a provider has registered, which no release may change.
var paths = map[string]entity.Provider{
	"/google": {Method: "google"}, "/github": {Method: "github"}, "/oauth2/idp": {Method: "oauth2", ID: "idp"},
}

func TestLogin(t *testing.T) {
	for path, p := range paths {
		f := &fake{}
		if got := f.get(t, path+"/login"); got != "302 https://idp.example/a?state=st&cb=https://app"+path+"/callback" || f.began != p.Key() {
			t.Errorf("%s: %s, begun as %q", path, got, f.began)
		}
		if got := (&fake{begin: errors.New("no key")}).get(t, path+"/login"); got != `500 {"error":"failed to generate state"}` {
			t.Errorf("%s, no state: %s", path, got)
		}
		want := `403 {"error":"` + p.Method + ` login disabled"}`
		if p.ID != "" {
			want = `404 {"error":"no such sign-in provider"}`
		}
		for name, f := range map[string]*fake{"/login": {missing: true}, "/callback": {missing: true}, "/login?gone": {authURL: controller.ErrNoProvider}} {
			if got := f.get(t, path+name); got != want {
				t.Errorf("%s%s, not set up: %s", path, name, got)
			}
		}
	}
}

func TestCallback(t *testing.T) {
	for path, p := range paths {
		f := &fake{}
		if got := f.get(t, path+"/callback?code=c&state=st"); got != "302 /pano" || f.finished != p.Key() {
			t.Errorf("%s: %s, finished as %q", path, got, f.finished)
		}
		if want := (entity.SignInRequest{Provider: p, Code: "c", CallbackURL: "https://app" + path + "/callback", SignUpRegion: "eu"}); !reflect.DeepEqual(f.asked, want) {
			t.Errorf("%s: asked %+v, want %+v", path, f.asked, want)
		}
		if want := (addon.User{ID: 7, Email: "ada@example.com", Name: "Ada", Picture: "/p"}); f.started.User != want || f.started.Method != p.Method {
			t.Errorf("%s: started %+v", path, f.started)
		}
	}
}

func TestRefusals(t *testing.T) {
	other := errors.New("down")
	for _, c := range []struct {
		f            *fake
		reason, code string
		to           string
	}{
		{&fake{finish: addon.ErrSignInExpired}, "state_expired", "signInExpired", ""},
		{&fake{signIn: controller.ErrEmailNotVerified}, "email_unverified", "EmailUnverified", "/pano"},
		{&fake{signIn: controller.ErrNotIdentified}, "exchange_failed", "signInFailed", "/pano"},
		{&fake{signIn: addon.ErrNoAccountInRegion}, "no_account_in_region", "noAccountInRegion", "/pano"},
		{&fake{signIn: addon.ErrSignUpsOff}, "sign_ups_off", "signUpsOff", "/pano"},
		{&fake{signIn: addon.ErrLicenseUserLimit}, "license_user_limit", "licenseUserLimit", "/pano"},
		{&fake{signIn: addon.ErrRootAccount}, "root_account", "signInFailed", "/pano"},
		{&fake{signIn: other}, "user_sync_failed", "signInFailed", "/pano"},
		{&fake{start: other}, "token_sign_failed", "signInFailed", "/pano"},
	} {
		for path, p := range paths {
			code := c.code
			if code == "EmailUnverified" {
				code = p.Method + code
			}
			got := c.f.get(t, path+"/callback?code=c&state=st")
			want := addon.SignInRefusal{Method: p.Method, Provider: p.ID, Reason: c.reason, Code: code, RedirectURL: c.to}
			if got != "302 /login?error="+code || c.f.refused != want {
				t.Errorf("%s, %s: %s, refused as %+v", path, c.reason, got, c.f.refused)
			}
		}
	}
}
