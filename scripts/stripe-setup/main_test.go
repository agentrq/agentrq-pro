// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package main

import (
	"bytes"
	"errors"
	"flag"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	t.Setenv("AGENTRQ_STRIPE_ACCOUNT_ID", "acct_1")
	t.Setenv("AGENTRQ_STRIPE_ACCOUNT_SECRET", "")
	for args, want := range map[string]string{
		"-server https://app.example":                "-secret-file",
		"-server https://app.example -secret-file f": "AGENTRQ_STRIPE_ACCOUNT_SECRET",
		"-live -replace false -secret-file f":        `"false" is none of the options`,
		"-replace -nothing":                          "not defined",
		"-secret-file f -replace false":              `"false" is none of the options`,
	} {
		var out bytes.Buffer
		if err := run(t.Context(), strings.Fields(args), strings.NewReader(""), &out); err == nil || !strings.Contains(err.Error(), want) || out.Len() != 0 {
			t.Errorf("%s: %v, and told %q", args, err, out.String())
		}
	}
	if err := run(t.Context(), []string{"-h"}, nil, nil); !errors.Is(err, flag.ErrHelp) {
		t.Errorf("help: %v", err)
	}
}
