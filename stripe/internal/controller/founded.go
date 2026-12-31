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

	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/mapper"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq-pro/stripe/internal/service"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/audit"
)

const (
	// AuditCancel is the audit line of a subscription that is to end once the
	// time paid for is over.
	AuditCancel audit.Action = "billing.subscription.cancel"
	// ActionCancelFounded counts those that were cancelled where somebody was
	// about to delete the organization or their account.
	ActionCancelFounded = "cancel_not_delete"
)

func (c *controller) Founded(ctx context.Context, who entity.Buyer) ([]entity.Founded, error) {
	rows, err := c.Repository.ListFounded(ctx, who.UserID)
	if err != nil {
		return nil, err
	}
	out, called := make([]entity.Founded, 0, len(rows)), map[int64]*string{}
	for _, row := range rows {
		s := mapper.SubscriptionToEntity(row)
		f, has := c.standing(s)
		if !has {
			continue
		}
		t, err := c.terms(ctx, c.Repository, s)
		if err != nil {
			return nil, err
		}
		// As billing has it: with nothing on sale nobody could keep it by
		// choosing a plan, and without email nobody is told.
		if t.deletes && t.selling && c.MailOn() {
			f.DataDays = int(keeps / day)
		}
		if f.Name, err = c.Repository.OrganizationName(ctx, s.OrganizationID); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	for i := range out {
		called[out[i].OrganizationID] = &out[i].Name
	}
	return out, c.call(ctx, called)
}

// standing is how s stands, and false for one that nothing is lost with.
func (c *controller) standing(s entity.Subscription) (entity.Founded, bool) {
	f := entity.Founded{OrganizationID: s.OrganizationID}
	lasts := s.UnknownPrice || runs(s.Status) || s.Status == entity.StatusUnpaid
	switch {
	case lasts && s.CustomerID != "" && s.StripeAccount != c.Service.Account():
		f.Standing = entity.StandingElsewhere
	case s.UnknownPrice, runs(s.Status) && !c.readable(s):
		f.Standing = entity.StandingByHand
	case s.Status == entity.StatusPastDue, s.Status == entity.StatusUnpaid:
		f.Standing = entity.StandingLate
	case !runs(s.Status):
		return f, false
	default:
		f.Standing, f.Until, f.Trial = entity.StandingRuns, s.PaidUntil, s.Status == entity.StatusTrial
		f.Waits = !s.Next.From.IsZero() || !s.PendingUntil.IsZero()
		// One that is to end only after another payment can still be cancelled
		// for the time that is paid.
		if !s.PaysAgain() {
			f.Standing, f.Until = entity.StandingCanceled, s.EndsAt
		}
	}
	return f, true
}

func (c *controller) CancelFounded(ctx context.Context, who entity.Buyer, organizationID int64, shown time.Time) (until time.Time, _ error) {
	// The account worked on may be of another organization, so who may is asked
	// about this one.
	rows, err := c.Repository.ListFounded(ctx, who.UserID)
	if err != nil {
		return until, err
	}
	if !slices.ContainsFunc(rows, func(s model.Subscription) bool { return s.OrganizationID == organizationID }) {
		return until, entity.ErrNotFounded
	}
	err = c.alone(ctx, organizationID, func(ctx context.Context) (unread bool, err error) {
		until, unread, err = c.cancelAtEnd(ctx, who, organizationID, shown)
		return unread, err
	})
	return until, err
}

// cancelAtEnd is CancelFounded, and whether what it did is not read yet.
func (c *controller) cancelAtEnd(ctx context.Context, who entity.Buyer, organizationID int64, shown time.Time) (until time.Time, notRead bool, _ error) {
	s, b, err := c.cancellable(ctx, organizationID, shown)
	if err != nil {
		return until, false, err
	}
	waited := waiting(s)
	if s.PaysAgain() && (waited || b.ScheduleID != "") {
		if s, b, err = c.clear(ctx, s, b, shown); err != nil {
			return until, false, err
		}
	}
	if !s.PaysAgain() {
		return s.EndsAt, false, nil // cancelled already: a second press does nothing
	}
	err = c.Service.CancelAtEnd(ctx, b.ID)
	now, unread := c.Refresh(ctx, organizationID)
	if err == nil && unread == nil && now.PaysAgain() {
		err = fmt.Errorf("%w: a subscription that goes on after it was cancelled", service.ErrNoAnswer)
	}
	if err != nil && (unread != nil || now.PaysAgain()) {
		unsure := errors.Is(err, service.ErrUnsure)
		switch err = noAnswer(err); {
		case unread != nil, unsure:
			err = fmt.Errorf("%w: %w: %w", entity.ErrCancelUnclear, entity.ErrUnclear, err)
		case waited:
			err = fmt.Errorf("%w: %w", entity.ErrOnlyTakenBack, err)
		}
		return until, false, err
	}
	// Else it was cancelled, and at most the answer was lost.
	if until = now.EndsAt; unread != nil {
		until = s.PaidUntil
		zlog.Warn().Err(unread).Int64("organization_id", organizationID).Msg("[stripe] a subscription was cancelled and could not be read yet")
	}
	c.Count(ctx, addon.Count{Action: ActionCancelFounded, UserID: who.UserID, Actor: "human"})
	audit.SuccessFromContext(ctx, AuditCancel).Int64("organization_id", organizationID).Time("ends_at", until).Msg("a subscription was cancelled for when the time paid for is over")
	return until, unread != nil, nil
}

// clear takes back what waits for s, or drops what a change left behind, and is
// what cancellable says after it. Stripe cancels nothing beside it, and it would
// only count once the subscription is over: nobody loses anything.
func (c *controller) clear(ctx context.Context, s entity.Subscription, b entity.Bought, shown time.Time) (entity.Subscription, entity.Bought, error) {
	waited := waiting(s)
	var failed error
	if b.ScheduleID != "" {
		failed = c.Service.TakeBack(ctx, b.ScheduleID)
	} else {
		failed = c.Service.Drop(ctx, b.InvoiceID)
	}
	now, is, err := c.cancellable(ctx, s.OrganizationID, shown)
	stays := err == nil && now.PaysAgain() && (waiting(now) || is.ScheduleID != "")
	if err != nil && !errors.Is(err, entity.ErrNoAnswer) && !errors.Is(err, entity.ErrBusy) {
		return now, is, err // such as a change that was paid for meanwhile
	}
	if err == nil && !stays {
		if waited {
			audit.SuccessFromContext(ctx, AuditTakeBack).Int64("organization_id", s.OrganizationID).Msg("a change of a subscription was taken back, as the subscription is cancelled")
		}
		return now, is, nil
	}
	unsure := errors.Is(failed, service.ErrUnsure)
	err = noAnswer(cmp.Or(failed, err, error(service.ErrNoAnswer)))
	if unsure {
		err = fmt.Errorf("%w: %w", entity.ErrUnclear, err) // It may still be at work: nobody else begins.
	}
	if waited || unsure {
		err = fmt.Errorf("%w: %w", entity.ErrOnlyTakenBack, err)
	}
	return now, is, err
}

// waiting is whether a change waits, for its date or its payment.
func waiting(s entity.Subscription) bool {
	return !s.Next.From.IsZero() || !s.PendingUntil.IsZero()
}

// cancellable is the organization's subscription, as Stripe has it now, if it
// can be cancelled for shown, the end that the person saw. One that nothing more
// is paid for is no error.
func (c *controller) cancellable(ctx context.Context, organizationID int64, shown time.Time) (entity.Subscription, entity.Bought, error) {
	s, b, err := c.refresh(ctx, organizationID, checkout{})
	switch {
	case err != nil:
	case s.UnknownPrice:
		err = entity.ErrNotOurs
	case s.Status == entity.StatusPastDue, s.Status == entity.StatusUnpaid:
		err = entity.ErrPayFirst
	case !runs(s.Status) || b.ID == "":
		err = entity.ErrNoSubscription
	case !s.PaysAgain():
	case b.ScheduleID != "" && !b.Ours:
		err = entity.ErrNotOurs
	case b.ScheduleID != "" && b.NextFrom.IsZero() && !c.leftOver(b):
		err = entity.ErrBusy
	case !s.PaidUntil.Equal(shown):
		err = entity.ErrOtherDate
	}
	return s, b, err
}
