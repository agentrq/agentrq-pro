// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"errors"
	"fmt"
	"time"

	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/authn/internal/model"
	"github.com/agentrq/agentrq/backend/addon"
)

const (
	// ErrEnded is a license in its days of grace, which starts no move.
	ErrEnded err = "the license has ended, and the accounts move only with one that is valid today, so nothing was moved. Renew it; until then only root can sign in, and the release you ran before, with the add-on off, still signs everyone in"
	// ErrTake is a start that could not move the accounts, and ErrGiveBack
	// one that could not put them back.
	ErrTake     err = "move the accounts"
	ErrGiveBack err = "put the accounts back"
)

type (
	// Mover moves the server's accounts between its own table and the
	// add-on's, as repository.Mover does.
	Mover interface {
		TakeUnless(refuse error) (model.Moved, error)
		GiveBack() (model.Moved, error)
		HaveMoved() (bool, error)
		Close()
	}

	// AccountsMove is where the server's accounts are kept.
	AccountsMove struct {
		Mover Mover
		// RestoreEnv is the variable that has a start put them back, and
		// EnabledEnv the one that turns the add-on on.
		RestoreEnv, EnabledEnv string
	}
)

// Take moves the server's accounts into the add-on's table, at the first
// start with it on. With a license that has ended it moves none, and the
// server starts without the add-on.
func (m AccountsMove) Take(ended bool) error {
	began := time.Now()
	var refuse error
	if ended {
		refuse = fmt.Errorf("authn: %w: %w", ErrEnded, addon.ErrNotLicensed)
	}
	moved, err := m.Mover.TakeUnless(refuse)
	if errors.Is(err, addon.ErrNotLicensed) {
		return err
	}
	if err != nil {
		return fmt.Errorf("%w: %w", ErrTake, err)
	}
	if moved.DroppedEmpty {
		zlog.Warn().Msg("[authn] an older release ran after the accounts were moved and made a users table again; nobody but root was in it, so it was dropped. Stop every instance of the older release")
	}
	if moved.Done {
		zlog.Info().Int64("accounts", moved.Accounts).Int64("deleted", moved.Deleted).Dur("took", time.Since(began)).
			Msg("[authn] moved the accounts to addon_authn_users and dropped the users table; to go back to an older release, put them back first: " + m.RestoreEnv)
	}
	return nil
}

// WayBack adds to err, why the add-on does not run, how a server whose
// accounts have moved goes on without it. The server logs err, and shows it on
// the admin page.
func (m AccountsMove) WayBack(err error) error {
	moved, e := m.Mover.HaveMoved()
	if e != nil || !moved {
		return errors.Join(err, e)
	}
	return fmt.Errorf("%w. The accounts have moved to the add-on, so only root can sign in until it has a license. To go on without one, start once with "+
		m.RestoreEnv+"=true, which puts them back, then start a release built on agentrq v0.30.0 or earlier with this add-on off ("+
		m.EnabledEnv+" unset, and Enabled off in the Sign-in block): it signs people in by itself", err)
}

// GiveBack puts the accounts back in the server's table, and closes the
// database for the process to end. It asks for no license: a server must be
// able to go back without one.
func (m AccountsMove) GiveBack() error {
	moved, err := m.Mover.GiveBack()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrGiveBack, err)
	}
	if moved.Done {
		zlog.Info().Int64("accounts", moved.Accounts).Int64("deleted", moved.Deleted).
			Msg("[authn] put the accounts back in the users table; start the older release now, without " + m.RestoreEnv)
	} else {
		zlog.Info().Msg("[authn] the accounts are in the users table already; nothing was changed")
	}
	m.Mover.Close()
	return nil
}
