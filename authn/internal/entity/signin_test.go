// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package entity

import "testing"

// A provider an admin names google is not Google.
func TestKey(t *testing.T) {
	for p, want := range map[Provider]string{
		{Method: MethodGoogle}:               "google",
		{Method: MethodGitHub}:               "github",
		{Method: MethodOAuth2, ID: "google"}: "oauth2:google",
	} {
		if got := p.Key(); got != want {
			t.Errorf("%+v: %q, want %q", p, got, want)
		}
	}
}
