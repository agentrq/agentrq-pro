// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package accountdatatest

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/internal/accountdata"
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
	may := func(_ context.Context, q addon.DataFileQuery) error {
		if q.Of != 7 {
			return addon.ErrNotFound
		}
		return nil
	}
	take := func(*gorm.DB, addon.DataFileImport) (addon.DataFileResult, error) {
		return addon.DataFileResult{Shown: []addon.DataList{{Label: "Book", Items: []string{"Emma"}}}}, nil
	}
	book := addon.DataFile{Kind: "book", Version: 1, Name: "a book", Where: "on the shelf", PerDay: 5, MayExport: may, MayImport: func(context.Context, addon.DataFileQuery) error { return nil }, Check: take, Write: take,
		Export: func(_ context.Context, _ addon.DataFileQuery, w addon.DataFileWriter) ([]addon.DataNote, error) {
			return nil, w.Set("title", "Emma")
		}}
	words := addon.AddOn{Name: "words", Block: "words", Defaults: []byte("enabled: false\n"), Build: func(addon.Host) (addon.Parts, error) {
		return addon.Parts{DataFiles: []addon.DataFile{book}, AccountData: &addon.AccountData{Version: 1, Check: bring(false), Write: bring(true),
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
	if status, file := ExportKind(s, alice, "book", accountdata.FormatID(7)); status != http.StatusOK || !strings.Contains(file, `"title":"Emma"`) {
		t.Errorf("a book: %d %s", status, file)
	}
	_, emma := ExportKind(s, alice, "book", accountdata.FormatID(7))
	if status, a := UploadKind(s, bob, "book", emma, false); status != http.StatusOK || len(a.Shown("Book")) != 1 || a.Shown("Pen") != nil {
		t.Errorf("a book, checked: %d %+v", status, a)
	}
	if a := ImportKind(s, bob, "book", emma); a.Import.Status != "done" {
		t.Errorf("a book, imported: %+v", a)
	}
	if status, _ := ExportKind(s, alice, "book", accountdata.FormatID(8)); status != http.StatusNotFound {
		t.Errorf("a book that is not: %d", status)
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
