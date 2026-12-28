// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"slices"
	"time"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/mapper"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq-pro/stripe/internal/repository"
	"github.com/agentrq/agentrq/backend/audit"
)

// page is how many rows are worked on at once.
const page = 100

// OrganizationMade is an organization made just now, while the add-on is on,
// in r's transaction: it has no plan until it subscribes.
func OrganizationMade(ctx context.Context, r repository.Repository, id int64, now time.Time) error {
	_, err := r.Create(ctx, mapper.NewToModel([]int64{id}, entity.StatusNone, entity.PlanNone, now))
	return err
}

// AccountDeleted is the account userID deleted just now, with its organization,
// in r's transaction, whether the add-on is on or not. Nothing here names the
// person after it.
func AccountDeleted(ctx context.Context, r repository.Repository, userID int64) error {
	if err := r.ForgetPerson(ctx, userID); err != nil {
		return err
	}
	return OrganizationGone(ctx, r)
}

// OrganizationGone is an organization that was deleted just now, in r's
// transaction. What is known of it goes, but for one with a customer: what it
// bought, or is about to pay on an open page, has to be cancelled first, or
// Stripe goes on charging. endGone does that. Deleted by its founder, the
// person stays, and so does that they had their trial.
func OrganizationGone(ctx context.Context, r repository.Repository) error {
	rows, err := r.ListWithoutOrganization(ctx)
	if err != nil {
		return err
	}
	var gone []int64
	for _, row := range rows {
		if s := mapper.SubscriptionToEntity(row); s.CustomerID == "" {
			gone = append(gone, s.OrganizationID)
		}
	}
	if len(gone) == 0 {
		return nil
	}
	return r.Delete(ctx, gone)
}

// AccountIDReset has the account oldID be newID wherever it is named here, in
// r's transaction.
func AccountIDReset(ctx context.Context, r repository.Repository, oldID, newID int64) error {
	return r.SaveAccountID(ctx, oldID, newID)
}

// Undecided counts the organizations with no row, which only an admin's answer
// gives them, and those that worked without a plan while the add-on was off.
func (c *controller) Undecided(ctx context.Context) (all, reopened int64, err error) {
	n, err := c.Repository.CountOrganizationsWithoutRow(ctx)
	if err != nil {
		return 0, 0, err
	}
	reopened, err = c.Repository.CountReopened(ctx, mapper.StatusesToModel(planless...))
	return n + reopened, reopened, err
}

func (c *controller) Decide(ctx context.Context, d entity.Decision) (int, error) {
	status, plan := entity.StatusNone, entity.PlanNone
	if d.Free {
		status, plan = entity.StatusFree, entity.PlanFree
	}
	decided := 0
	err := c.changePlans(ctx, func(r repository.Repository) error {
		if !d.Free {
			rows, err := r.ListPlans(ctx)
			if err != nil {
				return err
			}
			if slices.ContainsFunc(plansOf(rows), sells) != d.Selling {
				return entity.ErrOtherwise
			}
		}
		var free *model.Subscription
		if d.Free {
			free = &mapper.NewToModel([]int64{0}, status, plan, c.Now())[0]
		}
		reopened, err := r.SaveDecided(ctx, mapper.StatusesToModel(planless...), free, c.Now())
		if err != nil {
			return err
		}
		decided = int(reopened)
		for last := int64(0); ; {
			ids, err := r.ListOrganizationsWithoutRow(ctx, last, page)
			if err != nil || len(ids) == 0 {
				return err
			}
			// Another admin's answer that came first stands.
			n, err := r.Create(ctx, mapper.NewToModel(ids, status, plan, c.Now()))
			if err != nil {
				return err
			}
			decided, last = decided+n, ids[len(ids)-1]
		}
	})
	if err != nil {
		return 0, err
	}
	if decided > 0 {
		audit.SuccessFromContext(ctx, AuditDecide).Bool("free", d.Free).Int("organizations", decided).Msg("the organizations that were there before got their plan")
		c.ReadClosed(ctx)
		c.look() // some of them had a subscription that ended
	}
	return decided, nil
}
