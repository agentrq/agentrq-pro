// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package entity

import "testing"

func TestCanSubscribe(t *testing.T) {
	can := map[Status]bool{StatusNone: true, StatusFree: true, StatusFreeEnded: true, StatusEnded: true}
	for s := StatusUnknown; s <= StatusFreeEnded; s++ {
		if got := (Subscription{Status: s}).CanSubscribe(); got != can[s] {
			t.Errorf("at %d: %v", s, got)
		}
		if (Subscription{Status: s, UnknownPrice: true}).CanSubscribe() {
			t.Errorf("at %d beside a subscription at another price", s)
		}
	}
}
