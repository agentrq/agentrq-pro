// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package slots

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/rs/zerolog"
	zlog "github.com/rs/zerolog/log"
)

func take(t *testing.T, root string) *Slot {
	t.Helper()
	s, err := Take(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Release)
	return s
}

func mkdir(t *testing.T, path ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(path...), 0o700); err != nil {
		t.Fatal(err)
	}
}

// dirs are the places' folders, and releases them.
func dirs(ss []*Slot) []string {
	var out []string
	for _, s := range ss {
		out = append(out, s.Dir())
		s.Release()
	}
	return out
}

// The first server has the folder itself, and each other one a folder in
// it, until it gives it up.
func TestEachServerTakesAPlaceOfItsOwn(t *testing.T) {
	root := t.TempDir()
	a, b := take(t, root), take(t, root)
	if a.Dir() != root || b.Dir() != filepath.Join(root, "server-2") || a.Alone() || b.Alone() {
		t.Fatalf("places %q %q", a.Dir(), b.Dir())
	}
	a.Release()
	a.Release() // once is enough
	if c := take(t, root); c.Dir() != root {
		t.Errorf("a place given up was not taken again: %q", c.Dir())
	}
}

// Others are the places no server holds that may have deliveries, and one's
// own once given up.
func TestOthersAreThePlacesNoServerHolds(t *testing.T) {
	root := t.TempDir()
	a, b, c, d := take(t, root), take(t, root), take(t, root), take(t, root)
	mkdir(t, a.Dir(), QueueDir)
	mkdir(t, b.Dir(), HeldDir)
	mkdir(t, c.Dir(), HeldDir)
	// d has nothing, and these are no places.
	for _, name := range []string{"server-x", "server-1", "server-0", "queue-2"} {
		mkdir(t, root, name, HeldDir)
	}
	if got := dirs(a.Others()); len(got) != 0 {
		t.Errorf("others while all run = %v", got)
	}
	c.Release()
	a.Release()
	d.Release()
	if got := dirs(b.Others()); !slices.Equal(got, []string{a.Dir(), c.Dir()}) {
		t.Errorf("others = %v", got)
	}
	b.Release()
	if got := dirs(b.Others()); !slices.Equal(got, []string{a.Dir(), b.Dir(), c.Dir()}) {
		t.Errorf("others once given up = %v", got)
	}
}

func TestFirstWaitsForNobody(t *testing.T) {
	root := t.TempDir()
	a, b := take(t, root), take(t, root)
	if _, ok := b.First(); ok {
		t.Fatal("took a place a server holds")
	}
	a.Release()
	first, ok := b.First()
	if !ok || first.Dir() != root {
		t.Fatalf("first = %v, %v", first, ok)
	}
	first.Release()
}

// One server takes over at a time.
func TestOneServerGathersAtATime(t *testing.T) {
	s := take(t, t.TempDir())
	release, ok := s.TryGather()
	if !ok {
		t.Fatal("no lock")
	}
	if _, ok := s.TryGather(); ok {
		t.Fatal("two gather at once")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*retry)
	defer cancel()
	if _, ok := s.Gather(ctx); ok {
		t.Fatal("waited and got a lock still held")
	}
	time.AfterFunc(3*retry, release)
	ctx, cancel = context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	again, ok := s.Gather(ctx)
	if !ok {
		t.Fatal("never got the lock given up")
	}
	again()
}

// A full disk stops no start: what is there is locked, and where no lock file
// can be made, a server is alone.
func TestWhereNoLockFileCanBeMadeAServerIsAlone(t *testing.T) {
	open := openFile
	t.Cleanup(func() { openFile = open })
	// A full disk, a quota, a folder that takes no new file.
	for _, why := range []error{syscall.ENOSPC, syscall.EDQUOT, syscall.EACCES, syscall.EPERM, syscall.EROFS} {
		openFile = func(path string, _ int, _ os.FileMode) (*os.File, error) {
			return nil, &os.PathError{Op: "open", Path: path, Err: why}
		}
		root := t.TempDir()
		if s := take(t, root); !s.Alone() || s.Dir() != root {
			t.Errorf("%v: alone = %v, in %q", why, s.Alone(), s.Dir())
		}
		// A lock file that is there may be held: it stops the start.
		if err := os.WriteFile(filepath.Join(root, lockName), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Take(root); err == nil {
			t.Errorf("%v: took a place beside a lock it cannot open", why)
		}
	}
}

// A passing error making the first lock file stops the start: unlocked, the
// server would share the place with the next one.
func TestAPassingErrorStopsTheStart(t *testing.T) {
	open := openFile
	t.Cleanup(func() { openFile = open })
	for _, why := range []error{syscall.EIO, syscall.ESTALE, syscall.EMFILE} {
		openFile = func(path string, _ int, _ os.FileMode) (*os.File, error) {
			return nil, &os.PathError{Op: "open", Path: path, Err: why}
		}
		if _, err := Take(t.TempDir()); !errors.Is(err, why) {
			t.Errorf("%v: err = %v", why, err)
		}
	}
}

// A folder that takes no new file starts a server still. Root writes to any.
func TestAFolderThatTakesNoNewFileStartsAServerAlone(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes to any folder")
	}
	closed := t.TempDir()
	if err := os.Chmod(closed, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(closed, 0o700) })
	if s := take(t, closed); !s.Alone() || s.Dir() != closed {
		t.Errorf("alone = %v, in %q", s.Alone(), s.Dir())
	}
}

// Where nothing can be locked, a server is alone, in the folder itself.
func TestWithoutFileLocksAServerIsAlone(t *testing.T) {
	lock := tryLock
	t.Cleanup(func() { tryLock = lock })
	tryLock = func(*os.File) error { return errors.ErrUnsupported }
	root := t.TempDir()
	for range 2 {
		if s := take(t, root); !s.Alone() || s.Dir() != root {
			t.Errorf("alone = %v, in %q", s.Alone(), s.Dir())
		}
	}
}

func TestTakeSaysWhyItCannot(t *testing.T) {
	// No folder can be made where a file is.
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Take(file); err == nil {
		t.Error("took a place in a file")
	}
	// Nor a place be a file, past the first.
	blocked := t.TempDir()
	take(t, blocked)
	if err := os.WriteFile(filepath.Join(blocked, "server-2"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Take(blocked); err == nil {
		t.Error("made a folder over a file")
	}
	// Nor a lock be a folder.
	root := t.TempDir()
	mkdir(t, root, lockName)
	if _, err := Take(root); err == nil {
		t.Error("locked a folder")
	}
	// A folder shared by as many servers as it takes has no more places.
	before := limit
	t.Cleanup(func() { limit = before })
	limit = 1
	full := t.TempDir()
	take(t, full)
	if _, err := Take(full); err == nil {
		t.Error("took a place past the last")
	}
}

// What cannot be read or locked is left alone.
func TestAnUnreadableFolderHasNoOthers(t *testing.T) {
	root := t.TempDir()
	a, b := take(t, root), take(t, root)
	mkdir(t, b.Dir(), HeldDir)
	b.Release()
	// A lock that cannot be opened.
	lock := filepath.Join(b.Dir(), lockName)
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	mkdir(t, lock)
	if got := dirs(a.Others()); len(got) != 0 {
		t.Errorf("others = %v", got)
	}
	mkdir(t, root, gatherName)
	if _, ok := a.TryGather(); ok {
		t.Error("locked a folder")
	}
	gone := &Slot{root: filepath.Join(root, "gone"), n: 1}
	if got := gone.Others(); got != nil {
		t.Errorf("others of no folder = %v", got)
	}
}

// A place that cannot be looked into may have deliveries: it is said, once
// until its lock is taken again.
func TestAPlaceThatCannotBeLockedIsSaidOnce(t *testing.T) {
	var logged bytes.Buffer
	old := zlog.Logger
	t.Cleanup(func() { zlog.Logger = old })
	zlog.Logger = zerolog.New(&logged)

	root := t.TempDir()
	a, b := take(t, root), take(t, root)
	b.Release()
	// A link to itself: looking past it fails for root too.
	if err := os.RemoveAll(b.Dir()); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(b.Dir(), b.Dir()); err != nil {
		t.Fatal(err)
	}
	said := func() int { return strings.Count(logged.String(), "failed to lock a file") }
	a.Others()
	a.Others()
	if n := said(); n != 1 {
		t.Fatalf("said %d times", n)
	}
	if err := os.Remove(b.Dir()); err != nil {
		t.Fatal(err)
	}
	mkdir(t, b.Dir(), HeldDir)
	if got := dirs(a.Others()); !slices.Equal(got, []string{b.Dir()}) {
		t.Fatalf("others = %v", got)
	}
	if err := os.RemoveAll(b.Dir()); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(b.Dir(), b.Dir()); err != nil {
		t.Fatal(err)
	}
	a.Others()
	if n := said(); n != 2 {
		t.Errorf("said %d times", n)
	}
}
