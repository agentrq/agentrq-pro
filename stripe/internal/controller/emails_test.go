// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"strings"
	"testing"
)

// A name is written as it was chosen: a mark in it gets no backslash.
func TestEmailsWriteTheNameAsChosen(t *testing.T) {
	l := letter{Organization: `The "A" Team`}
	for name, write := range map[string]email{
		"ends first": endsFirst, "ends soon": endsSoon, "trial": trialEnds, "renews": renews, "cancelled": cancelled, "can take back": canTakeBack, "begun": begun,
		"stays free": staysFree, "ended": ended, "deletes soon": deletesSoon, "kept": keptAfterAll,
	} {
		if _, body := write(l); !strings.Contains(body, `organization "The "A" Team"`) {
			t.Errorf("%s: %s", name, body)
		}
	}
}
