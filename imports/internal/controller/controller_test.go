// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/imports/internal/entity"
	"github.com/agentrq/agentrq-pro/imports/internal/model"
	"github.com/agentrq/agentrq/backend/addon"
)

// importError is err as the *entity.ImportError it must be.
func importError(t *testing.T, err error) *entity.ImportError {
	t.Helper()
	var ie *entity.ImportError
	if !errors.As(err, &ie) {
		t.Fatalf("err = %v, not an import error", err)
	}
	return ie
}

// Not yet approved, an upload is checked and answered, and nothing is kept.
func TestAnUploadIsCheckedForApproval(t *testing.T) {
	r := newRig(t, Settings{MaxImportsPerDay: 2})
	imp, err := r.Import(context.Background(), owner, gz(t, export), false)
	if err != nil || imp.ID != 0 || imp.Status != entity.JobChecked || !reflect.DeepEqual(imp.Counts, counts) {
		t.Errorf("checked = %+v, %v", imp, err)
	}
	if js := r.repo.jobs(t); len(js) != 0 || len(r.server.actions()) != 0 || len(r.kick) != 0 {
		t.Errorf("kept %v, counted %v", js, r.server.actions())
	}
}

func TestAnUploadIsCheckedAndQueued(t *testing.T) {
	r := newRig(t, Settings{MaxImportsPerDay: 2})
	file := gz(t, export)
	imp, err := r.Import(context.Background(), owner, file, true)
	if err != nil {
		t.Fatal(err)
	}
	if imp.ID != 1 || imp.Status != entity.JobQueued || !reflect.DeepEqual(imp.Counts, counts) {
		t.Errorf("import = %+v", imp)
	}
	// The upload is kept as it came, gzipped.
	j := r.repo.job(t, 1)
	if j.UserID != owner || j.Status != model.JobQueued || !bytes.Equal(j.File, file) || !j.CreatedAt.Equal(t0) || j.Attempts != 0 {
		t.Errorf("job = %+v", j)
	}
	if got := r.server.actions(); !slices.Equal(got, []string{"queued/human"}) {
		t.Errorf("counted %v", got)
	}
	// The worker is woken; a second kick while one waits is dropped.
	r.wake()
	if len(r.kick) != 1 {
		t.Errorf("kicks waiting = %d", len(r.kick))
	}
}

func TestAnUploadThatIsNotAnExportGzipIsRefused(t *testing.T) {
	r := newRig(t, Settings{})
	whole := gz(t, export)
	for name, c := range map[string]struct {
		body []byte
		want string
	}{
		"nothing":        {nil, msgNotGzip},
		"plain JSON":     {export, msgNotGzip},
		"a bad header":   {[]byte{0x1f, 0x8b, 0, 0}, msgCorrupt},
		"cut short":      {whole[:len(whole)-6], msgCorrupt},
		"a bad checksum": {append(whole[:len(whole)-8:len(whole)-8], 0, 0, 0, 0, 0, 0, 0, 0), msgCorrupt},
	} {
		_, err := r.Import(context.Background(), owner, c.body, true)
		if ie := importError(t, err); ie.Status != 422 || ie.Message != c.want {
			t.Errorf("%s: %+v", name, ie)
		}
	}
	if js := r.repo.jobs(t); len(js) != 0 || !slices.Equal(r.server.actions(), slices.Repeat([]string{"refused/human"}, 5)) {
		t.Errorf("stored %v, counted %v", js, r.server.actions())
	}
}

// What a file unpacks to is capped: one byte past it is refused, read no
// further than that.
func TestAnUploadUnpacksTo64MiBAtMost(t *testing.T) {
	r := newRig(t, Settings{})
	_, err := r.Import(context.Background(), owner, gz(t, make([]byte, MaxUnpacked+1)), true)
	if ie := importError(t, err); ie.Status != 422 || ie.Message != msgTooLarge {
		t.Errorf("past the cap: %+v", ie)
	}
	if _, err := r.Import(context.Background(), owner, gz(t, make([]byte, MaxUnpacked)), true); err != nil {
		t.Errorf("at the cap: %v", err)
	}
}

func TestNoAccountOwnsNothing(t *testing.T) {
	r := newRig(t, Settings{})
	if _, err := r.Import(context.Background(), 0, gz(t, export), true); !errors.Is(err, entity.ErrNotFound) {
		t.Errorf("no account = %v", err)
	}
}

func TestOneImportAtATime(t *testing.T) {
	r := newRig(t, Settings{})
	ctx := context.Background()
	if _, err := r.Import(ctx, owner, gz(t, export), true); err != nil {
		t.Fatal(err)
	}
	_, err := r.Import(ctx, owner, gz(t, export), true)
	if ie := importError(t, err); ie.Status != 409 || ie.Message != "An import is already running; you'll get an email when it's done" {
		t.Errorf("a second = %+v", ie)
	}
	// Another account's runs beside it.
	if _, err := r.Import(ctx, owner+1, gz(t, export), true); err != nil {
		t.Errorf("another account = %v", err)
	}
	// Once it is finished, the next is taken.
	if err := r.repo.db.Model(&model.Job{}).Where("id = 1").Update("status", model.JobDone).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := r.Import(ctx, owner, gz(t, export), true); err != nil {
		t.Errorf("after the first finished = %v", err)
	}
	r.repo.failOn("ActiveJobIDs", errDown)
	if _, err := r.Import(ctx, owner+2, gz(t, export), true); !errors.Is(err, errDown) {
		t.Errorf("unreadable = %v", err)
	}
}

// Two uploads at once both find no import running: the one with the smaller
// id stays, the other is deleted and refused.
func TestTwoUploadsAtOnce(t *testing.T) {
	r := newRig(t, Settings{})
	ctx := context.Background()
	r.server.nextID = 10
	first := model.Job{ID: 5, UserID: owner, Status: model.JobQueued, CreatedAt: t0, UpdatedAt: t0}
	if err := r.repo.CreateJob(ctx, first); err != nil {
		t.Fatal(err)
	}
	r.repo.active = [][]int64{nil}
	_, err := r.Import(ctx, owner, gz(t, export), true)
	if ie := importError(t, err); ie.Status != 409 {
		t.Errorf("the later = %+v", ie)
	}
	if js := r.repo.jobs(t); len(js) != 1 || js[0].ID != 5 {
		t.Errorf("jobs = %+v", js)
	}
	if len(r.server.actions()) != 0 {
		t.Errorf("counted %v", r.server.actions())
	}

	// Ids cannot say which came first, as the nodes' clocks may differ:
	// the earlier steps back too when it sees the later, and both go.
	if err := r.repo.db.Model(&model.Job{}).Where("id = 5").Update("id", 50).Error; err != nil {
		t.Fatal(err)
	}
	r.repo.active = [][]int64{nil}
	if _, err := r.Import(ctx, owner, gz(t, export), true); importError(t, err).Status != 409 {
		t.Errorf("the earlier = %v", err)
	}
	if js := r.repo.jobs(t); len(js) != 1 || js[0].ID != 50 {
		t.Errorf("jobs = %+v", js)
	}
	// Alone, it stays.
	if err := r.repo.DeleteJob(ctx, 50); err != nil {
		t.Fatal(err)
	}
	r.repo.active = [][]int64{nil}
	if imp, err := r.Import(ctx, owner, gz(t, export), true); err != nil || imp.ID == 0 {
		t.Errorf("alone = %+v, %v", imp, err)
	}

	// The second read failing drops the row it made too, and says so if
	// that fails as well.
	r.repo.active = [][]int64{nil}
	r.repo.failOn("ActiveJobIDs", errDown)
	if _, err := r.Import(ctx, owner+1, gz(t, export), true); !errors.Is(err, errDown) {
		t.Errorf("unreadable = %v", err)
	}
	if n := len(r.repo.jobs(t)); n != 1 {
		t.Errorf("%d jobs", n)
	}
	r.repo.active = [][]int64{nil}
	errGone := errors.New("delete failed")
	r.repo.failOn("DeleteJob", errGone)
	if _, err := r.Import(ctx, owner+1, gz(t, export), true); !errors.Is(err, errDown) || !errors.Is(err, errGone) {
		t.Errorf("unreadable and undeletable = %v", err)
	}
}

func TestTheDailyCap(t *testing.T) {
	r := newRig(t, Settings{MaxImportsPerDay: 2})
	ctx := context.Background()
	for i, at := range []time.Duration{-25 * time.Hour, -23 * time.Hour, -time.Hour} {
		j := model.Job{ID: int64(100 + i), UserID: owner, Status: model.JobDone, CreatedAt: t0.Add(at), UpdatedAt: t0.Add(at)}
		if err := r.repo.CreateJob(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	_, err := r.Import(ctx, owner, gz(t, export), true)
	ie := importError(t, err)
	// A slot frees when the older of the two in the window ages out.
	if ie.Status != 429 || ie.Message != "You can import 2 times a day" || !ie.RetryAt.Equal(t0.Add(time.Hour)) {
		t.Errorf("at the cap = %+v", ie)
	}
	r.settings.MaxImportsPerDay = 1
	_, err = r.Import(ctx, owner, gz(t, export), true)
	if ie := importError(t, err); ie.Message != "You can import 1 time a day" || !ie.RetryAt.Equal(t0.Add(23*time.Hour)) {
		t.Errorf("past a lower cap = %+v", ie)
	}
	r.settings.MaxImportsPerDay = 3
	if _, err := r.Import(ctx, owner, gz(t, export), true); err != nil {
		t.Errorf("under the cap = %v", err)
	}
	r.settings.MaxImportsPerDay = 0
	if err := r.repo.db.Model(&model.Job{}).Where("status = ?", model.JobQueued).Update("status", model.JobDone).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := r.Import(ctx, owner, gz(t, export), true); err != nil {
		t.Errorf("no cap = %v", err)
	}
	r.settings.MaxImportsPerDay = 2
	r.repo.failOn("JobTimesSince", errDown)
	if _, err := r.Import(ctx, owner+1, gz(t, export), true); !errors.Is(err, errDown) {
		t.Errorf("unreadable = %v", err)
	}
}

func TestRetryAfter(t *testing.T) {
	for _, c := range []struct {
		in   time.Duration
		want int
	}{{1500 * time.Millisecond, 2}, {time.Hour, 3600}, {0, 1}, {-time.Minute, 1}} {
		if got := RetryAfter(t0.Add(c.in), t0); got != c.want {
			t.Errorf("RetryAfter(%v) = %d", c.in, got)
		}
	}
}

// The server's check refuses with every reason, and nothing is queued.
func TestTheServersCheck(t *testing.T) {
	r := newRig(t, Settings{})
	ctx := context.Background()
	r.server.checkErr = &addon.Refusal{Status: 422, Message: "This file cannot be imported: a (and 1 more)", Reasons: []string{"a", "b"}}
	_, err := r.Import(ctx, owner, gz(t, export), true)
	if ie := importError(t, err); ie.Status != 422 || ie.Message != "This file cannot be imported: a (and 1 more)" || !slices.Equal(ie.Reasons, []string{"a", "b"}) {
		t.Errorf("refused = %+v", ie)
	}
	if got := r.server.actions(); !slices.Equal(got, []string{"refused/human"}) {
		t.Errorf("counted %v", got)
	}
	r.server.checkErr = fmt.Errorf("read: %w", addon.ErrNotFound)
	if _, err := r.Import(ctx, owner, gz(t, export), true); !errors.Is(err, entity.ErrNotFound) {
		t.Errorf("no account = %v", err)
	}
	r.server.checkErr = errDown
	if _, err := r.Import(ctx, owner, gz(t, export), true); !errors.Is(err, errDown) {
		t.Errorf("failing = %v", err)
	}
	if js := r.repo.jobs(t); len(js) != 0 {
		t.Errorf("stored %v", js)
	}

	r.server.checkErr = nil
	r.repo.failOn("CreateJob", errDown)
	if _, err := r.Import(ctx, owner, gz(t, export), true); !errors.Is(err, errDown) {
		t.Errorf("unwritable = %v", err)
	}
}
