// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/stripe/stripe-go/v87"
)

const (
	// organizationKey is under which Stripe holds an organization's id.
	organizationKey = "agentrq_organization"
	// portalKey marks the portal's configuration that was made here, by what
	// it allows: another one is made once that changes.
	portalKey, portalVersion = "agentrq_portal", "1"
)

func (s *service) CreateCustomer(ctx context.Context, c Customer) (string, error) {
	if err := s.own(ctx); err != nil {
		return "", err
	}
	params := &stripe.CustomerCreateParams{Metadata: map[string]string{organizationKey: strconv.FormatInt(c.OrganizationID, 10)}}
	if c.Email != "" {
		params.Email = stripe.String(c.Email)
	}
	made, err := s.client.V1Customers.Create(ctx, params)
	if err != nil {
		return "", refused(err)
	}
	return made.ID, nil
}

func (s *service) SaveCustomerEmail(ctx context.Context, id, email string) error {
	if err := s.own(ctx); err != nil {
		return err
	}
	_, err := s.client.V1Customers.Update(ctx, id, &stripe.CustomerUpdateParams{Email: stripe.String(email)})
	if is(err, stripe.ErrorCodeResourceMissing) {
		return s.gone(ctx)
	}
	return refused(err)
}

func (s *service) CreateCheckout(ctx context.Context, c Checkout) (CheckoutPage, error) {
	params := &stripe.CheckoutSessionCreateParams{
		Mode: stripe.String(stripe.CheckoutSessionModeSubscription), Customer: stripe.String(c.CustomerID),
		// Also for a trial: it goes on by itself.
		PaymentMethodCollection: stripe.String(stripe.CheckoutSessionPaymentMethodCollectionAlways),
		SuccessURL:              stripe.String(c.DoneURL), CancelURL: stripe.String(c.BackURL), ExpiresAt: stripe.Int64(c.ExpiresAt.Unix()),
		ManagedPayments: &stripe.CheckoutSessionCreateManagedPaymentsParams{Enabled: stripe.Bool(c.Managed)},
	}
	if c.PromotionCodes {
		params.AllowPromotionCodes = stripe.Bool(true)
	}
	if !c.Managed {
		// A change is paid at once or not made, which Stripe does with no bank
		// debit.
		params.AllowedPaymentMethodTypes = []*string{stripe.String("card")}
	}
	for _, item := range c.Items {
		params.LineItems = append(params.LineItems, &stripe.CheckoutSessionCreateLineItemParams{Price: stripe.String(item.PriceID), Quantity: stripe.Int64(item.Quantity)})
	}
	if c.TrialDays > 0 {
		params.SubscriptionData = &stripe.CheckoutSessionCreateSubscriptionDataParams{TrialPeriodDays: stripe.Int64(int64(c.TrialDays))}
	}
	made, err := s.client.V1CheckoutSessions.Create(ctx, params)
	if noCustomer(err) {
		return CheckoutPage{}, s.gone(ctx)
	}
	if err != nil {
		return CheckoutPage{}, refused(err)
	}
	return CheckoutPage{ID: made.ID, URL: made.URL}, nil
}

// noCustomer is whether err is that the customer was deleted, and not that
// something else is missing. Stripe goes on listing nothing for one.
func noCustomer(err error) bool {
	var said *stripe.Error
	return errors.As(err, &said) && said.Code == stripe.ErrorCodeResourceMissing && said.Param == "customer"
}

// openCheckouts are the ids of the customer's that can still be paid, the
// newest first. Stripe's times are whole seconds: of two made in the same one
// every server takes the same for the newer.
func (s *service) openCheckouts(ctx context.Context, customerID string) ([]string, error) {
	var open []*stripe.CheckoutSession
	params := &stripe.CheckoutSessionListParams{Customer: stripe.String(customerID), Status: stripe.String(stripe.CheckoutSessionStatusOpen)}
	params.Limit = stripe.Int64(page)
	for c, err := range s.client.V1CheckoutSessions.List(ctx, params).All(ctx) {
		if is(err, stripe.ErrorCodeResourceMissing) {
			return nil, s.gone(ctx)
		}
		if err != nil {
			return nil, refused(err)
		}
		if len(open) == most {
			return nil, fmt.Errorf("%w: a customer with more than %d open checkouts", ErrNoAnswer, most)
		}
		open = append(open, c)
	}
	slices.SortFunc(open, func(a, b *stripe.CheckoutSession) int {
		return cmp.Or(cmp.Compare(b.Created, a.Created), cmp.Compare(b.ID, a.ID))
	})
	ids := make([]string, len(open))
	for i, c := range open {
		ids[i] = c.ID
	}
	return ids, nil
}

func (s *service) CheckoutOf(ctx context.Context, subscriptionID string) (Ordered, error) {
	params := &stripe.CheckoutSessionListParams{Subscription: stripe.String(subscriptionID)}
	params.Limit = stripe.Int64(1)
	for c, err := range s.client.V1CheckoutSessions.List(ctx, params).All(ctx) {
		if err != nil {
			return Ordered{}, refused(err)
		}
		// Of a trial Stripe says that it is paid, or that no payment is needed.
		return Ordered{CheckoutID: c.ID, Discounted: len(c.Discounts) > 0, Done: c.Status == stripe.CheckoutSessionStatusComplete && c.PaymentStatus != stripe.CheckoutSessionPaymentStatusUnpaid}, nil
	}
	return Ordered{}, nil
}

func (s *service) EndCheckout(ctx context.Context, id string) error {
	_, err := s.client.V1CheckoutSessions.Expire(ctx, id, nil)
	var said *stripe.Error
	if errors.As(err, &said) && (said.HTTPStatusCode == http.StatusBadRequest || said.HTTPStatusCode == http.StatusNotFound) {
		return nil // it is not open
	}
	return refused(err)
}

func (s *service) EndCheckouts(ctx context.Context, customerID, before string) error {
	for range 2 {
		open, err := s.openCheckouts(ctx, customerID)
		if err != nil {
			return err
		}
		if before != "" {
			if len(open) == 0 || open[0] != before {
				return ErrReplaced
			}
			open = open[1:]
		}
		if len(open) == 0 {
			return nil
		}
		for _, id := range open {
			// One that was paid just now cannot be ended: it is not open
			// either, which the next look tells.
			_, _ = s.client.V1CheckoutSessions.Expire(ctx, id, nil)
		}
	}
	return fmt.Errorf("%w: a checkout that stays open", ErrNoAnswer)
}

func (s *service) Drop(ctx context.Context, invoiceID string) error {
	_, err := s.client.V1Invoices.VoidInvoice(ctx, invoiceID, nil)
	return refused(err)
}

func (s *service) Cancel(ctx context.Context, subscriptionID string) error {
	return s.cancel(ctx, subscriptionID, nil)
}

func (s *service) CancelAtEnd(ctx context.Context, subscriptionID string) error {
	_, err := s.client.V1Subscriptions.Update(ctx, subscriptionID, &stripe.SubscriptionUpdateParams{CancelAtPeriodEnd: stripe.Bool(true)})
	return refused(err)
}

// refusedTrial is what Stripe keeps about a subscription that was refused. It
// is read back, so it does not change.
const refusedTrial = "agentrq: a second free trial"

func (s *service) Refuse(ctx context.Context, subscriptionID string) error {
	return s.cancel(ctx, subscriptionID, &stripe.SubscriptionCancelCancellationDetailsParams{Comment: stripe.String(refusedTrial)})
}

func (s *service) cancel(ctx context.Context, subscriptionID string, why *stripe.SubscriptionCancelCancellationDetailsParams) error {
	_, err := s.client.V1Subscriptions.Cancel(ctx, subscriptionID, &stripe.SubscriptionCancelParams{InvoiceNow: stripe.Bool(false), Prorate: stripe.Bool(false), CancellationDetails: why})
	if is(err, stripe.ErrorCodeResourceMissing) {
		return nil // it is over
	}
	return refused(err)
}

func (s *service) Portal(ctx context.Context, customerID, returnURL string) (string, error) {
	configuration, err := s.portalConfiguration(ctx)
	if err != nil {
		return "", err
	}
	made, err := s.client.V1BillingPortalSessions.Create(ctx, &stripe.BillingPortalSessionCreateParams{
		Configuration: stripe.String(configuration), Customer: stripe.String(customerID), ReturnURL: stripe.String(returnURL),
	})
	if noCustomer(err) {
		return "", s.gone(ctx)
	}
	if err != nil {
		return "", refused(err)
	}
	return made.URL, nil
}

// portalConfiguration is the id of the one that was made here: how it is paid, the
// invoices and cancelling at the end of the period. People, agents and plans
// are changed in AgentRQ, as Stripe's page knows none of their rules.
func (s *service) portalConfiguration(ctx context.Context) (string, error) {
	params := &stripe.BillingPortalConfigurationListParams{Active: stripe.Bool(true)}
	params.Limit = stripe.Int64(page)
	for c, err := range s.client.V1BillingPortalConfigurations.List(ctx, params).All(ctx) {
		if err != nil {
			return "", refused(err)
		}
		if c.Metadata[portalKey] == portalVersion {
			return c.ID, nil
		}
	}
	made, err := s.client.V1BillingPortalConfigurations.Create(ctx, &stripe.BillingPortalConfigurationCreateParams{
		Metadata: map[string]string{portalKey: portalVersion},
		Features: &stripe.BillingPortalConfigurationCreateFeaturesParams{
			InvoiceHistory:      &stripe.BillingPortalConfigurationCreateFeaturesInvoiceHistoryParams{Enabled: stripe.Bool(true)},
			PaymentMethodUpdate: &stripe.BillingPortalConfigurationCreateFeaturesPaymentMethodUpdateParams{Enabled: stripe.Bool(true)},
			SubscriptionCancel: &stripe.BillingPortalConfigurationCreateFeaturesSubscriptionCancelParams{
				Enabled: stripe.Bool(true), Mode: stripe.String(stripe.BillingPortalConfigurationFeaturesSubscriptionCancelModeAtPeriodEnd),
			},
		},
	})
	if err != nil {
		return "", refused(err)
	}
	return made.ID, nil
}

// unix is a time of Stripe's; zero for none.
func unix(seconds int64) time.Time {
	if seconds <= 0 {
		return time.Time{}
	}
	return time.Unix(seconds, 0).UTC()
}
