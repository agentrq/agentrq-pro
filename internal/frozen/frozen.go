// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package frozen is how an add-on by which others see into an account hears
// that the sign-in add-on closed one and keeps it.
package frozen

import (
	"sync/atomic"

	"gorm.io/gorm"
)

var on atomic.Pointer[func(tx *gorm.DB, accountID int64) error]

// On has f run in the transaction that closes, and keeps, the account of
// somebody removed or gone from an organization. Nil for none.
func On(f func(tx *gorm.DB, accountID int64) error) { on.Store(&f) }

// Tell runs what was asked for, about the account.
func Tell(tx *gorm.DB, accountID int64) error {
	if f := on.Load(); f != nil && *f != nil {
		return (*f)(tx, accountID)
	}
	return nil
}
