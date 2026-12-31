// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package handler

import (
	"net/http"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v3"

	"github.com/agentrq/agentrq-pro/authz"
)

// Every route of Billing is an admin's by the authorization add-on's table: a
// new one is added there too. That table goes by the organization worked in, so
// what a person founded is not in it: the controller looks at each itself.
func TestBillingIsAdminsOnly(t *testing.T) {
	app := fiber.New()
	Billing(Params{Controller: &fake{}})(app)
	routes := 0
	for _, r := range app.GetRoutes() {
		if r.Method == http.MethodHead {
			continue
		}
		routes++
		if strings.HasPrefix(r.Name, "founded_subscription:") {
			if authz.AdminOnly(r.Name) {
				t.Errorf("%s is refused to a founder who is a member where they work now", r.Name)
			}
		} else if !authz.AdminOnly(r.Name) {
			t.Errorf("%s %s (%q) is not in authz's table of the admins' routes", r.Method, r.Path, r.Name)
		}
	}
	if routes != len(BillingRoutes) {
		t.Errorf("%d routes of Billing, and %d names", routes, len(BillingRoutes))
	}
}
