// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package stripe

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/service"
	"github.com/agentrq/agentrq-pro/stripe/internal/stripetest"
)

func TestSetUp(t *testing.T) {
	pretended := stripetest.New(t)
	stripeURL = pretended.URL
	t.Cleanup(func() { stripeURL = "" })
	letOut(t, pretended)
	t.Setenv(accountEnv, stripetest.Account)
	t.Setenv(keyEnv, stripetest.Key)
	file := filepath.Join(t.TempDir(), "webhook.env")
	run := func(file string, replace bool) (string, error) {
		var out bytes.Buffer
		err := SetUp(t.Context(), nil, &out, SetUpParams{Server: "https://app.example", File: file, Replace: replace})
		if said := out.String(); strings.Contains(said, "whsec_") || strings.Contains(said, stripetest.Key) {
			t.Errorf("a secret is shown: %s", said)
		}
		return out.String(), err
	}
	said, err := run(file, false)
	if err != nil || !strings.Contains(said, "from now on") || !strings.Contains(said, "https://app.example/api/v1/public/addons/stripe/webhook") {
		t.Fatalf("%s, %v", said, err)
	}
	held, err := os.ReadFile(file)
	is, _ := os.Stat(file)
	if err != nil || string(held) != "# The secret of Stripe's webhook we_1\nAGENTRQ_STRIPE_WEBHOOK_SECRET=whsec_1\n" || is.Mode().Perm() != 0o600 {
		t.Errorf("the file has %q, %v, %v", held, is.Mode(), err)
	}
	if said, err := run(file, false); err != nil || !strings.Contains(said, "Nothing was made") {
		t.Errorf("again: %s, %v", said, err)
	}
	if said, err := run(file+"1", true); err != nil || !strings.Contains(said, "The old webhook stays until then") {
		t.Errorf("replaced: %s, %v", said, err)
	}
	if said, err := run(file+"1", false); err != nil || !strings.Contains(said, "The old webhook is removed.") {
		t.Errorf("after the restart: %s, %v", said, err)
	}
	must(t, os.WriteFile(file+"3", []byte("AGENTRQ_STRIPE_WEBHOOK_SECRET=whsec_mine\n"), 0o600))
	for _, other := range []string{file + "3", file + "4"} {
		if _, err := run(other, false); !errors.Is(err, entity.ErrSecretTold) {
			t.Errorf("%s: %v", other, err)
		}
	}
	if _, err := run(file, true); !errors.Is(err, entity.ErrPlaceTaken) {
		t.Errorf("over the old one: %v", err)
	}
	if _, err := run(filepath.Join(file, "in a file"), true); err == nil || errors.Is(err, entity.ErrPlaceTaken) {
		t.Errorf("no such folder: %v", err)
	}
	if _, err := run("", false); err == nil {
		t.Error("no file was named")
	}
	pretended.Fail(400)
	if _, err := run(file+"2", true); err == nil || strings.Contains(err.Error(), stripetest.Key) {
		t.Errorf("no answer: %v", err)
	}
	pretended.Fail(0)
	pretended.Break("/v1/webhook_endpoints", 400, false)
	if _, err := run(file+"2", true); err == nil {
		t.Error("not made, and no error")
	}
	if _, err := os.Stat(file + "2"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("an empty file is left: %v", err)
	}
	t.Setenv(keyEnv, "sk_live_1")
	if _, err := run(file+"2", true); !errors.Is(err, service.ErrLiveKey) {
		t.Errorf("a live key: %v", err)
	}
	t.Setenv(keyEnv, "")
	if _, err := run(file+"2", true); !errors.Is(err, service.ErrNoKey) {
		t.Errorf("no key: %v", err)
	}
	// A live one is set up after a yes, which this Stripe has no key for.
	asked := len(pretended.Endpoints())
	for _, tc := range []struct{ key, says, want string }{
		{"sk_live_1", "yes\n", "ask Stripe"}, {"rk_live_1", "yes", "ask Stripe"},
		{"sk_live_1", "y\n", "nothing was done"}, {"sk_live_1", "", "nothing was done"},
		{stripetest.Key, "yes\n", "is a sandbox's"},
	} {
		t.Setenv(keyEnv, tc.key)
		var out bytes.Buffer
		err := SetUp(t.Context(), strings.NewReader(tc.says), &out, SetUpParams{Server: "https://app.example", File: file + "2", Live: true})
		if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error()+out.String(), tc.key) {
			t.Errorf("live, with %s and %q: %v, and told %q", tc.key, tc.says, err, out.String())
		}
		if asks := strings.Contains(out.String(), "LIVE Stripe account "+stripetest.Account) && strings.Contains(out.String(), "https://app.example"); asks != (tc.key != stripetest.Key) {
			t.Errorf("live, with %s: asked %q", tc.key, out.String())
		}
	}
	if len(pretended.Endpoints()) != asked {
		t.Error("a webhook was made")
	}
}
