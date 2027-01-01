// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package webhook is the webhooks add-on: a workspace sends its events to
// the endpoints it registers, signed as Standard Webhooks signs them. A
// server built with it imports it for its init.
package webhook

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/agentrq/agentrq-pro/internal/accountid"
	"github.com/agentrq/agentrq-pro/internal/accountmove"
	webhookctrl "github.com/agentrq/agentrq-pro/webhook/internal/controller"
	"github.com/agentrq/agentrq-pro/webhook/internal/handler"
	"github.com/agentrq/agentrq-pro/webhook/internal/license"
	"github.com/agentrq/agentrq-pro/webhook/internal/model"
	"github.com/agentrq/agentrq-pro/webhook/internal/repository"
	"github.com/agentrq/agentrq-pro/webhook/internal/repository/slots"
	"github.com/agentrq/agentrq-pro/webhook/internal/webhookmcp"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/mustafaturan/fq"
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
	Hooks:      addon.Hooks{AccountDeleted: accountCleared, AccountEmptied: accountCleared, AccountIDReset: accountIDReset, WorkspaceIDReset: workspaceIDReset, WorkspaceMoved: workspaceMoved, WorkspaceMerged: workspaceMerged, AccountMoved: accountMoved},
	Check:      check,
	Build:      build,
	Telemetry:  webhookctrl.Telemetry,
	License:    "PolyForm Noncommercial License 1.0.0",
	LicenseURL: "https://github.com/agentrq/agentrq-pro/blob/main/LICENSE.md",
	// Whom to ask for a commercial license.
	LicenseEmail:   "license@agentrq.com",
	LicenseSubject: "Commercial License for Webhooks Add-on",
	// Its own key, which the config page leaves out while the server's covers it.
	LicenseField: "licenseKey",
	LicensedBy:   licensedBy,
}

func init() {
	addon.Register(AddOn)
	// Its webhooks are merged while it is off too, and send again once it is on.
	accountmove.Have(AddOn.Name, accountmove.Part{Merging: webhooksMerging})
}

// The server calls these in a transaction of its own.

// accountCleared follows an account deleted or emptied: either way its
// webhooks and their logs go at once.
func accountCleared(tx *gorm.DB, userID int64, _ time.Time) error {
	ctx, r := repository.In(tx)
	return webhookctrl.AccountCleared(ctx, r, userID)
}

func accountIDReset(tx *gorm.DB, oldID, newID int64) error {
	ctx, r := repository.In(tx)
	return webhookctrl.AccountIDReset(ctx, r, oldID, newID)
}

func workspaceIDReset(tx *gorm.DB, _, oldID, newID int64) error {
	ctx, r := repository.In(tx)
	return webhookctrl.WorkspaceIDReset(ctx, r, oldID, newID)
}

func workspaceMoved(tx *gorm.DB, workspaceID, _, to int64) error {
	ctx, r := repository.In(tx)
	return webhookctrl.WorkspaceMoved(ctx, r, workspaceID, to)
}

func workspaceMerged(tx *gorm.DB, _, workspaceID, otherID int64) error {
	ctx, r := repository.In(tx)
	return webhookctrl.WorkspaceMerged(ctx, r, workspaceID, otherID)
}

func webhooksMerging(tx *gorm.DB, merges []addon.WorkspaceMerge) ([]accountmove.Word, error) {
	ctx, r := repository.In(tx)
	return webhookctrl.Merging(ctx, r, merges)
}

// usesWorkspace is whether the workspace has a webhook.
func usesWorkspace(tx *gorm.DB, workspaceID int64) (bool, error) {
	ctx, r := repository.In(tx)
	n, err := r.CountWebhooks(ctx, workspaceID)
	return n > 0, err
}

func accountMoved(tx *gorm.DB, from, to int64) error {
	ctx, r := repository.In(tx)
	return webhookctrl.AccountMoved(ctx, r, from, to)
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

// check refuses a block an admin may not save: one whose license key may not
// be (license.CheckSaved). Which server the key is for is checked at the
// start, where the server's host is known.
func check(c addon.Config) error {
	var cfg config
	if err := c.Populate(block, &cfg); err != nil {
		return err
	}
	return license.CheckSaved(cfg.LicenseKey, now(), checkLicense)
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
	if err := accountid.CatchUp(context.Background(), h, accountIDReset); err != nil {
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
	accountmove.Have("webhook", accountmove.Part{Uses: usesWorkspace, Merging: webhooksMerging})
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
		Routes: handler.Routes(ctrl, h.AccountID),
		// The supervisor's only: a workspace's agent never manages where
		// its events go.
		SupervisorTools:        []addon.Tool{webhookmcp.Tool(ctrl)},
		SupervisorInstructions: webhookmcp.Instructions,
		AccountData:            accountData(ctrl),
		Start:                  ctrl.Start,
		Stop: func(ctx context.Context) error {
			return stop(ctx, ctrl, queue)
		},
	}, nil
}
