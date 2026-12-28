// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"errors"
	"fmt"
	"testing"
)

// Only another transaction's doing is one a new transaction gets past.
func TestWrittenMeanwhile(t *testing.T) {
	for err, want := range map[error]bool{
		pgError("40001"): true, fmt.Errorf("saving: %w", pgError("40P01")): true,
		pgError("23505"): false, errors.New("40001"): false, nil: false,
	} {
		if got := WrittenMeanwhile(err); got != want {
			t.Errorf("%v: %v", err, got)
		}
	}
}

func TestLockedOut(t *testing.T) {
	for err, want := range map[error]bool{pgError("55P03"): true, fmt.Errorf("holding: %w", pgError("55P03")): true, pgError("40001"): false, nil: false} {
		if got := LockedOut(err); got != want {
			t.Errorf("%v: %v", err, got)
		}
	}
}
