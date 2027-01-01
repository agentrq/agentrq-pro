// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"

	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/limits/internal/model"
	"github.com/agentrq/agentrq-pro/limits/internal/repository"
	"github.com/agentrq/agentrq/backend/addon"
)

var agentsAndMachines = limit.Category{Title: "Agent connections and machines", Help: "What each user may run and connect. Lowering a limit stops and removes nothing."}

// The limits' own kinds. The root gives those of places their counts, on the
// transaction that makes the thing.
var (
	// Agents are those starting or running on a machine, as the server's
	// license counts them. One that is away is not among them: it waits to be
	// started again, or its machine has not been heard from for half an hour.
	// Neither is refused as it comes back, for it was let start already.
	Agents = limit.Kind{Key: limit.Agents, Label: "Active agent connections", Help: "Agents that AgentRQ started on a machine, while they start or run.", Free: "Stop", Else: "remove the machine of one that does not answer", Category: agentsAndMachines, Order: 10}
	// Machines are those connected to the account, online or not.
	Machines = limit.Kind{Key: "machines", Label: "Machines", Help: "Machines a user has connected, online or not.", Free: "Remove", Category: agentsAndMachines, Order: 20}
	// DataKept is how many days a finished task is kept that nobody touches.
	DataKept = limit.Kind{Key: "data", Label: "Data kept", Unit: "days", Help: "Finished tasks that nobody touched for longer are deleted once a day, with their messages and files. Nothing else is. A task that a doc links to, or whose file a doc shows, stays; any other link to a deleted file stops working. Files on the server's own disk still go after 7 days, unless that setting was changed.", Least: 1, Deletes: true,
		Category: limit.Category{Title: "Data", Help: "How long finished work is kept."}, Order: 50}
)

// CountAgents is how many agents account has.
func CountAgents(ctx context.Context, r repository.Repository, account int64) (int64, error) {
	return r.CountSessions(ctx, account, model.ActiveStatuses, model.SignInKind)
}

// CountAgentsBy is CountAgents of each of accounts that has any.
func CountAgentsBy(ctx context.Context, r repository.Repository, accounts []int64) (map[int64]int64, error) {
	return r.CountSessionsBy(ctx, accounts, model.ActiveStatuses, model.SignInKind)
}

// CountMachines is how many machines account has.
func CountMachines(ctx context.Context, r repository.Repository, account int64) (int64, error) {
	return r.CountMachines(ctx, account)
}

// CountMachinesBy is CountMachines of each of accounts that has any.
func CountMachinesBy(ctx context.Context, r repository.Repository, accounts []int64) (map[int64]int64, error) {
	return r.CountMachinesBy(ctx, accounts)
}

// IsMachine is whether what the server made, of type t, takes a machine's
// place.
func IsMachine(t addon.ObjectType) bool { return t == addon.ObjectMachine }
