// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package entity

import "testing"

// Free cannot be bought, and Pro not before an admin has put it on sale.
func TestFirstPlans(t *testing.T) {
	plans := FirstPlans()
	if len(plans) != 2 || plans[0].ID != PlanFree || plans[0].Kind != PlanGiven || plans[0].State != PlanOffSale || plans[0].SeatMonth != 0 {
		t.Fatalf("%+v", plans)
	}
	if pro := plans[1]; pro.ID != PlanPro || pro.Kind != PlanSold || pro.State != PlanDraft || pro.SeatMonth != 2000 || pro.SeatYear != 20000 || pro.AgentMonth != 100 || pro.AgentYear != 1000 {
		t.Errorf("%+v", pro)
	}
}
