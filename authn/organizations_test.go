// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package authn

import "testing"

// Another add-on tells a wait that took too long from a failure.
func TestLockedOut(t *testing.T) {
	for err, want := range map[error]bool{pgError("55P03"): true, pgError("23505"): false, nil: false} {
		if got := LockedOut(err); got != want {
			t.Errorf("%v: %v", err, got)
		}
	}
}
