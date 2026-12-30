// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package accountdatatest moves an account from one test server to another, by
// the routes a person's browser calls.
package accountdatatest

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"time"

	"github.com/agentrq/agentrq/backend/addon/servertest"
)

// Answer is what the server says of an import.
type Answer struct {
	Import struct {
		Status string
		// Approval stands for what a check showed.
		Approval string
		Counts   struct {
			Workspaces, Tasks, Unchanged int
			Skipped                      []string
			ActiveTriggers               []string
			AddOns                       []struct {
				Label string
				Count int
			}
			// Shown and AgentTexts are what an add-on's file has the person see.
			Shown []struct {
				Label string
				Items []string
			}
			AgentTexts []struct{ Kind, Title, Text string }
		}
		Reasons []string
		// AddOnNotes are what the add-ons have to say of it.
		AddOnNotes []struct{ Text string }
	}
	Error struct{ Reasons []string }
}

// Counts are the add-ons' counts, by their labels.
func (a Answer) Counts() map[string]int {
	out := map[string]int{}
	for _, c := range a.Import.Counts.AddOns {
		out[c.Label] = c.Count
	}
	return out
}

// Shown is what the add-ons have the person see under label.
func (a Answer) Shown(label string) []string {
	for _, l := range a.Import.Counts.Shown {
		if l.Label == label {
			return l.Items
		}
	}
	return nil
}

// Export is the file of user's data export, unpacked, or with a status other
// than 200 what the server answered.
func Export(s *servertest.Server, user int64) (int, string) {
	return download(s, user, "/account/export")
}

// ExportKind is the file of an add-on's own kind, of the thing of, as Export.
func ExportKind(s *servertest.Server, user int64, kind, of string) (int, string) {
	return download(s, user, "/data/"+kind+"/export?of="+of)
}

func download(s *servertest.Server, user int64, path string) (int, string) {
	status, raw := s.Call(user, http.MethodGet, path, "")
	if zr, err := gzip.NewReader(strings.NewReader(raw)); err == nil {
		file, _ := io.ReadAll(zr)
		raw = string(file)
	}
	return status, raw
}

// Section is the data of a section of file, "" when it has none.
func Section(file, name string) string {
	var f struct {
		Sections map[string]struct{ Data json.RawMessage }
	}
	_ = json.Unmarshal([]byte(file), &f)
	return string(f.Sections[name].Data)
}

// WithSection is file with data for a section's.
func WithSection(file, name, data string) string {
	return strings.Replace(file, Section(file, name), data, 1)
}

// accounts is where an account's file goes.
const accounts = "/account/import"

// Upload sends file as an import of user's: to be checked, or approved, once a
// check has shown what is approved.
func Upload(s *servertest.Server, user int64, file string, approve bool) (int, Answer) {
	return uploadTo(s, user, accounts, file, approve)
}

// UploadKind sends a file of an add-on's own kind, that makes a new thing, as
// Upload.
func UploadKind(s *servertest.Server, user int64, kind, file string, approve bool) (int, Answer) {
	return uploadTo(s, user, "/data/"+kind+"/import", file, approve)
}

func uploadTo(s *servertest.Server, user int64, path, file string, approve bool) (int, Answer) {
	if !approve {
		return upload(s, user, path, file)
	}
	_, shown := upload(s, user, path, file)
	return upload(s, user, path+"?confirm=true&approval="+url.QueryEscape(shown.Import.Approval), file)
}

func upload(s *servertest.Server, user int64, path, file string) (int, Answer) {
	var body bytes.Buffer
	zw := gzip.NewWriter(&body)
	_, _ = zw.Write([]byte(file))
	_ = zw.Close()
	r := httptest.NewRequest(http.MethodPost, servertest.Origin+"/api/v1"+path, &body)
	s.SignIn(r, user)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w.Code, answer(w.Body.String())
}

func answer(raw string) (a Answer) {
	_ = json.Unmarshal([]byte(raw), &a)
	return a
}

// Import approves file and waits up to a minute for the import to end. A file
// that is refused at once has no Import.Status.
func Import(s *servertest.Server, user int64, file string) Answer {
	return importTo(s, user, accounts, file)
}

// ImportKind is Import of a file of an add-on's own kind.
func ImportKind(s *servertest.Server, user int64, kind, file string) Answer {
	return importTo(s, user, "/data/"+kind+"/import", file)
}

func importTo(s *servertest.Server, user int64, path, file string) Answer {
	status, a := uploadTo(s, user, path, file, true)
	for end := time.Now().Add(time.Minute); status == http.StatusAccepted && (a.Import.Status == "queued" || a.Import.Status == "running") && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		// One that failed waits minutes for its next attempt: here it is due at once.
		s.DB().Table("account_import_jobs").Where("finished_at IS NULL AND claimed_at > ?", time.Now().UTC()).UpdateColumn("claimed_at", nil)
		_, raw := s.Call(user, http.MethodGet, path, "")
		a = answer(raw)
	}
	return a
}
