// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package handler

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v3"

	"github.com/agentrq/agentrq-pro/authn/internal/controller"
	"github.com/agentrq/agentrq-pro/authn/internal/entity"
)

// fakeInvitees knows the link "t", and cannot read "down".
type fakeInvitees struct{ controller.Invitees }

func (fakeInvitees) Read(_ context.Context, token string) (entity.Invited, error) {
	switch token {
	case "t":
		return entity.Invited{ID: 5, OrganizationName: "Ada"}, nil
	case "down":
		return entity.Invited{}, io.ErrUnexpectedEOF
	}
	return entity.Invited{}, controller.ErrGone
}

func (f *fake) send(t *testing.T, r *http.Request) (*http.Response, string) {
	t.Helper()
	res, err := f.app().Test(r)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res, string(body)
}

const (
	kept      = "agentrq_invitation_yes=t; max-age=600; path=/base/api/v1/auth; HttpOnly; secure; SameSite=Lax"
	forgotten = "agentrq_invitation_yes=; "
)

func TestInvitationByLink(t *testing.T) {
	for _, c := range []struct {
		path, kind, payload string
		status              int
		body, cookie        string
	}{
		{"/invitation", "application/json", `{"token":"t"}`, 200, `{"invitation":{"organizationName":"Ada","invitedByName":"","role":"unknown","email":"","expiresAt":"0001-01-01T00:00:00Z"}}`, ""},
		{"/invitation", "application/json", `{"token":"x"}`, 410, "invitationGone", ""},
		{"/invitation", "application/json", `{`, 410, "invitationGone", ""},
		{"/invitation", "application/json", `{"token":"down"}`, 500, "internal server error", ""},
		{"/invitation/yes", "application/json", `{"token":"t"}`, 204, "", kept},
		{"/invitation/yes", "application/json", `{"token":"x"}`, 410, "invitationGone", ""},
		{"/invitation/yes", "text/plain", `{"token":"t"}`, 410, "invitationGone", ""},
	} {
		r := httptest.NewRequest(http.MethodPost, c.path, strings.NewReader(c.payload))
		r.Header.Set("Content-Type", c.kind)
		res, body := (&fake{}).send(t, r)
		if cookie := res.Header.Get("Set-Cookie"); res.StatusCode != c.status || !strings.Contains(body, c.body) || !strings.EqualFold(cookie, c.cookie) {
			t.Errorf("%s %s %s: %d %s, cookie %q", c.path, c.kind, c.payload, res.StatusCode, body, cookie)
		}
	}
}

// A yes goes with the sign-in it was said by, and with no other; and where it
// ends says what came of it.
func TestAYesThroughTheSignIn(t *testing.T) {
	const cookies = "agentrq_invitation_yes=a; other=x; agentrq_invitation_yes=b; agentrq_invitation_yes=c; agentrq_invitation_yes=d; agentrq_invitation_yes=e"
	// st and other are the hashes of two sign-ins' states.
	st, other := entity.HashToken("st"), entity.HashToken("other")
	for _, c := range []struct{ query, cookies, want string }{
		{"", cookies, forgotten},
		{"?invitation=no", cookies, forgotten},
		{"?invitation=yes", cookies, "agentrq_invitation_yes=" + st + ".a.b.c.d; "},
		{"?invitation=yes", "agentrq_invitation_yes=" + other + ".a", forgotten}, // which was another's
		{"?invitation=yes", "", ""},
	} {
		r := httptest.NewRequest(http.MethodGet, "/google/login"+c.query, nil)
		r.Header.Set("Cookie", c.cookies)
		res, _ := (&fake{}).send(t, r)
		if got := res.Header.Get("Set-Cookie"); res.StatusCode != http.StatusFound || !strings.HasPrefix(got, c.want) || (got == "") != (c.want == "") {
			t.Errorf("%+v: %d, cookie %q", c, res.StatusCode, got)
		}
	}
	for site, want := range map[string]string{"same-origin": st, "same-site": "", "cross-site": "", "none": ""} {
		r := httptest.NewRequest(http.MethodGet, "/google/login?invitation=yes", nil)
		r.Header.Set("Cookie", cookies)
		r.Header.Set("Sec-Fetch-Site", site)
		if res, _ := (&fake{}).send(t, r); res.StatusCode != http.StatusFound || !strings.HasPrefix(res.Header.Get("Set-Cookie"), "agentrq_invitation_yes="+want) || want == "" && !strings.HasPrefix(res.Header.Get("Set-Cookie"), forgotten) {
			t.Errorf("a yes from %s: %d, cookie %q", site, res.StatusCode, res.Header.Get("Set-Cookie"))
		}
	}
	bound := "agentrq_invitation_yes=x; agentrq_invitation_yes=" + st + ".a.b"
	for _, c := range []struct {
		cookies string
		in      entity.SignedIn
		to, end string
		asked   []string
	}{
		{bound, entity.SignedIn{Joined: 7}, "", "/base/organization-invitation?joined=00000000007", []string{"a", "b"}},
		{bound, entity.SignedIn{}, "", "/base/organization-invitation", []string{"a", "b"}},
		{bound, entity.SignedIn{Waits: entity.WaitSeat}, "", "/base/organization-invitation?wait=seat", []string{"a", "b"}},
		// Of no sign-in yet, or of another in this browser.
		{cookies, entity.SignedIn{}, "", "/pano", nil},
		{"agentrq_invitation_yes=" + other + ".a", entity.SignedIn{}, "", "/pano", nil},
		{"", entity.SignedIn{}, "", "/pano", nil},
		{"", entity.SignedIn{Asks: true}, "/pano?a=1&b=2", "/base/organization-invitation?ask=1&redirect_url=%2Fpano%3Fa%3D1%26b%3D2", nil},
		{"", entity.SignedIn{Asks: true}, "https://app/pano?a=1#b", "/base/organization-invitation?ask=1&redirect_url=%2Fpano%3Fa%3D1%23b", nil},
		{"", entity.SignedIn{Asks: true}, "https://app", "/base/organization-invitation?ask=1&redirect_url=%2F", nil},
		{"", entity.SignedIn{Asks: true}, "https://app//other/x", "https://app//other/x", nil},
		{"", entity.SignedIn{Asks: true}, "https://other/x", "https://other/x", nil},
		{"", entity.SignedIn{Asks: true}, "http://app/x", "http://app/x", nil},
	} {
		f := &fake{in: c.in, to: c.to}
		r := httptest.NewRequest(http.MethodGet, "/google/callback?code=c&state=st", nil)
		r.Header.Set("Cookie", c.cookies)
		res, _ := f.send(t, r)
		if end := res.Header.Get("Location"); end != c.end || !slices.Equal(f.asked.Invitation, c.asked) || strings.HasPrefix(res.Header.Get("Set-Cookie"), forgotten) != (c.cookies != "") {
			t.Errorf("%+v: ends at %s, asked %q, cookie %q", c, end, f.asked.Invitation, res.Header.Get("Set-Cookie"))
		}
	}
}

func TestAnswerRoutes(t *testing.T) {
	const invited, one = "/organization-invitations", "/organization-invitations/00000000005"
	const row = `"organizationName":"Ada","invitedByName":"","role":"unknown","email":"","expiresAt":"0001-01-01T00:00:00Z"}`
	for _, r := range []struct {
		method, path, payload string
		status                int
		body, asked           string
	}{
		{http.MethodGet, invited, "", 200, `{"invitations":[]}`, "invited 8"},
		{http.MethodPost, invited + "/open", `{"token":"mine"}`, 200, `{"invitation":{"id":"00000000005",` + row + `,"emailMatches":true}`, "open 8 mine"},
		{http.MethodPost, invited + "/open", `{"token":"x"}`, 200, `{"invitation":{` + row + `,"emailMatches":false}`, "open 8 x"},
		{http.MethodPost, invited + "/later", "", 204, "", "later 8"},
		{http.MethodPost, one + "/accept", "", 200, `{"accountId":"00000000007"}`, "accept 8 5"},
		{http.MethodPost, one + "/decline", "", 204, "", "decline 8 5"},
	} {
		if status, body, asked := answered(t, nil, r.method, r.path, r.payload); status != r.status || body != r.body || !slices.Equal(asked, []string{r.asked}) {
			t.Errorf("%s %s: %d %s, asked %q", r.method, r.path, status, body, asked)
		}
		if status, body, _ := answered(t, io.ErrUnexpectedEOF, r.method, r.path, r.payload); status != http.StatusInternalServerError || strings.Contains(body, "EOF") {
			t.Errorf("%s %s, broken: %d %s", r.method, r.path, status, body)
		}
	}
	app := fiber.New()
	OrganizationRoutes(OrganizationParams{})(app)
	named := 0
	for _, r := range app.GetRoutes() {
		if strings.HasPrefix(r.Path, invited) && r.Method != http.MethodHead {
			if named++; !slices.Contains(AnswerRoutes(), r.Name) {
				t.Errorf("%s %s is %q", r.Method, r.Path, r.Name)
			}
		}
	}
	if named != len(AnswerRoutes()) {
		t.Errorf("%d routes for %q", named, AnswerRoutes())
	}
}

// Another site's page answers nothing for a person, a sibling host's neither.
func TestOnlyTheOwnPageAnswers(t *testing.T) {
	for _, c := range []struct {
		site, origin, with string
		passes             bool
	}{
		{"", "", "", true},
		{"same-origin", "https://app.example.com", "", true},
		{"none", "", "", true},
		{"", "http://example.com", "", true}, // the request's own host
		{"same-site", "https://App.example.com", "", true},
		{"", "https://inside", "XMLHttpRequest", true},
		{"same-site", "https://evil.example.com", "", false},
		{"cross-site", "https://evil.example", "XMLHttpRequest", false},
		{"cross-site", "null", "", false},
		{"", "https://evil.example", "", false},
	} {
		for _, path := range []string{"/00000000005/accept", "/00000000005/decline", "/later"} {
			var asked []string
			app := fiber.New()
			OrganizationRoutes(OrganizationParams{
				Members: fakeMembers{asked: &asked}, Origins: []string{"https://app.example.com"},
				PersonID: func(fiber.Ctx) string { return "8" },
				Request:  func(fiber.Ctx) (context.Context, context.CancelFunc) { return context.WithCancel(context.Background()) },
			})(app)
			r := httptest.NewRequest(http.MethodPost, "/organization-invitations"+path, nil)
			for name, value := range map[string]string{"Sec-Fetch-Site": c.site, "Origin": c.origin, "X-Requested-With": c.with} {
				if value != "" {
					r.Header.Set(name, value)
				}
			}
			res, err := app.Test(r)
			if err != nil {
				t.Fatal(err)
			}
			if passes := res.StatusCode < 300; passes != c.passes || (len(asked) == 1) != c.passes || !c.passes && res.StatusCode != http.StatusForbidden {
				t.Errorf("%+v %s: %d, asked %q", c, path, res.StatusCode, asked)
			}
		}
	}
}
