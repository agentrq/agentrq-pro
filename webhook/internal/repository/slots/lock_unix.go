// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

//go:build linux || darwin || freebsd || netbsd || openbsd || dragonfly

package slots

import (
	"errors"
	"os"
	"syscall"
)

// flock is syscall.Flock; tests replace it.
var flock = syscall.Flock

// lockFile locks f for this process until it is closed or the process ends.
func lockFile(f *os.File) error {
	err := flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	// A network file system may answer a lock held elsewhere with EACCES.
	if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EACCES) {
		return errLocked
	}
	return err
}
