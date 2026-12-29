// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/mapper"
	"github.com/agentrq/agentrq-pro/stripe/internal/repository"
	"github.com/agentrq/agentrq/backend/addon"
)

// unheard is how long a plan that runs may go unread and still say which of its
// data may go: Stripe is asked about it every day.
const unheard = 2 * nightly

// unsure is whether what s says may be behind what is paid, at the time now:
// somebody may have paid on a page of Stripe's, a change may have been made
// that nobody could read, what was to come has come, or Stripe could not be read
// for days. What is stored may keep data for less long than what they have.
func unsure(s entity.Subscription, now time.Time) bool {
	// Once a plan runs there is no other page to pay on.
	return s.CheckoutPlanID != entity.PlanNone && !runs(s.Status) || !s.PendingUntil.IsZero() ||
		s.ChangingUntil.After(s.SyncedAt) || runs(s.Status) && now.Sub(s.SyncedAt) > unheard || cameSince(s, now)
}

// cameSince is whether s, which runs, was to end or to become another by now,
// and Stripe was not read since, or did not have it so yet.
func cameSince(s entity.Subscription, now time.Time) bool {
	came := func(at time.Time) bool { return !at.IsZero() && !at.After(now) }
	return runs(s.Status) && (came(s.EndsAt) || came(s.Next.From))
}

// seatsUnknown is whether what s says of the seats may be more than there are,
// at the time now: a change is being made, or was and nobody has read Stripe
// since; what was to come has come; it is paid at a price, or stands at
// something, that is not known here; or an order is open and nobody wrote down
// for how many. On Free there are no seats to count.
func seatsUnknown(s entity.Subscription, now time.Time) bool {
	if orders(s, now) && s.CheckoutSeats == 0 {
		return true
	}
	known := s.Status == entity.StatusUnpaid || runs(s.Status) || slices.Contains(planless, s.Status)
	return s.Status != entity.StatusFree && (!known || s.UnknownPrice || s.ChangingUntil.After(s.SyncedAt) || cameSince(s, now))
}

// orders is whether s, without a plan that runs, may get one at the time now
// from an order that can be paid, or was with nobody having read Stripe since.
// That is for a few days at most: one of another account of Stripe's is never
// read.
func orders(s entity.Subscription, now time.Time) bool {
	return s.CheckoutPlanID != entity.PlanNone && !runs(s.Status) && now.Before(s.PayableUntil.Add(unheard))
}

// ordered are the seats of that order; 0 for none.
func ordered(s entity.Subscription, now time.Time) int64 {
	if !orders(s, now) {
		return 0
	}
	return s.CheckoutSeats
}

// closes is whether nobody can work in the organization of account until it
// has seen to its plan, as ListClosed says it of all. It is so on purpose of
// one that is unpaid in another account of Stripe's too, which is left open as
// there would be no way back (stuck): nobody pays for one more there, so nobody
// new joins, until an admin of the server has seen to it.
func closes(ctx context.Context, r repository.Repository, terms entity.Terms, account int64, s entity.Subscription) (bool, error) {
	if !stops(s) {
		return false, nil
	}
	if roots, err := isRoots(ctx, r, account, s.OrganizationID); err != nil || roots {
		return false, err // the server never closes root's
	}
	rows, err := r.ListPlans(ctx)
	return slices.Contains(closing(sellingWith(terms, rows)), s.Status), err
}

// isRoots is whether account, of the organization, is root's or in root's own
// organization, whose accounts are never closed.
func isRoots(ctx context.Context, r repository.Repository, account, organizationID int64) (bool, error) {
	founder, err := r.AccountOf(ctx, organizationID)
	return account == addon.RootAccountID || founder == addon.RootAccountID, err
}

// PlanOf is the plan that the limits of account's organization are of, as r
// sees it at the time now. One that no admin has decided on has none, and the system defaults
// count. One that has no plan any more, or whose subscription is of no plan
// here, keeps its data whatever its age: what becomes of it is decided
// elsewhere, or not known. So does one that may have another plan by now. terms
// are those that who subscribes accepts: nobody is closed while they lack
// something, as nobody can subscribe.
func PlanOf(ctx context.Context, r repository.Repository, terms entity.Terms, account int64, now time.Time) (limit.Plan, error) {
	organization, _, err := r.OrganizationOf(ctx, account)
	if err != nil || organization == 0 {
		return limit.Plan{}, err
	}
	row, err := r.GetByOrganization(ctx, organization)
	if errors.Is(err, repository.ErrNotFound) {
		return limit.Plan{}, nil
	}
	if err != nil {
		return limit.Plan{}, err
	}
	s := mapper.SubscriptionToEntity(row)
	if s.Status != entity.StatusFree && !runs(s.Status) {
		closed, err := closes(ctx, r, terms, account, s)
		if err != nil {
			return limit.Plan{}, err
		}
		if closed {
			return limit.Plan{KeepsData: true, Closed: true}, nil
		}
		return limit.Plan{KeepsData: true, SeatsUnknown: seatsUnknown(s, now), Ordered: ordered(s, now)}, nil
	}
	plan, err := r.GetPlan(ctx, s.PlanID)
	if err != nil {
		return limit.Plan{}, err
	}
	seats := s.SeatsToFill()
	if s.Status == entity.StatusFree {
		seats = 0 // Nobody is paid for: it is for everybody there is.
	}
	out := mapper.PlanToLimit(mapper.PlanToEntity(plan), s, seats)
	// Each person has the plan's agents for themselves. Who is alone in the
	// organization has those of every seat they pay for.
	if s.Status != entity.StatusFree {
		people, err := r.CountPeople(ctx, organization)
		if err != nil {
			return limit.Plan{}, err
		}
		if people == 1 {
			out.Times = max(s.Seats, 1)
			out.Agents *= out.Times
		}
	}
	out.KeepsData = out.KeepsData || unsure(s, now)
	out.SeatsUnknown, out.Ordered = seatsUnknown(s, now), ordered(s, now)
	return out, nil
}

// Unsubscribed is whether account's organization has no plan while one can be
// bought for it, as r sees it: none that runs, a payment that Stripe still tries
// included, and none an admin gave it. terms are as PlanOf's, and stripeAccount
// is the account of Stripe's there is now. It is never so of one that Billing
// sells nothing to, as there would be no way out: one no admin has decided on,
// one paid at a price unknown here, or one unpaid in another account (stuck).
func Unsubscribed(ctx context.Context, r repository.Repository, terms entity.Terms, stripeAccount string, account int64) (bool, error) {
	organization, _, err := r.OrganizationOf(ctx, account)
	if err != nil || organization == 0 {
		return false, err
	}
	rows, err := r.ListPlans(ctx)
	if err != nil || !sellingWith(terms, rows) {
		return false, err
	}
	row, err := r.GetByOrganization(ctx, organization)
	if errors.Is(err, repository.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	s := mapper.SubscriptionToEntity(row)
	stuck := s.Status == entity.StatusUnpaid && s.StripeAccount != stripeAccount
	return s.Status != entity.StatusFree && !runs(s.Status) && !s.UnknownPrice && !stuck, nil
}

// IsMember is whether whoever's account this is is in an organization and no
// admin of it, as r sees it.
func IsMember(ctx context.Context, r repository.Repository, account int64) (bool, error) {
	organization, person, err := r.OrganizationOf(ctx, account)
	if err != nil || organization == 0 {
		return false, err
	}
	admins, err := r.ListAdmins(ctx, organization)
	return err == nil && !slices.Contains(admins, person), err
}

func (c *controller) LimitedPlans(ctx context.Context) ([]limit.NamedPlan, error) {
	rows, err := c.Repository.ListPlans(ctx)
	if err != nil {
		return nil, err
	}
	free, err := c.Repository.ListPlanCounts(ctx, mapper.StatusesToModel(entity.StatusFree))
	if err != nil {
		return nil, err
	}
	over := false
	if len(free) == 0 {
		// An admin gives it only to those that were there before.
		undecided, _, err := c.Undecided(ctx)
		if err != nil {
			return nil, err
		}
		over = undecided == 0
	}
	var out []limit.NamedPlan
	for _, row := range rows {
		if p := mapper.PlanToEntity(row); p.State != entity.PlanDeleted && (p.ID != entity.PlanFree || !over) {
			out = append(out, mapper.PlanToNamed(p))
		}
	}
	return out, nil
}
