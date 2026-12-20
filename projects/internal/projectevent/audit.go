// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectevent

import (
	"context"

	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq/backend/audit"
)

// AuditPanoShare writes the audit line of a Pano doc a link shared with the
// team on the way: the same change AgentRQ's own share is, audited the same.
func AuditPanoShare(ctx context.Context, teamID, docID int64) {
	audit.SuccessFromContext(ctx, audit.PanoShare).Str("pano_doc_id", monoflake.ID(docID).String()).
		Str("team_id", monoflake.ID(teamID).String()).Msg("team access changed")
}
