// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package entity

import "testing"

func TestAnImportErrorSaysWhy(t *testing.T) {
	if e := (&ImportError{Status: 409, Message: "An import is already running"}); e.Error() != e.Message {
		t.Errorf("Error() = %q", e.Error())
	}
}
