// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package limits

import (
	"context"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/limits/internal/controller"
	"github.com/agentrq/agentrq-pro/limits/internal/repository"
	"github.com/agentrq/agentrq/backend/addon"
)

// What the server, and the add-ons that have kinds, call in a transaction of
// theirs: each takes the repository on that transaction.

var (
	agents   = counted(controller.Agents, controller.CountAgents, controller.CountAgentsBy)
	machines = counted(controller.Machines, controller.CountMachines, controller.CountMachinesBy)
)

// counted is kind with its count, of one account and of each of several.
func counted(kind limit.Kind, count func(context.Context, repository.Repository, int64) (int64, error), each func(context.Context, repository.Repository, []int64) (map[int64]int64, error)) limit.Kind {
	kind.Count = func(tx *gorm.DB, account int64) (int64, error) {
		return count(repository.ContextOf(tx), repository.Within(tx), account)
	}
	kind.CountEach = func(tx *gorm.DB, accounts []int64) (map[int64]int64, error) {
		return each(repository.ContextOf(tx), repository.Within(tx), accounts)
	}
	return kind
}

// place is the limit.Keeper.
func place(tx *gorm.DB, account int64, others []int64, k limit.Kind) (places, over int64, err error) {
	planOf := func() (limit.Plan, error) { return limit.PlanOf(tx, account) }
	return controller.Place(repository.ContextOf(tx), repository.Within(tx), account, others, planOf, k.Key, func() (int64, error) { return k.Count(tx, account) })
}

// hooks ask for a place for what the server makes, in its transaction. They
// run while the add-on is off too, when every place is given.
var hooks = addon.Hooks{
	AgentStarting: func(tx *gorm.DB, s addon.AgentSession) error { return limit.Take(tx, s.UserID, agents) },
	ObjectCreated: func(tx *gorm.DB, o addon.Object) error {
		if !controller.IsMachine(o.Type) {
			return nil
		}
		return limit.Take(tx, o.UserID, machines)
	},
}
