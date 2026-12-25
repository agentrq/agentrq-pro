// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package logtest reads what an add-on logs, for the tests of a package that
// start servers too. Those never set zlog.Logger: a server stopped by an
// earlier test may still be finishing work, and logging it, so the write is
// a data race, seen in the runs slow enough. servertest sets the logger once
// and gives each line to the server whose test runs: this asks that one.
package logtest

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/agentrq/agentrq/backend/addon/servertest"
)

// Log is what the process logs about one thing while a test runs.
type Log struct {
	s     *servertest.Server
	about string
	read  int
}

// Of starts a server, without add-ons, whose log is the process's until the
// test ends. Only the lines that hold about are read: the server logs too.
func Of(t testing.TB, about string) *Log {
	t.Helper()
	return &Log{s: servertest.Start(t, servertest.Options{}), about: about}
}

// Next is the lines logged since the last Next, one JSON object each, its
// fields by name.
func (l *Log) Next() string {
	lines := l.s.Log()
	var out []string
	for _, fields := range lines[l.read:] {
		// The fields came from JSON, so they go back into it.
		line, _ := json.Marshal(fields)
		if strings.Contains(string(line), l.about) {
			out = append(out, string(line))
		}
	}
	l.read = len(lines)
	return strings.Join(out, "\n")
}
