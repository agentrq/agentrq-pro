// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	zlog "github.com/rs/zerolog/log"
)

// held keeps the jobs taken off a queue and not yet done, one file each in
// a folder of this server's own: a queue gives a job up when it is taken, and one may wait hours
// to be due, so a crash or a stop would lose it otherwise. A start resumes
// each at its own due time, never at the back of its queue.
//
// A crash just after a job is taken can leave it both on its queue and
// here, and one during an attempt can make it again: a receiver drops what
// it has seen by its webhook-id.
type held struct {
	dir string
	mu  sync.Mutex
	// in are the jobs held now, by file name, so a job is held once.
	in map[string]bool
}

func newHeld(dir string) *held { return &held{dir: dir, in: map[string]bool{}} }

// heldSuffix marks a held job's file; one being written has tmpSuffix too.
const (
	heldSuffix = ".job"
	tmpSuffix  = ".tmp"
)

// heldName is a job's file: its delivery, attempt and due time, which a
// job sent later with the same attempt does not share.
func heldName(j job) string {
	return strconv.FormatInt(j.id, 10) + "-" + strconv.Itoa(int(j.attempts)) + "-" + strconv.FormatInt(j.due.UnixNano(), 10) + heldSuffix
}

// hold writes a job's file, and reports false for a job held already. A
// file that cannot be written is logged, and the job goes on unheld.
func (h *held) hold(j job) bool {
	added, err := h.put(j)
	if err != nil {
		zlog.Error().Err(err).Int64("deliveryID", j.id).Msg("[webhook] failed to hold a delivery on disk")
	}
	return added
}

// put holds a job and writes its file, and reports false for a job held
// already. A job whose file cannot be written is held all the same: the
// caller keeps it in memory, or forgets it.
func (h *held) put(j job) (bool, error) {
	name := heldName(j)
	if !h.reserve(name) {
		return false, nil
	}
	// Written whole, then renamed: a crash never leaves half a job.
	path := filepath.Join(h.dir, name)
	b, err := j.encode()
	if err == nil {
		err = os.WriteFile(path+tmpSuffix, b, 0o600)
	}
	if err == nil {
		err = os.Rename(path+tmpSuffix, path)
	}
	return true, err
}

// reserve marks a job's file as held, and reports false if it was.
func (h *held) reserve(name string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.in[name] {
		return false
	}
	h.in[name] = true
	return true
}

func (h *held) forget(name string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.in, name)
}

// done removes a job's file, once its attempt is made or its next queued. A
// file that cannot be removed stays held, so no read of the folder sends it
// again.
func (h *held) done(j job) {
	name := heldName(j)
	if err := os.Remove(filepath.Join(h.dir, name)); err != nil && !os.IsNotExist(err) {
		zlog.Error().Err(err).Int64("deliveryID", j.id).Msg("[webhook] failed to remove a held delivery")
		return
	}
	h.forget(name)
}

// load returns the jobs in the folder that are not held yet, as a last run
// left them, and holds them. A file that is not a whole job is removed: no
// other server writes to this folder while this one has it. One that cannot
// be read may be a whole job: it stays, for the next look, and is in the
// error.
func (h *held) load() ([]job, error) {
	entries, err := os.ReadDir(h.dir)
	if err != nil {
		return nil, fmt.Errorf("read the held deliveries: %w", err)
	}
	var out []job
	var errs []error
	for _, e := range entries {
		whole := strings.TrimSuffix(e.Name(), tmpSuffix)
		if !h.reserve(whole) {
			continue // held, or being written
		}
		path := filepath.Join(h.dir, e.Name())
		var b []byte
		if !e.IsDir() {
			if b, err = os.ReadFile(path); err != nil {
				h.forget(whole)
				if !errors.Is(err, os.ErrNotExist) { // done just now
					errs = append(errs, fmt.Errorf("read a held delivery: %w", err))
				}
				continue
			}
		}
		j, ok := decodeJob(b)
		if !ok || heldName(j) != e.Name() {
			_ = os.RemoveAll(path) // before a worker may write it
			h.forget(whole)
			continue
		}
		out = append(out, j)
	}
	return out, errors.Join(errs...)
}
