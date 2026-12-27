// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package handler

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v3"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq/backend/addon"
)

func (f *fake) Billing(_ context.Context, who entity.Buyer) (entity.Billing, error) {
	f.body = fmt.Sprintf("read for %d of %d", who.UserID, who.OrganizationID)
	return entity.Billing{Subscription: entity.Subscription{Status: entity.StatusNone}}, f.err
}

func (f *fake) RefreshBilling(_ context.Context, who entity.Buyer) (entity.Billing, error) {
	f.body = fmt.Sprintf("refresh for %d of %d", who.UserID, who.OrganizationID)
	return entity.Billing{Subscription: entity.Subscription{Status: entity.StatusTrial}}, f.err
}

func (f *fake) Checkout(_ context.Context, who entity.Buyer, o entity.Order) (string, error) {
	f.body = fmt.Sprintf("checkout of %d for %d of %d, %s", o.PlanID, who.UserID, who.OrganizationID, who.Email)
	return "https://checkout.example/1", f.err
}

func (f *fake) Portal(_ context.Context, who entity.Buyer) (string, error) {
	f.body = fmt.Sprintf("portal for %d of %d", who.UserID, who.OrganizationID)
	return "https://billing.example/1", f.err
}

func TestBilling(t *testing.T) {
	const order = `{"planId":2,"period":"month"}`
	for _, tc := range []struct {
		method, path, body string
		err                error
		status             int
		did, answer        string
	}{
		{"GET", "/billing", "", nil, 200, "read for 7 of 1", `{"status":"none"`},
		{"POST", "/billing/refresh", "", nil, 200, "refresh for 7 of 1", `{"status":"trial"`},
		{"POST", "/billing/checkout", order, nil, 200, "checkout of 2 for 7 of 1, ada@example.com", `{"url":"https://checkout.example/1"}`},
		{"POST", "/billing/checkout", "{", nil, 400, "", "not valid JSON"},
		{"POST", "/billing/portal", "", nil, 200, "portal for 7 of 1", `{"url":"https://billing.example/1"}`},
		{"GET", "/billing", "", entity.ErrNotAdmin, 403, "read for 7 of 1", "Only an admin"},
		{"POST", "/billing/checkout", order, entity.ErrHasPlan, 409, "checkout of 2 for 7 of 1, ada@example.com", "already has a subscription"},
		{"POST", "/billing/checkout", order, entity.ErrUndecided, 409, "checkout of 2 for 7 of 1, ada@example.com", "needs no plan"},
		{"POST", "/billing/checkout", order, entity.ErrNotOffered, 409, "checkout of 2 for 7 of 1, ada@example.com", "not on sale"},
		{"POST", "/billing/portal", "", entity.ErrNoCustomer, 409, "portal for 7 of 1", "no card"},
		{"POST", "/billing/portal", "", fmt.Errorf("%w: status 500, request req_1", entity.ErrNoAnswer), 424, "portal for 7 of 1", `"message":"Stripe did not answer. Nothing changed; try again."`},
		{"POST", "/billing/checkout", order, entity.ErrBusy, 424, "checkout of 2 for 7 of 1, ada@example.com", "try again"},
		{"POST", "/billing/refresh", "", errors.New("the database's address"), 500, "refresh for 7 of 1", `"message":"internal server error"`},
	} {
		f := &fake{err: tc.err}
		app := fiber.New()
		Billing(Params{
			Controller: f, Request: func(c fiber.Ctx) (context.Context, context.CancelFunc) { return context.WithCancel(c.Context()) },
			Identity: func(fiber.Ctx) addon.Identity {
				return addon.Identity{UserID: 7, OrganizationID: 1, Email: "ada@example.com"}
			},
		})(app)
		res, err := app.Test(httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body)))
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		if res.StatusCode != tc.status || f.body != tc.did || !strings.Contains(string(body), tc.answer) {
			t.Errorf("%s %s with %v: %d %s, did %q", tc.method, tc.path, tc.err, res.StatusCode, body, f.body)
		}
	}
}
