// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/agentrq/agentrq-pro/imports/internal/model"
	"github.com/agentrq/agentrq/backend/addon"
)

// queued is an upload checked and queued, as the endpoint leaves it.
func (r *rig) queued(t *testing.T) int64 {
	t.Helper()
	imp, err := r.Import(context.Background(), owner, gz(t, export), true)
	if err != nil {
		t.Fatal(err)
	}
	r.server.counted = nil
	return imp.ID
}

func TestAJobIsImportedAndItsOwnerEmailed(t *testing.T) {
	r := newRig(t, Settings{})
	id := r.queued(t)
	r.clock.add(time.Minute)
	r.work(context.Background())

	j := r.repo.job(t, id)
	if j.Status != model.JobDone || j.File != nil || j.Attempts != 1 || !j.FinishedAt.Equal(t0.Add(time.Minute)) ||
		j.Result != `{"workspaces":2,"tasks":3,"messages":4,"memories":1,"presets":1,"panoDocs":1,"settings":1,"unchanged":5,"skipped":["task \"Fix\" is left out: another account holds its id"]}` {
		t.Errorf("job = %+v", j)
	}
	// The server is given the file unpacked, and the job's id to name the
	// run by.
	if len(r.server.imported) != 1 || !bytes.Equal(r.server.imported[0], export) || !slices.Equal(r.server.keys, []string{strconv.FormatInt(id, 10)}) {
		t.Errorf("imported %q as %v", r.server.imported, r.server.keys)
	}
	mails := r.server.sent()
	if len(mails) != 1 || mails[0].userID != owner || mails[0].subject != "Your AgentRQ import is done" {
		t.Fatalf("mails = %+v", mails)
	}
	for _, line := range []string{"  Workspaces: 2\n", "  Tasks: 3\n", "  Messages: 4\n", "  Memories: 1\n", "  Presets: 1\n", "  Pano docs: 1\n", "  Settings: 1\n",
		"5 records were left as they were", "  - task \"Fix\" is left out: another account holds its id\n", "Each task comes in once"} {
		if !strings.Contains(mails[0].body, line) {
			t.Errorf("no %q in %s", line, mails[0].body)
		}
	}
	if strings.Contains(mails[0].body, "Copyright") || !strings.HasPrefix(mails[0].body, "Hi,") {
		t.Errorf("body = %q", mails[0].body)
	}
	if got := r.server.actions(); !slices.Equal(got, []string{"imported/"}) {
		t.Errorf("counted %v", got)
	}
}

func TestARefusedJobFailsAndItsOwnerIsToldEveryReason(t *testing.T) {
	r := newRig(t, Settings{})
	id := r.queued(t)
	r.server.importErr = []error{&addon.Refusal{Status: 422, Message: "This file cannot be imported: a (and 1 more)", Reasons: []string{"a clash", "another"}}}
	r.work(context.Background())

	if j := r.repo.job(t, id); j.Status != model.JobFailed || j.File != nil || j.Result != "a clash\nanother" {
		t.Errorf("job = %+v", j)
	}
	mails := r.server.sent()
	if len(mails) != 1 || mails[0].subject != "Your AgentRQ import failed" || !strings.Contains(mails[0].body, "nothing was imported") ||
		!strings.Contains(mails[0].body, "The reasons:\n\n  - a clash\n  - another\n") {
		t.Fatalf("mails = %+v", mails)
	}
	if got := r.server.actions(); !slices.Equal(got, []string{"refused/"}) {
		t.Errorf("counted %v", got)
	}

	// A refusal with no reasons of its own gives its message as the one.
	id = r.queued(t)
	r.server.importErr = []error{&addon.Refusal{Status: 429, Message: "You have too many workspaces"}}
	r.work(context.Background())
	if j := r.repo.job(t, id); j.Status != model.JobFailed || j.Result != "You have too many workspaces" {
		t.Errorf("job = %+v", j)
	}
	if mails := r.server.sent(); !strings.Contains(mails[1].body, "The reason:\n\n  - You have too many workspaces\n") {
		t.Errorf("body = %s", mails[1].body)
	}
}

// A file no longer an export (a release that read it otherwise) fails as
// a refusal does.
func TestAJobWhoseFileDoesNotUnpackFails(t *testing.T) {
	r := newRig(t, Settings{})
	if err := r.repo.CreateJob(context.Background(), model.Job{ID: 9, UserID: owner, Status: model.JobQueued, File: export, CreatedAt: t0, UpdatedAt: t0}); err != nil {
		t.Fatal(err)
	}
	r.work(context.Background())
	if j := r.repo.job(t, 9); j.Status != model.JobFailed || j.Result != msgNotGzip {
		t.Errorf("job = %+v", j)
	}
	if len(r.server.imported) != 0 || len(r.server.sent()) != 1 {
		t.Errorf("imported %d, mailed %d", len(r.server.imported), len(r.server.sent()))
	}
}

func TestAJobOfAnAccountThatIsGoneFailsQuietly(t *testing.T) {
	r := newRig(t, Settings{})
	id := r.queued(t)
	r.server.importErr = []error{addon.ErrNotFound}
	r.work(context.Background())
	if j := r.repo.job(t, id); j.Status != model.JobFailed || j.File != nil {
		t.Errorf("job = %+v", j)
	}
	if len(r.server.sent()) != 0 || !slices.Equal(r.server.actions(), []string{"failed/"}) {
		t.Errorf("mailed %v, counted %v", r.server.sent(), r.server.actions())
	}
}

// A failure of the server's is tried again, at the next tick, three times
// in all; then the job fails and its owner is told nothing came in.
func TestAFailingJobIsTriedThreeTimes(t *testing.T) {
	r := newRig(t, Settings{})
	id := r.queued(t)
	r.server.importErr = []error{errDown, errDown, errDown}
	for attempt := 1; attempt <= 2; attempt++ {
		r.work(context.Background())
		if j := r.repo.job(t, id); j.Status != model.JobQueued || j.Attempts != attempt || len(j.File) == 0 {
			t.Fatalf("after attempt %d: %+v", attempt, j)
		}
		if len(r.server.imported) != attempt {
			t.Fatalf("a requeued job ran again before the next tick: %d runs", len(r.server.imported))
		}
	}
	r.work(context.Background())
	if j := r.repo.job(t, id); j.Status != model.JobFailed || j.Attempts != 3 || j.File != nil || j.Result != errDown.Error() {
		t.Errorf("after the third = %+v", j)
	}
	mails := r.server.sent()
	if len(mails) != 1 || mails[0].subject != "Your AgentRQ import failed" || !strings.Contains(mails[0].body, "nothing was imported") {
		t.Errorf("mails = %+v", mails)
	}
	if got := r.server.actions(); !slices.Equal(got, []string{"failed/"}) {
		t.Errorf("counted %v", got)
	}
}

// A stop cuts an import short: the job goes back in the queue whatever its
// attempts, for another node or the next start.
func TestAStopRequeuesTheJob(t *testing.T) {
	r := newRig(t, Settings{})
	j := model.Job{ID: 9, UserID: owner, Status: model.JobQueued, File: gz(t, export), Attempts: 2, CreatedAt: t0, UpdatedAt: t0}
	if err := r.repo.CreateJob(context.Background(), j); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	r.server.importing = func(context.Context) { cancel() }
	r.server.importErr = []error{context.Canceled}
	r.work(ctx)
	if j := r.repo.job(t, 9); j.Status != model.JobQueued || j.Attempts != 3 {
		t.Errorf("job = %+v", j)
	}
	if len(r.server.sent()) != 0 {
		t.Errorf("mailed %v", r.server.sent())
	}
}

// A long import keeps its job claimed, so no other node takes it as one a
// dead node left; a heartbeat that fails is logged and the import goes on.
func TestALongImportKeepsItsJobClaimed(t *testing.T) {
	defer func(d time.Duration) { heartbeat = d }(heartbeat)
	heartbeat = time.Millisecond
	r := newRig(t, Settings{})
	j := model.Job{ID: 9, UserID: owner, Status: model.JobQueued, File: gz(t, export), CreatedAt: t0, UpdatedAt: t0}
	if err := r.repo.CreateJob(context.Background(), j); err != nil {
		t.Fatal(err)
	}
	r.server.importing = func(context.Context) {
		r.clock.add(time.Hour)
		later := r.clock.now().UTC()
		for r.repo.job(t, 9).ClaimedAt == nil || !r.repo.job(t, 9).ClaimedAt.Equal(later) {
			time.Sleep(time.Millisecond)
		}
		r.repo.failOn("HeartbeatJob", errDown)
		time.Sleep(5 * time.Millisecond)
	}
	r.work(context.Background())
	if j := r.repo.job(t, 9); j.Status != model.JobDone {
		t.Errorf("job = %+v", j)
	}
}

func TestWritesThatFail(t *testing.T) {
	r := newRig(t, Settings{})
	id := r.queued(t)
	r.server.importErr = []error{errDown}
	r.repo.failOn("RequeueJob", errDown)
	r.work(context.Background())
	if j := r.repo.job(t, id); j.Status != model.JobRunning {
		t.Errorf("an unwritten requeue = %+v", j)
	}

	// An unwritten end tells nobody: the job runs again once stale.
	r.repo.failOn("FinishJob", errDown)
	r.clock.add(11 * time.Minute)
	r.work(context.Background())
	if j := r.repo.job(t, id); j.Status != model.JobRunning || j.Attempts != 2 {
		t.Errorf("an unwritten end = %+v", j)
	}
	if len(r.server.sent()) != 0 || len(r.server.actions()) != 0 {
		t.Errorf("mailed %v, counted %v", r.server.sent(), r.server.actions())
	}
}

// Another node took the job meanwhile: it ends it, and this one tells
// nobody.
func TestAJobAnotherNodeTookIsLeftToIt(t *testing.T) {
	r := newRig(t, Settings{})
	id := r.queued(t)
	claimed := false
	r.repo.claimed = func() (model.Job, bool, error) {
		if claimed {
			return model.Job{}, false, nil
		}
		claimed = true
		j, ok, err := r.repo.Repository.ClaimJob(context.Background(), t0, t0)
		j.Attempts-- // the claim this node made, since taken again
		return j, ok, err
	}
	r.work(context.Background())
	if j := r.repo.job(t, id); j.Status != model.JobRunning {
		t.Errorf("job = %+v", j)
	}
	if len(r.server.sent()) != 0 || len(r.server.actions()) != 0 {
		t.Errorf("mailed %v, counted %v", r.server.sent(), r.server.actions())
	}
}

func TestAClaimThatFails(t *testing.T) {
	r := newRig(t, Settings{})
	calls := 0
	r.repo.claimed = func() (model.Job, bool, error) {
		calls++
		return model.Job{}, false, errDown
	}
	r.work(context.Background())
	// Failing as the worker stops is not logged; it just ends.
	ctx, cancel := context.WithCancel(context.Background())
	r.repo.claimed = func() (model.Job, bool, error) {
		calls++
		cancel()
		return model.Job{}, false, context.Canceled
	}
	r.work(ctx)
	if calls != 2 {
		t.Errorf("claimed %d times", calls)
	}
}

func TestAnEmailThatFailsIsLogged(t *testing.T) {
	r := newRig(t, Settings{})
	id := r.queued(t)
	r.server.mailErr = errors.New("smtp down")
	r.work(context.Background())
	if j := r.repo.job(t, id); j.Status != model.JobDone {
		t.Errorf("job = %+v", j)
	}
}

func TestAResultIsCappedByCharacters(t *testing.T) {
	long := strings.Repeat("é", maxResultChars+5)
	if got := capChars(long, maxResultChars); utf8.RuneCountInString(got) != maxResultChars || !utf8.ValidString(got) {
		t.Errorf("capped to %d characters", utf8.RuneCountInString(got))
	}
	if got := capChars("short", maxResultChars); got != "short" {
		t.Errorf("short = %q", got)
	}
}

// waitFor polls cond until it holds, or fails the test.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (r *rig) status(t *testing.T, id int64) int16 {
	t.Helper()
	return r.repo.job(t, id).Status
}

func TestTheWorkerRunsWhatIsQueuedUntilStopped(t *testing.T) {
	r := newRig(t, Settings{})
	r.tick = time.Hour
	if err := r.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Kicked by the upload.
	id := r.queued(t)
	waitFor(t, "the kicked job", func() bool { return r.status(t, id) == model.JobDone })
	if err := r.Stop(context.Background()); err != nil {
		t.Errorf("stop = %v", err)
	}
}

func TestTheWorkerFindsJobsByItsTick(t *testing.T) {
	r := newRig(t, Settings{})
	r.tick = 10 * time.Millisecond
	if err := r.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Stop(context.Background()) })
	// Queued on another node: no kick here.
	j := model.Job{ID: 9, UserID: owner, Status: model.JobQueued, File: gz(t, export), CreatedAt: t0, UpdatedAt: t0}
	if err := r.repo.CreateJob(context.Background(), j); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the job another node queued", func() bool { return r.status(t, 9) == model.JobDone })
}

func TestStopKeepsToItsDeadline(t *testing.T) {
	r := newRig(t, Settings{})
	if err := r.Stop(context.Background()); err != nil {
		t.Errorf("stop before a start = %v", err)
	}
	release := make(chan struct{})
	started := make(chan struct{})
	r.server.importing = func(context.Context) {
		close(started)
		<-release
	}
	if err := r.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	r.queued(t)
	<-started
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := r.Stop(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("stop = %v", err)
	}
	close(release)
	if err := r.Stop(context.Background()); err != nil {
		t.Errorf("stop once it ended = %v", err)
	}
}

func TestNewDefaults(t *testing.T) {
	c := New(Params{}).(*controller)
	if c.tick != tick || c.now == nil || cap(c.kick) != 1 {
		t.Errorf("controller = %+v", c)
	}
}
