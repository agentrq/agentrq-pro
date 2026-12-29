// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/stripe/stripe-go/v87"
)

// taxCode is what Stripe reckons the tax of a product by: software as a
// service, for business use.
const taxCode = "txcd_10103001"

// agentAmount is what a price in Stripe says its extra agents cost under.
const agentAmount = "agentrq_agent_amount"

func (s *service) SaveProduct(ctx context.Context, p Product) error {
	if err := s.own(ctx); err != nil {
		return err
	}
	update := func() error {
		_, err := s.client.V1Products.Update(ctx, p.ID, &stripe.ProductUpdateParams{
			Active: stripe.Bool(true), Name: stripe.String(p.Name), Description: stripe.String(p.Description),
			TaxCode: stripe.String(taxCode), UnitLabel: stripe.String(p.Unit),
		})
		return err
	}
	err := update()
	if !is(err, stripe.ErrorCodeResourceMissing) {
		return refused(err)
	}
	params := &stripe.ProductCreateParams{
		ID: stripe.String(p.ID), Name: stripe.String(p.Name), TaxCode: stripe.String(taxCode), UnitLabel: stripe.String(p.Unit),
	}
	if p.Description != "" { // Stripe takes no empty one here
		params.Description = stripe.String(p.Description)
	}
	_, err = s.client.V1Products.Create(ctx, params)
	if is(err, stripe.ErrorCodeResourceAlreadyExists) {
		err = update() // another server made it just now, maybe with another name
	}
	return refused(err)
}

func (s *service) RenameProduct(ctx context.Context, id, name, unit string) error {
	if err := s.own(ctx); err != nil {
		return err
	}
	_, err := s.client.V1Products.Update(ctx, id, &stripe.ProductUpdateParams{Name: stripe.String(name), UnitLabel: stripe.String(unit)})
	if is(err, stripe.ErrorCodeResourceMissing) {
		return nil
	}
	return refused(err)
}

func (s *service) ArchiveProduct(ctx context.Context, id string) error {
	_, err := s.client.V1Products.Update(ctx, id, &stripe.ProductUpdateParams{Active: stripe.Bool(false)})
	if is(err, stripe.ErrorCodeResourceMissing) {
		return nil
	}
	return refused(err)
}

func (s *service) Price(ctx context.Context, p Price) (string, error) {
	interval := stripe.PriceRecurringIntervalMonth
	if p.Yearly {
		interval = stripe.PriceRecurringIntervalYear
	}
	// The key says all there is to the price, and Stripe has one price for it.
	// Not an idempotency key of ours too: Stripe answers a repeated one with
	// what it said first, for a day, also when that was an error of its own.
	// The library makes one for each call, for its own retries.
	key := fmt.Sprintf("%s_%s_%d", p.ProductID, interval, p.Amount)
	if p.AgentAmount > 0 {
		key += "_" + agents(p)
	}
	held, err := s.priceByKey(ctx, key)
	if err != nil {
		return "", err
	}
	if held != nil && fits(held, p, interval) {
		if held.Active {
			return held.ID, nil
		}
		// Somebody archived it in Stripe.
		_, err := s.client.V1Prices.Update(ctx, held.ID, &stripe.PriceUpdateParams{Active: stripe.Bool(true)})
		return held.ID, refused(err)
	}
	params := &stripe.PriceCreateParams{
		Currency: stripe.String(stripe.CurrencyUSD), Product: stripe.String(p.ProductID), UnitAmount: stripe.Int64(p.Amount), LookupKey: stripe.String(key),
		Recurring: &stripe.PriceCreateRecurringParams{Interval: stripe.String(interval)},
		// Tax comes on top.
		TaxBehavior: stripe.String(stripe.PriceTaxBehaviorExclusive),
	}
	if p.AgentAmount > 0 {
		params.AddMetadata(agentAmount, agents(p))
	}
	if held != nil {
		// Somebody gave the key to another price in Stripe.
		params.TransferLookupKey = stripe.Bool(true)
	}
	made, err := s.client.V1Prices.Create(ctx, params)
	if err == nil {
		return made.ID, nil
	}
	// Another server may have made it just now.
	if held, again := s.priceByKey(ctx, key); again == nil && held != nil && held.Active && fits(held, p, interval) {
		return held.ID, nil
	}
	return "", refused(err)
}

// agents is what p says of its extra agents in Stripe; "" for none.
func agents(p Price) string {
	if p.AgentAmount == 0 {
		return ""
	}
	return strconv.FormatInt(p.AgentAmount, 10)
}

// fits is whether held charges what p says, and is of the same extra agents,
// whoever made it.
func fits(held *stripe.Price, p Price, interval stripe.PriceRecurringInterval) bool {
	every := held.Recurring
	return held.UnitAmount == p.Amount && held.Currency == stripe.CurrencyUSD && held.BillingScheme == stripe.PriceBillingSchemePerUnit &&
		held.Metadata[agentAmount] == agents(p) && held.TransformQuantity == nil && held.TaxBehavior == stripe.PriceTaxBehaviorExclusive && held.Product != nil && held.Product.ID == p.ProductID &&
		every != nil && every.Interval == interval && every.IntervalCount == 1 && every.UsageType == stripe.PriceRecurringUsageTypeLicensed
}

// priceByKey is the price with the lookup key, archived or not; nil for none.
func (s *service) priceByKey(ctx context.Context, key string) (*stripe.Price, error) {
	params := &stripe.PriceListParams{LookupKeys: []*string{stripe.String(key)}}
	params.Limit = stripe.Int64(1)
	for price, err := range s.client.V1Prices.List(ctx, params).All(ctx) {
		if err != nil {
			return nil, refused(err)
		}
		return price, nil
	}
	return nil, nil
}

// is is whether Stripe said code.
func is(err error, code stripe.ErrorCode) bool {
	var said *stripe.Error
	return errors.As(err, &said) && said.Code == code
}

// refused is ErrRefused for a key that may not do it, and else noAnswer.
func refused(err error) error {
	if err == nil {
		return nil
	}
	var said *stripe.Error
	if errors.As(err, &said) && (said.HTTPStatusCode == http.StatusUnauthorized || said.HTTPStatusCode == http.StatusForbidden) {
		return fmt.Errorf("%w: status %d, request %s", ErrRefused, said.HTTPStatusCode, said.RequestID)
	}
	return noAnswer(err)
}
