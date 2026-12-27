// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package authn

import (
	"context"
	"os"

	"github.com/agentrq/agentrq-pro/authn/internal/controller"
	"github.com/agentrq/agentrq-pro/authn/internal/repository"
	"github.com/agentrq/agentrq/backend/addon"
)

type err string

func (e err) Error() string { return string(e) }

const (
	// ErrRestoreEnv is a restoreEnv that is neither.
	ErrRestoreEnv err = restoreEnv + " is neither true nor false"
	// ErrRestored ends the start that put the accounts back.
	ErrRestored err = "the accounts were put back, and this server does not start: unset " + restoreEnv
)

// exit ends the process; a test replaces it.
var exit = os.Exit

func mover(h addon.Host) controller.Mover {
	return controller.NewMover(repository.NewTables(h.DB(context.Background()), h.LockAccounts))
}

func accountsMove(h addon.Host) controller.AccountsMove {
	return controller.AccountsMove{Mover: mover(h), RestoreEnv: restoreEnv, EnabledEnv: enabledEnv}
}

// giveBack puts the accounts back in the server's table and ends the process.
func giveBack(h addon.Host) error {
	if err := accountsMove(h).GiveBack(); err != nil {
		return err
	}
	exit(0)
	return ErrRestored
}
