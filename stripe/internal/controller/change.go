// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"fmt"
	"time"

	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/mapper"
	"github.com/agentrq/agentrq-pro/stripe/internal/service"
	"github.com/agentrq/agentrq/backend/audit"
)

const (
	// AuditChange and AuditTakeBack are the audit lines of a change of a
	// subscription, and of one that is not to come.
	AuditChange   audit.Action = "billing.subscription.change"
	AuditTakeBack audit.Action = "billing.subscription.take_back"

	// stands is how long a quote can be taken.
	stands = 30 * time.Minute
)

// move is a change worked out: what the subscription is and becomes.
type move struct {
	was    entity.Subscription
	bought entity.Bought
	to     service.Change
	period entity.Period
	// atOnce is whether it counts at once, and not from the next payment on.
	atOnce bool
	// turns is whether it goes on by another period than now.
	turns bool
}

// work works out what ch does, or why it cannot be done.
func (c *controller) work(ctx context.Context, who entity.Buyer, ch entity.Change) (m move, _ error) {
	if err := c.admin(ctx, who); err != nil {
		return m, err
	}
	s, b, err := c.changeable(ctx, who.OrganizationID)
	if err != nil {
		return m, err
	}
	rows, err := c.Repository.ListPrices(ctx, priceIDs([]entity.Bought{b}))
	if err != nil {
		return m, err
	}
	prices := mapper.PricesToEntity(rows)
	was, period := entity.Plan{}, prices[s.PriceID].Period
	if was, err = c.plan(ctx, s.PlanID); err != nil {
		return m, err
	}
	people, err := c.Repository.CountPeople(ctx, who.OrganizationID)
	if err != nil {
		return m, err
	}
	if ch.Seats == 0 {
		ch.Seats = s.Seats
	}
	ch.Seats = max(ch.Seats, people)

	// Who stays on a plan goes on at the price they have, on sale or not.
	is, seat, agent := was, s.PriceID, ""
	if stays := ch.PlanID == s.PlanID && ch.Period == period; !stays {
		if is, seat, err = c.offer(ctx, entity.Order{PlanID: ch.PlanID, Period: ch.Period}); err != nil {
			return m, err
		}
	} else {
		for _, item := range b.Items {
			if prices[item.PriceID].Item == entity.ItemAgent {
				agent = item.PriceID
			}
		}
	}
	if err := checkAgents(is, ch); err != nil {
		return m, err
	}
	if ch.ExtraAgents > 0 && agent == "" {
		if is.Price(entity.ItemAgent, ch.Period) == 0 {
			return m, entity.WrongError{Field: "extraAgents", Text: is.Name + " has no extra agents to buy."}
		}
		if agent, err = c.price(ctx, is, entity.ItemAgent, ch.Period); err != nil {
			return m, err
		}
	}
	if seat == s.PriceID && ch.Seats == s.Seats && ch.ExtraAgents == s.ExtraAgents {
		return m, entity.ErrSame
	}
	return move{
		was: s, bought: b, period: ch.Period, turns: ch.Period != period,
		// Nothing was paid in a trial, so nothing is taken from anybody.
		atOnce: s.Status == entity.StatusTrial || !less(was, is, period, ch, s),
		to: service.Change{SubscriptionID: b.ID, Items: mapper.PaidToService(items(b.Items, prices,
			entity.Paid{PriceID: seat, Quantity: ch.Seats}, entity.Paid{PriceID: agent, Quantity: ch.ExtraAgents}))},
	}, nil
}

// changeable is the organization's subscription, as Stripe has it now, if it
// can be changed.
func (c *controller) changeable(ctx context.Context, organizationID int64) (entity.Subscription, entity.Bought, error) {
	s, b, err := c.refresh(ctx, organizationID, nightly)
	switch {
	case errors.Is(err, entity.ErrNotFound):
		err = entity.ErrNoSubscription
	case err != nil:
	case s.UnknownPrice:
		err = entity.ErrNotOurs
	case s.Status == entity.StatusPastDue, s.Status == entity.StatusUnpaid:
		err = entity.ErrPayFirst
	case !runs(s.Status) || b.ID == "":
		err = entity.ErrNoSubscription
	case !s.EndsAt.IsZero():
		err = entity.ErrEnding
	case !s.Next.From.IsZero():
		err = entity.ErrPlanned
	}
	return s, b, err
}

// checkAgents is whether p can be had with as many extra agents as ch asks for.
func checkAgents(p entity.Plan, ch entity.Change) error {
	most := (p.AgentsMost - p.AgentsIncluded) * ch.Seats
	switch {
	case ch.ExtraAgents < 0:
		return entity.WrongError{Field: "extraAgents", Text: "Enter 0 or more."}
	case ch.ExtraAgents > max(most, 0):
		return entity.WrongError{Field: "extraAgents", Text: fmt.Sprintf("At most %d extra agents can be bought.", max(most, 0))}
	}
	return nil
}

// less is whether an organization has less after ch than it paid for: it keeps
// that until the paid period is over. A plan is the smaller one if a person
// costs less with it.
func less(was, is entity.Plan, period entity.Period, ch entity.Change, s entity.Subscription) bool {
	costs := func(p entity.Plan) int64 {
		if amount := p.Price(entity.ItemSeat, ch.Period); amount > 0 {
			return amount
		}
		return p.Price(entity.ItemSeat, period)
	}
	return ch.Seats < s.Seats ||
		period == entity.PeriodYear && ch.Period == entity.PeriodMonth ||
		is.ID != was.ID && costs(is) < costs(was) ||
		is.AgentsIncluded*ch.Seats+ch.ExtraAgents < was.AgentsIncluded*s.Seats+s.ExtraAgents
}

// items are those that a subscription is to have, in the place of what it has:
// one for the people and, if there are any, one for the agents. What has a
// quantity of 0 goes.
func items(has []entity.Paid, prices map[string]entity.Price, seat, agent entity.Paid) (out []entity.Paid) {
	for _, item := range has {
		to := &seat
		if prices[item.PriceID].Item == entity.ItemAgent {
			to = &agent
		}
		if to.ItemID != "" {
			out = append(out, entity.Paid{ItemID: item.ItemID, PriceID: item.PriceID}) // one too many
			continue
		}
		to.ItemID = item.ItemID
	}
	out = append(out, seat)
	if agent.Quantity > 0 || agent.ItemID != "" {
		out = append(out, agent)
	}
	return out
}

// quote is what m costs, reckoned at the time at.
func (c *controller) quote(ctx context.Context, m move, at time.Time) (q entity.Quote, err error) {
	// Stripe reckons in seconds.
	q = entity.Quote{AtOnce: m.atOnce, At: at.Truncate(time.Second), From: m.was.PaidUntil}
	m.to.At = q.At
	// In a trial nothing is due, and Stripe is not asked: it names the first
	// payment then, which this is not.
	if m.atOnce && m.was.Status != entity.StatusTrial {
		if q.Due, err = c.Service.Due(ctx, m.to); err != nil {
			return q, noAnswer(err)
		}
		if m.turns {
			// The new period begins now, and is the longer one.
			q.From = q.At.AddDate(1, 0, 0)
		}
	}
	if q.Recurring, err = c.Service.Recurring(ctx, m.to); err != nil {
		return q, noAnswer(err)
	}
	return q, nil
}

func (c *controller) Quote(ctx context.Context, who entity.Buyer, ch entity.Change) (entity.Quote, error) {
	m, err := c.work(ctx, who, ch)
	if err != nil {
		return entity.Quote{}, err
	}
	return c.quote(ctx, m, c.Now())
}

// Change charges what q says or nothing: Stripe reckons the change again at the
// same moment, and any other answer is asked about again.
func (c *controller) Change(ctx context.Context, who entity.Buyer, ch entity.Change, q entity.Quote) (string, error) {
	if age := c.Now().Sub(q.At); age < -time.Second || age > stands {
		return "", entity.ErrAmount
	}
	m, err := c.work(ctx, who, ch)
	if err != nil {
		return "", err
	}
	is, err := c.quote(ctx, m, q.At)
	if err != nil {
		return "", err
	}
	if is.AtOnce != q.AtOnce || is.Due != q.Due || is.Recurring != q.Recurring {
		return "", entity.ErrAmount
	}
	m.to.At = is.At
	payURL := ""
	if m.atOnce {
		payURL, err = c.Service.ChangeNow(ctx, m.to)
	} else {
		err = c.Service.ChangeLater(ctx, m.to, m.bought.ScheduleID, m.period == entity.PeriodYear)
	}
	if err != nil {
		return "", noAnswer(err)
	}
	audit.SuccessFromContext(ctx, AuditChange).Int64("organization_id", who.OrganizationID).Int16("plan", ch.PlanID).Int64("extra_agents", ch.ExtraAgents).
		Bool("at_once", m.atOnce).Bool("waits_for_payment", payURL != "").Msg("a subscription was changed")
	c.readAgain(ctx, who.OrganizationID)
	return payURL, nil
}

// readAgain reads what was just changed. It is done in Stripe already, so an
// answer that does not come is no failure: the webhook or the night brings it.
func (c *controller) readAgain(ctx context.Context, organizationID int64) {
	if _, err := c.Refresh(ctx, organizationID); err != nil {
		zlog.Warn().Err(err).Int64("organization_id", organizationID).Msg("[stripe] a change was made and could not be read yet")
	}
}

func (c *controller) TakeBack(ctx context.Context, who entity.Buyer) error {
	if err := c.admin(ctx, who); err != nil {
		return err
	}
	_, b, err := c.refresh(ctx, who.OrganizationID, nightly)
	if errors.Is(err, entity.ErrNotFound) {
		return entity.ErrNoSubscription
	}
	if err != nil || b.ScheduleID == "" {
		return err // nothing waits: it is as they want it
	}
	if err := c.Service.TakeBack(ctx, b.ScheduleID); err != nil {
		return noAnswer(err)
	}
	audit.SuccessFromContext(ctx, AuditTakeBack).Int64("organization_id", who.OrganizationID).Msg("a change of a subscription was taken back")
	c.readAgain(ctx, who.OrganizationID)
	return nil
}

func (c *controller) NextPayment(ctx context.Context, who entity.Buyer) (int64, error) {
	b, err := c.Billing(ctx, who)
	if err != nil || !runs(b.Status) || !b.EndsAt.IsZero() || b.StripeAccount != c.Service.Account() {
		return 0, err
	}
	amount, err := c.Service.NextPayment(ctx, b.SubscriptionID)
	if err != nil {
		return 0, noAnswer(err)
	}
	return amount, nil
}
