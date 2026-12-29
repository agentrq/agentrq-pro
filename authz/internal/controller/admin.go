// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

// adminOnly are the routes of an organization's administration, by name. Who
// is in it, and leaving it, are every member's and not here.
var adminOnly = map[string]bool{
	// Billing.
	"billing:read":            true,
	"billing:refresh":         true,
	"billing_checkout:create": true,
	"billing_portal:create":   true,
	"billing_payment:read":    true,
	"billing_change:preview":  true,
	"billing_change:create":   true,
	"billing_change:delete":   true,
	// Inviting.
	"organization_invitation:list":   true,
	"organization_invitation:create": true,
	"organization_invitation:send":   true,
	"organization_invitation:delete": true,
	// Roles, and removing somebody.
	"organization_member:update": true,
	"organization_member:delete": true,
	// Renaming and deleting the organization.
	"organization:update": true,
	"organization:delete": true,
}

// AdminOnly is whether only an admin of the organization goes through the
// route scope names.
func AdminOnly(scope string) bool { return adminOnly[scope] }
