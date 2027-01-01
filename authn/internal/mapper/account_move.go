// Copyright 2027 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mapper

import (
	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/authn/internal/view"
	"github.com/agentrq/agentrq-pro/internal/accountmove"
	"github.com/agentrq/agentrq/backend/addon"
)

// StayingToEntity are the lists the other add-ons say stay.
func StayingToEntity(lists []accountmove.Staying) []entity.Staying {
	out := make([]entity.Staying, len(lists))
	for i, l := range lists {
		out[i] = entity.Staying(l)
	}
	return out
}

// MoveStatusToEntity is how far the server says a move is.
func MoveStatusToEntity(s addon.AccountMoveStatus) entity.MoveStatus {
	return entity.MoveStatus{State: s.State, To: s.ToUserID, Why: s.Why}
}

// MovePreviewToView is a preview as the API answers it, with no list null.
func MovePreviewToView(p entity.MovePreview) view.MovePreviewResponse {
	out := view.MovePreviewResponse{Name: p.Name, Refusals: append([]string{}, p.Refusals...), Staying: make([]view.Staying, len(p.Staying)), LosesGitLab: p.LosesGitLab}
	for i, s := range p.Staying {
		out.Staying[i] = view.Staying(s)
	}
	return out
}

// MoveStatusToView is a move's state as the API answers it.
func MoveStatusToView(s entity.MoveStatus) view.MoveStatusResponse {
	out := view.MoveStatusResponse{State: s.State, Why: s.Why}
	if s.To != 0 {
		out.AccountID = monoflake.ID(s.To).String()
	}
	return out
}
