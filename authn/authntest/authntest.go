// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package authntest gives the tests of an add-on that needs the sign-in one a
// licensed one.
package authntest

import (
	"crypto/ed25519"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/authn"
	"github.com/agentrq/agentrq-pro/authn/internal/license"
	"github.com/agentrq/agentrq/backend/addon"
)

const server = "agentrq.example"

// AddOn is the sign-in add-on on a server whose license ends at ends, or
// never when that is zero. The add-ons' real key is not trusted while the
// test runs.
func AddOn(t testing.TB, ends time.Time) addon.AddOn {
	t.Helper()
	// Neither fails: crypto/rand never does, and the key is of the right kind.
	pub, priv, _ := ed25519.GenerateKey(nil)
	key, _ := license.Sign(priv, server, ends)
	t.Cleanup(license.Trust(pub))
	a := authn.AddOn
	a.Build = func(h addon.Host) (addon.Parts, error) {
		h.LicenseEdition, h.LicenseKey, h.LicenseNames = license.Commercial, key, []string{server}
		return authn.AddOn.Build(h)
	}
	return a
}
