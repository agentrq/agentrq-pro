// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package stripe

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"

	"github.com/agentrq/agentrq-pro/stripe/internal/controller"
	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/service"
)

// SetUp has a sandbox send its webhooks to the server at address, and writes the
// secret that they are signed with into file, for who runs it alone to read. It
// tells out what it did, and never the secret. replace makes a new webhook
// beside one that is there, which goes when it is run again. The account and its key are the environment's; a
// live key is refused.
func SetUp(ctx context.Context, out io.Writer, address, file string, replace bool) error {
	if file == "" {
		return errors.New("name the file for the secret with -secret-file")
	}
	asked, err := service.New(service.Params{Account: os.Getenv(accountEnv), Key: os.Getenv(keyEnv), URL: stripeURL})
	if err != nil {
		return fmt.Errorf("the account in %s and its key in %s cannot be used: %w", accountEnv, keyEnv, err)
	}
	did, err := controller.SetUp(ctx, asked, entity.SetUp{Address: address, Secret: secretFile(file), Replace: replace})
	if err != nil {
		return err
	}
	says := fmt.Sprintf("Stripe sends its webhooks to %s already, and their secret is in %s. Nothing was made.\n", did.Address, file)
	if did.Made {
		says = fmt.Sprintf("Stripe sends its webhooks to %s from now on.\nTheir secret is in %s, as %s. Put it into the server's environment and restart the server.\n", did.Address, file, webhookSecretEnv)
	}
	if did.Old > 0 {
		says += "The old webhook stays until then, so that the server misses nothing. After the restart, run this again with the same file and without -replace: it removes the old one.\n"
	}
	if did.Removed > 0 {
		says += "The old webhook is removed.\n"
	}
	_, err = io.WriteString(out, says)
	return err
}

// secretFile is a file with the secret, as a line of an environment file. A
// comment before it says which webhook it is of.
type secretFile string

const secretOf = "# The secret of Stripe's webhook "

func (f secretFile) Of() string {
	held, err := os.ReadFile(string(f))
	first, _, _ := strings.Cut(string(held), "\n")
	id, is := strings.CutPrefix(first, secretOf)
	if err != nil || !is {
		return ""
	}
	return id
}

func (f secretFile) Reserve() error {
	file, err := os.OpenFile(string(f), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return entity.ErrPlaceTaken
	}
	if err != nil {
		return err
	}
	return file.Close()
}

func (f secretFile) Keep(id, secret string) error {
	return os.WriteFile(string(f), []byte(secretOf+id+"\n"+webhookSecretEnv+"="+secret+"\n"), 0o600)
}

func (f secretFile) Drop() error { return os.Remove(string(f)) }
