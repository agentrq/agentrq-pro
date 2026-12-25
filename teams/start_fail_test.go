// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teams

import (
	"context"
	"errors"
	"io/fs"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/agentrq/agentrq/backend/addon"
)

// failingStart is a start store each of whose steps fails when its error is
// set, and which records whether a start was marked.
type failingStart struct {
	liveStore
	last, move, owners, mark error
	started                  bool
	marked                   bool
	// files are to be deleted; reading them fails with list, and forgetting
	// one with forget.
	files        []string
	list, forget error
}

func (s *failingStart) DeletedFiles(context.Context) ([]string, error) { return s.files, s.list }

func (s *failingStart) FileDeleted(_ context.Context, f string) error {
	if s.forget == nil {
		s.files = slices.DeleteFunc(slices.Clone(s.files), func(o string) bool { return o == f })
	}
	return s.forget
}

func (s *failingStart) LastStart(context.Context) (time.Time, bool, error) {
	return time.Time{}, s.started, s.last
}

func (s *failingStart) MarkStart(context.Context, time.Time) error {
	if s.mark != nil {
		return s.mark
	}
	s.marked = true
	return nil
}

func (s *failingStart) MoveWorkspaceIDs(context.Context, []addon.WorkspaceIDReset) error {
	return s.move
}

func (s *failingStart) SharedWorkspaceOwners(context.Context) ([]int64, error) {
	return nil, s.owners
}

// A catch-up that cannot read the last start, move the team rows, list the
// shared workspaces' owners or record the start says which, with the
// store's error, and records no start.
func TestCatchUpSaysWhichStepFailed(t *testing.T) {
	unavailable := errors.New("database unavailable")
	for _, tc := range []struct {
		store *failingStart
		want  string
	}{
		{&failingStart{last: unavailable}, "read the last start: database unavailable"},
		{&failingStart{move: unavailable}, "move the team rows by the workspace id resets: database unavailable"},
		{&failingStart{owners: unavailable}, "list the shared workspaces' owners: database unavailable"},
		{&failingStart{mark: unavailable}, "record the start: database unavailable"},
	} {
		h, _ := testHost(nil, nil)
		w := &worker{h: h, store: tc.store, now: time.Now}
		err := w.catchUp(context.Background())
		if !errors.Is(err, unavailable) || err.Error() != tc.want {
			t.Errorf("catchUp = %v, want %q", err, tc.want)
		}
		if tc.store.marked {
			t.Errorf("a catch-up that failed with %q recorded its start", tc.want)
		}
	}
}

// A catch-up that cannot read the account id resets goes no further: the
// rows it would move next may name an account by the id it had.
func TestCatchUpWithoutTheAccountIDResets(t *testing.T) {
	unavailable := errors.New("database unavailable")
	h, _ := testHost(nil, nil)
	h.AccountIDResets = func(context.Context, time.Time) ([]addon.AccountIDReset, error) { return nil, unavailable }
	store := &failingStart{move: errors.New("the workspace id resets were moved")}
	w := &worker{h: h, store: store, now: time.Now}
	if err := w.catchUp(context.Background()); !errors.Is(err, unavailable) || store.marked {
		t.Errorf("catchUp = %v, and it recorded its start: %v", err, store.marked)
	}
}

// A start that cannot follow the server's events says so, after its
// catch-up, and begins no work.
func TestStartWithoutTheServersEvents(t *testing.T) {
	h, _ := testHost(nil, nil)
	closed := errors.New("events closed")
	h.Events = func(context.Context) (<-chan addon.Event, error) { return nil, closed }
	store := &failingStart{started: true}
	w := &worker{h: h, store: store, now: time.Now}
	err := w.start(context.Background())
	if !errors.Is(err, closed) || err.Error() != "follow the server's events: events closed" {
		t.Errorf("start = %v", err)
	}
	if !store.marked {
		t.Error("the catch-up before the events did not record its start")
	}
	if err := w.stop(context.Background()); err != nil {
		t.Errorf("stop after a failed start = %v", err)
	}
}

// A stop whose own context ends before the work it waits for gives up with
// that context's error.
func TestStopGivesUpWithItsContext(t *testing.T) {
	h, _ := testHost(nil, nil)
	w := &worker{h: h, store: &failingStart{started: true}, teams: noExpiry{}, sweep: time.Hour, now: time.Now}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := w.start(ctx); err != nil {
		t.Fatal(err)
	}
	stopCtx, stop := context.WithCancel(context.Background())
	stop()
	if err := w.stop(stopCtx); !errors.Is(err, context.Canceled) {
		t.Errorf("stop = %v, want the stop's context canceled", err)
	}
}

// purgedFiles is a file store whose deletes answer the error set for the
// key, and are recorded.
type purgedFiles struct {
	addon.Files
	errs map[string]error
	mu   sync.Mutex
	gone []string
}

func (f *purgedFiles) Delete(key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.errs[key] == nil {
		f.gone = append(f.gone, key)
	}
	return f.errs[key]
}

func (f *purgedFiles) deleted() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.gone)
}

// A file is forgotten once it is deleted, or was gone already; one whose
// delete fails stays to be tried again, and holds up no other.
func TestPurgeDeletesTheFilesOfTeamsGone(t *testing.T) {
	ctx, down := context.Background(), errors.New("disk down")
	files := &purgedFiles{errs: map[string]error{"b": down, "c": fs.ErrNotExist}}
	store := &failingStart{files: []string{"a", "b", "c", "d"}}
	w := &worker{h: addon.Host{Files: files}, store: store}
	if err := w.purge(ctx); !errors.Is(err, down) || !slices.Equal(store.files, []string{"b"}) || !slices.Equal(files.gone, []string{"a", "d"}) {
		t.Errorf("purge = %v, left %v, deleted %v", err, store.files, files.gone)
	}
	files.errs = nil
	if err := w.purge(ctx); err != nil || len(store.files) != 0 {
		t.Errorf("the next run = %v, left %v", err, store.files)
	}
	store.files, store.forget = []string{"e"}, down
	if err := w.purge(ctx); !errors.Is(err, down) || len(store.files) != 1 {
		t.Errorf("a file it could not forget = %v, left %v", err, store.files)
	}
	store.list = errors.New("database unavailable")
	if err := w.purge(ctx); !errors.Is(err, store.list) {
		t.Errorf("with no list = %v", err)
	}
}
