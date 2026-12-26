// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package authn

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"time"

	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/authn/internal/repository"
	"github.com/agentrq/agentrq/backend/addon"
)

type err string

func (e err) Error() string { return string(e) }

const (
	// restoreEnv makes a start put the accounts back where a release without
	// the add-on reads them, and end there, serving nothing.
	restoreEnv = "AGENTRQ_AUTHN_RESTORE_ACCOUNTS"

	// ErrRestoreEnv is a restoreEnv that is neither.
	ErrRestoreEnv err = restoreEnv + " is neither true nor false"
	// ErrRestored ends the start that put the accounts back.
	ErrRestored err = "the accounts were put back, and this server does not start: unset " + restoreEnv
)

// exit ends the process; a test replaces it.
var exit = os.Exit

func restoring(value string) bool {
	on, _ := strconv.ParseBool(value)
	return on
}

// turnedOnBy is the variable that turns the add-on on, given restoreEnv's
// value: that one itself when it is true, so that it never starts a server
// that serves instead of putting the accounts back.
func turnedOnBy(restore string) string {
	if restoring(restore) {
		return restoreEnv
	}
	return enabledEnv
}

func mover(h addon.Host) repository.Mover {
	return repository.Mover{DB: h.DB(context.Background()), Lock: h.LockAccounts}
}

// takeAccounts moves the server's accounts into the add-on's table, at the
// first start with it on.
func takeAccounts(h addon.Host) error {
	began := time.Now()
	moved, err := mover(h).Take()
	if err != nil {
		return fmt.Errorf("move the accounts: %w", err)
	}
	if moved.DroppedEmpty {
		zlog.Warn().Msg("[authn] an older release ran after the accounts were moved and made a users table again; nobody but root was in it, so it was dropped. Stop every instance of the older release")
	}
	if moved.Done {
		zlog.Info().Int64("accounts", moved.Accounts).Int64("deleted", moved.Deleted).Dur("took", time.Since(began)).
			Msg("[authn] moved the accounts to addon_authn_users and dropped the users table; to go back to an older release, put them back first: " + restoreEnv)
	}
	return nil
}

// giveBack puts the accounts back in the server's table and ends the process.
// It asks for no license: a server must be able to go back without one.
func giveBack(h addon.Host) error {
	ctx := context.Background()
	moved, err := mover(h).GiveBack()
	if err != nil {
		return fmt.Errorf("put the accounts back: %w", err)
	}
	if moved.Done {
		zlog.Info().Int64("accounts", moved.Accounts).Int64("deleted", moved.Deleted).
			Msg("[authn] put the accounts back in the users table; start the older release now, without " + restoreEnv)
	} else {
		zlog.Info().Msg("[authn] the accounts are in the users table already; nothing was changed")
	}
	// Closed, a SQLite database is one file again, for the older release.
	if conns, err := h.DB(ctx).DB(); err == nil {
		_ = conns.Close()
	}
	exit(0)
	return ErrRestored
}
