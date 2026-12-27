// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"errors"
	"strings"
	"testing"

	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq/backend/addon"
)

// fakeMover answers moved and err, or why it may not move.
type fakeMover struct {
	moved  entity.Moved
	there  bool
	err    error
	closed bool
}

func (f *fakeMover) TakeUnless(refuse error) (entity.Moved, error) {
	if refuse != nil {
		return entity.Moved{}, refuse
	}
	return f.moved, f.err
}

func (f *fakeMover) GiveBack() (entity.Moved, error) { return f.moved, f.err }
func (f *fakeMover) HaveMoved() (bool, error)        { return f.there, f.err }
func (f *fakeMover) Close()                          { f.closed = true }

const env = "PUT_BACK"

func TestTake(t *testing.T) {
	for name, c := range map[string]struct {
		fake  fakeMover
		ended bool
		want  []error
		log   string
	}{
		"moved":              {fakeMover{moved: entity.Moved{Accounts: 3, Deleted: 1, Done: true}}, false, nil, `"accounts":3,"deleted":1`},
		"moved before":       {fakeMover{}, false, nil, ""},
		"an older release":   {fakeMover{moved: entity.Moved{DroppedEmpty: true}}, false, nil, "an older release ran"},
		"an ended license":   {fakeMover{}, true, []error{ErrEnded, addon.ErrNotLicensed}, ""},
		"it cannot be moved": {fakeMover{err: errDown}, false, []error{ErrTake, errDown}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			log := logged(t)
			err := AccountsMove{Mover: &c.fake, RestoreEnv: env}.Take(c.ended)
			if (err != nil) != (len(c.want) > 0) {
				t.Errorf("err = %v", err)
			}
			for _, want := range c.want {
				if !errors.Is(err, want) {
					t.Errorf("err = %v, want %v", err, want)
				}
			}
			if got := log.String(); !strings.Contains(got, c.log) || (got == "") != (c.log == "") || c.fake.moved.Done && !strings.Contains(got, env) {
				t.Errorf("logged %s", got)
			}
		})
	}
}

// Only a server whose accounts have moved is told of the way back.
func TestWayBack(t *testing.T) {
	why := errors.New("no license")
	for name, c := range map[string]struct {
		fake fakeMover
		told bool
	}{"moved": {fakeMover{there: true}, true}, "not moved": {fakeMover{}, false}, "not known": {fakeMover{err: errDown}, false}} {
		err := AccountsMove{Mover: &c.fake, RestoreEnv: env, EnabledEnv: "ENABLED"}.WayBack(why)
		if !errors.Is(err, why) || errors.Is(err, errDown) != (c.fake.err != nil) || strings.Contains(err.Error(), env+"=true") != c.told ||
			strings.Contains(err.Error(), "with this add-on off (ENABLED unset") != c.told {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The database is closed once the accounts are back, and left open when they
// could not be put there.
func TestGiveBack(t *testing.T) {
	for want, f := range map[string]*fakeMover{
		`"accounts":3,"deleted":1`: {moved: entity.Moved{Accounts: 3, Deleted: 1, Done: true}}, "nothing was changed": {}, "": {err: errDown},
	} {
		log := logged(t)
		err := AccountsMove{Mover: f, RestoreEnv: env}.GiveBack()
		if !errors.Is(err, f.err) || f.err != nil && !errors.Is(err, ErrGiveBack) || f.closed != (f.err == nil) || !strings.Contains(log.String(), want) {
			t.Errorf("%v, closed: %v; logged %s", err, f.closed, log)
		}
	}
}
