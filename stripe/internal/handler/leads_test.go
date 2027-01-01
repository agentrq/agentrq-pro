// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package handler

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v3"

	"github.com/agentrq/agentrq-pro/stripe/internal/controller/followup"
	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
)

// fakeLeads is a followup.Controller that says what it was asked.
type fakeLeads struct {
	followup.Controller
	did string
	err error
}

func (f *fakeLeads) List(_ context.Context, q entity.LeadQuery) (entity.Leads, error) {
	f.did = fmt.Sprintf("list %d page %d", q.Reason, q.Page)
	return entity.Leads{Free: 7}, f.err
}

func (f *fakeLeads) Save(_ context.Context, c entity.LeadChange) (entity.Lead, error) {
	f.did = fmt.Sprintf("save %d %s by %d at %d", c.OrganizationID, *c.Note, c.AdminID, c.Revision)
	return entity.Lead{OrganizationID: 1}, f.err
}

func (f *fakeLeads) Letter(_ context.Context, id int64, found bool) (entity.Letter, error) {
	f.did = fmt.Sprintf("letter %d", id)
	if found {
		f.did += " found"
	}
	return entity.Letter{Subject: "Hello"}, f.err
}

func (f *fakeLeads) Preview(_ context.Context, l entity.Letter) (string, error) {
	f.did = "preview " + l.Subject
	return "<p>", f.err
}

func (f *fakeLeads) Send(_ context.Context, l entity.Letter) (entity.Sent, error) {
	f.did = fmt.Sprintf("send %s to %d by %d", l.Subject, l.ID, l.AdminID)
	return entity.Sent{Lead: entity.Lead{OrganizationID: 1}, NoCopy: []string{"copy@example.com"}}, f.err
}

func (f *fakeLeads) Search(_ context.Context, s entity.LeadSearch) (entity.LeadsFound, error) {
	f.did = fmt.Sprintf("search %d", len(s.Terms))
	return entity.LeadsFound{More: true}, f.err
}

func (f *fakeLeads) TakeOff(_ context.Context, who entity.LeadOff) error {
	f.did = fmt.Sprintf("off %d %s", who.ID, who.Email)
	return f.err
}

func (f *fakeLeads) Offered() bool { return f.err == nil }

func (f *fakeLeads) Preference(_ context.Context, id int64) (entity.Preference, error) {
	f.did = fmt.Sprintf("preference of %d", id)
	return entity.Preference{Offered: true, On: true}, f.err
}

func (f *fakeLeads) SavePreference(_ context.Context, id int64, on bool) (entity.Preference, error) {
	f.did = fmt.Sprintf("preference of %d %v", id, on)
	return entity.Preference{Offered: true, On: on}, f.err
}

func (f *fakeLeads) KnowsLink(_ context.Context, token string) error {
	f.did = "ask " + token
	return f.err
}

func (f *fakeLeads) Unsubscribe(_ context.Context, token string) error {
	f.did = "unsubscribe " + token
	return f.err
}

func (f *fakeLeads) params(on bool) Params {
	return Params{
		Controller: &fake{}, FollowUp: f, FollowUpOn: on, PersonID: func(fiber.Ctx) string { return "00000000005" },
		Request: func(c fiber.Ctx) (context.Context, context.CancelFunc) { return context.WithCancel(c.Context()) },
	}
}

func ask(t *testing.T, register func(fiber.Router), method, path, body string) (*http.Response, string) {
	t.Helper()
	app := fiber.New()
	register(app)
	res, err := app.Test(httptest.NewRequest(method, path, strings.NewReader(body)))
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(res.Body)
	return res, string(got)
}

func TestLeadsOfAnAdmin(t *testing.T) {
	const one, letter = "/follow-up/00000000001", `{"subject":"Hello","body":"Hi"}`
	for _, tc := range []struct {
		method, path, body string
		err                error
		status             int
		did, answer        string
	}{
		{"GET", "/follow-up?reason=payment&page=2", "", nil, 200, "list 2 page 2", `"free":7`},
		{"GET", "/follow-up", "", errors.New("the database's address"), 500, "list 0 page 1", `"internal server error"`},
		{"PUT", one, `{"note":"n","revision":3}`, nil, 200, "save 1 n by 5 at 3", `"id":"00000000001"`},
		{"PUT", one, "{", nil, 400, "", "not valid JSON"},
		{"PUT", one, `{"note":"n"}`, entity.ErrLeadChanged, 409, "save 1 n by 5 at 0", "Another admin"},
		{"GET", one + "/letter", "", nil, 200, "letter 1", `"subject":"Hello"`},
		{"GET", one + "/letter", "", entity.ErrNoLead, 404, "letter 1", "not on the list"},
		{"GET", one + "/letter?found=1", "", nil, 200, "letter 1 found", `"subject":"Hello"`},
		{"POST", "/follow-up/search", `{"text":"a@example.com, Ada"}`, nil, 200, "search 2", `"more":true`},
		{"POST", "/follow-up/search", "{", nil, 400, "", "too long"},
		{"POST", "/follow-up/search", `{"text":""}`, entity.WrongError{Field: "search", Text: "Type."}, 400, "search 0", `"field":"search"`},
		{"POST", "/follow-up/unsubscribe", `{"id":"00000000001"}`, nil, 200, "off 1 ", `"unsubscribed":true`},
		{"POST", "/follow-up/unsubscribe", `{"email":"a@example.com"}`, nil, 200, "off 0 a@example.com", `"unsubscribed":true`},
		{"POST", "/follow-up/unsubscribe", "{", nil, 400, "", "not valid JSON"},
		{"POST", "/follow-up/unsubscribe", "{}", entity.ErrNoLead, 404, "off 0 ", "not on the list"},
		{"POST", one + "/letter/preview", letter, nil, 200, "preview Hello", `{"html":"\u003cp\u003e"}`},
		{"POST", one + "/letter/preview", "{", nil, 400, "", "not valid JSON"},
		{"POST", one + "/letter/preview", letter, entity.ErrWriteOff{Lacks: "Set it."}, 409, "preview Hello", "Set it."},
		{"POST", one + "/letter", letter, nil, 200, "send Hello to 1 by 5", `"noCopy":["copy@example.com"]`},
		{"POST", one + "/letter", "{", nil, 400, "", "not valid JSON"},
		{"POST", one + "/letter", letter, entity.ErrContacted, 409, "send Hello to 1 by 5", "Somebody has written"},
		{"POST", one + "/letter", letter, entity.ErrUnsubscribed, 409, "send Hello to 1 by 5", "unsubscribed"},
		{"POST", one + "/letter", letter, entity.ErrNotSent, 424, "send Hello to 1 by 5", "did not take"},
		{"POST", one + "/letter", letter, entity.ErrMaybeSent, 409, "send Hello to 1 by 5", "may have been sent"},
		{"POST", one + "/letter", letter, entity.WrongError{Field: "body", Text: "No."}, 400, "send Hello to 1 by 5", `"field":"body"`},
	} {
		f := &fakeLeads{err: tc.err}
		res, body := ask(t, Admin(f.params(true)), tc.method, tc.path, tc.body)
		if res.StatusCode != tc.status || f.did != tc.did || !strings.Contains(body, tc.answer) {
			t.Errorf("%s %s %s: %d %s, did %q", tc.method, tc.path, tc.body, res.StatusCode, body, f.did)
		}
	}
	// A page knows from the plans whether there is a list.
	for on, status := range map[bool]int{true: 200, false: 404} {
		f := &fakeLeads{}
		if res, _ := ask(t, Admin(f.params(on)), "GET", "/follow-up", ""); res.StatusCode != status {
			t.Errorf("on %v: %d", on, res.StatusCode)
		}
		if _, body := ask(t, Admin(f.params(on)), "GET", "/plans", ""); strings.Contains(body, `"followUp":true`) != on {
			t.Errorf("on %v: %s", on, body)
		}
	}
}

func TestUnsubscribe(t *testing.T) {
	for _, tc := range []struct {
		method    string
		err       error
		status    int
		did, says string
	}{
		// A mail scanner opens the link, and nothing happens.
		{"GET", nil, 200, "ask abc", "Unsubscribe from these emails?"},
		{"GET", entity.ErrBadLink, 404, "ask abc", "This link does not work"},
		{"POST", nil, 200, "unsubscribe abc", "You are unsubscribed"},
		{"POST", entity.ErrBadLink, 404, "unsubscribe abc", "This link does not work"},
		{"POST", errors.New("the database's address"), 500, "unsubscribe abc", "That did not work"},
	} {
		f := &fakeLeads{err: tc.err}
		// It works also once the admins do not follow up any more.
		res, body := ask(t, Public(f.params(false)), tc.method, "/unsubscribe?token=abc", "List-Unsubscribe=One-Click")
		if res.StatusCode != tc.status || f.did != tc.did || !strings.Contains(body, tc.says) || strings.Contains(body, "address</") {
			t.Errorf("%s with %v: %d %s, did %q", tc.method, tc.err, res.StatusCode, body, f.did)
		}
		for name, want := range map[string]string{"Content-Type": "text/html", "Cache-Control": "no-store", "Referrer-Policy": "no-referrer", "X-Frame-Options": "DENY", "Content-Security-Policy": "form-action 'self'"} {
			if got := res.Header.Get(name); !strings.Contains(got, want) {
				t.Errorf("%s is %q", name, got)
			}
		}
	}
}

// A person's own setting, which is there only where the admins follow up.
func TestPreference(t *testing.T) {
	down := errors.New("the database's address")
	for _, tc := range []struct {
		method, body string
		on           bool
		err          error
		status       int
		did, answer  string
	}{
		{"GET", "", true, nil, 200, "preference of 5", `{"offered":true,"on":true}`},
		{"GET", "", true, down, 500, "preference of 5", "internal server error"},
		{"GET", "", false, nil, 404, "", ""},
		{"PUT", `{"on":false}`, true, nil, 200, "preference of 5 false", `{"offered":true,"on":false}`},
		{"PUT", `{"on":true}`, true, down, 500, "preference of 5 true", "internal server error"},
		{"PUT", `{}`, true, nil, 400, "", "not valid JSON"},
	} {
		f := &fakeLeads{err: tc.err}
		if res, body := ask(t, Billing(f.params(tc.on)), tc.method, "/team-emails", tc.body); res.StatusCode != tc.status || f.did != tc.did || !strings.Contains(body, tc.answer) {
			t.Errorf("%s %s: %d %s, did %q", tc.method, tc.body, res.StatusCode, body, f.did)
		}
	}
	for want, err := range map[string]error{`{"offered":true}`: nil, `{"offered":false}`: down} {
		if res, body := ask(t, Public((&fakeLeads{err: err}).params(true)), "GET", "/emails", ""); res.StatusCode != 200 || body != want {
			t.Errorf("who signs up is told %d %s", res.StatusCode, body)
		}
	}
}
