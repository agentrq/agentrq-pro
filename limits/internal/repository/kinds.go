// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/limits/internal/model"
	"github.com/agentrq/agentrq/backend/addon"
)

var agentsAndMachines = limit.Category{Title: "Agents and machines", Help: "What an organization may run and connect. Lowering a limit stops and removes nothing."}

// Agents are those starting or running on a machine, as the server's license
// counts them. One that is away is not among them: it waits to be started
// again, or its machine has not been heard from for half an hour. Neither is
// refused as it comes back, for it was let start already.
var Agents = limit.Kind{Key: "agents", Label: "Active agents", Help: "Agents that AgentRQ started on a machine, while they start or run.", Free: "Stop", Note: "An agent on a machine that does not answer counts too: removing that machine frees its place at once.", Category: agentsAndMachines, Order: 10, Count: func(tx *gorm.DB, account int64) (n int64, err error) {
	return n, tx.Model(&model.Session{}).Where("user_id = ? AND status IN ? AND kind <> ?", account, model.ActiveStatuses, model.SignInKind).Count(&n).Error
}}

// Machines are those connected to the account, online or not.
var Machines = limit.Kind{Key: "machines", Label: "Machines", Help: "Machines connected to an organization, online or not.", Free: "Remove", Category: agentsAndMachines, Order: 20, Count: func(tx *gorm.DB, account int64) (n int64, err error) {
	return n, tx.Model(&model.Machine{}).Where("user_id = ?", account).Count(&n).Error
}}

// Data is how many days a finished task is kept that nobody touches.
var Data = limit.Kind{Key: "data", Label: "Data kept", Unit: "days", Help: "Finished tasks that nobody touched for longer are deleted once a day, with their messages and files. Nothing else is. A task that a doc links to, or whose file a doc shows, stays; any other link to a deleted file stops working. Files on the server's own disk still go after 7 days, unless that setting was changed.", Least: 1, Deletes: true,
	Category: limit.Category{Title: "Data", Help: "How long finished work is kept."}, Order: 50}

// Hooks ask for a place for what the server makes, in its transaction. They
// run while the add-on is off too, when every place is given.
var Hooks = addon.Hooks{
	AgentStarting: func(tx *gorm.DB, s addon.AgentSession) error { return limit.Take(tx, s.UserID, Agents) },
	ObjectCreated: func(tx *gorm.DB, o addon.Object) error {
		if o.Type != addon.ObjectMachine {
			return nil
		}
		return limit.Take(tx, o.UserID, Machines)
	},
}
