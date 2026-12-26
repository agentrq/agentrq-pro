// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package license

import (
	"crypto/ed25519"
	"time"

	jwtv5 "github.com/golang-jwt/jwt/v5"
)

// Sign signs a license for server, of type Commercial, that ends at ends, or
// never when that is zero, and Trust has keys verified with k until restore
// is called. They are for the tests of the add-ons that need this one
// (authn/authntest): nothing in a server calls either.
func Sign(k ed25519.PrivateKey, server string, ends time.Time) (string, error) {
	c := claims{License: License{Type: Commercial, ServerName: server}}
	if !ends.IsZero() {
		c.ExpiresAt = jwtv5.NewNumericDate(ends)
	}
	return jwtv5.NewWithClaims(jwtv5.SigningMethodEdDSA, c).SignedString(k)
}

func Trust(k ed25519.PublicKey) (restore func()) {
	was := key
	key = k
	return func() { key = was }
}
