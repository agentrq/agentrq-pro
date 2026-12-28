// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"strings"
	"testing"
	"time"
)

// An export takes the account of whoever is signed in, so only the person who
// created an organization gets its data that way, and every admin is written.
func TestEmailsSayWhoCanExport(t *testing.T) {
	l := letter{Organization: "Team"}
	dated := l
	dated.DeletesAt = time.Date(2027, 2, 10, 12, 0, 0, 0, time.UTC)
	for name, body := range map[string]string{
		"ends first": second(endsFirst(l)), "ends soon": second(endsSoon(l)), "ended": second(ended(l)),
		"ended, with a date": second(ended(dated)), "deletes soon": second(deletesSoon(dated)),
	} {
		if !strings.Contains(body, "The person who created the organization can") || strings.Contains(body, "your account") {
			t.Errorf("%s: %s", name, body)
		}
	}
}

func second(_, body string) string { return body }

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
