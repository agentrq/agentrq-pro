// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectmapper

import (
	"testing"

	"github.com/agentrq/agentrq/backend/storedlink"
)

// A person's picture saved at a bucket that is private now is shown from the
// server.
func TestAPictureSavedAtTheBucketMoves(t *testing.T) {
	storedlink.SetMoves(storedlink.Move{From: "https://s3/b", To: "https://app/storage"})
	defer storedlink.SetMoves()
	if got := fromTeamOwner(1, "n", "https://s3/b/avatars/u-1/a.png").Picture; got != "https://app/storage/avatars/u-1/a.png" {
		t.Errorf("picture %q", got)
	}
}
