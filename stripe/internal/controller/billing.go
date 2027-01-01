// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/mustafaturan/monoflake"
	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/mapper"
	"github.com/agentrq/agentrq-pro/stripe/internal/repository"
	"github.com/agentrq/agentrq-pro/stripe/internal/service"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/audit"
)

const (
	// ActionPromotionCheckout counts pages offering code entry, not redemptions.
	ActionPromotionCheckout = "promotion_checkout"
	// AuditCheckout, AuditPortal and AuditEnd are the audit lines of what is
	// done in Stripe for an organization.
	AuditCheckout audit.Action = "billing.checkout.create"
	AuditPortal   audit.Action = "billing.portal.create"
	AuditEnd      audit.Action = "billing.subscription.end"
	// ActionFreeDeletion counts the organizations whose data was deleted after
	// the end of Free.
	ActionFreeDeletion = "free_deletion"
	// AuditDelete is that the data of an organization without a plan was deleted.
	AuditDelete audit.Action = "billing.data.delete"

	// open is how long a page of Stripe's can be paid on. Stripe takes no
	// less than half an hour.
	open = time.Hour

	// billingPath is the Billing page. Its checkout parameter says how they
	// came back.
	billingPath = "/settings?tab=addon-stripe-billing"
)

// admin refuses whoever is no admin of the organization of the account they
// work on.
func (c *controller) admin(ctx context.Context, who *entity.Buyer) error {
	id, _, err := c.Repository.OrganizationOf(ctx, who.AccountID)
	if err != nil {
		return err
	}
	who.OrganizationID = id
	admins, err := c.Repository.ListAdmins(ctx, id)
	if err != nil || slices.Contains(admins, who.UserID) {
		return err
	}
	return entity.NotAdminError{Closed: c.saysClosed(who.AccountID)}
}

func (c *controller) Billing(ctx context.Context, who entity.Buyer) (entity.Billing, error) {
	if err := c.admin(ctx, &who); err != nil {
		return entity.Billing{}, err
	}
	return c.billing(ctx, who)
}

// billing is Billing for who, an admin of the organization.
func (c *controller) billing(ctx context.Context, who entity.Buyer) (entity.Billing, error) {
	row, err := c.Repository.GetByOrganization(ctx, who.OrganizationID)
	if errors.Is(err, repository.ErrNotFound) {
		return entity.Billing{OrganizationID: who.OrganizationID}, nil // no admin has decided yet
	}
	if err != nil {
		return entity.Billing{}, err
	}
	out := entity.Billing{OrganizationID: who.OrganizationID, Subscription: mapper.SubscriptionToEntity(row), AddsTax: c.Managed, Terms: c.Terms, Reminds: c.MailOn(), PromotionCodes: c.PromotionCodes}
	out.Changing = out.ChangingUntil.After(c.Now())
	if out.TrialUsed, err = c.hadTrial(ctx, who, out.Subscription); err != nil {
		return entity.Billing{}, err
	}
	// One with no subscription that counted had its trial refused, if any.
	out.TrialElsewhere = out.TrialUsed && (!out.Subscription.TrialUsed || out.SubscriptionID == "")
	if out.People, out.Invited, err = c.places(ctx, who.OrganizationID); err != nil {
		return entity.Billing{}, err
	}
	if c.Inviting {
		out.SeatsUnknown, out.Ordered = seatsUnknown(out.Subscription, c.Now()), ordered(out.Subscription, c.Now())
	}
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
		// Who has subscribed can change: nothing new is accepted for it.
		if p.State == entity.PlanOnSale && (c.Terms.Lacks() == "" || runs(out.Status)) {
			out.Offers = append(out.Offers, p)
		}
	}
	if !c.deletes(out.Subscription) || !c.selling(plans) {
		// They are about to be told that it stays, or could not keep it by
		// choosing a plan, and it does not count until they can.
		out.Canceled.DeletesAt = time.Time{}
	}
	roots, err := isRoots(ctx, c.Repository, who.AccountID, who.OrganizationID)
	if err != nil {
		return entity.Billing{}, err
	}
	out.Closed = !roots && !out.UnknownPrice && !out.Reopened && slices.Contains(closing(c.selling(plans)), out.Status) && !c.stuck(out.Subscription)
	if out.Closed {
		out.Ordered = 0 // Nobody can join it, whatever is ordered.
	}
	rows, err := c.Repository.ListPrices(ctx, []string{out.PriceID, out.AgentPriceID, out.Next.PriceID})
	if err != nil {
		return entity.Billing{}, err
	}
	prices := mapper.PricesToEntity(rows)
	out.Period, out.SeatAmount, out.NextPeriod = prices[out.PriceID].Period, prices[out.PriceID].Amount, prices[out.Next.PriceID].Period
	if out.AgentAmount = prices[out.AgentPriceID].Amount; out.AgentAmount == 0 {
		out.AgentAmount = out.Plan.BoughtAt(prices[out.PriceID]).Price(entity.ItemAgent, out.Period)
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
		out.Seats = out.People
	}
	if out.ActiveAgents, err = c.ActiveAgents(ctx, who.AccountID); err != nil {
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
	out, err := c.billing(ctx, who)
	if err == nil && !out.Closed && c.saysClosed(who.AccountID) {
		// Another server opened it, and this one has not heard.
		c.ReadClosed(ctx)
	}
	return out, err
}

// hadTrial is whether there is no trial for s any more: it had its own, or who
// asks had theirs in another organization, which may be gone, or has a page
// open for one there.
func (c *controller) hadTrial(ctx context.Context, who entity.Buyer, s entity.Subscription) (bool, error) {
	if s.TrialUsed {
		return true, nil
	}
	return trialTaken(ctx, c.Repository, who.UserID, who.OrganizationID, c.Now())
}

// trialTaken is whether the person's one trial is not for organizationID.
func trialTaken(ctx context.Context, r repository.Repository, userID, organizationID int64, now time.Time) (bool, error) {
	had, err := r.HasTrial(ctx, userID)
	if err != nil || had {
		return had, err
	}
	return r.HasTrialPage(ctx, userID, organizationID, now)
}

// places are how many people an organization pays for at least, and how many
// seats invitations hold beside them.
func (c *controller) places(ctx context.Context, organizationID int64) (people, invited int64, err error) {
	people, invited, err = c.Repository.CountPlaces(ctx, organizationID)
	if !c.Inviting {
		invited = 0
	}
	return max(people, 1), invited, err
}

// Checkout keeps an organization to one subscription, also when it is asked
// twice at once: the newest page alone can be paid, and its address is given
// out only once nothing was bought on an older one.
func (c *controller) Checkout(ctx context.Context, who entity.Buyer, o entity.Order) (url string, _ error) {
	if err := c.admin(ctx, &who); err != nil {
		return "", err
	}
	if !o.AgreesToRenew || o.Terms != c.Terms || o.Refunds != entity.ToldWith(c.Terms) || o.Renewal != entity.Renewal(o.Period) {
		return "", entity.ErrNotAgreed
	}
	s, err := c.canSubscribe(ctx, who.OrganizationID, checkout{})
	// A customer that Stripe never heard of, as after a sandbox was emptied,
	// has bought nothing: a new one is made.
	unheard := errors.Is(err, service.ErrGone) && s.CanSubscribe()
	if err != nil && !unheard {
		return "", err
	}
	if c.Terms.Lacks() != "" {
		return "", entity.ErrNotOffered
	}
	if !s.DataDeletedAt().IsZero() && !o.KnowsDeleted {
		return "", entity.ErrDeleted
	}
	seen := orderOf(s)
	p, price, err := c.offer(ctx, o)
	if err != nil {
		return "", err
	}
	people, _, err := c.places(ctx, who.OrganizationID)
	if err != nil {
		return "", err
	}
	asks := s
	if asks.TrialUsed, err = c.hadTrial(ctx, who, s); err != nil {
		return "", err
	}
	if o.NewPrice == "" {
		return "", entity.ErrOldPage // It asks for the same again, whatever is read anew.
	}
	trial := asks.Trial(p)
	if o.Seats < people || o.SeatAmount != p.Price(entity.ItemSeat, o.Period) || o.AgentAmount != p.Price(entity.ItemAgent, o.Period) || o.TrialDays != trial || o.PlanName != p.Name || o.AddsTax != c.Managed || o.Promises != entity.PromisesOf(o.Period, trial, c.MailOn()) {
		return "", entity.ErrAmount
	}
	if said := o.RemindersShown; said != nil {
		if ways := entity.RemindersOf(o.Period, trial, c.MailOn()); *said != ways.All && *said != ways.British && *said != ways.Elsewhere {
			return "", entity.ErrAmount
		}
	}
	if err := checkSeats(o.Seats, people); err != nil {
		return "", err
	}
	account := c.Service.Account()
	customer := s.CustomerID
	if customer == "" || unheard || s.StripeAccount != account {
		if customer, err = c.newCustomer(ctx, who, s); err != nil {
			return "", err
		}
	}
	until := c.Now().Add(open)
	order := service.Checkout{
		CustomerID: customer, Items: []service.Item{{PriceID: price, Quantity: o.Seats}}, TrialDays: trial, Managed: c.Managed, PromotionCodes: c.PromotionCodes,
		DoneURL: c.back("done", who), BackURL: c.back("back", who), ExpiresAt: until,
	}
	page, err := c.Service.CreateCheckout(ctx, order)
	if errors.Is(err, service.ErrGone) {
		// Somebody deleted the customer in Stripe, with all that it had.
		if order.CustomerID, err = c.newCustomer(ctx, who, s); err != nil {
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
	made := checkout{planID: p.ID, seats: o.Seats, until: until, seen: seen}
	defer func() {
		if url == "" {
			c.forgetOrder(ctx, who.OrganizationID, made)
		}
	}()
	// The receipts go to who pays, not to who opened the first page. Only now can
	// nobody pay on that one any more, with this address on it.
	if err := c.Service.SaveCustomerEmail(ctx, order.CustomerID, who.Email); err != nil {
		return "", noAnswer(err)
	}
	// Another admin's page that came in between has this address now. Nobody
	// pays on it either: they open a new one.
	if err := c.Service.EndCheckouts(ctx, order.CustomerID, page.ID); errors.Is(err, service.ErrReplaced) {
		theirs, failed := c.Repository.GetByOrganization(ctx, who.OrganizationID)
		if err := c.Service.EndCheckouts(ctx, order.CustomerID, ""); err != nil {
			return "", noAnswer(err)
		}
		if failed != nil {
			return "", failed
		}
		made.seen = orderOf(mapper.SubscriptionToEntity(theirs)) // It is over as well.
		return "", entity.ErrBusy
	} else if err != nil {
		return "", noAnswer(err)
	}
	// Read again once the page is over, for whom neither the page nor a
	// webhook tells of it.
	if trial > 0 {
		made.userID = who.UserID
	}
	s, err = c.canSubscribe(ctx, who.OrganizationID, made)
	if errors.Is(err, entity.ErrBusy) {
		// Theirs may be of a page that was ended for this one before it was
		// written down. With none open beside this one, whose address nobody
		// gets either, theirs is over.
		theirs, failed := c.Repository.GetByOrganization(ctx, who.OrganizationID)
		if failed == nil && c.Service.EndCheckouts(ctx, order.CustomerID, page.ID) == nil {
			made.seen = orderOf(mapper.SubscriptionToEntity(theirs))
		}
	}
	if err != nil {
		return "", err
	}
	if !s.DataDeletedAt().IsZero() && !o.KnowsDeleted {
		// Just now. From here on the page keeps it from being deleted.
		return "", entity.ErrDeleted
	}
	// While the servers are restarted with a key of another account, one of
	// each can sell a page.
	if s.CustomerID != order.CustomerID || s.StripeAccount != account || trial > 0 && s.TrialUsed {
		return "", entity.ErrBusy
	}
	if err := c.stillOffered(ctx, p.ID); err != nil {
		return "", err
	}
	// An account deleted since has its row until endGone was there. One that is
	// deleted from here on has this page ended by it.
	if err := c.admin(ctx, &who); err != nil {
		return "", err
	}
	agreed := entity.Consent{CheckoutID: page.ID, Buyer: who, Order: o}
	if err := c.Repository.CreateConsent(ctx, mapper.ConsentToModel(agreed, c.Now())); err != nil {
		return "", err
	}
	line := audit.SuccessFromContext(ctx, AuditCheckout).Int64("organization_id", who.OrganizationID).Int16("plan", p.ID).Int64("seats", o.Seats).Int("trial_days", trial)
	if c.PromotionCodes {
		c.Count(ctx, addon.Count{Action: ActionPromotionCheckout, UserID: who.UserID, Actor: "human"})
		line = line.Bool("promotion_codes", true)
	}
	line.Msg("a checkout was opened")
	return page.URL, nil
}

// forgetOrder forgets made, whose page nobody got the address of, and the order
// before it, whose page is over: neither is to keep somebody from joining. That
// is only for as long as such a page is open, should it fail.
func (c *controller) forgetOrder(ctx context.Context, organizationID int64, made checkout) {
	made.refused = true
	if _, _, err := c.refresh(context.WithoutCancel(ctx), organizationID, made); err != nil && !errors.Is(err, entity.ErrNotFound) {
		zlog.Warn().Err(err).Int64("organization_id", organizationID).Msg("[stripe] an order that was refused could not be forgotten: nobody joins beyond its seats until its page is over")
	}
}

// endFormerAdmins has nobody pay on a page that somebody opened who is no admin
// any more. Another admin's page stays.
func (c *controller) endFormerAdmins(ctx context.Context) error {
	pages, err := c.Repository.ListConsentsOfNoAdmin(ctx, c.Now().Add(-open))
	for _, page := range pages {
		err = errors.Join(err, guard("closing a payment page", func() error { return c.Service.EndCheckout(ctx, page.CheckoutID) }))
	}
	return err
}

// back is where who comes back to from Stripe. It names the organization they
// were in: by then their session may be in another one.
func (c *controller) back(from string, who entity.Buyer) string {
	return c.billingOf(who.OrganizationID) + "&checkout=" + from
}

// billingOf is the Billing page, naming the organization that it is meant for.
func (c *controller) billingOf(organization int64) string { return BillingOf(c.Origin, organization) }

// BillingOf is the page of the server at origin to subscribe on.
func BillingOf(origin string, organization int64) string {
	return origin + billingPath + "&organization=" + monoflake.ID(organization).String()
}

// stillOffered refuses a plan that is not on sale any more. It waits for who
// changes a plan now: one that has a checkout is not deleted after it.
func (c *controller) stillOffered(ctx context.Context, id int16) error {
	return c.changePlans(ctx, func(r repository.Repository) error {
		row, err := r.GetPlan(ctx, id)
		if err == nil && mapper.PlanToEntity(row).State != entity.PlanOnSale {
			err = entity.ErrNotOffered
		}
		return err
	})
}

// canSubscribe asks Stripe where the organization stands, and refuses one that
// cannot buy a plan. Once made is there, no subscription that is unfinished can
// be paid beside it.
func (c *controller) canSubscribe(ctx context.Context, organizationID int64, made checkout) (entity.Subscription, error) {
	s, _, err := c.refresh(ctx, organizationID, made)
	for range tries {
		if err != nil || made.planID == entity.PlanNone || s.Unfinished.SubscriptionID == "" {
			break
		}
		// One that was paid just now cannot be dropped: the next look tells.
		_ = c.Service.Drop(ctx, s.Unfinished.InvoiceID)
		s, _, err = c.refresh(ctx, organizationID, made)
	}
	switch {
	case errors.Is(err, entity.ErrNotFound):
		return s, entity.ErrUndecided
	case err != nil:
		return s, err
	case !s.CanSubscribe():
		return s, entity.ErrHasPlan
	case made.planID != entity.PlanNone && s.Unfinished.SubscriptionID != "":
		return s, fmt.Errorf("%w: an unfinished subscription that stays", entity.ErrNoAnswer)
	}
	return s, c.beingDeleted(ctx, s)
}

// beingDeleted is ErrDeleting while the accounts of the organization of s are
// emptied, where there are several: a plan that is paid for in between would
// leave some of them emptied. A claim lasts no longer than later. Once an
// account is emptied it holds until all are, for as long as the deletion is due
// and this server deletes.
func (c *controller) beingDeleted(ctx context.Context, s entity.Subscription) error {
	now := c.Now()
	if due := s.Canceled.DeletesAt; c.deletes(s) && !s.Canceled.EmptiedAt.IsZero() && !due.IsZero() && !due.After(now) {
		return entity.ErrDeleting
	}
	if s.Canceled.DeletingAt.IsZero() || now.Sub(s.Canceled.DeletingAt) >= later {
		return nil
	}
	accounts, err := c.Repository.ListAccountsIn(ctx, s.OrganizationID)
	if err == nil && len(accounts) > 1 {
		err = entity.ErrDeleting
	}
	return err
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
	id, err := c.madePrice(ctx, p, item, period)
	if err == nil && id == "" {
		// What is stored of it says something else: nothing is sold without a price.
		err = entity.ErrNotOffered
	}
	return id, err
}

// madePrice is price, and "" for one that is not made.
func (c *controller) madePrice(ctx context.Context, p entity.Plan, item entity.Item, period entity.Period) (string, error) {
	rows, err := c.Repository.ListPricesOfPlan(ctx, c.Service.Account(), p.ID)
	// The one that was offered last comes first.
	for _, row := range rows {
		price := mapper.PriceToEntity(row)
		if price.ID = ""; price == priceOf(p, item, period) {
			return row.ID, nil
		}
	}
	return "", err
}

// newCustomer has the account in Stripe that is asked now know the
// organization: for the first checkout, after a change of the account, and once
// the one it had is gone.
func (c *controller) newCustomer(ctx context.Context, who entity.Buyer, s entity.Subscription) (string, error) {
	account := c.Service.Account()
	if s.CheckoutPlanID != entity.PlanNone && s.StripeAccount != account && !service.Sandbox(s.StripeAccount) {
		// Only the other account's key can tell whether that was paid.
		zlog.Warn().Int64("organization_id", s.OrganizationID).Str("customer", s.CustomerID).Str("stripe_account", s.StripeAccount).
			Msg("[stripe] an organization may have paid on a page of another Stripe account, which was not read since: it can buy nothing until that account's key is set once more for a reading")
		return "", entity.ErrElsewhere
	}
	var bought []entity.Bought
	if s.CustomerID != "" && s.StripeAccount == account {
		// One that somebody deleted there is still told of.
		subs, err := c.Service.Subscriptions(ctx, s.CustomerID)
		if err != nil && !errors.Is(err, service.ErrGone) {
			return "", noAnswer(err)
		}
		bought = mapper.BoughtToEntity(subs)
	}
	records, _, err := c.recordsOf(ctx, s, bought)
	if err != nil {
		return "", err
	}
	id, err := c.Service.CreateCustomer(ctx, service.Customer{OrganizationID: who.OrganizationID, Email: who.Email})
	if err != nil {
		return "", noAnswer(err)
	}
	was, now, saved := s, c.Now(), false
	s.StripeAccount, s.CustomerID = account, id
	err = c.Repository.Transaction(ctx, func(r repository.Repository) (err error) {
		if saved, err = r.SaveCustomer(ctx, mapper.CustomerToModel(s, now)); err != nil || !saved {
			return err
		}
		// The row names the new one from here on.
		return record(ctx, r, records, now)
	})
	if err == nil && !saved {
		// Another checkout made one first, or the account was deleted. The one
		// made here has nothing.
		err = entity.ErrBusy
	}
	if err == nil && was.CustomerID != "" {
		zlog.Warn().Int64("organization_id", s.OrganizationID).Str("customer", was.CustomerID).Str("stripe_account", was.StripeAccount).
			Msg("[stripe] an organization has a new customer in Stripe: the one it had is not read any more")
	}
	return id, err
}

func (c *controller) Portal(ctx context.Context, who entity.Buyer) (string, error) {
	if err := c.admin(ctx, &who); err != nil {
		return "", err
	}
	s, b, err := c.refresh(ctx, who.OrganizationID, checkout{})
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
	url, err := c.Service.Portal(ctx, s.CustomerID, c.back("portal", who))
	if errors.Is(err, service.ErrGone) {
		return "", entity.ErrNoCustomer
	}
	if err != nil {
		return "", noAnswer(err)
	}
	audit.SuccessFromContext(ctx, AuditPortal).Int64("organization_id", who.OrganizationID).Msg("Stripe's page to manage a subscription was opened")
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
		if err := guard("ending what a deleted account bought", func() error { return c.end(ctx, s) }); err != nil {
			c.tried = s.OrganizationID
			failed = append(failed, fmt.Errorf("organization %d: %w", s.OrganizationID, err))
			if len(failed) > 1 {
				break // Stripe is likely away
			}
		}
	}
	return errors.Join(failed...)
}

// end ends all that s's customer has in Stripe, and then forgets the
// organization but for its record. The pages that can still be paid go first,
// so that nothing comes after what is ended.
func (c *controller) end(ctx context.Context, s entity.Subscription) error {
	if s.CustomerID == "" {
		return c.Repository.Delete(ctx, []int64{s.OrganizationID})
	}
	if err := c.Service.EndCheckouts(ctx, s.CustomerID, ""); err != nil && !errors.Is(err, service.ErrGone) {
		return err
	}
	for range 2 {
		// Stripe tells of a customer that somebody deleted there, too.
		subs, err := c.Service.Subscriptions(ctx, s.CustomerID)
		if err != nil && !errors.Is(err, service.ErrGone) {
			return err
		}
		left, bought := 0, mapper.BoughtToEntity(subs)
		for _, b := range bought {
			if b.Over {
				continue
			}
			left++
			if b.InvoiceID != "" {
				// It has a page of its own to pay it on, also once the
				// subscription is cancelled. One that was just paid is refused,
				// and read anew in the next round.
				if err := c.Service.Drop(ctx, b.InvoiceID); err != nil {
					return err
				}
				if b.Status == entity.StatusNone {
					continue // it never begins now
				}
			}
			if err := c.Service.Cancel(ctx, b.ID); err != nil {
				return err
			}
			audit.SuccessFromContext(ctx, AuditEnd).Int64("organization_id", s.OrganizationID).Msg("a deleted account's subscription was cancelled")
		}
		if left == 0 {
			return c.forget(ctx, s, bought)
		}
	}
	return fmt.Errorf("%w: a subscription that goes on after it was cancelled", entity.ErrNoAnswer)
}

// forget deletes the row of s, whose customer bought all of bought, which is
// over, and leaves the records of it.
func (c *controller) forget(ctx context.Context, s entity.Subscription, bought []entity.Bought) error {
	records, trial, err := c.recordsOf(ctx, s, bought)
	if err != nil {
		return err
	}
	now := c.Now()
	return c.Repository.Transaction(ctx, func(r repository.Repository) error {
		// Who made the checkout may have been forgotten since.
		row, err := r.GetByOrganization(ctx, s.OrganizationID)
		if errors.Is(err, repository.ErrNotFound) {
			return nil // another server was first
		}
		if err != nil {
			return err
		}
		// Before the trial is stored: whoever deletes their account meanwhile
		// waits for this row, and finds the trial after it.
		if deleted, err := r.DeleteAsRead(ctx, row); err != nil || !deleted {
			return cmp.Or(err, error(entity.ErrBusy))
		}
		if err := record(ctx, r, records, now); err != nil {
			return err
		}
		if !trial || row.TrialUsed || row.CheckoutUserID == 0 {
			return nil
		}
		return r.CreateTrial(ctx, mapper.TrialToModel(row.CheckoutUserID, now))
	})
}

// recordsOf are the records of what the customer of s bought, as Stripe tells it
// in bought, and whether a trial of ours was among it. What Stripe does not
// tell of the last subscription is as it was known here.
func (c *controller) recordsOf(ctx context.Context, s entity.Subscription, bought []entity.Bought) (out []entity.Record, trial bool, _ error) {
	rows, err := c.Repository.ListPrices(ctx, append(priceIDs(bought), s.PriceID))
	if err != nil {
		return nil, false, err
	}
	planRows, err := c.Repository.ListPlans(ctx)
	if err != nil {
		return nil, false, err
	}
	prices, plans := mapper.PricesToEntity(rows), map[int16]entity.Plan{}
	for _, row := range planRows {
		plans[row.ID] = mapper.PlanToEntity(row)
	}
	of := func(b entity.Bought, priceID string) entity.Record {
		return entity.Record{
			Bought: b, OrganizationID: s.OrganizationID, StripeAccount: s.StripeAccount, CustomerID: s.CustomerID,
			Plan: plans[prices[priceID].PlanID], PriceID: priceID, Period: prices[priceID].Period,
		}
	}
	for _, b := range bought {
		has, ours := whatFor(b.Items, prices)
		trial = trial || b.Trial && ours
		switch {
		case b.Status == entity.StatusNone: // nobody paid for it
		case !ours && b.ID == s.SubscriptionID:
			out = append(out, of(b, s.PriceID)) // moved to a price that was not made here
		default:
			out = append(out, of(b, has.PriceID))
		}
	}
	if s.SubscriptionID != "" && !slices.ContainsFunc(bought, func(b entity.Bought) bool { return b.ID == s.SubscriptionID }) {
		last := entity.Bought{ID: s.SubscriptionID, Trial: s.TrialUsed}
		if s.Status == entity.StatusEnded {
			last.EndedAt = s.EndedAt // of another status it is an admin's decision
		}
		out = append(out, of(last, s.PriceID))
	}
	return out, trial, nil
}

// record stores the records of what was bought, at the time at.
func record(ctx context.Context, r repository.Repository, records []entity.Record, at time.Time) error {
	for _, one := range records {
		if err := r.CreateRecord(ctx, mapper.RecordToModel(one, at)); err != nil {
			return err
		}
	}
	return nil
}
