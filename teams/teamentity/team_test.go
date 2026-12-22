// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamentity

import "testing"

func TestTeamErrorIsItsMessage(t *testing.T) {
	if got := (&TeamError{Kind: TeamGone, Message: "no longer valid"}).Error(); got != "no longer valid" {
		t.Errorf("TeamError.Error returned %q, want its message", got)
	}
}

func TestTeamVersionErrorSaysToReload(t *testing.T) {
	if got := (&TeamVersionError{Version: 4}).Error(); got != "someone changed this team: reload it and try again" {
		t.Errorf("TeamVersionError.Error returned %q", got)
	}
}
