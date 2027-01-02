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

// MergesToEntity is what the server and the other add-ons say of the
// workspaces that would be merged, and of those that would not.
func MergesToEntity(m accountmove.Merges) ([]entity.Merge, []entity.Kept) {
	merges, apart := make([]entity.Merge, len(m.Merged)), make([]entity.Kept, len(m.Apart))
	for i, one := range m.Merged {
		merges[i] = entity.Merge{WorkspaceID: one.WorkspaceID, OtherID: one.OtherID, Name: one.Name, ForkOfID: one.ForkOfID, AllowsAll: one.AllowsAll, Says: one.Says}
	}
	for i, k := range m.Apart {
		apart[i] = entity.Kept{Name: k.Name, Why: k.Why}
	}
	return merges, apart
}

// MergesFromEntity are the merges as the server compares them with its own.
func MergesFromEntity(merges []entity.Merge) []addon.WorkspaceMerge {
	out := make([]addon.WorkspaceMerge, len(merges))
	for i, m := range merges {
		out[i] = addon.WorkspaceMerge{WorkspaceID: m.WorkspaceID, OtherID: m.OtherID, Name: m.Name, ForkOfID: m.ForkOfID, AllowsAll: m.AllowsAll}
	}
	return out
}

// MergesFromView are the merges a person agreed to, as the page sends back what
// it was given.
func MergesFromView(merges []view.Merge) []entity.Merge {
	out := make([]entity.Merge, len(merges))
	for i, m := range merges {
		out[i] = entity.Merge{
			WorkspaceID: monoflake.IDFromBase62(m.WorkspaceID).Int64(), OtherID: monoflake.IDFromBase62(m.OtherID).Int64(),
			Name: m.Name, ForkOfID: monoflake.IDFromBase62(m.ForkOfID).Int64(), AllowsAll: m.AllowsAll,
		}
	}
	return out
}

// MoveStatusToEntity is how far the server says a move is.
func MoveStatusToEntity(s addon.AccountMoveStatus) entity.MoveStatus {
	return entity.MoveStatus{State: s.State, To: s.ToUserID, Why: s.Why}
}

// MovePreviewToView is a preview as the API answers it, with no list null.
func MovePreviewToView(p entity.MovePreview) view.MovePreviewResponse {
	out := view.MovePreviewResponse{
		Name: p.Name, Refusals: append([]string{}, p.Refusals...), Staying: make([]view.Staying, len(p.Staying)), LosesGitLab: p.LosesGitLab,
		Merges: make([]view.Merge, len(p.Merges)), Apart: make([]view.Kept, len(p.Apart)),
	}
	for i, s := range p.Staying {
		out.Staying[i] = view.Staying(s)
	}
	for i, m := range p.Merges {
		out.Merges[i] = view.Merge{
			WorkspaceID: monoflake.ID(m.WorkspaceID).String(), OtherID: monoflake.ID(m.OtherID).String(),
			Name: m.Name, AllowsAll: m.AllowsAll, Says: append([]string{}, m.Says...),
		}
		if m.ForkOfID != 0 {
			out.Merges[i].ForkOfID = monoflake.ID(m.ForkOfID).String()
		}
	}
	for i, k := range p.Apart {
		out.Apart[i] = view.Kept(k)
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
