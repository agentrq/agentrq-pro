// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package slots gives each server running on an add-on's folder a place of
// its own in it, and tells which places no running server holds.
//
// A server holds its place by a lock on a file, which the system releases
// when the process ends, however it ends. So a place that can be locked is
// one whose server is gone, and nobody has to be asked who is alive.
//
// The first place is the folder itself, so a server alone on it keeps the
// files where it always has; the others are folders server-<n> in it.
package slots

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	zlog "github.com/rs/zerolog/log"
)

// QueueDir and HeldDir are the folders of a place that hold its deliveries.
const (
	QueueDir = "queue"
	HeldDir  = "held"
)

const (
	lockName = "lock"
	// gatherName is locked while one server takes over the places of others.
	gatherName = "gather.lock"
	prefix     = "server-"
	// retry is how often a lock waited for is tried again.
	retry = 20 * time.Millisecond
)

// limit is more servers than one folder is shared by; tests lower it.
var limit = 1024

type err string

func (e err) Error() string { return string(e) }

// errLocked is a lock another running server holds.
const errLocked err = "locked"

// tryLock locks an open file without waiting, and openFile opens a lock file;
// tests replace them.
var (
	tryLock  = lockFile
	openFile = os.OpenFile
)

// Slot is a server's place in the folder.
type Slot struct {
	root string
	n    int
	// lock is the open lock file, nil once released.
	lock *os.File
	// alone says the folder takes no locks, so no other place is looked at.
	alone bool
	// said are the lock files that could not be taken, once logged.
	said sync.Map
}

// Take takes the first place no running server holds. Where the folder takes
// no file locks, or no first lock file, it is the first place, and only one
// server may use it.
func Take(root string) (*Slot, error) {
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, err
	}
	if err := probe(root); err != nil {
		return alone(root, err), nil
	}
	for n := 1; n <= limit; n++ {
		s := &Slot{root: root, n: n}
		if err := os.MkdirAll(s.Dir(), 0o700); err != nil {
			return nil, err
		}
		lock := filepath.Join(s.Dir(), lockName)
		f, err := openLock(lock)
		switch {
		case err == nil:
			s.lock = f
			if n > 1 {
				zlog.Info().Str("folder", s.Dir()).Msg("[webhook] other servers run on the storage folder: this one has a folder of its own in it")
			}
			return s, nil
		case n == 1 && takesNoFile(err) && !exists(lock):
			// There is no lock file and none can be made, on a full disk or in
			// a folder that takes no new file: no server holds it, and one that
			// started here without locks must start still.
			return alone(root, err), nil
		case !errors.Is(err, errLocked):
			// The folder takes locks, so a server may hold the first place:
			// sharing it is worse than not starting.
			return nil, err
		}
	}
	return nil, fmt.Errorf("%d servers hold a place in %s already", limit, root)
}

// takesNoFile is whether err says the folder takes no new file, a full disk or
// a folder that is not to be written. A passing error says nothing of it, and
// stops the start instead: another server may lock the place right after.
func takesNoFile(err error) bool {
	for _, lasting := range []error{syscall.ENOSPC, syscall.EDQUOT, syscall.EACCES, syscall.EPERM, syscall.EROFS} {
		if errors.Is(err, lasting) {
			return true
		}
	}
	return false
}

// alone is the first place, unlocked: the only one a server then looks at.
func alone(root string, why error) *Slot {
	zlog.Warn().Err(why).Str("folder", root).
		Msg("[webhook] the storage folder cannot be locked: this server uses it as if alone, so run no other server on it")
	return &Slot{root: root, n: 1, alone: true}
}

// probe locks a new file, which nobody else can hold: a refusal, whatever it
// says, means the folder takes no locks. Where no file can be made it cannot
// tell, and says nothing: the lock files there already may still be taken.
func probe(root string) error {
	f, err := os.CreateTemp(root, "probe-*")
	if err != nil {
		return nil
	}
	defer func() {
		_ = f.Close()
		_ = os.Remove(f.Name())
	}()
	return tryLock(f)
}

func openLock(path string) (*os.File, error) {
	// Opened to write: a network file system locks no other.
	f, err := openFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := tryLock(f); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

// Dir is the place's folder, which QueueDir and HeldDir are in.
func (s *Slot) Dir() string {
	if s.n == 1 {
		return s.root
	}
	return filepath.Join(s.root, prefix+strconv.Itoa(s.n))
}

// Alone says the folder takes no locks.
func (s *Slot) Alone() bool { return s.alone }

// Release gives the place up.
func (s *Slot) Release() {
	if s.lock != nil {
		_ = s.lock.Close()
		s.lock = nil
	}
}

// First takes the first place, and reports false while a server holds it.
func (s *Slot) First() (*Slot, bool) {
	return s.try(1)
}

func (s *Slot) try(n int) (*Slot, bool) {
	o := &Slot{root: s.root, n: n}
	f, ok := s.look(filepath.Join(o.Dir(), lockName))
	if !ok {
		return nil, false
	}
	o.lock = f
	return o, true
}

// look takes a lock it can do without. What is wrong with one that no server
// holds is logged once, until it is taken: it is tried again at every look.
func (s *Slot) look(path string) (*os.File, bool) {
	f, err := openLock(path)
	if err == nil {
		s.said.Delete(path)
		return f, true
	}
	if !errors.Is(err, errLocked) {
		if _, said := s.said.LoadOrStore(path, true); !said {
			zlog.Error().Err(err).Str("file", path).Msg("[webhook] failed to lock a file in the storage folder")
		}
	}
	return nil, false
}

// Others takes each place but s's own that no server holds and that may have
// deliveries: the caller releases them. s's own counts once it is released.
func (s *Slot) Others() []*Slot {
	entries, err := os.ReadDir(s.root)
	if err != nil {
		zlog.Error().Err(err).Msg("[webhook] failed to read the storage folder")
		return nil
	}
	ns := []int{1}
	for _, e := range entries {
		rest, ok := strings.CutPrefix(e.Name(), prefix)
		if n, err := strconv.Atoi(rest); ok && err == nil && n > 1 {
			ns = append(ns, n)
		}
	}
	slices.Sort(ns)
	var out []*Slot
	for _, n := range ns {
		if n == s.n && s.lock != nil {
			continue
		}
		o := &Slot{root: s.root, n: n}
		if !exists(filepath.Join(o.Dir(), QueueDir)) && !exists(filepath.Join(o.Dir(), HeldDir)) {
			continue
		}
		if o, ok := s.try(n); ok {
			out = append(out, o)
		}
	}
	return out
}

// exists is false only for what is not there: a folder that cannot be looked
// into may have deliveries, and locking it says why.
func exists(path string) bool {
	_, err := os.Stat(path)
	return !errors.Is(err, os.ErrNotExist)
}

// TryGather locks the folder for taking over places, so one server does it
// at a time, and reports false while another does.
func (s *Slot) TryGather() (release func(), ok bool) {
	f, ok := s.look(filepath.Join(s.root, gatherName))
	if !ok {
		return nil, false
	}
	return func() { _ = f.Close() }, true
}

// Gather is TryGather, waiting for another server until ctx ends.
func (s *Slot) Gather(ctx context.Context) (release func(), ok bool) {
	for {
		if release, ok = s.TryGather(); ok {
			return release, true
		}
		select {
		case <-ctx.Done():
			return nil, false
		case <-time.After(retry):
		}
	}
}
