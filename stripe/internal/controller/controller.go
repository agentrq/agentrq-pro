// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package controller keeps what the organizations bought as Stripe has it.
package controller

import (
	"context"
	"errors"
	"fmt"
	"time"

	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/mapper"
	"github.com/agentrq/agentrq-pro/stripe/internal/repository"
	"github.com/agentrq/agentrq-pro/stripe/internal/service"
)

const (
	// nightly is how long a reading stands before Stripe is asked again,
	// and later when after one that failed.
	nightly, later = 24 * time.Hour, time.Hour
	// tries is how often a reading that another one overtook is done again.
	tries = 3
	// page is how many due organizations are read from the table at once.
	page = 100
)

type (
	// Params are what New makes a Controller from.
	Params struct {
		Repository repository.Repository
		Service    service.Service
		// Ready runs once the first start is done: from then on an
		// organization that comes has no plan.
		Ready func()
		Now        func() time.Time
		// Every is how often a server looks for readings that are due, and
		// Pause how long it waits after each, so Stripe's limit of requests
		// is left to people.
		Every, Pause time.Duration
		// Grace is how long a server that stops waits for a reading.
		Grace time.Duration
	}

	// Controller keeps what the organizations bought as Stripe has it.
	Controller interface {
		// Webhook reads the subscription anew that a webhook tells of. The
		// webhook's own words are not used: they come late, twice and in any
		// order. ErrForged for one that Stripe did not sign; after any other
		// error, Stripe is to send it again.
		Webhook(ctx context.Context, body []byte, signature string) error
		// Refresh reads an organization's subscription from Stripe and saves
		// it. Without a clear answer nothing changes, and the error says so.
		Refresh(ctx context.Context, organizationID int64) (entity.Subscription, error)
		// Start makes the organizations Free that are there at the first
		// start of all, then reads every subscription once a day until ctx
		// ends. Where the first fails, nobody is closed and it is tried again.
		// Stop waits for the reading in progress.
		Start(ctx context.Context) error
		Stop(ctx context.Context) error
	}

	controller struct {
		Params
		// ready is whether the first start is done; only Start, then the run
		// it starts, use it.
		ready bool
		done  chan struct{}
	}
)

// New is a Controller on p.
func New(p Params) Controller { return &controller{Params: p, done: make(chan struct{})} }

// prepare does what a start has to do before anybody can be closed.
func (c *controller) prepare(ctx context.Context) error {
	if c.ready {
		return nil
	}
	free, first, err := c.Repository.FirstStart(ctx, c.Now())
	if err != nil {
		return fmt.Errorf("make the organizations Free that are there at the first start: %w", err)
	}
	c.ready = true
	c.Ready()
	if first {
		zlog.Info().Int("organizations", free).Msg("[stripe] the first start with the add-on on: every organization there is stays Free")
		return nil
	}
	n, err := c.Repository.Undecided(ctx)
	if err != nil {
		zlog.Warn().Err(err).Msg("[stripe] the organizations that came while the add-on was off could not be counted")
	}
	if n > 0 {
		zlog.Warn().Int64("organizations", n).Msg("[stripe] these organizations came while the add-on was off: they stay open until an admin decides whether they are Free")
	}
	return nil
}

func (c *controller) Webhook(ctx context.Context, body []byte, signature string) error {
	customer, err := c.Service.Customer(body, signature)
	if err != nil {
		return entity.ErrForged
	}
	if customer == "" {
		return nil
	}
	row, err := c.Repository.ByCustomer(ctx, customer)
	if errors.Is(err, repository.ErrNotFound) {
		// Somebody else's in the same Stripe account.
		return nil
	}
	if err != nil {
		return err
	}
	_, err = c.Refresh(ctx, row.OrganizationID)
	return err
}

func (c *controller) Refresh(ctx context.Context, organizationID int64) (entity.Subscription, error) {
	for range tries {
		row, err := c.Repository.ByOrganization(ctx, organizationID)
		if errors.Is(err, repository.ErrNotFound) {
			return entity.Subscription{}, entity.ErrNotFound
		}
		if err != nil {
			return entity.Subscription{}, err
		}
		was := mapper.SubscriptionToEntity(row)
		if was.CustomerID == "" {
			return was, nil
		}
		answer, err := c.Service.Subscription(ctx, was.CustomerID)
		if err != nil {
			return was, fmt.Errorf("%w: %w", entity.ErrNoAnswer, err)
		}
		now := c.Now()
		is := mapper.AnswerToEntity(was, answer, now)
		saved, err := c.Repository.SaveReading(ctx, mapper.ReadingToModel(is, now.Add(nightly)))
		if err != nil {
			return was, err
		}
		if saved {
			if is.Status != was.Status {
				zlog.Info().Int64("organization_id", organizationID).Uint8("from", uint8(was.Status)).Uint8("to", uint8(is.Status)).Msg("[stripe] a subscription changed")
			}
			is.Readings++
			return is, nil
		}
		// Another reading was saved since: this answer may be the older one.
	}
	return entity.Subscription{}, entity.ErrBusy
}

func (c *controller) Start(ctx context.Context) error {
	// Before anybody new can come, where it can be done at once.
	c.warn(ctx, c.prepare(ctx))
	go func() {
		defer close(c.done)
		c.run(ctx)
	}()
	return nil
}

func (c *controller) Stop(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), c.Grace)
	defer cancel()
	select {
	case <-c.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *controller) run(ctx context.Context) {
	t := time.NewTicker(c.Every)
	defer t.Stop()
	for {
		err := c.prepare(ctx)
		if err == nil {
			err = c.readDue(ctx)
		}
		c.warn(ctx, err)
		if !wait(ctx, t.C) {
			return
		}
	}
}

// warn says that a round failed, unless the server stops.
func (c *controller) warn(ctx context.Context, err error) {
	if err != nil && ctx.Err() == nil {
		zlog.Warn().Err(err).Msg("[stripe] keeping up with Stripe failed; everybody goes on with the last known state, and it is tried again")
	}
}

func wait(ctx context.Context, c <-chan time.Time) bool {
	select {
	case <-ctx.Done():
		return false
	case <-c:
		return true
	}
}

// readDue reads the subscriptions that nobody read for a day. One that Stripe
// says nothing clear of waits for an hour and holds up no other; once two in a
// row fail, the others wait too, as Stripe is likely away.
func (c *controller) readDue(ctx context.Context) error {
	failed := 0
	for {
		rows, err := c.Repository.Due(ctx, c.Now(), page)
		if err != nil || len(rows) == 0 {
			return err
		}
		for _, row := range rows {
			mine, err := c.Repository.Claim(ctx, row, c.Now().Add(later))
			if err != nil {
				return err
			}
			if !mine {
				continue
			}
			if _, err := c.Refresh(ctx, row.OrganizationID); err != nil {
				if failed++; failed > 1 {
					return err
				}
				zlog.Warn().Err(err).Int64("organization_id", row.OrganizationID).Msg("[stripe] a subscription could not be read; the last known state stands, and it is tried again")
			} else {
				failed = 0
			}
			if !wait(ctx, time.After(c.Pause)) {
				return ctx.Err()
			}
		}
	}
}
