// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package service

import (
	"context"
	"fmt"
	"slices"

	"github.com/stripe/stripe-go/v87"
)

// Stripe's words that the library has no constants for.
const (
	invoiceAtOnce = "always_invoice"
	noProration   = "none"
	onlyIfPaid    = "pending_if_incomplete"
	previewNext   = "next"
	previewLater  = "recurring"
)

// preview is the invoice that a change would make, in Stripe's mode.
func (s *service) preview(ctx context.Context, c Change, mode string) (int64, error) {
	details := &stripe.InvoiceCreatePreviewSubscriptionDetailsParams{}
	if mode == previewNext {
		details.ProrationBehavior, details.ProrationDate = stripe.String(invoiceAtOnce), stripe.Int64(c.At.Unix())
	}
	for _, item := range c.Items {
		p := &stripe.InvoiceCreatePreviewSubscriptionDetailsItemParams{}
		if item.ID != "" {
			p.ID = stripe.String(item.ID)
		}
		if item.Quantity == 0 {
			p.Deleted = stripe.Bool(true)
		} else {
			p.Price, p.Quantity = stripe.String(item.PriceID), stripe.Int64(item.Quantity)
		}
		details.Items = append(details.Items, p)
	}
	invoice, err := s.client.V1Invoices.CreatePreview(ctx, &stripe.InvoiceCreatePreviewParams{
		Subscription: stripe.String(c.SubscriptionID), PreviewMode: stripe.String(mode), SubscriptionDetails: details,
	})
	if err != nil {
		return 0, refused(err)
	}
	return invoice.AmountDue, nil
}

func (s *service) Due(ctx context.Context, c Change) (int64, error) {
	return s.preview(ctx, c, previewNext)
}

func (s *service) Recurring(ctx context.Context, c Change) (int64, error) {
	return s.preview(ctx, c, previewLater)
}

func (s *service) NextPayment(ctx context.Context, subscriptionID string) (int64, error) {
	invoice, err := s.client.V1Invoices.CreatePreview(ctx, &stripe.InvoiceCreatePreviewParams{Subscription: stripe.String(subscriptionID)})
	if err != nil {
		return 0, refused(err)
	}
	return invoice.AmountDue, nil
}

func (s *service) ChangeNow(ctx context.Context, c Change) (string, error) {
	params := &stripe.SubscriptionUpdateParams{
		ProrationBehavior: stripe.String(invoiceAtOnce), ProrationDate: stripe.Int64(c.At.Unix()),
		PaymentBehavior: stripe.String(onlyIfPaid),
	}
	params.AddExpand("latest_invoice")
	for _, item := range c.Items {
		p := &stripe.SubscriptionUpdateItemParams{}
		if item.ID != "" {
			p.ID = stripe.String(item.ID)
		}
		if item.Quantity == 0 {
			p.Deleted = stripe.Bool(true)
		} else {
			// Always with its quantity: a new price without one is for 1.
			p.Price, p.Quantity = stripe.String(item.PriceID), stripe.Int64(item.Quantity)
		}
		params.Items = append(params.Items, p)
	}
	sub, err := s.client.V1Subscriptions.Update(ctx, c.SubscriptionID, params)
	if err != nil {
		return "", refused(err)
	}
	if sub.PendingUpdate == nil {
		return "", nil
	}
	if sub.LatestInvoice == nil || sub.LatestInvoice.HostedInvoiceURL == "" {
		return "", fmt.Errorf("%w: a payment that did not go through, with no page to pay it on", ErrNoAnswer)
	}
	return sub.LatestInvoice.HostedInvoiceURL, nil
}

func (s *service) ChangeLater(ctx context.Context, c Change, scheduleID string, yearly bool) error {
	var schedule *stripe.SubscriptionSchedule
	var err error
	if scheduleID == "" {
		schedule, err = s.client.V1SubscriptionSchedules.Create(ctx, &stripe.SubscriptionScheduleCreateParams{FromSubscription: stripe.String(c.SubscriptionID)})
	} else {
		// One that was made and not filled in, as when the server was stopped.
		schedule, err = s.client.V1SubscriptionSchedules.Retrieve(ctx, scheduleID, nil)
	}
	if err != nil {
		return refused(err)
	}
	at := -1
	if schedule.CurrentPhase != nil {
		at = slices.IndexFunc(schedule.Phases, func(p *stripe.SubscriptionSchedulePhase) bool { return p.StartDate == schedule.CurrentPhase.StartDate })
	}
	if at < 0 {
		return fmt.Errorf("%w: a schedule without a current phase", ErrNoAnswer)
	}
	interval := stripe.PriceRecurringIntervalMonth
	if yearly {
		interval = stripe.PriceRecurringIntervalYear
	}
	now := &stripe.SubscriptionScheduleUpdatePhaseParams{
		StartDate: stripe.Int64(schedule.CurrentPhase.StartDate), EndDate: stripe.Int64(schedule.CurrentPhase.EndDate),
		ProrationBehavior: stripe.String(noProration),
	}
	for _, item := range schedule.Phases[at].Items {
		now.Items = append(now.Items, &stripe.SubscriptionScheduleUpdatePhaseItemParams{Price: stripe.String(item.Price.ID), Quantity: stripe.Int64(item.Quantity)})
	}
	next := &stripe.SubscriptionScheduleUpdatePhaseParams{
		StartDate: stripe.Int64(schedule.CurrentPhase.EndDate), ProrationBehavior: stripe.String(noProration),
		Duration: &stripe.SubscriptionScheduleUpdatePhaseDurationParams{Interval: stripe.String(interval), IntervalCount: stripe.Int64(1)},
	}
	for _, item := range c.Items {
		if item.Quantity > 0 {
			next.Items = append(next.Items, &stripe.SubscriptionScheduleUpdatePhaseItemParams{Price: stripe.String(item.PriceID), Quantity: stripe.Int64(item.Quantity)})
		}
	}
	_, err = s.client.V1SubscriptionSchedules.Update(ctx, schedule.ID, &stripe.SubscriptionScheduleUpdateParams{
		// It goes on from there as any other.
		EndBehavior:       stripe.String(stripe.SubscriptionScheduleEndBehaviorRelease),
		ProrationBehavior: stripe.String(noProration),
		Phases:            []*stripe.SubscriptionScheduleUpdatePhaseParams{now, next},
	})
	return refused(err)
}

func (s *service) TakeBack(ctx context.Context, scheduleID string) error {
	_, err := s.client.V1SubscriptionSchedules.Release(ctx, scheduleID, nil)
	return refused(err)
}
