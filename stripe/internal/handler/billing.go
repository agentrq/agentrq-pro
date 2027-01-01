// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package handler

import (
	"context"
	"errors"
	"net/http"

	"github.com/gofiber/fiber/v3"
	"github.com/mustafaturan/monoflake"
	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/mapper"
	"github.com/agentrq/agentrq-pro/stripe/internal/view"
)

// BillingRoutes are the names of the routes of Billing, which stay open to an
// account without a plan.
var BillingRoutes = []string{
	"billing:read", "billing:refresh", "billing_checkout:create", "billing_portal:create", "billing_payment:read", "billing_change:preview", "billing_change:create", "billing_change:delete",
	"founded_subscription:read", "founded_subscription:cancel",
}

// Billing are the routes of what the organization a person works in has and
// can buy. None takes an organization's id but the last, which is about those
// that the person founded, whichever they work in: a founder may be a member
// alone where they are now, so its names are not among the admins' routes.
func Billing(p Params) func(fiber.Router) {
	return func(r fiber.Router) {
		r.Get("/billing", p.billing(p.Controller.Billing)).Name("billing:read")
		r.Post("/billing/refresh", p.billing(p.Controller.RefreshBilling)).Name("billing:refresh")
		r.Post("/billing/checkout", p.checkout).Name("billing_checkout:create")
		r.Post("/billing/portal", p.portal).Name("billing_portal:create")
		r.Get("/billing/payment", p.payment).Name("billing_payment:read")
		r.Post("/billing/quote", p.quote).Name("billing_change:preview")
		r.Post("/billing/change", p.change).Name("billing_change:create")
		// Not DELETE: what a proxy makes of the body of one is open.
		r.Post("/billing/change/undo", p.takeBack).Name("billing_change:delete")
		r.Get("/billing/founded", p.founded).Name("founded_subscription:read")
		r.Post("/billing/founded/:organizationId/cancel", p.cancelFounded).Name("founded_subscription:cancel")
		if p.FollowUpOn {
			p.preference(r)
		}
	}
}

func (p Params) buyer(c fiber.Ctx) entity.Buyer {
	return mapper.IdentityToEntity(p.Identity(c), p.AccountID(c))
}

func (p Params) billing(read func(context.Context, entity.Buyer) (entity.Billing, error)) fiber.Handler {
	return func(c fiber.Ctx) error {
		ctx, cancel := p.Request(c)
		defer cancel()
		b, err := read(ctx, p.buyer(c))
		if err != nil {
			return notBought(c, err)
		}
		return c.JSON(mapper.BillingToView(b))
	}
}

func (p Params) checkout(c fiber.Ctx) error {
	order, ok := mapper.OrderRequestToEntity(c.Body())
	if !ok {
		return notJSON(c)
	}
	return p.page(c, func(ctx context.Context, who entity.Buyer) (string, error) {
		return p.Controller.Checkout(ctx, who, order)
	})
}

func (p Params) portal(c fiber.Ctx) error { return p.page(c, p.Controller.Portal) }

func (p Params) payment(c fiber.Ctx) error {
	ctx, cancel := p.Request(c)
	defer cancel()
	next, err := p.Controller.NextPayment(ctx, p.buyer(c))
	if err != nil {
		return notBought(c, err)
	}
	return c.JSON(mapper.PaymentToView(next))
}

func (p Params) quote(c fiber.Ctx) error {
	change, _, ok := mapper.ChangeRequestToEntity(c.Body())
	if !ok {
		return notJSON(c)
	}
	ctx, cancel := p.Request(c)
	defer cancel()
	q, err := p.Controller.Quote(ctx, p.buyer(c), change)
	if err != nil {
		return notBought(c, err)
	}
	return c.JSON(mapper.QuoteToView(q))
}

func (p Params) change(c fiber.Ctx) error {
	change, shown, ok := mapper.ChangeRequestToEntity(c.Body())
	if !ok {
		return notJSON(c)
	}
	ctx, cancel := p.Request(c)
	defer cancel()
	payURL, err := p.Controller.Change(ctx, p.buyer(c), change, shown)
	if err != nil {
		return notBought(c, err)
	}
	return c.JSON(view.Changed{PayURL: payURL})
}

func (p Params) takeBack(c fiber.Ctx) error {
	shown, ok := mapper.WaitingRequestToEntity(c.Body())
	if !ok {
		return notJSON(c)
	}
	ctx, cancel := p.Request(c)
	defer cancel()
	if err := p.Controller.TakeBack(ctx, p.buyer(c), shown); err != nil {
		return notBought(c, err)
	}
	return c.JSON(view.Changed{})
}

func (p Params) founded(c fiber.Ctx) error {
	ctx, cancel := p.Request(c)
	defer cancel()
	has, err := p.Controller.Founded(ctx, p.buyer(c))
	if err != nil {
		return notBought(c, err)
	}
	return c.JSON(mapper.FoundedToView(has))
}

func (p Params) cancelFounded(c fiber.Ctx) error {
	shown, ok := mapper.CancelFoundedRequestToEntity(c.Body())
	if !ok {
		return notJSON(c)
	}
	ctx, cancel := p.Request(c)
	defer cancel()
	until, err := p.Controller.CancelFounded(ctx, p.buyer(c), monoflake.IDFromBase62(c.Params("organizationId")).Int64(), shown)
	if err != nil {
		return notBought(c, err)
	}
	return c.JSON(mapper.CanceledFoundedToView(until))
}

// page answers with the address of a page of Stripe's.
func (p Params) page(c fiber.Ctx, open func(context.Context, entity.Buyer) (string, error)) error {
	ctx, cancel := p.Request(c)
	defer cancel()
	url, err := open(ctx, p.buyer(c))
	if err != nil {
		return notBought(c, err)
	}
	return c.JSON(view.Page{URL: url})
}

// refusals are what a person is told, with its status.
var refusals = map[error]int{
	entity.ErrUndecided: http.StatusConflict, entity.ErrHasPlan: http.StatusConflict,
	entity.ErrNotOffered: http.StatusConflict, entity.ErrElsewhere: http.StatusConflict, entity.ErrNoCustomer: http.StatusConflict,
	entity.ErrNoSubscription: http.StatusConflict, entity.ErrPayFirst: http.StatusConflict, entity.ErrEnding: http.StatusConflict,
	entity.ErrPlanned: http.StatusConflict, entity.ErrChanging: http.StatusConflict, entity.ErrNotTaken: http.StatusConflict, entity.ErrNotOurs: http.StatusConflict, entity.ErrNothingWaits: http.StatusConflict, entity.ErrNotShown: http.StatusConflict, entity.ErrSame: http.StatusConflict, entity.ErrAmount: http.StatusConflict, entity.ErrNotAgreed: http.StatusConflict, entity.ErrOldPage: http.StatusConflict, entity.ErrDeleted: http.StatusConflict, entity.ErrDeleting: http.StatusConflict,
	entity.ErrOtherDate: http.StatusConflict, entity.ErrNotFounded: http.StatusNotFound,
	// Stripe's, which the reason in the log is of.
	entity.ErrOnlyTakenBack: http.StatusFailedDependency, entity.ErrCancelUnclear: http.StatusFailedDependency,
}

func notBought(c fiber.Ctx, err error) error {
	var wrong entity.WrongError
	if errors.As(err, &wrong) {
		return refused(c, http.StatusBadRequest, wrong.Text, wrong.Field)
	}
	var notAdmin entity.NotAdminError
	if errors.As(err, &notAdmin) {
		return refused(c, http.StatusForbidden, notAdmin.Error(), "")
	}
	for refusal, status := range refusals {
		if errors.Is(err, refusal) {
			return refused(c, status, refusal.Error(), "")
		}
	}
	if errors.Is(err, entity.ErrUnclear) {
		return refused(c, http.StatusFailedDependency, entity.ErrUnclear.Error(), "")
	}
	for _, away := range []error{entity.ErrNoAnswer, entity.ErrBusy, entity.ErrRefused, entity.ErrNotSaved} {
		if errors.Is(err, away) {
			return refused(c, http.StatusFailedDependency, "Stripe did not answer. Nothing changed; try again.", "")
		}
	}
	zlog.Error().Err(err).Msg("[stripe] a request about billing failed")
	return refused(c, http.StatusInternalServerError, "internal server error", "")
}
