// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package organization is how an add-on learns which accounts are of one
// organization, from the sign-in add-on, which keeps them and which it does not
// import. On a server without organizations each account is one of its own.
package organization

import (
	"sync/atomic"

	"gorm.io/gorm"
)

// Reader reads the organizations, in the transaction it is given.
type Reader struct {
	// Of is the organization the account is in, 0 for none.
	Of func(db *gorm.DB, account int64) (int64, error)
	// Accounts are those of its members, one each.
	Accounts func(db *gorm.DB, organization int64) ([]int64, error)
}

var reader atomic.Pointer[Reader]

// Have has r be asked from now on. Nil is a server without organizations.
func Have(r *Reader) { reader.Store(r) }

// Of is the organization the account is in. An account in none is alone, and
// its own id stands for that.
func Of(db *gorm.DB, account int64) (int64, error) {
	r := reader.Load()
	if r == nil {
		return account, nil
	}
	id, err := r.Of(db, account)
	if err == nil && id == 0 {
		id = account
	}
	return id, err
}

// Accounts are those of the organization's members, as Of names it.
func Accounts(db *gorm.DB, organization int64) ([]int64, error) {
	if r := reader.Load(); r != nil {
		if all, err := r.Accounts(db, organization); err != nil || len(all) > 0 {
			return all, err
		}
	}
	return []int64{organization}, nil
}
