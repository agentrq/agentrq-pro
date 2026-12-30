// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/mapper"
	"github.com/agentrq/agentrq-pro/stripe/internal/repository"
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

	// held is how long a change has the subscription to itself, also if its
	// server dies, and spare what is left of that when it gives up.
	held, spare = 3 * time.Minute, 30 * time.Second
)

// move is a change worked out: what the subscription is and becomes.
type move struct {
	was entity.Subscription
	// is what it is to have: as entity.Next, without From.
	is     entity.Next
	to     service.Change
	period entity.Period
	// atOnce is whether it counts at once, and not from the next payment on.
	atOnce bool
	// turns is whether it goes on by another period than now.
	turns bool
	// agentAmount is what an extra agent costs with it, and revision is of the
	// plan it is to have.
	agentAmount, revision int64
	// discounted is whether there is a discount on it.
	discounted bool
	// people and invited are who has a seat as it was worked out.
	people, invited int64
	// since is when the period that is paid for now began.
	since time.Time
}

// work works out what ch does, or why it cannot be done. Like admin, it sees to
// it that who has an organization.
func (c *controller) work(ctx context.Context, who *entity.Buyer, ch entity.Change) (m move, _ error) {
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
	// Who has a plan that was deleted keeps it, and can leave it.
	if was, err = c.plan(ctx, s.PlanID); err != nil && !errors.Is(err, entity.ErrNoPlan) {
		return m, err
	}
	people, invited, err := c.places(ctx, who.OrganizationID)
	if err != nil {
		return m, err
	}
	if ch.Seats == 0 {
		ch.Seats = max(s.Seats, people)
	} else if err := checkSeats(ch.Seats, people); err != nil {
		return m, err
	} else if ch.Seats < s.Seats && ch.Seats < people+invited {
		return m, heldError(people, invited)
	}

	// Who stays on a plan goes on at the price they have, on sale or not, also
	// for the first extra agent.
	is, seat, agent, keeps := was.BoughtAt(prices[s.PriceID]), s.PriceID, s.AgentPriceID, s.ExtraAgents
	if stays := ch.PlanID == s.PlanID && ch.Period == period; !stays {
		agent, keeps = "", 0
		if is, seat, err = c.offer(ctx, entity.Order{PlanID: ch.PlanID, Period: ch.Period}); err != nil {
			return m, err
		}
	}
	had, err := c.agents(ctx, was, s.Seats, s.ExtraAgents)
	if err != nil {
		return m, err
	}
	gets, err := c.agents(ctx, is, ch.Seats, ch.ExtraAgents)
	if err != nil {
		return m, err
	}
	if err := checkAgents(is, ch, keeps, gets == endless); err != nil {
		return m, err
	}
	if ch.ExtraAgents > 0 && agent == "" {
		if is.Price(entity.ItemAgent, ch.Period) == 0 {
			return m, entity.WrongError{Field: "extraAgents", Text: is.Name + " has no additional agent connections to buy."}
		}
		if agent, err = c.price(ctx, is, entity.ItemAgent, ch.Period); err != nil {
			return m, err
		}
	}
	if seat == s.PriceID && ch.Seats == s.Seats && ch.ExtraAgents == s.ExtraAgents {
		return m, entity.ErrSame
	}
	agentAmount := is.Price(entity.ItemAgent, ch.Period)
	if gets == endless {
		agentAmount = 0
	}
	return move{
		was: s, period: ch.Period, turns: ch.Period != period, since: b.PaidFrom, agentAmount: agentAmount, revision: is.Revision, people: people, invited: invited, discounted: b.Discounted,
		is: entity.Next{PlanID: is.ID, PriceID: seat, Seats: ch.Seats, ExtraAgents: ch.ExtraAgents},
		// Nothing was paid in a trial, so nothing is taken from anybody.
		atOnce: s.Status == entity.StatusTrial || !less(was, is, prices[s.PriceID], ch, s, had, gets),
		to: service.Change{SubscriptionID: b.ID, From: s.PaidUntil, Items: mapper.PaidToService(items(b.Items, prices,
			entity.Paid{PriceID: seat, Quantity: ch.Seats}, entity.Paid{PriceID: agent, Quantity: ch.ExtraAgents}))},
	}, nil
}

// changeable is the organization's subscription, as Stripe has it now, if it
// can be changed.
func (c *controller) changeable(ctx context.Context, organizationID int64) (entity.Subscription, entity.Bought, error) {
	s, b, err := c.refresh(ctx, organizationID, checkout{})
	switch {
	case errors.Is(err, entity.ErrNotFound):
		err = entity.ErrNoSubscription
	case err != nil:
	case s.UnknownPrice:
		err = entity.ErrNotOurs
	case s.Status == entity.StatusPastDue, s.Status == entity.StatusUnpaid, !s.PendingUntil.IsZero():
		err = entity.ErrPayFirst
	case !runs(s.Status) || b.ID == "":
		err = entity.ErrNoSubscription
	case !s.EndsAt.IsZero():
		err = entity.ErrEnding
	case !s.Next.From.IsZero():
		err = entity.ErrPlanned
	case b.ScheduleID == "":
	case !b.Ours:
		err = entity.ErrNotOurs
	case !c.leftOver(b):
		err = entity.ErrBusy
	default:
		// One with nothing to come stays for a period after a change for less,
		// and after one that broke off. Its dates are not those of what is
		// bought next.
		if err = c.Service.TakeBack(ctx, b.ScheduleID); err != nil {
			err = noAnswer(err)
		}
	}
	return s, b, err
}

// leftOver is whether b has a schedule of ours that does nothing any more. One
// that was made just now is about to be filled in by the change it is for.
func (c *controller) leftOver(b entity.Bought) bool {
	return b.Ours && b.NextFrom.IsZero() && c.Now().Sub(b.ScheduleMade) > soon
}

// endless is as many agents as they want.
const endless = math.MaxInt64

// agents is how many p allows for people, with extra ones on top. A plan that
// says no number has the system default, which is the organization's, however
// many people it has.
func (c *controller) agents(ctx context.Context, p entity.Plan, people, extra int64) (int64, error) {
	if p.AgentsIncluded > 0 {
		return p.AgentsIncluded*people + extra, nil
	}
	values, err := c.Allowed(ctx, p.ID)
	if err != nil {
		return 0, err
	}
	if n, limited := values[limit.Agents]; limited && n >= 0 {
		return n + extra, nil
	}
	return endless, nil
}

// checkSeats is whether an organization with people in it can have seats.
func checkSeats(seats, people int64) error {
	switch most := max(entity.SeatsMost, people); {
	case seats < people:
		return entity.WrongError{Field: "seats", Text: fmt.Sprintf("Your organization has %d people by now, and each of them needs a seat.", people)}
	case seats > most:
		return entity.WrongError{Field: "seats", Text: fmt.Sprintf("At most %d seats can be bought.", most)}
	}
	return nil
}

// heldError refuses to give back seats that invitations hold: those who are
// invited could not join any more.
func heldError(people, invited int64) error {
	hold := "1 open invitation holds a seat"
	if invited > 1 {
		hold = fmt.Sprintf("%d open invitations hold a seat each", invited)
	}
	return entity.WrongError{Field: "seats", Text: fmt.Sprintf("%s, so you need %d seats. Take invitations back under Organization to have fewer.", hold, people+invited)}
}

// checkAgents is whether p can be had with as many extra agents as ch asks for.
// Who has more than p sells by now, keeps, may keep them or give some up. None
// are sold with one that has noLimit.
func checkAgents(p entity.Plan, ch entity.Change, keeps int64, noLimit bool) error {
	most := max((p.AgentsMost-p.AgentsIncluded)*ch.Seats, keeps, 0)
	if noLimit {
		most = keeps
	}
	switch {
	case ch.ExtraAgents < 0:
		return entity.WrongError{Field: "extraAgents", Text: "Enter 0 or more."}
	case ch.ExtraAgents > most && noLimit:
		return entity.WrongError{Field: "extraAgents", Text: p.Name + " has no limit of agent connections, so there are no additional ones to buy."}
	case ch.ExtraAgents > most:
		return entity.WrongError{Field: "extraAgents", Text: fmt.Sprintf("At most %d additional agent connections can be bought.", most)}
	}
	return nil
}

// less is whether an organization, which pays the price paid for a person, has
// less after ch than it paid for: it keeps that until the paid period is over.
// had and gets are the agents that it is allowed before and after.
func less(was, is entity.Plan, paid entity.Price, ch entity.Change, s entity.Subscription, had, gets int64) bool {
	return ch.Seats < s.Seats ||
		paid.Period == entity.PeriodYear && ch.Period == entity.PeriodMonth ||
		is.ID != was.ID && smaller(was, is, paid) ||
		gets < had ||
		// Paid for all the same, though they allow nothing more.
		is.ID == was.ID && had == endless && ch.ExtraAgents < s.ExtraAgents
}

// smaller is whether the plan is costs less for a person than what was is paid
// at. Two prices of one period are compared, and what they pay goes before what
// the plan costs others now.
func smaller(was, is entity.Plan, paid entity.Price) bool {
	if costs := is.Price(entity.ItemSeat, paid.Period); costs > 0 {
		return costs < paid.Amount
	}
	// Paid by the month, and only sold by the year.
	yearly := was.SeatYear
	if yearly == 0 {
		yearly = 12 * paid.Amount
	}
	return is.SeatYear < yearly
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
		to.ItemID, to.WasPriceID = item.ItemID, item.PriceID
	}
	out = append(out, seat)
	if agent.Quantity > 0 || agent.ItemID != "" {
		out = append(out, agent)
	}
	return out
}

// quote is what m costs, reckoned at the time at.
func (c *controller) quote(ctx context.Context, m move, at time.Time) (entity.Quote, error) {
	// Stripe reckons in seconds.
	q := entity.Quote{AtOnce: m.atOnce, At: at.Truncate(time.Second), From: m.was.PaidUntil, Seats: m.is.Seats, People: m.people, Invited: m.invited, AgentAmount: m.agentAmount, Revision: m.revision, Discounted: m.discounted}
	m.to.At = q.At
	// In a trial nothing is due, and Stripe is not asked: it names the first
	// payment then, which this is not.
	if m.atOnce && m.was.Status != entity.StatusTrial {
		due, err := c.Service.Due(ctx, m.to)
		if err != nil {
			return q, noAnswer(err)
		}
		q.Due = mapper.AmountToEntity(due)
		if m.turns {
			// The new period begins now, and is the longer one.
			q.From = q.At.AddDate(1, 0, 0)
		}
	}
	recurring, err := c.Service.Recurring(ctx, m.to)
	if err != nil {
		return q, noAnswer(err)
	}
	q.Recurring = mapper.AmountToEntity(recurring)
	return q, nil
}

func (c *controller) Quote(ctx context.Context, who entity.Buyer, ch entity.Change) (entity.Quote, error) {
	m, err := c.work(ctx, &who, ch)
	if err != nil {
		return entity.Quote{}, err
	}
	return c.quote(ctx, m, c.Now())
}

// alone runs steps while nobody else changes the organization's subscription,
// on any server: each change sends all that it is to have, by its own reading.
// After ErrUnclear the hold runs out by itself, as Stripe may still be at work.
// So it does when steps say that what they did is unread: until a reading after
// it, what is stored counts as not known for sure.
func (c *controller) alone(ctx context.Context, organizationID int64, steps func(context.Context) (unread bool, _ error)) (err error) {
	hold, is, err := c.Repository.HoldChange(ctx, organizationID, c.Now, held)
	if err != nil {
		return err
	}
	if !is {
		if _, err := c.Repository.GetByOrganization(ctx, organizationID); errors.Is(err, repository.ErrNotFound) {
			return entity.ErrNoSubscription
		}
		return entity.ErrChanging
	}
	unread := false
	defer func() {
		if unread || errors.Is(err, entity.ErrUnclear) {
			return
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), patience)
		defer cancel()
		if err := c.Repository.EndHold(ctx, organizationID, hold); err != nil {
			zlog.Warn().Err(err).Int64("organization_id", organizationID).Msg("[stripe] a subscription stays held for a few minutes: it cannot be changed until then")
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, held-spare)
	defer cancel()
	unread, err = steps(ctx)
	return err
}

// Change charges what q says or nothing: Stripe reckons the change again at the
// same moment, and any other answer is asked about again.
func (c *controller) Change(ctx context.Context, who entity.Buyer, ch entity.Change, q entity.Quote) (payURL string, _ error) {
	if age := c.Now().Sub(q.At); age < -time.Second || age > stands {
		return "", entity.ErrAmount
	}
	if err := c.admin(ctx, &who); err != nil {
		return "", err
	}
	err := c.alone(ctx, who.OrganizationID, func(ctx context.Context) (unread bool, err error) {
		payURL, unread, err = c.change(ctx, who, ch, q)
		return unread, err
	})
	return payURL, err
}

// change is Change, and whether what it did is not read yet.
func (c *controller) change(ctx context.Context, who entity.Buyer, ch entity.Change, q entity.Quote) (payURL string, notRead bool, _ error) {
	m, err := c.work(ctx, &who, ch)
	if err != nil {
		return "", false, err
	}
	if q.At.Before(m.since) {
		// Paid anew since: Stripe reckons nothing at a time before that.
		return "", false, entity.ErrAmount
	}
	is, err := c.quote(ctx, m, q.At)
	if err != nil {
		return "", false, err
	}
	if is.AtOnce != q.AtOnce || is.Due != q.Due || is.Recurring != q.Recurring || is.Seats != q.Seats || is.AgentAmount != q.AgentAmount || !is.From.Equal(q.From) || is.Revision != q.Revision {
		return "", false, entity.ErrAmount
	}
	// Nobody is charged for an account that was deleted meanwhile.
	if err := c.admin(ctx, &who); err != nil {
		return "", false, err
	}
	m.to.At = is.At
	if m.atOnce {
		payURL, err = c.Service.ChangeNow(ctx, m.to)
	} else {
		err = c.Service.ChangeLater(ctx, m.to, m.period == entity.PeriodYear)
	}
	now, unread := c.Refresh(ctx, who.OrganizationID)
	if err != nil {
		if err = m.why(err, now, unread); err != nil {
			return "", false, err
		}
	} else if unread != nil {
		// It is done in Stripe: the webhook brings it, or the reading once the
		// hold is over.
		zlog.Warn().Err(unread).Int64("organization_id", who.OrganizationID).Msg("[stripe] a change was made and could not be read yet")
	}
	audit.SuccessFromContext(ctx, AuditChange).Int64("organization_id", who.OrganizationID).Int16("plan", ch.PlanID).Int64("seats", m.is.Seats).Int64("extra_agents", ch.ExtraAgents).
		Bool("at_once", m.atOnce).Bool("waits_for_payment", payURL != "").Msg("a subscription was changed")
	return payURL, unread != nil, nil
}

// why is what the person is told of Stripe's err for m, after a reading that
// says now, or unread; nil if m was made and only the answer was lost. That
// nothing was charged is said for a clear refusal alone.
func (m move) why(err error, now entity.Subscription, unread error) error {
	switch {
	case errors.Is(err, service.ErrMoved):
		return entity.ErrAmount
	case errors.Is(err, service.ErrEnds):
		return entity.ErrEnding
	}
	unsure, refused := errors.Is(err, service.ErrUnsure), errors.Is(err, service.ErrNoAnswer) && !errors.Is(err, service.ErrAway)
	err = noAnswer(err)
	switch {
	case unread != nil:
		return fmt.Errorf("%w: %w", entity.ErrUnclear, err)
	case !now.PendingUntil.IsZero():
		return entity.ErrPayFirst
	case m.made(now):
		return nil
	case unsure:
		return fmt.Errorf("%w: %w", entity.ErrUnclear, err)
	case !now.EndsAt.IsZero():
		return entity.ErrEnding // cancelled since it was read
	case refused:
		return fmt.Errorf("%w: %w", entity.ErrNotTaken, err)
	}
	return err
}

// made is whether s shows that m was made.
func (m move) made(s entity.Subscription) bool {
	is := has(s)
	if !m.atOnce {
		is = s.Next
		is.From = time.Time{}
	}
	return is == m.is
}

// has is what s is now, as Next has it.
func has(s entity.Subscription) entity.Next {
	return entity.Next{PlanID: s.PlanID, PriceID: s.PriceID, Seats: s.Seats, ExtraAgents: s.ExtraAgents}
}

// TakeBack takes back the change that was shown, and no other: an older page may
// show one that is not the one that waits by now.
func (c *controller) TakeBack(ctx context.Context, who entity.Buyer, shown entity.Waiting) error {
	if err := c.admin(ctx, &who); err != nil {
		return err
	}
	return c.alone(ctx, who.OrganizationID, func(ctx context.Context) (bool, error) { return c.takeBack(ctx, who, shown) })
}

// takeBack is TakeBack, and whether what it did is not read yet.
func (c *controller) takeBack(ctx context.Context, who entity.Buyer, shown entity.Waiting) (notRead bool, _ error) {
	s, b, err := c.refresh(ctx, who.OrganizationID, checkout{})
	switch {
	case err != nil:
		return false, err
	case !s.PendingUntil.IsZero():
	case s.Next.From.IsZero():
		// Never told as taken back: it may have been made meanwhile.
		return false, entity.ErrNothingWaits
	case !b.Ours:
		return false, entity.ErrNotOurs
	}
	if err := waits(s, shown); err != nil {
		return false, err
	}
	if s.PendingUntil.IsZero() {
		err = c.Service.TakeBack(ctx, b.ScheduleID)
	} else {
		err = c.Service.Drop(ctx, b.InvoiceID)
	}
	now, unread := c.Refresh(ctx, who.OrganizationID)
	if err != nil {
		unsure := errors.Is(err, service.ErrUnsure)
		err = noAnswer(err)
		switch waits := !now.PendingUntil.IsZero() || !now.Next.From.IsZero(); {
		case unread != nil, waits && unsure:
			return false, fmt.Errorf("%w: %w", entity.ErrUnclear, err)
		case waits:
			return false, err
		case has(now) != has(s):
			return false, entity.ErrNothingWaits // it was made instead
		}
		// It was taken back, and only the answer was lost.
	} else if unread != nil {
		zlog.Warn().Err(unread).Int64("organization_id", who.OrganizationID).Msg("[stripe] a change was taken back and could not be read yet")
	}
	audit.SuccessFromContext(ctx, AuditTakeBack).Int64("organization_id", who.OrganizationID).Msg("a change of a subscription was taken back")
	return unread != nil, nil
}

// waits refuses a change that was shown and is not the one that s waits for.
func waits(s entity.Subscription, shown entity.Waiting) error {
	is := entity.Waiting{PendingUntil: s.PendingUntil}
	if is.PendingUntil.IsZero() {
		is.Next = s.Next
		is.Next.PlanID = entity.PlanNone
	}
	if !is.PendingUntil.Equal(shown.PendingUntil) || !is.Next.From.Equal(shown.Next.From) {
		return entity.ErrNotShown
	}
	// Two times that are equal can still be told apart by their zones.
	shown.PendingUntil, shown.Next.From = is.PendingUntil, is.Next.From
	if is != shown {
		return entity.ErrNotShown
	}
	return nil
}

func (c *controller) NextPayment(ctx context.Context, who entity.Buyer) (entity.Payment, error) {
	b, err := c.Billing(ctx, who)
	if err != nil || !runs(b.Status) || !b.PaysAgain() || b.StripeAccount != c.Service.Account() {
		return entity.Payment{}, err
	}
	amount, err := c.Service.NextPayment(ctx, b.SubscriptionID)
	if err != nil {
		return entity.Payment{}, noAnswer(err)
	}
	out := entity.Payment{Amount: mapper.AmountToEntity(amount)}
	subs, err := c.Service.Subscriptions(ctx, b.CustomerID)
	if err != nil {
		zlog.Warn().Err(err).Int64("organization_id", who.OrganizationID).Msg("[stripe] the currency of the next payment, and whether the last one has arrived, could not be read")
	}
	for _, s := range mapper.BoughtToEntity(subs) {
		if s.ID == b.SubscriptionID {
			out.Currency, out.OnItsWay, out.Discounted = s.Currency, s.OnItsWay, s.Discounted
		}
	}
	return out, nil
}
