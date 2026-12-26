// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

//go:build linux || darwin || freebsd || netbsd || openbsd || dragonfly

package slots

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// refuse has the next locks after the probe answer errs, then lock as ever.
func refuse(t *testing.T, errs ...error) {
	before := flock
	t.Cleanup(func() { flock = before })
	calls := 0
	flock = func(fd, how int) error {
		calls++
		if calls > 1 && calls-2 < len(errs) {
			return errs[calls-2]
		}
		return before(fd, how)
	}
}

// A network file system may say a lock is held with another error, which
// must not pass for a folder that takes no locks.
func TestALockHeldElsewhereIsNotAFolderWithoutLocks(t *testing.T) {
	root := t.TempDir()
	// The first place is held by a server on another machine.
	refuse(t, syscall.EACCES)
	if s := take(t, root); s.Alone() || s.Dir() != filepath.Join(root, "server-2") {
		t.Errorf("alone = %v, in %q", s.Alone(), s.Dir())
	}
}

// A folder that refuses every lock as held is one without locks.
func TestAFolderThatRefusesEveryLockTakesNone(t *testing.T) {
	before := flock
	t.Cleanup(func() { flock = before })
	flock = func(int, int) error { return syscall.EACCES }
	root := t.TempDir()
	if s := take(t, root); !s.Alone() || s.Dir() != root {
		t.Errorf("alone = %v, in %q", s.Alone(), s.Dir())
	}
	if es, err := os.ReadDir(root); err != nil || len(es) != 0 {
		t.Errorf("left %v, %v", es, err)
	}
}

// Once the folder is known to take locks, one that fails stops the server,
// which would otherwise share a place with its holder.
func TestALockThatFailsSharesNothing(t *testing.T) {
	root := t.TempDir()
	take(t, root)
	refuse(t, syscall.EWOULDBLOCK, syscall.ENOLCK)
	if s, err := Take(root); err == nil {
		t.Errorf("took %q, alone = %v", s.Dir(), s.Alone())
	}
}
