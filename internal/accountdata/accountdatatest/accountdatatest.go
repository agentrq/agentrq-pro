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

// Upload sends file as an import of user's: to be checked, or approved, once a
// check has shown what is approved.
func Upload(s *servertest.Server, user int64, file string, approve bool) (int, Answer) {
	if !approve {
		return upload(s, user, file, "")
	}
	_, shown := upload(s, user, file, "")
	return upload(s, user, file, "?confirm=true&approval="+url.QueryEscape(shown.Import.Approval))
}

func upload(s *servertest.Server, user int64, file, query string) (int, Answer) {
	var body bytes.Buffer
	zw := gzip.NewWriter(&body)
	_, _ = zw.Write([]byte(file))
	_ = zw.Close()
	r := httptest.NewRequest(http.MethodPost, servertest.Origin+"/api/v1/account/import"+query, &body)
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
	status, a := Upload(s, user, file, true)
	for end := time.Now().Add(time.Minute); status == http.StatusAccepted && (a.Import.Status == "queued" || a.Import.Status == "running") && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		_, raw := s.Call(user, http.MethodGet, "/account/import", "")
		a = answer(raw)
	}
	return a
}
