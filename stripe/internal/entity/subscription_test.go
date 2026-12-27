// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package entity

import "testing"

// Only somebody who clearly has no plan is closed.
func TestClosed(t *testing.T) {
	for s := StatusUnknown; s <= StatusFreeEnded+1; s++ {
		want := s == StatusNone || s == StatusUnpaid || s == StatusEnded || s == StatusFreeEnded
		if s.Closed() != want {
			t.Errorf("status %d: closed %v", s, s.Closed())
		}
	}
	if ErrForged.Error() == "" {
		t.Error("an error with no text")
	}
}
