// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"fmt"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/mapper"
	"github.com/agentrq/agentrq-pro/stripe/internal/repository"
)

// free is the plan only an admin gives. It is never deleted: that it is there
// says that this is no first start.
var free = entity.Plan{ID: entity.PlanFree, Name: "Free", Kind: entity.PlanGiven, State: entity.PlanOffSale, Position: 1}

// others are the plans a server starts with beside it. Pro waits for an admin
// to put it on sale. From then on the plans are what the admins make of them.
var others = []entity.Plan{{
	ID: entity.PlanPro, Name: "Pro", Kind: entity.PlanSold, State: entity.PlanDraft, Position: 2, TrialDays: 14, AgentsIncluded: 10, AgentsMost: 500,
	SeatMonth: 2000, SeatYear: 20000, AgentMonth: 100, AgentYear: 1000,
}}

// firstPlans makes the plans a server starts with, at its first start alone:
// one that an admin deleted later stays deleted. Of several servers that start
// at once, one makes them.
func (c *controller) firstPlans(ctx context.Context) error {
	err := c.Repository.Transaction(ctx, func(r repository.Repository) error {
		first, err := r.CreatePlan(ctx, mapper.PlanToModel(free, c.Now()))
		if err != nil || !first {
			return err
		}
		for _, p := range others {
			if _, err := r.CreatePlan(ctx, mapper.PlanToModel(p, c.Now())); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("make the first plans: %w", err)
	}
	return nil
}
