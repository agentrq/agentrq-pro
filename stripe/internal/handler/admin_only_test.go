// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package handler

import (
	"net/http"
	"testing"

	"github.com/gofiber/fiber/v3"

	"github.com/agentrq/agentrq-pro/authz"
)

// Every route of Billing is an admin's by the authorization add-on's table: a
// new one is added there too.
func TestBillingIsAdminsOnly(t *testing.T) {
	app := fiber.New()
	Billing(Params{Controller: &fake{}})(app)
	routes := 0
	for _, r := range app.GetRoutes() {
		if r.Method == http.MethodHead {
			continue
		}
		routes++
		if !authz.AdminOnly(r.Name) {
			t.Errorf("%s %s (%q) is not in authz's table of the admins' routes", r.Method, r.Path, r.Name)
		}
	}
	if routes != len(BillingRoutes) {
		t.Errorf("%d routes of Billing, and %d names", routes, len(BillingRoutes))
	}
}
