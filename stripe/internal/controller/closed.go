// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/mapper"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq-pro/stripe/internal/repository"
	"github.com/agentrq/agentrq/backend/addon"
)

// away is how long the add-on is off before those without a plan count as having
// worked without it. A server that is restarted, or down for a night, is not it.
const away = 24 * time.Hour

// planless are the states without a plan that an organization had or was offered.
var planless = []entity.Status{entity.StatusNone, entity.StatusFreeEnded, entity.StatusEnded}

// running are those of a subscription that can end in Stripe while nothing here
// runs.
var running = []entity.Status{entity.StatusTrial, entity.StatusActive, entity.StatusPastDue}

// stops is whether an organization that stands at s may not be able to work.
func stops(s entity.Subscription) bool {
	return (s.Status == entity.StatusUnpaid || slices.Contains(planless, s.Status)) && !s.UnknownPrice && !s.Reopened
}

// closing are the states in which an organization cannot work until it has seen
// to its plan. Nobody is closed for having none while none is sold: there would
// be no way back. One that no admin has decided on, or whose last payment
// failed while Stripe still tries, works on.
func closing(selling bool) []entity.Status {
	out := []entity.Status{entity.StatusUnpaid}
	if selling {
		out = append(out, planless...)
	}
	return out
}

// stuck is whether s has an unpaid subscription in another account of Stripe's
// than the one there is now: it can neither pay that here nor buy another one,
// and is not closed, as there would be no way back.
func (c *controller) stuck(s entity.Subscription) bool {
	return s.Status == entity.StatusUnpaid && s.StripeAccount != c.Service.Account()
}

// selling is whether an organization can get one of plans by itself.
func (c *controller) selling(plans []model.Plan) bool { return sellingWith(c.Terms, plans) }

func sellingWith(terms entity.Terms, plans []model.Plan) bool {
	return terms.Lacks() == "" && slices.ContainsFunc(plansOf(plans), sells)
}

// sells is whether p is for an organization to get by itself.
func sells(p entity.Plan) bool {
	return p.State == entity.PlanOnSale && (p.SeatMonth > 0 || p.SeatYear > 0)
}

// seen writes down that the add-on runs. After longer than later, in which no
// server did, whoever's data was to be deleted meanwhile is warned again: they
// could not choose a plan. The others are not, or a server that is off each
// night would warn them for ever. Whoever's data was deleted before could work.
// After longer than away the ends of Free move too, as at a start (reopen): a
// server that ran on but could write nothing told nobody of them.
func (c *controller) seen(ctx context.Context) error {
	return c.Repository.Transaction(ctx, func(r repository.Repository) error {
		now := c.Now()
		long, err := r.SaveSeenAgain(ctx, entity.PlanFree, now, now.Add(-away))
		if err == nil && long {
			err = delayFree(ctx, r, now)
		}
		again := long
		if err == nil && !long {
			again, err = r.SaveSeenAgain(ctx, entity.PlanFree, now, now.Add(-later))
		}
		if err != nil {
			return err
		}
		if again {
			return errors.Join(r.SaveCanceledMissed(ctx, now, false), r.SaveDeletedAgain(ctx, now))
		}
		return r.SaveSeen(ctx, entity.PlanFree, now)
	})
}

// dropDates has everybody have the full time anew once they can subscribe
// again, as nobody can now by this server's terms. Once in a server's life: one
// that has yet to restart with these terms may write dates meanwhile, and to
// take them back each time would be an email each time. So are they seen to a
// little later, once all have restarted.
func (c *controller) dropDates(ctx context.Context) error {
	if c.Terms.Lacks() == "" || c.dropped {
		return nil
	}
	err := c.Repository.Transaction(ctx, func(r repository.Repository) error {
		due := c.Now().Add(later)
		return errors.Join(r.SaveCanceledAnew(ctx, due), r.SaveDeletedAgain(ctx, due))
	})
	c.dropped = err == nil
	return err
}

// reopen leaves to an admin whoever has no plan, when the add-on was off for
// longer than away: they worked meanwhile, and are not to find themselves closed
// because it was turned on again. So are those whose subscription turns out to
// have ended by then. Of several servers that start one does it.
func (c *controller) reopen(ctx context.Context) error {
	n, now := int64(0), c.Now()
	err := c.Repository.Transaction(ctx, func(r repository.Repository) error {
		again, err := r.SaveSeenAgain(ctx, entity.PlanFree, now, now.Add(-away))
		if err == nil && again {
			if err = delayFree(ctx, r, now); err == nil {
				err = r.SaveReopened(ctx, mapper.StatusesToModel(slices.Concat(running, planless)...), now)
			}
			if err == nil {
				n, err = r.CountReopened(ctx, mapper.StatusesToModel(planless...))
			}
		}
		return err
	})
	if err != nil {
		return fmt.Errorf("look up who worked while the add-on was off: %w", err)
	}
	if n > 0 {
		zlog.Warn().Int64("organizations", n).Msg("[stripe] these organizations worked without a plan while the add-on was off: they stay open until an admin decides on the Plans page")
		c.ReadClosed(ctx)
	}
	return nil
}

// delayFree moves the ends of Free that came while the add-on was off, or that
// come within a week, to a week from now. Those they are of are told of it anew.
func delayFree(ctx context.Context, r repository.Repository, now time.Time) error {
	endings, err := r.ListFreeEndings(ctx)
	if err != nil {
		return err
	}
	least := fullHour(now.Add(week))
	for _, e := range endings {
		if e.EndsAt == nil || !e.EndsAt.Before(least) {
			continue
		}
		// The data goes no earlier than the plan, and never less than two weeks
		// after the email that says so.
		to := model.FreeDates{EndsAt: &least, DeletesAt: e.DeletesAt}
		if to.DeletesAt != nil && to.DeletesAt.Before(least) {
			to.DeletesAt = &least
		}
		if _, err := r.SaveFreeEnd(ctx, model.FreeWhich{FreeDates: model.FreeDates{EndsAt: e.EndsAt, DeletesAt: e.DeletesAt}}, to, now); err != nil {
			return err
		}
	}
	return nil
}

func plansOf(rows []model.Plan) []entity.Plan {
	out := make([]entity.Plan, len(rows))
	for i, row := range rows {
		out[i] = mapper.PlanToEntity(row)
	}
	return out
}

func (c *controller) ListClosed(ctx context.Context) ([]int64, error) {
	rows, err := c.Repository.ListPlans(ctx)
	if err != nil {
		return nil, err
	}
	ids, err := c.Repository.ListAccounts(ctx, mapper.StatusesToModel(closing(c.selling(rows))...), c.Service.Account())
	if err != nil {
		return nil, err
	}
	// The others in root's own organization are as open as root, whom AgentRQ
	// never closes.
	organization, _, err := c.Repository.OrganizationOf(ctx, addon.RootAccountID)
	if err != nil || organization == 0 {
		return ids, err
	}
	roots, err := c.Repository.ListAccountsIn(ctx, organization)
	return slices.DeleteFunc(ids, func(id int64) bool { return id != addon.RootAccountID && slices.Contains(roots, id) }), err
}

func (c *controller) ClosedAccounts(ctx context.Context) ([]int64, error) {
	ids, err := c.ListClosed(ctx)
	if err == nil {
		c.said.Store(&ids)
	}
	return ids, err
}

// saysClosed is whether an account was closed when this server last asked.
// AgentRQ leaves root's open though it is in the list.
func (c *controller) saysClosed(account int64) bool {
	ids := c.said.Load()
	return ids != nil && account != addon.RootAccountID && slices.Contains(*ids, account)
}

func (c *controller) ReadClosed(ctx context.Context) {
	if err := c.ClosedChanged(ctx); err != nil {
		zlog.Warn().Err(err).Msg("[stripe] who has no plan could not be read at once; it is, within a minute")
	}
}
