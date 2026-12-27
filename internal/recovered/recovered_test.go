// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package recovered

import (
	"bytes"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	zlog "github.com/rs/zerolog/log"
)

func TestLog(t *testing.T) {
	var out bytes.Buffer
	was := zlog.Logger
	zlog.Logger = zerolog.New(&out)
	t.Cleanup(func() { zlog.Logger = was })

	func() { defer Log("nothing wrong") }()
	if out.Len() != 0 {
		t.Fatalf("logged without a panic: %s", &out)
	}
	func() {
		defer Log("some work")
		panic("boom")
	}()
	for _, want := range []string{`"level":"error"`, `"in":"some work"`, `"panic":"boom"`, "recovered_test.go"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %s in %s", want, &out)
		}
	}
}
