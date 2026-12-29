// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package authz is the authorization add-on: each request of a signed-in
// person for an object, such as a workspace, is checked against the
// organization the object belongs to. The sign-in add-on, which it needs, has
// the organizations. A server built with it imports it for its init.
package authz

import (
	"fmt"
	"time"

	"github.com/agentrq/agentrq-pro/authn"
	"github.com/agentrq/agentrq-pro/authz/internal/controller"
	"github.com/agentrq/agentrq-pro/authz/internal/handler"
	"github.com/agentrq/agentrq-pro/authz/internal/model"
	"github.com/agentrq/agentrq-pro/authz/internal/repository"
	"github.com/agentrq/agentrq/backend/addon"
)

// AddOn is the add-on as it registers.
var AddOn = addon.AddOn{
	Name:       "authz",
	Block:      "authz",
	Defaults:   []byte("enabled: false\n"),
	EnabledEnv: "AGENTRQ_AUTHZ_ENABLED",
	Models:     []any{&model.Relation{}, &model.Fill{}},
	Sealed:     &addon.Sealed{}, // no table holds anything sealed
	Hooks:      hooks,
	Authorizes: true,
	Build:      build,
	Telemetry:  controller.Telemetry,
	License:    "PolyForm Noncommercial License 1.0.0",
	LicenseURL: "https://github.com/agentrq/agentrq-pro/blob/main/LICENSE.md",
	// Whom to ask for a commercial license.
	LicenseEmail:   "license@agentrq.com",
	LicenseSubject: "Commercial License for Authorization Add-on",
}

func init() { addon.Register(AddOn) }

// AdminOnly is whether, with this add-on on, only an admin of the organization
// goes through the route scope names.
func AdminOnly(scope string) bool { return controller.AdminOnly(scope) }

// authnBuilt is whether the sign-in add-on was built in this start; tests
// replace it.
var authnBuilt = authn.Built

// errAuthnOff is Build's answer when the sign-in add-on, which has the
// organizations, does not run. The server then starts without this one, and
// asks nothing. It checks no license itself: any key that covers one covers
// the other.
var errAuthnOff = fmt.Errorf("authz: the Sign-in add-on does not run, and it has the organizations; turn it on (authn.enabled, or AGENTRQ_AUTHN_ENABLED=true), with a valid license key. Until then everyone can do what they could without this add-on: %w", addon.ErrDependencyOff)

func build(h addon.Host) (addon.Parts, error) {
	if !authnBuilt() {
		return addon.Parts{}, errAuthnOff
	}
	c := controller.New(controller.Params{Repository: repository.New(h.DB), Count: h.Count, Now: time.Now})
	return addon.Parts{
		Authz: &addon.Authz{Check: handler.Check(c)},
		// Before the server listens, and after the sign-in add-on's, which
		// gives everyone their organization.
		Start: c.CatchUp,
	}, nil
}
