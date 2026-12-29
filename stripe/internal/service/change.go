// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package service

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/stripe/stripe-go/v87"
)

// Stripe's words that the library has no constants for.
const (
	invoiceAtOnce = "always_invoice"
	noProration   = "none"
	onlyIfPaid    = "pending_if_incomplete"
	previewNext   = "next"
	previewLater  = "recurring"

	// changeKey marks a schedule that was made here.
	changeKey = "agentrq_change"
)

// preview is the invoice that a change would make, in Stripe's mode.
func (s *service) preview(ctx context.Context, c Change, mode string) (*stripe.Invoice, error) {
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
	return s.reckon(ctx, &stripe.InvoiceCreatePreviewParams{
		Subscription: stripe.String(c.SubscriptionID), PreviewMode: stripe.String(mode), SubscriptionDetails: details,
	})
}

// reckon is an invoice that would be made. Every amount is shown as US dollars,
// so one in another currency is no answer.
func (s *service) reckon(ctx context.Context, params *stripe.InvoiceCreatePreviewParams) (*stripe.Invoice, error) {
	invoice, err := s.client.V1Invoices.CreatePreview(ctx, params)
	if err != nil {
		return nil, refused(err)
	}
	if invoice.Currency != stripe.CurrencyUSD {
		return nil, fmt.Errorf("%w: an invoice in %q", ErrNoAnswer, invoice.Currency)
	}
	return invoice, nil
}

func (s *service) Due(ctx context.Context, c Change) (Amount, error) {
	invoice, err := s.preview(ctx, c, previewNext)
	if err != nil {
		return Amount{}, err
	}
	return withoutTax(invoice, invoice.AmountDue), nil
}

func (s *service) Recurring(ctx context.Context, c Change) (Amount, error) {
	invoice, err := s.preview(ctx, c, previewLater)
	if err != nil {
		return Amount{}, err
	}
	// Not what is due, from which a customer's credit is taken off: that is
	// gone after some payments.
	return withoutTax(invoice, invoice.Total), nil
}

func (s *service) NextPayment(ctx context.Context, subscriptionID string) (Amount, error) {
	invoice, err := s.reckon(ctx, &stripe.InvoiceCreatePreviewParams{Subscription: stripe.String(subscriptionID)})
	if err != nil {
		return Amount{}, err
	}
	out := withoutTax(invoice, invoice.AmountDue)
	if invoice.Lines != nil {
		for _, line := range invoice.Lines.Data {
			// What somebody added by hand in Stripe can be for any time.
			ours := line.Parent != nil && line.Parent.Type == stripe.InvoiceLineItemParentTypeSubscriptionItemDetails
			if ours && line.Period != nil && line.Period.End > out.Until.Unix() {
				out.Until = unix(line.Period.End)
			}
		}
	}
	return out, nil
}

func (s *service) Payer(ctx context.Context, subscriptionID string, from time.Time) (Payer, error) {
	params := &stripe.InvoiceListParams{Subscription: stripe.String(subscriptionID)}
	params.Limit = stripe.Int64(page)
	var out Payer
	// own is the newest that was made for the period that runs, void only if there
	// is no other, and change the first of those made for a change in it. A trial
	// that is ended by hand and a change to the year begin a period with a change.
	var own, change *stripe.Invoice
	newest, lived := true, []string(nil)
	for invoice, err := range s.client.V1Invoices.List(ctx, params).All(ctx) { // the newest comes first
		if err != nil {
			return Payer{}, noAnswer(err)
		}
		if address := invoice.CustomerAddress; address != nil && newest {
			out.Countries = known(address.Country)
		} else if address != nil && len(lived) == 0 {
			lived = known(address.Country)
		}
		newest = false
		at, void := unix(invoice.Created), invoice.Status == stripe.InvoiceStatusVoid
		this := !from.IsZero() && at.After(from.Add(-2*time.Second)) // Stripe's times are a second apart
		if this && at.Before(from.Add(near)) {
			switch invoice.BillingReason {
			case stripe.InvoiceBillingReasonSubscriptionCycle, stripe.InvoiceBillingReasonSubscriptionCreate:
				if own == nil || own.Status == stripe.InvoiceStatusVoid {
					own = invoice
				}
			default:
				if !void {
					change = invoice
				}
			}
		}
		if !this && len(out.Countries)+len(lived) > 0 {
			break
		}
	}
	if len(out.Countries) > 0 {
		lived = nil // The newest one says where they moved to.
	}
	if own == nil {
		own = change
	}
	if own != nil && own.Status == stripe.InvoiceStatusPaid && own.StatusTransitions != nil {
		// What was charged, after a credit, as NextPayment has it.
		out.Paid, out.Taxed, out.PaidAt = own.AmountDue, withoutTax(own, own.AmountDue).Taxed, unix(own.StatusTransitions.PaidAt)
	}
	// Where they live now: an invoice may be a year old.
	one := &stripe.SubscriptionRetrieveParams{}
	one.AddExpand("default_payment_method")
	one.AddExpand("customer.invoice_settings.default_payment_method")
	sub, err := s.client.V1Subscriptions.Retrieve(ctx, subscriptionID, one)
	if err != nil {
		out.Countries = append(out.Countries, lived...)
		return out, refused(err)
	}
	by := []*stripe.PaymentMethod{sub.DefaultPaymentMethod}
	if sub.Customer != nil {
		if sub.Customer.Address != nil {
			out.Countries = append(out.Countries, known(sub.Customer.Address.Country)...)
		}
		if sub.Customer.InvoiceSettings != nil {
			by = append(by, sub.Customer.InvoiceSettings.DefaultPaymentMethod)
		}
	}
	var cards []string
	for _, one := range by {
		if one != nil && one.BillingDetails != nil && one.BillingDetails.Address != nil {
			out.Countries = append(out.Countries, known(one.BillingDetails.Address.Country)...)
		}
		if one != nil && one.Card != nil {
			cards = append(cards, known(one.Card.Country)...)
		}
	}
	if len(out.Countries) == 0 {
		out.Countries = cards
	}
	out.Countries = append(out.Countries, lived...) // where they lived once, and may still
	return out, nil
}

// known is country alone, or nothing for "".
func known(country string) []string {
	if country == "" {
		return nil
	}
	return []string{country}
}

// near is how long after the start of a period the invoice for it is made at most.
const near = 6 * time.Hour

// withoutTax is cents, an amount of invoice, without the tax that Stripe added.
// With a credit that paid all but some of the tax, nothing but tax is left.
func withoutTax(invoice *stripe.Invoice, cents int64) Amount {
	tax := int64(0)
	for _, t := range invoice.TotalTaxes {
		if t.TaxBehavior == stripe.InvoiceTotalTaxTaxBehaviorExclusive {
			tax += t.Amount
		}
	}
	tax = max(tax, 0) // Less than none is some given back.
	return Amount{Cents: max(cents-tax, 0), Taxed: tax > 0 && cents > 0, Total: cents}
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

func (s *service) ChangeLater(ctx context.Context, c Change, yearly bool) error {
	schedule, err := s.client.V1SubscriptionSchedules.Create(ctx, &stripe.SubscriptionScheduleCreateParams{FromSubscription: stripe.String(c.SubscriptionID)})
	if err != nil {
		return refused(err)
	}
	if len(schedule.Phases) != 1 {
		return fmt.Errorf("%w: a new schedule with %d phases", ErrNoAnswer, len(schedule.Phases))
	}
	is := schedule.Phases[0]
	// It may have been renewed or cancelled since it was read: the change would
	// come a period late, or undo the end.
	if is.EndDate != c.From.Unix() {
		s.letGo(ctx, schedule.ID)
		return ErrMoved
	}
	if schedule.EndBehavior != stripe.SubscriptionScheduleEndBehaviorRelease {
		s.letGo(ctx, schedule.ID)
		return ErrEnds
	}
	now, next := phase(is), phase(is)
	now.StartDate, now.EndDate = stripe.Int64(is.StartDate), stripe.Int64(is.EndDate)
	for _, item := range is.Items {
		now.Items = append(now.Items, phaseItem(item.Price.ID, item.Quantity, item))
	}
	next.StartDate = stripe.Int64(is.EndDate)
	next.Duration = &stripe.SubscriptionScheduleUpdatePhaseDurationParams{Interval: stripe.String(stripe.PriceRecurringIntervalMonth), IntervalCount: stripe.Int64(1)}
	if yearly {
		next.Duration.Interval = stripe.String(stripe.PriceRecurringIntervalYear)
	}
	for _, item := range c.Items {
		if item.Quantity == 0 {
			continue
		}
		var was *stripe.SubscriptionSchedulePhaseItem
		if at := slices.IndexFunc(is.Items, func(o *stripe.SubscriptionSchedulePhaseItem) bool { return o.Price.ID == item.WasPriceID }); at >= 0 {
			was = is.Items[at]
		}
		next.Items = append(next.Items, phaseItem(item.PriceID, item.Quantity, was))
	}
	if _, err = s.client.V1SubscriptionSchedules.Update(ctx, schedule.ID, &stripe.SubscriptionScheduleUpdateParams{
		// It goes on from there as any other.
		EndBehavior:       stripe.String(stripe.SubscriptionScheduleEndBehaviorRelease),
		ProrationBehavior: stripe.String(noProration),
		Phases:            []*stripe.SubscriptionScheduleUpdatePhaseParams{now, next},
		Metadata:          map[string]string{changeKey: "1"},
	}); err != nil {
		s.letGo(ctx, schedule.ID)
	}
	return refused(err)
}

// letGo has the schedule that was made just now go: an empty one that stays
// would have nobody cancel. If this fails too, it goes before the next change.
func (s *service) letGo(ctx context.Context, scheduleID string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), patience)
	defer cancel()
	_ = s.TakeBack(ctx, scheduleID)
}

// phase is one with all but the items and the times of is. Stripe replaces the
// phases with what it is sent: a discount that is left out is gone. The card is
// left out: the subscription's own is charged then, also one that is changed
// while the change waits.
func phase(is *stripe.SubscriptionSchedulePhase) *stripe.SubscriptionScheduleUpdatePhaseParams {
	out := &stripe.SubscriptionScheduleUpdatePhaseParams{ProrationBehavior: stripe.String(noProration), Metadata: is.Metadata}
	for _, d := range is.Discounts {
		coupon, discount, code := reduced(d.Coupon, d.Discount, d.PromotionCode)
		out.Discounts = append(out.Discounts, &stripe.SubscriptionScheduleUpdatePhaseDiscountParams{Coupon: coupon, Discount: discount, PromotionCode: code})
	}
	for _, rate := range is.DefaultTaxRates {
		out.DefaultTaxRates = append(out.DefaultTaxRates, stripe.String(rate.ID))
	}
	if is.CollectionMethod != nil {
		out.CollectionMethod = stripe.String(*is.CollectionMethod)
	}
	if is.Description != "" {
		out.Description = stripe.String(is.Description)
	}
	if is.AutomaticTax != nil {
		out.AutomaticTax = &stripe.SubscriptionScheduleUpdatePhaseAutomaticTaxParams{Enabled: stripe.Bool(is.AutomaticTax.Enabled)}
	}
	return out
}

// phaseItem is an item at a price, with the discounts and taxes of the one it
// is in the place of, if there is one.
func phaseItem(priceID string, quantity int64, was *stripe.SubscriptionSchedulePhaseItem) *stripe.SubscriptionScheduleUpdatePhaseItemParams {
	out := &stripe.SubscriptionScheduleUpdatePhaseItemParams{Price: stripe.String(priceID), Quantity: stripe.Int64(quantity)}
	if was == nil {
		return out
	}
	out.Metadata = was.Metadata
	for _, d := range was.Discounts {
		coupon, discount, code := reduced(d.Coupon, d.Discount, d.PromotionCode)
		out.Discounts = append(out.Discounts, &stripe.SubscriptionScheduleUpdatePhaseItemDiscountParams{Coupon: coupon, Discount: discount, PromotionCode: code})
	}
	for _, rate := range was.TaxRates {
		out.TaxRates = append(out.TaxRates, stripe.String(rate.ID))
	}
	return out
}

// reduced is what a discount in a schedule is known by, one of the three: one
// that is there already goes on as it is, for as long as it was given.
func reduced(coupon *stripe.Coupon, discount *stripe.Discount, code *stripe.PromotionCode) (couponID, discountID, codeID *string) {
	switch {
	case discount != nil:
		return nil, stripe.String(discount.ID), nil
	case code != nil:
		return nil, nil, stripe.String(code.ID)
	case coupon != nil:
		return stripe.String(coupon.ID), nil, nil
	}
	return nil, nil, nil
}

func (s *service) TakeBack(ctx context.Context, scheduleID string) error {
	_, err := s.client.V1SubscriptionSchedules.Release(ctx, scheduleID, nil)
	return refused(err)
}
