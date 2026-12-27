// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package webhook is the webhooks add-on: a workspace sends its events to
// the endpoints it registers, signed as Standard Webhooks signs them. A
// server built with it imports it for its init.
package webhook

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/agentrq/agentrq-pro/internal/accountid"
	webhookctrl "github.com/agentrq/agentrq-pro/webhook/internal/controller"
	"github.com/agentrq/agentrq-pro/webhook/internal/handler"
	"github.com/agentrq/agentrq-pro/webhook/internal/license"
	"github.com/agentrq/agentrq-pro/webhook/internal/model"
	"github.com/agentrq/agentrq-pro/webhook/internal/repository"
	"github.com/agentrq/agentrq-pro/webhook/internal/slots"
	"github.com/agentrq/agentrq-pro/webhook/internal/webhookmcp"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/mustafaturan/fq"
	zlog "github.com/rs/zerolog/log"
	"gorm.io/gorm"
)

// block is the add-on's config block.
const block = "webhooks"

// defaults seed the add-on's block. allowPrivateNetworks lets a webhook
// reach private addresses, and plain http, for a server whose receivers are
// on its own network; loopback is refused either way. licenseKey is the
// commercial license's key, which an admin may also paste on the config
// page: without one, the add-on runs for noncommercial use.
const defaults = `enabled: ${AGENTRQ_WEBHOOKS_ENABLED:false}
allowPrivateNetworks: ${AGENTRQ_WEBHOOKS_ALLOW_PRIVATE_NETWORKS:false}
licenseKey: ${AGENTRQ_ADDONS_WEBHOOKS_LICENSE_KEY:}
`

// AddOn is the add-on as it registers.
var AddOn = addon.AddOn{
	Name:     "webhook",
	Block:    block,
	Defaults: []byte(defaults),
	Models:   model.Models(),
	// The signing secrets, which rekey encrypts with a new key.
	Sealed: &addon.Sealed{Columns: []addon.SealedColumn{
		{Model: &model.Webhook{}, Column: "secret"},
		{Model: &model.Webhook{}, Column: "prev_secret"},
	}},
	Hooks:      addon.Hooks{AccountDeleted: accountDeleted, AccountIDReset: repository.MoveAccountID, WorkspaceIDReset: repository.MoveWorkspaceID},
	Check:      check,
	Build:      build,
	Telemetry:  webhookctrl.Telemetry,
	License:    "PolyForm Noncommercial License 1.0.0",
	LicenseURL: "https://github.com/agentrq/agentrq-pro/blob/main/LICENSE.md",
	// Whom to ask for a commercial license.
	LicenseEmail:   "license@agentrq.com",
	LicenseSubject: "Commercial License for Webhooks Add-on",
}

func init() { addon.Register(AddOn) }

// accountDeleted deletes a deleted account's webhooks, on or off: their
// endpoints, secrets and logs are the person's.
func accountDeleted(tx *gorm.DB, userID int64, _ time.Time) error {
	return repository.DeleteAccountWebhooks(tx, userID)
}

// config is the add-on's block.
type config struct {
	AllowPrivateNetworks bool   `yaml:"allowPrivateNetworks"`
	LicenseKey           string `yaml:"licenseKey"`
}

// now is the clock license keys are checked by, checkLicense the check a
// save makes, and cover the one the start makes; tests replace them.
var (
	now          = time.Now
	checkLicense = license.Check
	cover        = license.Cover
)

// check refuses a block an admin may not save: one whose license key is
// set and is not genuine, or not for this add-on. AgentRQ runs it at every
// start too, so a key that has merely ended passes: it must not stop the
// server, and the start logs it. Which server the key is for is checked at
// the start, where the server's host is known.
func check(c addon.Config) error {
	var cfg config
	if err := c.Populate(block, &cfg); err != nil {
		return err
	}
	if strings.TrimSpace(cfg.LicenseKey) == "" {
		return nil
	}
	_, err := checkLicense(cfg.LicenseKey, now())
	if errors.Is(err, license.ErrNotCurrent) {
		return nil
	}
	return err
}

// licensed is nil when the server's license covers the add-on, and logs the
// license; otherwise it is addon.ErrNotLicensed, with the reason, and the
// server starts without the add-on. Its own key is tried first, then the
// server's.
func licensed(h addon.Host, own string) error {
	names := h.LicenseNames
	var errs []error
	for _, key := range keysFor(own, h.LicenseKey) {
		l, err := cover(h.LicenseEdition, key, names, now())
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if !l.ExpiresAt.IsZero() && l.ExpiresAt.Before(now()) {
			zlog.Warn().Str("server", l.ServerName).Time("ended", l.ExpiresAt).Time("off after", l.ExpiresAt.Add(license.Grace)).Str("public_key", license.PublicKey()).
				Msg("[webhook] the license key has ended: renew it, or the add-on is off at the first start after its grace")
			return nil
		}
		ev := zlog.Info().Str("server", l.ServerName).Str("type", l.Type).Str("public_key", license.PublicKey())
		if !l.ExpiresAt.IsZero() {
			ev = ev.Time("until", l.ExpiresAt)
		}
		ev.Msg("[webhook] licensed")
		return nil
	}
	if len(errs) == 0 {
		errs = append(errs, license.ErrNoKey)
	}
	err := errors.Join(errs...)
	if errors.Is(err, license.ErrNotThisServer) {
		zlog.Warn().Err(err).Strs("accepted", names).
			Msg("[webhook] off: the license key names another server; a key must name one of the names this server's own license accepts")
	}
	return fmt.Errorf("webhook: %w; for a license, email license@agentrq.com: %w", err, addon.ErrNotLicensed)
}

// keysFor are the keys an add-on tries, its own and then the server's, each
// once: one key from Contextual, Inc. may license the server and its
// add-ons together.
func keysFor(own, server string) []string {
	var keys []string
	for _, k := range []string{strings.TrimSpace(own), strings.TrimSpace(server)} {
		if k != "" && !slices.Contains(keys, k) {
			keys = append(keys, k)
		}
	}
	return keys
}

// openQueue opens the deliveries' queue, on disk under the add-on's folder.
var openQueue = func(dir string) (fq.FileQueue, error) {
	dir = filepath.Join(dir, slots.QueueDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return fq.New(fq.Params{Path: dir, Queues: webhookctrl.Queues})
}

// stop waits for the controller to finish, or for ctx, then closes the
// queue. What it cuts short stays held on disk for the next start.
//
// Once finished, what waits is handed over. Cut short, it is not: a delivery
// may still be on its way, and the place stays taken until the process ends.
func stop(ctx context.Context, ctrl webhookctrl.Controller, queue fq.FileQueue) error {
	done := make(chan struct{})
	go func() {
		ctrl.Wait()
		close(done)
	}()
	var err error
	select {
	case <-done:
	case <-ctx.Done():
		err = ctx.Err()
	}
	// Closed whatever the deadline: it flushes what was pushed.
	queue.Close(context.WithoutCancel(ctx))
	if err == nil {
		ctrl.HandOver(ctx)
	}
	return err
}

func build(h addon.Host) (addon.Parts, error) {
	var cfg config
	if err := h.Config.Populate(block, &cfg); err != nil {
		return addon.Parts{}, err
	}
	if err := licensed(h, cfg.LicenseKey); err != nil {
		return addon.Parts{}, err
	}
	if err := accountid.CatchUp(context.Background(), h, repository.MoveAccountID); err != nil {
		return addon.Parts{}, err
	}
	// A place of this server's own: the folder may be shared with others.
	slot, err := slots.Take(h.DataDir)
	if err != nil {
		return addon.Parts{}, fmt.Errorf("webhook storage: %w", err)
	}
	heldDir := filepath.Join(slot.Dir(), slots.HeldDir)
	if err := os.MkdirAll(heldDir, 0o700); err != nil {
		slot.Release()
		return addon.Parts{}, fmt.Errorf("webhook held deliveries: %w", err)
	}
	queue, err := openQueue(slot.Dir())
	if err != nil {
		slot.Release()
		return addon.Parts{}, fmt.Errorf("webhook queue: %w", err)
	}
	ctrl := webhookctrl.New(webhookctrl.Params{
		Repository: repository.New(h.DB),
		Host:       h,
		Queue:      queue,
		Held:       heldDir,
		Slot:       slot,
		OpenQueue:  openQueue,
		Settings:   webhookctrl.Settings{AllowPrivateNetworks: cfg.AllowPrivateNetworks},
	})
	return addon.Parts{
		Routes: handler.Routes(ctrl, h.UserID),
		// The supervisor's only: a workspace's agent never manages where
		// its events go.
		SupervisorTools:        []addon.Tool{webhookmcp.Tool(ctrl)},
		SupervisorInstructions: webhookmcp.Instructions,
		Start:                  ctrl.Start,
		Stop: func(ctx context.Context) error {
			return stop(ctx, ctrl, queue)
		},
	}, nil
}
