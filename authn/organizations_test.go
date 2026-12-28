// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package authn_test

import (
	"testing"

	"github.com/agentrq/agentrq-pro/authn"
)

// Another add-on tells a wait that took too long from a failure.
func TestLockedOut(t *testing.T) {
	for err, want := range map[error]bool{pgError("55P03"): true, pgError("23505"): false, nil: false} {
		if got := authn.LockedOut(err); got != want {
			t.Errorf("%v: %v", err, got)
		}
	}
}
