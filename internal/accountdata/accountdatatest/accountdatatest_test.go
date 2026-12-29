// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package accountdatatest

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/addon/addontest"
	"github.com/agentrq/agentrq/backend/addon/servertest"
)

// An account's one word goes to another server, and a file changed on the way
// is refused there.
func TestAnAccountMoves(t *testing.T) {
	var written string
	bring := func(write bool) func(*gorm.DB, addon.AccountDataImport) (addon.AccountDataResult, error) {
		return func(_ *gorm.DB, in addon.AccountDataImport) (addon.AccountDataResult, error) {
			if string(in.Data) != `"hello"` {
				return addon.AccountDataResult{}, &addon.Refusal{Message: "no greeting", Reasons: []string{"no greeting"}}
			}
			if write {
				written = string(in.Data)
			}
			return addon.AccountDataResult{Counts: []addon.AccountDataCount{{Label: "Words", N: 1}}}, nil
		}
	}
	words := addon.AddOn{Name: "words", Block: "words", Defaults: []byte("enabled: false\n"), Build: func(addon.Host) (addon.Parts, error) {
		return addon.Parts{AccountData: &addon.AccountData{Version: 1, Check: bring(false), Write: bring(true),
			Export: func(context.Context, int64) (json.RawMessage, error) { return json.RawMessage(`"hello"`), nil }}}, nil
	}}
	s := servertest.Start(t, servertest.Options{AddOns: []addon.AddOn{words, addontest.SignInAddOn(), addontest.AccountsAddOn()}})
	const alice, bob = int64(482467435371298817), int64(482467435371298818)
	s.AddUser(alice, "Alice")
	s.AddUser(bob, "Bob")
	status, file := Export(s, alice)
	if status != http.StatusOK || Section(file, "words") != `"hello"` || Section(file, "others") != "" {
		t.Fatalf("exported %d %s", status, file)
	}
	if status, a := Upload(s, bob, WithSection(file, "words", `"bye"`), false); status != http.StatusUnprocessableEntity || len(a.Error.Reasons) != 1 {
		t.Errorf("another word: %d %+v", status, a)
	}
	if status, a := Upload(s, bob, file, false); status != http.StatusOK || a.Import.Status != "checked" || a.Counts()["Words"] != 1 || written != "" {
		t.Errorf("checked: %d %+v, wrote %q", status, a, written)
	}
	if a := Import(s, bob, file); a.Import.Status != "done" || written != `"hello"` {
		t.Errorf("imported: %+v, wrote %q", a, written)
	}
}
