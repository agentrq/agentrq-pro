// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package retrytx

import (
	"testing"
	"time"
)

// Limit makes Run try n times and wait for its turn no longer than wait,
// until the test ends.
func Limit(t *testing.T, n int, wait time.Duration) {
	oldTries, oldWait := tries, turnWait
	tries, turnWait = n, wait
	t.Cleanup(func() { tries, turnWait = oldTries, oldWait })
}
