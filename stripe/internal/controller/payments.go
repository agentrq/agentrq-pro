// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"time"

	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/mapper"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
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

// notices are all of them. Stripe, as the seller, sends one when a trial begins
// and 15 days before a yearly renewal, and none before the end of a trial of
// ours: https://docs.stripe.com/payments/managed-payments/how-it-works
var notices = []notice{
	{entity.NoticeTrialEnds, 3 * day, trialEnds, func(s entity.Subscription) bool { return s.Status == entity.StatusTrial && s.PaysAgain() }, paidUntil},
	{entity.NoticeRenews, 35 * day, renews, func(s entity.Subscription) bool { return s.Status == entity.StatusActive && s.PaysAgain() }, paidUntil},
	{entity.NoticeCanceled, 0, cancelled, func(s entity.Subscription) bool { return runs(s.Status) && !s.EndsAt.IsZero() }, func(s entity.Subscription) time.Time { return s.EndsAt }},
}

// seeToPayments tells the admins of what is about to be paid, and that their
// subscription was cancelled.
func (c *controller) seeToPayments(ctx context.Context) error {
	if !c.MailOn() {
		return nil
	}
	for _, n := range notices {
		due := func(ctx context.Context, now time.Time, most int) ([]model.Subscription, error) {
			return c.Repository.ListNoticesDue(ctx, model.NoticesDue{Kind: mapper.NoticeKindToModel(n.kind), StripeAccount: c.Service.Account(), Now: now, Until: now.Add(n.ahead), Most: most})
		}
		err := c.seeToDue(ctx, due, func(row model.Subscription, claimed time.Time, r *round) error {
			s := mapper.SubscriptionToEntity(row)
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
	l := letter{EndsAt: claim.About, Waits: !s.Next.From.IsZero(), Foreign: b.ScheduleID != "" && !b.Ours}
	if n.kind != entity.NoticeCanceled {
		amount, err := c.Service.NextPayment(ctx, s.SubscriptionID)
		if err != nil {
			return noAnswer(err)
		}
		price := s.PriceID
		// One that was set up in Stripe can come at a later payment.
		if l.Changes = l.Waits && !s.Next.From.After(claim.About); l.Changes {
			price = s.Next.PriceID
		}
		prices, err := c.Repository.ListPrices(ctx, []string{price})
		if err != nil {
			return err
		}
		l.Amount, l.Period = mapper.AmountToEntity(amount), mapper.PricesToEntity(prices)[price].Period
	}
	// Whoever has no address cannot be told, now or later.
	if err := c.tell(ctx, s.OrganizationID, l, n.says, r); err != nil && !errors.Is(err, entity.ErrNoAddress) {
		return err
	}
	// Kept also by a server that stops: it would be told again.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), saveTime)
	defer cancel()
	now := c.Now()
	claim.SentAt = &now
	return c.Repository.SaveNoticeSent(ctx, claim)
}
