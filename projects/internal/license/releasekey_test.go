// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

//go:build !agentrq_qa

package license

import "testing"

// Only a server built with -tags agentrq_qa verifies with the QA key.
func TestABuildWithoutTheQATagVerifiesWithTheRealKey(t *testing.T) {
	if !key.Equal(mustPublicKey(publicKey)) {
		t.Fatal("key is not the add-ons' public key")
	}
}

// A release names its key as the published key's line ends, which a log
// reader compares.
func TestAReleaseNamesThePublishedKey(t *testing.T) {
	if got := PublicKey(); got != "3nRoXeRq1SyPoKMKAyCv28CNkN6kp802wXncZMCM1mw=" {
		t.Fatalf("PublicKey() = %q", got)
	}
}
