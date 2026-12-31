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
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq/backend/addon"
)

func (f *fake) Billing(_ context.Context, who entity.Buyer) (entity.Billing, error) {
	f.body = fmt.Sprintf("read for %d of %d", who.UserID, who.AccountID)
	return entity.Billing{Subscription: entity.Subscription{Status: entity.StatusNone}}, f.err
}

func (f *fake) RefreshBilling(_ context.Context, who entity.Buyer) (entity.Billing, error) {
	f.body = fmt.Sprintf("refresh for %d of %d", who.UserID, who.AccountID)
	return entity.Billing{Subscription: entity.Subscription{Status: entity.StatusTrial}}, f.err
}

func (f *fake) Checkout(_ context.Context, who entity.Buyer, o entity.Order) (string, error) {
	f.body = fmt.Sprintf("checkout of %d for %d of %d, %s", o.PlanID, who.UserID, who.AccountID, who.Email)
	return "https://checkout.example/1", f.err
}

func (f *fake) Portal(_ context.Context, who entity.Buyer) (string, error) {
	f.body = fmt.Sprintf("portal for %d of %d", who.UserID, who.AccountID)
	return "https://billing.example/1", f.err
}

func (f *fake) Quote(_ context.Context, who entity.Buyer, ch entity.Change) (entity.Quote, error) {
	f.body = fmt.Sprintf("quote of %d with %d for %d of %d", ch.PlanID, ch.ExtraAgents, who.UserID, who.AccountID)
	return entity.Quote{AtOnce: true, Due: entity.Amount{Cents: 5}}, f.err
}

func (f *fake) Change(_ context.Context, who entity.Buyer, ch entity.Change, q entity.Quote) (string, error) {
	f.body = fmt.Sprintf("change to %d with %d at %d for %d of %d", ch.PlanID, ch.ExtraAgents, q.Due.Cents, who.UserID, who.AccountID)
	if ch.ExtraAgents == 0 {
		return "", f.err
	}
	return "https://invoice.example/1", f.err
}

func (f *fake) TakeBack(_ context.Context, who entity.Buyer, shown entity.Waiting) error {
	f.body = fmt.Sprintf("take back %s with %d from %d, or until %d, for %d of %d", shown.Next.PriceID, shown.Next.ExtraAgents, max(shown.Next.From.Unix(), 0), max(shown.PendingUntil.Unix(), 0), who.UserID, who.AccountID)
	return f.err
}

func (f *fake) Founded(_ context.Context, who entity.Buyer) ([]entity.Founded, error) {
	f.body = fmt.Sprintf("founded by %d of %d", who.UserID, who.AccountID)
	return []entity.Founded{{OrganizationID: 8, Name: "Acme", Standing: entity.StandingRuns, Until: time.Unix(1700000000, 0).UTC(), DataDays: 14}}, f.err
}

func (f *fake) CancelFounded(_ context.Context, who entity.Buyer, organizationID int64, shown time.Time) (time.Time, error) {
	f.body = fmt.Sprintf("cancel of %d for %d, by %d of %d", organizationID, shown.Unix(), who.UserID, who.AccountID)
	return shown, f.err
}

func (f *fake) NextPayment(_ context.Context, who entity.Buyer) (entity.Payment, error) {
	f.body = fmt.Sprintf("payment of %d of %d", who.UserID, who.AccountID)
	return entity.Payment{Amount: entity.Amount{Cents: 2500, Taxed: true}}, f.err
}

func TestBilling(t *testing.T) {
	const order = `{"planId":2,"period":"month"}`
	for _, tc := range []struct {
		method, path, body string
		err                error
		status             int
		did, answer        string
	}{
		{"GET", "/billing", "", nil, 200, "read for 7 of 8", `{"status":"none"`},
		{"POST", "/billing/refresh", "", nil, 200, "refresh for 7 of 8", `{"status":"trial"`},
		{"POST", "/billing/checkout", order, nil, 200, "checkout of 2 for 7 of 8, ada@example.com", `{"url":"https://checkout.example/1"}`},
		{"POST", "/billing/checkout", "{", nil, 400, "", "not valid JSON"},
		{"POST", "/billing/portal", "", nil, 200, "portal for 7 of 8", `{"url":"https://billing.example/1"}`},
		{"GET", "/billing", "", entity.NotAdminError{}, 403, "read for 7 of 8", "change its plan. Ask an admin of your organization."},
		{"POST", "/billing/checkout", order, entity.ErrHasPlan, 409, "checkout of 2 for 7 of 8, ada@example.com", "already has a subscription"},
		{"POST", "/billing/checkout", order, entity.ErrUndecided, 409, "checkout of 2 for 7 of 8, ada@example.com", "needs no plan"},
		{"POST", "/billing/checkout", order, entity.ErrNotOffered, 409, "checkout of 2 for 7 of 8, ada@example.com", "not on sale"},
		{"POST", "/billing/portal", "", entity.ErrNoCustomer, 409, "portal for 7 of 8", "no subscription to manage"},
		{"POST", "/billing/portal", "", fmt.Errorf("%w: status 500, request req_1", entity.ErrNoAnswer), 424, "portal for 7 of 8", `"message":"Stripe did not answer. Nothing changed; try again."`},
		{"POST", "/billing/checkout", order, entity.ErrBusy, 424, "checkout of 2 for 7 of 8, ada@example.com", "try again"},
		{"GET", "/billing/payment", "", nil, 200, "payment of 7 of 8", `{"amount":2500,"taxed":true}`},
		{"GET", "/billing/payment", "", entity.ErrNoAnswer, 424, "payment of 7 of 8", "did not answer"},
		{"POST", "/billing/quote", `{"planId":3,"extraAgents":4}`, nil, 200, "quote of 3 with 4 for 7 of 8", `{"atOnce":true,"due":5,`},
		{"POST", "/billing/quote", `{"planId":3}`, entity.WrongError{Field: "extraAgents", Text: "At most 4."}, 400, "quote of 3 with 0 for 7 of 8", `{"error":{"message":"At most 4.","code":400},"field":"extraAgents"}`},
		{"POST", "/billing/quote", "{", nil, 400, "", "not valid JSON"},
		{"POST", "/billing/change", `{"planId":3,"extraAgents":4,"quote":{"due":5}}`, nil, 200, "change to 3 with 4 at 5 for 7 of 8", `{"payUrl":"https://invoice.example/1"}`},
		{"POST", "/billing/change", `{"planId":3,"quote":{"due":5}}`, nil, 200, "change to 3 with 0 at 5 for 7 of 8", `{}`},
		{"POST", "/billing/change", `{"planId":3}`, entity.ErrAmount, 409, "change to 3 with 0 at 0 for 7 of 8", "The plan or its price changed meanwhile"},
		{"POST", "/billing/change", `{"planId":3}`, fmt.Errorf("%w: away", entity.ErrUnclear), 424, "change to 3 with 0 at 0 for 7 of 8", "may have been made"},
		{"POST", "/billing/change", "{", nil, 400, "", "not valid JSON"},
		{"POST", "/billing/change/undo", `{"priceId":"price_3","seats":1,"extraAgents":4,"from":"2023-11-14T22:13:20Z"}`, nil, 200, "take back price_3 with 4 from 1700000000, or until 0, for 7 of 8", `{}`},
		{"POST", "/billing/change/undo", `{"pendingUntil":"2023-11-14T22:13:20Z"}`, entity.ErrNotShown, 409, "take back  with 0 from 0, or until 1700000000, for 7 of 8", "Another change is waiting"},
		{"POST", "/billing/change/undo", "", nil, 400, "", "not valid JSON"},
		{"GET", "/billing/founded", "", nil, 200, "founded by 7 of 8", `{"subscriptions":[{"organizationId":"00000000008","name":"Acme","standing":"runs","until":"2023-11-14T22:13:20Z","dataDays":14}]}`},
		{"GET", "/billing/founded", "", errors.New("away"), 500, "founded by 7 of 8", "internal server error"},
		{"POST", "/billing/founded/00000000009/cancel", `{"until":"2023-11-14T22:13:20Z"}`, nil, 200, "cancel of 9 for 1700000000, by 7 of 8", `{"until":"2023-11-14T22:13:20Z"}`},
		{"POST", "/billing/founded/00000000009/cancel", "", nil, 400, "", "not valid JSON"},
		{"POST", "/billing/founded/00000000009/cancel", `{"until":"2023-11-14T22:13:20Z"}`, entity.ErrNotFounded, 404, "cancel of 9 for 1700000000, by 7 of 8", "no such organization of yours"},
		{"POST", "/billing/founded/00000000009/cancel", `{"until":"2023-11-14T22:13:20Z"}`, entity.ErrOtherDate, 409, "cancel of 9 for 1700000000, by 7 of 8", "on another day"},
		{"POST", "/billing/founded/00000000009/cancel", `{"until":"2023-11-14T22:13:20Z"}`, fmt.Errorf("%w: %w", entity.ErrOnlyTakenBack, entity.ErrNoAnswer), 424, "cancel of 9 for 1700000000, by 7 of 8", "may be taken back already"},
		{"POST", "/billing/founded/00000000009/cancel", `{"until":"2023-11-14T22:13:20Z"}`, fmt.Errorf("%w: %w", entity.ErrCancelUnclear, entity.ErrUnclear), 424, "cancel of 9 for 1700000000, by 7 of 8", "may be cancelled"},
		{"POST", "/billing/refresh", "", errors.New("the database's address"), 500, "refresh for 7 of 8", `"message":"internal server error"`},
	} {
		f := &fake{err: tc.err}
		app := fiber.New()
		Billing(Params{
			Controller: f, Request: func(c fiber.Ctx) (context.Context, context.CancelFunc) { return context.WithCancel(c.Context()) },
			Identity: func(fiber.Ctx) addon.Identity {
				return addon.Identity{UserID: 7, OrganizationID: 1, Email: "ada@example.com"}
			},
			AccountID: func(fiber.Ctx) string { return "8" },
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
