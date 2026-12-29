// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package frozen

import (
	"errors"
	"testing"

	"gorm.io/gorm"
)

func TestTell(t *testing.T) {
	tx, refused := &gorm.DB{}, errors.New("refused")
	if err := Tell(tx, 1); err != nil {
		t.Fatal(err)
	}
	var told int64
	On(func(got *gorm.DB, id int64) error {
		if got != tx {
			t.Errorf("another transaction")
		}
		told = id
		return refused
	})
	if err := Tell(tx, 7); !errors.Is(err, refused) || told != 7 {
		t.Errorf("told %d, %v", told, err)
	}
	On(nil)
	if err := Tell(tx, 8); err != nil || told != 7 {
		t.Errorf("told %d, %v, want nobody told", told, err)
	}
}
