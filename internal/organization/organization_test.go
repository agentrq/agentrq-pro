// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package organization

import (
	"errors"
	"slices"
	"testing"

	"gorm.io/gorm"
)

func TestOrganizations(t *testing.T) {
	down := errors.New("down")
	of := func(account int64) (int64, []int64) {
		t.Helper()
		id, err := Of(nil, account)
		if err != nil {
			t.Fatal(err)
		}
		all, err := Accounts(nil, id)
		if err != nil {
			t.Fatal(err)
		}
		return id, all
	}
	if id, all := of(7); id != 7 || !slices.Equal(all, []int64{7}) {
		t.Errorf("without organizations: %d of %v", id, all)
	}
	Have(&Reader{
		Of: func(_ *gorm.DB, account int64) (int64, error) {
			switch account {
			case 7, 8:
				return 100, nil
			case 404:
				return 0, down
			}
			return 0, nil
		},
		Accounts: func(_ *gorm.DB, organization int64) ([]int64, error) {
			switch organization {
			case 100:
				return []int64{7, 8}, nil
			case 404:
				return nil, down
			}
			return nil, nil
		},
	})
	t.Cleanup(func() { Have(nil) })
	if id, all := of(7); id != 100 || !slices.Equal(all, []int64{7, 8}) {
		t.Errorf("in one: %d of %v", id, all)
	}
	if id, all := of(9); id != 9 || !slices.Equal(all, []int64{9}) {
		t.Errorf("in none: %d of %v", id, all)
	}
	if _, err := Of(nil, 404); !errors.Is(err, down) {
		t.Errorf("unread: %v", err)
	}
	if _, err := Accounts(nil, 404); !errors.Is(err, down) {
		t.Errorf("unread members: %v", err)
	}
}
