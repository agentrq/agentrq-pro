// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Command stripe-setup has Stripe tell a server what changes: it
// makes the webhook, and writes its secret into a file that only you can read.
// The secret is never shown.
//
//	export AGENTRQ_STRIPE_ACCOUNT_ID=... AGENTRQ_STRIPE_ACCOUNT_SECRET=...
//	go run ./scripts/stripe-setup -server https://agentrq.example.com \
//	  -secret-file ~/stripe-webhook.env
//
// Run again it makes nothing twice, and removes what -replace replaced. A live
// key is refused without -live, which asks once more. The products, the prices and the settings of
// Stripe's own pages are made by the server, when a plan goes on sale and when
// they are first needed.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/agentrq/agentrq-pro/stripe"
)

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "stripe-setup:", err)
		os.Exit(2)
	}
}

func run(ctx context.Context, args []string, in io.Reader, out io.Writer) error {
	flags := flag.NewFlagSet("stripe-setup", flag.ContinueOnError)
	server := flags.String("server", "", "the server's address, such as https://agentrq.example.com")
	file := flags.String("secret-file", "", "the file to write the webhook's secret into; it must not be there yet")
	replace := flags.Bool("replace", false, "make a new webhook with a new secret; the one that is there stays until you run this again")
	live := flags.Bool("live", false, "set up the live account, which charges real money, with its live key")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() > 0 {
		// "-replace false" would be read as -replace.
		return fmt.Errorf("%q is none of the options", flags.Arg(0))
	}
	return stripe.SetUp(ctx, in, out, stripe.SetUpParams{Server: *server, File: *file, Replace: *replace, Live: *live})
}
