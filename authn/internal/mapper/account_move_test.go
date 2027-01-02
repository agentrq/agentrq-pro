// Copyright 2027 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mapper

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/internal/accountmove"
	"github.com/agentrq/agentrq/backend/addon"
)

func TestAMoveAsTheAPIAnswersIt(t *testing.T) {
	for want, v := range map[string]any{
		`{"name":"Acme","refusals":[],"staying":[],"losesGitLab":false,"merges":[],"apart":[]}`:                                   MovePreviewToView(entity.MovePreview{Name: "Acme"}),
		`{"name":"","refusals":["No."],"staying":[{"title":"Teams","names":["Crew"]}],"losesGitLab":true,"merges":[],"apart":[]}`: MovePreviewToView(entity.MovePreview{LosesGitLab: true, Refusals: []string{"No."}, Staying: StayingToEntity([]accountmove.Staying{{Title: "Teams", Names: []string{"Crew"}}})}),
		`{"state":""}`: MoveStatusToView(MoveStatusToEntity(addon.AccountMoveStatus{})),
		`{"state":"failed","accountId":"00000000009","why":"Busy."}`: MoveStatusToView(MoveStatusToEntity(addon.AccountMoveStatus{State: addon.AccountMoveFailed, ToUserID: 9, Why: "Busy."})),
	} {
		if got, err := json.Marshal(v); err != nil || string(got) != want {
			t.Errorf("%s, %v, want %s", got, err, want)
		}
	}
}

// What the page is given of the merges is what it sends back, and the server
// gets the same as it said.
func TestMergesComeBackAsTheyWere(t *testing.T) {
	said := []addon.WorkspaceMerge{{WorkspaceID: 5, OtherID: 6, Name: "api", AllowsAll: true}, {WorkspaceID: 7, OtherID: 8, Name: "fix", ForkOfID: 5}}
	merges, apart := MergesToEntity(accountmove.Merges{
		Merged: []accountmove.Merge{{WorkspaceMerge: said[0], Says: []string{"Sends."}}, {WorkspaceMerge: said[1]}},
		Apart:  []accountmove.Kept{{Name: "web", Why: "Shared."}},
	})
	apart = append(apart, entity.Kept{Name: "supervisor", Why: "Shared.", OtherName: "Supervisor (Acme)"})
	page := MovePreviewToView(entity.MovePreview{Merges: merges, Apart: apart})
	got, err := json.Marshal(page)
	want := `{"name":"","refusals":[],"staying":[],"losesGitLab":false,"merges":[{"workspaceId":"00000000005","otherId":"00000000006","name":"api","allowsAll":true,"says":["Sends."]},` +
		`{"workspaceId":"00000000007","otherId":"00000000008","name":"fix","forkOfId":"00000000005","allowsAll":false,"says":[]}],"apart":[{"name":"web","why":"Shared."},{"name":"supervisor","why":"Shared.","otherName":"Supervisor (Acme)"}]}`
	if err != nil || string(got) != want {
		t.Errorf("%s, %v, want %s", got, err, want)
	}
	if back := MergesFromEntity(MergesFromView(page.Merges)); !slices.Equal(back, said) {
		t.Errorf("back came %+v, want %+v", back, said)
	}
}
