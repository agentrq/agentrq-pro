// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package entity

import "testing"

func TestErrorsReadAsTheirText(t *testing.T) {
	if ErrNoAnswer.Error() != "no clear answer from Stripe" {
		t.Error(ErrNoAnswer)
	}
}
