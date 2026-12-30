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

func TestImportedWorkInWords(t *testing.T) {
	some := ImportedWork{Issues: 1}.Add(ImportedWork{Issues: 1, Entries: 1, Chosen: 3})
	for want, w := range map[string]ImportedWork{"nothing in the projects": {}, "2 issues, 1 line of history, 3 projects to lead or issues to do": some} {
		if got := w.String(); got != want {
			t.Errorf("%+v is %q, want %q", w, got, want)
		}
	}
}
