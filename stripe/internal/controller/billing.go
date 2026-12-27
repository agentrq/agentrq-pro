// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/mapper"
	"github.com/agentrq/agentrq-pro/stripe/internal/repository"
	"github.com/agentrq/agentrq-pro/stripe/internal/service"
	"github.com/agentrq/agentrq/backend/audit"
)

const (
	// AuditCheckout, AuditPortal and AuditEnd are the audit lines of what is
	// done in Stripe for an organization.
	AuditCheckout audit.Action = "billing.checkout.create"
	AuditPortal   audit.Action = "billing.portal.create"
	AuditEnd      audit.Action = "billing.subscription.end"

	// open is how long a page of Stripe's can be paid on. Stripe takes no
	// less than half an hour.
	open = time.Hour

	// billingPath is the Billing page. Its checkout parameter says how they
	// came back.
	billingPath = "/settings?tab=addon-stripe-billing"
)

// admin refuses whoever is no admin of the organization. The server names none
// for root, who has their own as everybody has.
func (c *controller) admin(ctx context.Context, who *entity.Buyer) error {
	if who.OrganizationID == 0 {
		id, err := c.Repository.PersonalOrganization(ctx, who.UserID)
		if err != nil {
			return err
		}
		who.OrganizationID = id
	}
	is, err := c.Repository.IsAdmin(ctx, who.OrganizationID, who.UserID)
	if err == nil && !is {
		err = entity.ErrNotAdmin
	}
	return err
}

func (c *controller) Billing(ctx context.Context, who entity.Buyer) (entity.Billing, error) {
	if err := c.admin(ctx, &who); err != nil {
		return entity.Billing{}, err
	}
	row, err := c.Repository.GetByOrganization(ctx, who.OrganizationID)
	if errors.Is(err, repository.ErrNotFound) {
		return entity.Billing{}, nil // no admin has decided yet
	}
	if err != nil {
		return entity.Billing{}, err
	}
	out := entity.Billing{Subscription: mapper.SubscriptionToEntity(row)}
	plans, err := c.Repository.ListPlans(ctx)
	if err != nil {
		return entity.Billing{}, err
	}
	for _, row := range plans {
		p := mapper.PlanToEntity(row)
		if p.ID == out.PlanID {
			out.Plan = p
		}
		if p.ID == out.Next.PlanID {
			out.NextPlan = p
		}
		if p.State == entity.PlanOnSale {
			out.Offers = append(out.Offers, p)
		}
	}
	rows, err := c.Repository.ListPrices(ctx, []string{out.PriceID, out.AgentPriceID, out.Next.PriceID})
	if err != nil {
		return entity.Billing{}, err
	}
	prices := mapper.PricesToEntity(rows)
	out.Period, out.SeatAmount, out.NextPeriod = prices[out.PriceID].Period, prices[out.PriceID].Amount, prices[out.Next.PriceID].Period
	if out.AgentAmount = prices[out.AgentPriceID].Amount; out.AgentAmount == 0 {
		out.AgentAmount = out.Plan.Price(entity.ItemAgent, out.Period)
	}
	out.Allowed = map[int16]map[string]int64{}
	for _, p := range append([]entity.Plan{out.Plan, out.NextPlan}, out.Offers...) {
		if _, asked := out.Allowed[p.ID]; asked || p.ID == entity.PlanNone {
			continue
		}
		if out.Allowed[p.ID], err = c.Allowed(ctx, p.ID); err != nil {
			return entity.Billing{}, err
		}
	}
	if out.Status == entity.StatusFree {
		// Nobody is paid for: it is for everybody there is.
		if out.Seats, err = c.Repository.CountPeople(ctx, who.OrganizationID); err != nil {
			return entity.Billing{}, err
		}
	}
	if out.ActiveAgents, err = c.ActiveAgents(ctx, who.UserID); err != nil {
		return entity.Billing{}, err
	}
	return out, nil
}

func (c *controller) RefreshBilling(ctx context.Context, who entity.Buyer) (entity.Billing, error) {
	if err := c.admin(ctx, &who); err != nil {
		return entity.Billing{}, err
	}
	if _, err := c.Refresh(ctx, who.OrganizationID); err != nil && !errors.Is(err, entity.ErrNotFound) {
		return entity.Billing{}, err
	}
	return c.Billing(ctx, who)
}

// Checkout keeps an organization to one subscription, also when it is asked
// twice at once: the newest page alone can be paid, and its address is given
// out only once nothing was bought on an older one.
func (c *controller) Checkout(ctx context.Context, who entity.Buyer, o entity.Order) (string, error) {
	if err := c.admin(ctx, &who); err != nil {
		return "", err
	}
	s, err := c.canSubscribe(ctx, who.OrganizationID, time.Time{})
	if err != nil {
		return "", err
	}
	p, price, err := c.offer(ctx, o)
	if err != nil {
		return "", err
	}
	people, err := c.Repository.CountPeople(ctx, who.OrganizationID)
	if err != nil {
		return "", err
	}
	customer, err := c.customer(ctx, who, s)
	if err != nil {
		return "", err
	}
	trial := p.TrialDays
	if s.TrialUsed {
		trial = 0
	}
	seats, until := max(o.Seats, people, 1), c.Now().Add(open)
	order := service.Checkout{
		CustomerID: customer, Items: []service.Item{{PriceID: price, Quantity: seats}}, TrialDays: trial, Managed: c.Managed,
		DoneURL: c.Origin + billingPath + "&checkout=done", BackURL: c.Origin + billingPath + "&checkout=back", ExpiresAt: until,
	}
	page, err := c.Service.CreateCheckout(ctx, order)
	if errors.Is(err, service.ErrGone) {
		// Somebody deleted the customer in Stripe, with all that it had.
		s.CustomerID = ""
		if order.CustomerID, err = c.customer(ctx, who, s); err != nil {
			return "", err
		}
		page, err = c.Service.CreateCheckout(ctx, order)
	}
	if err != nil {
		return "", noAnswer(err)
	}
	if err := c.Service.EndCheckouts(ctx, order.CustomerID, page.ID); errors.Is(err, service.ErrReplaced) {
		return "", entity.ErrBusy
	} else if err != nil {
		return "", noAnswer(err)
	}
	// Read again once the page is over, for whom neither the page nor a
	// webhook tells of it.
	s, err = c.canSubscribe(ctx, who.OrganizationID, until)
	if err != nil {
		return "", err
	}
	if trial > 0 && s.TrialUsed {
		return "", entity.ErrBusy
	}
	// An account deleted since has its row until endGone was there. One that is
	// deleted from here on has this page ended by it.
	if err := c.admin(ctx, &who); err != nil {
		return "", err
	}
	audit.SuccessFromContext(ctx, AuditCheckout).Int64("organization_id", who.OrganizationID).Int16("plan", p.ID).Int64("seats", seats).Int("trial_days", trial).
		Msg("a checkout was opened")
	return page.URL, nil
}

// canSubscribe asks Stripe where the organization stands, and refuses one that
// cannot buy a plan.
func (c *controller) canSubscribe(ctx context.Context, organizationID int64, payable time.Time) (entity.Subscription, error) {
	s, _, err := c.refresh(ctx, organizationID, payable)
	switch {
	case errors.Is(err, entity.ErrNotFound):
		return s, entity.ErrUndecided
	case err != nil:
		return s, err
	case !s.CanSubscribe():
		return s, entity.ErrHasPlan
	}
	return s, nil
}

// offer is the plan that o is for and Stripe's price for a person, which is
// made if the account in Stripe lacks it.
func (c *controller) offer(ctx context.Context, o entity.Order) (p entity.Plan, priceID string, _ error) {
	p, err := c.plan(ctx, o.PlanID)
	if err != nil && !errors.Is(err, entity.ErrNoPlan) {
		return p, "", err
	}
	if p.State != entity.PlanOnSale || o.Period == 0 || p.Price(entity.ItemSeat, o.Period) == 0 {
		return p, "", entity.ErrNotOffered
	}
	id, err := c.price(ctx, p, entity.ItemSeat, o.Period)
	return p, id, err
}

// price is Stripe's id of what item costs with p, which is made if the account
// in Stripe lacks it.
func (c *controller) price(ctx context.Context, p entity.Plan, item entity.Item, period entity.Period) (string, error) {
	if id, err := c.madePrice(ctx, p, item, period); err != nil || id != "" {
		return id, err
	}
	if p.State != entity.PlanOnSale {
		return "", entity.ErrNotOffered
	}
	if err := c.saveInStripe(ctx, p); err != nil {
		return "", err
	}
	return c.madePrice(ctx, p, item, period)
}

// madePrice is price, and "" for one that is not made.
func (c *controller) madePrice(ctx context.Context, p entity.Plan, item entity.Item, period entity.Period) (string, error) {
	rows, err := c.Repository.ListPricesOfPlan(ctx, c.Service.Account(), p.ID)
	for id, price := range mapper.PricesToEntity(rows) {
		if price.Item == item && price.Period == period && price.Amount == p.Price(item, period) {
			return id, nil
		}
	}
	return "", err
}

// customer is whom the account in Stripe that is asked now knows the
// organization as. It is made for the first checkout, and after a change of
// the account.
func (c *controller) customer(ctx context.Context, who entity.Buyer, s entity.Subscription) (string, error) {
	account := c.Service.Account()
	if s.CustomerID != "" && s.StripeAccount == account {
		return s.CustomerID, nil
	}
	id, err := c.Service.CreateCustomer(ctx, service.Customer{OrganizationID: who.OrganizationID, Email: who.Email})
	if err != nil {
		return "", noAnswer(err)
	}
	s.StripeAccount, s.CustomerID = account, id
	saved, err := c.Repository.SaveCustomer(ctx, mapper.CustomerToModel(s, c.Now()))
	if err == nil && !saved {
		// Another checkout made one first, or the account was deleted. The one
		// made here has nothing.
		err = entity.ErrBusy
	}
	return id, err
}

func (c *controller) Portal(ctx context.Context, who entity.Buyer) (string, error) {
	if err := c.admin(ctx, &who); err != nil {
		return "", err
	}
	s, b, err := c.refresh(ctx, who.OrganizationID, time.Time{})
	if errors.Is(err, entity.ErrBusy) || errors.Is(err, entity.ErrNoAnswer) {
		// What cannot be read may be what they want to see to there.
		row, stored := c.Repository.GetByOrganization(ctx, who.OrganizationID)
		s, err = mapper.SubscriptionToEntity(row), stored
	}
	if err != nil && !errors.Is(err, entity.ErrNotFound) {
		return "", err
	}
	if s.CustomerID == "" || s.StripeAccount != c.Service.Account() {
		return "", entity.ErrNoCustomer
	}
	if c.leftOver(b) {
		// Left by a change that broke off or that was made. With one, nobody
		// can cancel there.
		if err := c.Service.TakeBack(ctx, b.ScheduleID); err != nil {
			return "", noAnswer(err)
		}
	}
	url, err := c.Service.Portal(ctx, s.CustomerID, c.Origin+billingPath+"&checkout=portal")
	if errors.Is(err, service.ErrGone) {
		return "", entity.ErrNoCustomer
	}
	if err != nil {
		return "", noAnswer(err)
	}
	audit.SuccessFromContext(ctx, AuditPortal).Int64("organization_id", who.OrganizationID).Msg("Stripe's page for the card and the invoices was opened")
	return url, nil
}

// noAnswer is what Stripe's refusal or silence is for a person: the reason is
// in the log.
func noAnswer(err error) error {
	zlog.Warn().Err(err).Msg("[stripe] a request to Stripe failed; nothing changed")
	return fmt.Errorf("%w: %w", entity.ErrNoAnswer, err)
}

// endGone ends what the organizations that are gone bought, and forgets each
// once Stripe says that nothing of theirs runs.
func (c *controller) endGone(ctx context.Context) error {
	rows, err := c.Repository.ListWithoutOrganization(ctx)
	if err != nil {
		return err
	}
	// Those after the last that failed come first, so that none that always
	// fails keeps the others from being ended.
	at := 0
	for at < len(rows) && rows[at].OrganizationID <= c.tried {
		at++
	}
	rows = slices.Concat(rows[at:], rows[:at])
	var failed []error
	for _, row := range rows {
		s := mapper.SubscriptionToEntity(row)
		if s.CustomerID != "" && s.StripeAccount != c.Service.Account() {
			zlog.Warn().Int64("organization_id", s.OrganizationID).Msg("[stripe] a deleted account has a customer in another Stripe account: what it bought there must be cancelled there")
			continue
		}
		if err := c.end(ctx, s); err != nil {
			c.tried = s.OrganizationID
			failed = append(failed, fmt.Errorf("organization %d: %w", s.OrganizationID, err))
			if len(failed) > 1 {
				break // Stripe is likely away
			}
		}
	}
	return errors.Join(failed...)
}

// end ends all that s's customer has in Stripe. The pages that can still be
// paid go first, so that nothing comes after what is ended.
func (c *controller) end(ctx context.Context, s entity.Subscription) error {
	if s.CustomerID == "" {
		return c.Repository.Delete(ctx, []int64{s.OrganizationID})
	}
	err := c.Service.EndCheckouts(ctx, s.CustomerID, "")
	if errors.Is(err, service.ErrGone) {
		return c.Repository.Delete(ctx, []int64{s.OrganizationID})
	}
	if err != nil {
		return err
	}
	for range 2 {
		subs, err := c.Service.Subscriptions(ctx, s.CustomerID)
		if err != nil {
			return err
		}
		left := 0
		for _, b := range mapper.BoughtToEntity(subs) {
			if b.Over {
				continue
			}
			left++
			if err := c.Service.Cancel(ctx, b.ID); err != nil {
				return err
			}
			audit.SuccessFromContext(ctx, AuditEnd).Int64("organization_id", s.OrganizationID).Msg("a deleted account's subscription was cancelled")
		}
		if left == 0 {
			return c.Repository.Delete(ctx, []int64{s.OrganizationID})
		}
	}
	return fmt.Errorf("%w: a subscription that goes on after it was cancelled", entity.ErrNoAnswer)
}
