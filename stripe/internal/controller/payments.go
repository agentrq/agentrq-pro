// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"slices"
	"time"

	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/mapper"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq-pro/stripe/internal/service"
)

// notice is an email that Stripe does not send by itself, which goes once.
type notice struct {
	kind entity.NoticeKind
	// ahead is how long before the payment it is due; 0 for one that is due at
	// once.
	ahead time.Duration
	says  email
	// counts is whether s is still one that it is about, and about the time it
	// names.
	counts func(s entity.Subscription) bool
	about  func(s entity.Subscription) time.Time
}

func paidUntil(s entity.Subscription) time.Time { return s.PaidUntil }

// notices are all of them. Stripe, as the seller, sends one when a trial begins,
// one 15 days before a yearly renewal, and one before the end of a trial of more
// than 7 days: https://docs.stripe.com/payments/managed-payments/how-it-works
// Ours before the end of a trial stays: Stripe does not send that one for whoever
// is not its seller, and it does not say all that the law below asks for.
var notices = []notice{
	{entity.NoticeBegun, 0, begun, func(s entity.Subscription) bool { return runs(s.Status) }, func(s entity.Subscription) time.Time { return s.BeganAt }},
	{entity.NoticeTrialEnds, entity.RemindsFirst * day, trialEnds, func(s entity.Subscription) bool { return s.Status == entity.StatusTrial && s.PaysAgain() }, paidUntil},
	{entity.NoticeRenews, entity.RemindsRenewal * day, renews, func(s entity.Subscription) bool { return s.Status == entity.StatusActive && s.PaysAgain() }, paidUntil},
	{entity.NoticeCanceled, 0, cancelled, func(s entity.Subscription) bool { return runs(s.Status) && !s.EndsAt.IsZero() }, func(s entity.Subscription) time.Time { return s.EndsAt }},
	{entity.NoticeReminds, entity.RemindsByLaw * day, reminds, func(s entity.Subscription) bool {
		return (s.Status == entity.StatusActive || s.Status == entity.StatusTrial) && s.PaysAgain()
	}, paidUntil},
	{entity.NoticeCoolingOff, 0, canTakeBack, func(s entity.Subscription) bool { return runs(s.Status) && !s.RenewedAt.IsZero() }, func(s entity.Subscription) time.Time { return s.RenewedAt }},
}

// What the law of the United Kingdom has a seller tell a consumer there: Digital
// Markets, Competition and Consumers Act 2024, sections 256, 258, 259 and 266, and
// Schedule 23, Part 3. Nobody knows who is a consumer and who a company, so
// everybody there is told. Section 275(3) leaves out every contract from before
// contractsFrom: nobody can take money back then, but they are reminded too, as
// the page to subscribe on says it to everybody.
var contractsFrom = time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC)

const (
	// unitedKingdom is Stripe's name for it.
	unitedKingdom = "GB"
	// coolingOff is for how many days they can cancel with money back after the
	// first payment that follows a trial, and after each for another year. They
	// are to be told in an email of its own, on that day or as soon as it can be
	// done. If not, they have 14 days from when they are told, and 12 months
	// longer if they never are: S.I. 2026/1275, regulation 6.
	coolingOff = 14
	// reminded is for how long nobody is reminded again, nor for the first time
	// after they subscribed: of what is paid by the month, the last payment within
	// six months.
	reminded = 170 * day
)

// british are the notices that only that law asks for. The one that a subscription
// has begun has all that they agreed to, for them to keep: section 256.
var british = []entity.NoticeKind{entity.NoticeCoolingOff, entity.NoticeReminds, entity.NoticeBegun}

// seeToPayments tells the admins of what is about to be paid, and that their
// subscription was cancelled.
func (c *controller) seeToPayments(ctx context.Context) error {
	if !c.MailOn() {
		return nil
	}
	for _, n := range notices {
		due := func(ctx context.Context, now time.Time, most int) ([]model.Subscription, error) {
			since := now.Add(-reminded)
			if n.kind == entity.NoticeCoolingOff || n.kind == entity.NoticeBegun {
				since = now.AddDate(-1, 0, -coolingOff) // Nobody can take back what is older.
			}
			return c.Repository.ListNoticesDue(ctx, model.NoticesDue{Kind: mapper.NoticeKindToModel(n.kind), StripeAccount: c.Service.Account(), Now: now, Until: now.Add(n.ahead), Since: since, Most: most, Law: (entity.RemindsFirst + entity.RemindsApart) * day, Apart: entity.RemindsApart * day})
		}
		err := c.seeToDue(ctx, due, func(row model.Subscription, claimed time.Time, r *round) error {
			s := mapper.SubscriptionToEntity(row)
			if now := c.Now(); n.kind == entity.NoticeBegun && now.Before(s.BeganAt.Add(later)) {
				claimed = now.Add(soon) // They wait for it, and Stripe may not have its page yet.
			}
			claim := mapper.NoticeToModel(s.OrganizationID, n.kind, n.about(s), claimed)
			mine, err := c.Repository.ClaimNotice(ctx, claim, c.Now())
			if err != nil || !mine {
				return err
			}
			err = c.tellOfPayment(ctx, n, claim, r)
			if r.away > 1 {
				return err // the others wait too
			}
			if err != nil {
				zlog.Warn().Err(err).Int64("organization_id", s.OrganizationID).Msg("[stripe] an organization could not be told of its next payment or its end; it is tried again in an hour")
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// tellOfPayment sends n, which this server claimed, unless Stripe says that it
// is not so any more.
func (c *controller) tellOfPayment(ctx context.Context, n notice, claim model.Notice, r *round) error {
	if r.silent() {
		return errSilent
	}
	s, b, err := c.readCanceled(ctx, claim.OrganizationID, r)
	if err != nil {
		return err
	}
	if s.UnknownPrice || !n.counts(s) || !n.about(s).Equal(claim.About) {
		return nil // another notice is due, or none
	}
	l := letter{EndsAt: claim.About, Currency: b.Currency, Trial: s.Status == entity.StatusTrial, Waits: !s.Next.From.IsZero(), Foreign: b.ScheduleID != "" && !b.Ours}
	if n.kind != entity.NoticeCanceled {
		var from time.Time
		if s.Status != entity.StatusTrial {
			from = b.PaidFrom
		}
		who, err := c.Service.Payer(ctx, s.SubscriptionID, from)
		if errors.Is(err, service.ErrRefused) {
			zlog.Warn().Err(err).Int64("organization_id", s.OrganizationID).Msg("[stripe] the key may not read payment methods, so where this buyer lives now is not known; their last invoice counts, and without one they are told what the law of the United Kingdom asks for")
		} else if err != nil {
			return noAnswer(err)
		}
		payer := mapper.PayerToEntity(who)
		// Whoever lives nobody knows where may live there, and so may whoever moved.
		l.British = len(payer.Countries) == 0 || slices.Contains(payer.Countries, unitedKingdom)
		right := n.kind == entity.NoticeCoolingOff || n.kind == entity.NoticeBegun
		if !l.British && slices.Contains(british, n.kind) || right && s.BeganAt.Before(contractsFrom) {
			// Nothing asks for it there, and nobody asks again.
			return c.skipped(ctx, claim)
		}
		l.Before, l.BeforeTaxed, l.PaidAt, l.Support, l.Managed = payer.Paid, payer.Taxed, payer.PaidAt, c.Support, b.Managed
	}
	switch {
	case n.kind == entity.NoticeCanceled, !s.PaysAgain():
	case n.kind == entity.NoticeCoolingOff:
	default:
		amount, err := c.Service.NextPayment(ctx, s.SubscriptionID)
		if err != nil {
			return noAnswer(err)
		}
		price := s.PriceID
		// One that was set up in Stripe can come at a later payment.
		if l.Changes = l.Waits && !s.Next.From.After(s.PaidUntil); l.Changes {
			price = s.Next.PriceID
		}
		rows, err := c.Repository.ListPrices(ctx, []string{s.PriceID, price})
		if err != nil {
			return err
		}
		prices := mapper.PricesToEntity(rows)
		l.Amount, l.Period = mapper.AmountToEntity(amount), prices[price].Period
		if n.kind == entity.NoticeRenews && l.Period != entity.PeriodYear && prices[s.PriceID].Period != entity.PeriodYear {
			return nil // a change to the year was planned, and is not any more
		}
		if !s.EndsAt.IsZero() && !s.EndsAt.After(l.Amount.Until) {
			l.Last = s.EndsAt
		}
	}
	if n.kind == entity.NoticeCoolingOff || n.kind == entity.NoticeBegun {
		l = takesBack(l, c.Now())
	}
	if n.kind == entity.NoticeBegun {
		page, err := c.Service.CheckoutOf(ctx, s.SubscriptionID)
		if err != nil {
			return noAnswer(err)
		}
		row, found, err := c.Repository.GetConsent(ctx, s.OrganizationID, page.CheckoutID)
		if err != nil {
			return err
		}
		if !found {
			// The proof is there before the page can be opened: without any, or on
			// a page that is not ours, somebody made it in Stripe itself.
			if any, err := c.Repository.HasConsent(ctx, s.OrganizationID); err != nil {
				return err
			} else if !any || page.CheckoutID != "" {
				return c.skipped(ctx, claim)
			}
		}
		if !found || !page.Done {
			return c.stillOpen(ctx, claim)
		}
		l.Consent, l.PaysAt = mapper.ConsentToEntity(row), s.PaidUntil
		if !s.PaysAgain() {
			l.EndsOn = s.EndsAt
		}
	}
	switch err := c.tell(ctx, s.OrganizationID, l, n.says, r); {
	case errors.Is(err, entity.ErrNoAddress) && n.kind == entity.NoticeBegun:
		return c.stillOpen(ctx, claim) // They may have one later, and this is for them to keep.
	case errors.Is(err, entity.ErrNoAddress):
		return c.skipped(ctx, claim)
	case err != nil:
		return err
	}
	now := c.Now()
	claim.SentAt = &now
	return c.saveNotice(ctx, claim)
}

// skipped keeps that nobody is to be told of claim, now or later.
func (c *controller) skipped(ctx context.Context, claim model.Notice) error {
	now := c.Now()
	claim.SkippedAt = &now
	return c.saveNotice(ctx, claim)
}

// stillOpen keeps that nobody could be told of claim yet. It is looked at again
// when the claim is over, and once a day after the first day.
func (c *controller) stillOpen(ctx context.Context, claim model.Notice) error {
	now := c.Now()
	if now.Before(claim.About.Add(day)) {
		return nil
	}
	claim.ClaimedUntil = now.Add(day).Unix()
	return c.saveNotice(ctx, claim)
}

// saveNotice keeps what became of claim, also by a server that stops: it would
// be told again.
func (c *controller) saveNotice(ctx context.Context, claim model.Notice) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), saveTime)
	defer cancel()
	return c.Repository.SaveNotice(ctx, claim)
}
