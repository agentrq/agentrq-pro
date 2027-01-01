// Copyright 2027 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mapper

import (
	"encoding/json"
	"testing"

	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/internal/accountmove"
	"github.com/agentrq/agentrq/backend/addon"
)

func TestAMoveAsTheAPIAnswersIt(t *testing.T) {
	for want, v := range map[string]any{
		`{"name":"Acme","refusals":[],"staying":[],"losesGitLab":false}`:                                   MovePreviewToView(entity.MovePreview{Name: "Acme"}),
		`{"name":"","refusals":["No."],"staying":[{"title":"Teams","names":["Crew"]}],"losesGitLab":true}`: MovePreviewToView(entity.MovePreview{LosesGitLab: true, Refusals: []string{"No."}, Staying: StayingToEntity([]accountmove.Staying{{Title: "Teams", Names: []string{"Crew"}}})}),
		`{"state":""}`: MoveStatusToView(MoveStatusToEntity(addon.AccountMoveStatus{})),
		`{"state":"failed","accountId":"00000000009","why":"Busy."}`: MoveStatusToView(MoveStatusToEntity(addon.AccountMoveStatus{State: addon.AccountMoveFailed, ToUserID: 9, Why: "Busy."})),
	} {
		if got, err := json.Marshal(v); err != nil || string(got) != want {
			t.Errorf("%s, %v, want %s", got, err, want)
		}
	}
}
