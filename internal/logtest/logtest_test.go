// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package logtest

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	zlog "github.com/rs/zerolog/log"
)

// Each line is read once, and only those about the thing asked for.
func TestNext(t *testing.T) {
	log := Of(t, "[mine]")
	if got := log.Next(); got != "" {
		t.Errorf("before anything it reads %q", got)
	}
	zlog.Warn().Str("key", "a").Msg("[mine] one")
	zlog.Info().Msg("[another's]")
	zlog.Info().Msg("[mine] two")
	lines := strings.Split(log.Next(), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], `"key":"a"`) || !strings.Contains(lines[0], `"level":"warn"`) || !strings.Contains(lines[1], "[mine] two") {
		t.Errorf("it reads %q", lines)
	}
	if got := log.Next(); got != "" {
		t.Errorf("read again it gives %q", got)
	}
}

var (
	startsServers = regexp.MustCompile(`"github\.com/agentrq/[^"]*/(servertest|accountidtest|logtest)"`)
	setsTheLogger = regexp.MustCompile(`\bzlog\.Logger = `)
)

// No package whose tests start a server sets the process's logger: a run
// slow enough fails on the race with one stopped before.
func TestNoTestBesideAServerSetsTheLogger(t *testing.T) {
	servers, setters := map[string]bool{}, map[string][]string{}
	for _, top := range []string{"authn", "internal", "projects", "teams", "webhook"} {
		err := filepath.WalkDir(filepath.Join("..", "..", top), func(path string, _ fs.DirEntry, err error) error {
			if err != nil || !strings.HasSuffix(path, "_test.go") {
				return err
			}
			src, err := os.ReadFile(path)
			dir := filepath.Dir(path)
			if startsServers.Match(src) {
				servers[dir] = true
			}
			// This file names it in its pattern alone.
			if setsTheLogger.Match(src) {
				setters[dir] = append(setters[dir], path)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if !servers[filepath.Join("..", "..", "teams")] || len(setters) == 0 {
		t.Fatalf("the tests that start servers are in %v, and those that set the logger in %v: the patterns find none", servers, setters)
	}
	for dir := range servers {
		if len(setters[dir]) > 0 {
			t.Errorf("%v set zlog.Logger where a server's test runs: read the log with logtest", setters[dir])
		}
	}
}
