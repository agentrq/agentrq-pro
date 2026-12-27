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

	"github.com/agentrq/agentrq-pro/stripe/internal/controller"
	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/service"
)

// SetUp has a sandbox send its webhooks to the server at address, and writes the
// secret that they are signed with into file, for who runs it alone to read. It
// tells out what it did, and never the secret. replace makes a new webhook in
// place of one that is there. The account and its key are the environment's; a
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
	switch {
	case err != nil:
		return err
	case !did.Made:
		_, err = fmt.Fprintf(out, "Stripe sends its webhooks to %s already. Nothing was made. If %s has the secret of another webhook, run this again with -replace and another file.\n", did.Address, file)
	default:
		_, err = fmt.Fprintf(out, "Stripe sends its webhooks to %s from now on.\nTheir secret is in %s, as %s. Put it into the server's environment and restart the server.\n", did.Address, file, webhookSecretEnv)
	}
	return err
}

// secretFile is a file with the secret, as a line of an environment file.
type secretFile string

func (f secretFile) There() bool {
	is, err := os.Stat(string(f))
	return err == nil && is.Size() > 0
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

func (f secretFile) Keep(secret string) error {
	return os.WriteFile(string(f), []byte(webhookSecretEnv+"="+secret+"\n"), 0o600)
}

func (f secretFile) Drop() error { return os.Remove(string(f)) }
