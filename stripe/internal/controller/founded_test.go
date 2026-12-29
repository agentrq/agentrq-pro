// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"errors"
	"strings"
	"testing"
)

// In an organization somebody founded beside their Personal one, the founder's
// account is one of its own: names and emails are still the person's, and the
// person is told first that the data is deleted.
func TestCanceledInAFoundedOrganization(t *testing.T) {
	w := canceled(t, true)
	// 10's account there is 510, and 9 is an admin beside them.
	must(t, w.db.Exec("UPDATE addon_authn_members SET id = 510, founded = ? WHERE organization_id = 1 AND user_id = 10", true).Error)
	w.member(t, 1, 9, 1)

	// Both emails say when the data is deleted, which its founder hears first.
	got := w.told(t, 0)
	if len(got) != 2 || !strings.HasPrefix(got[0], "10: ") || !strings.HasPrefix(got[1], "9: ") {
		t.Errorf("the end is told %q", got)
	}
	if !strings.Contains(w.bodies[0], `"Person 10’s organization"`) {
		t.Errorf("it is not called by its founder: %s", w.bodies[0])
	}
	if account, err := w.repo.AccountOf(ctx, 1); err != nil || account != 510 {
		t.Errorf("the founder's account is %d, %v", account, err)
	}
	w.repo.fails = "OrganizationOf"
	if err := w.tell(ctx, 1, letter{DeletesAt: now.Add(day)}, func(letter) (string, string) { return "", "" }, now.Add(later), &round{}); !errors.Is(err, down) {
		t.Errorf("told without knowing whose it is: %v", err)
	}
}
