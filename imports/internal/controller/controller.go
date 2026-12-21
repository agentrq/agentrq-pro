// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package controller takes an account's data export as its owner uploads
// it, checks it at once, and brings it in from a queue that every node of
// the server works, so an import outlives a restart.
package controller

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/agentrq/agentrq-pro/imports/internal/entity"
	"github.com/agentrq/agentrq-pro/imports/internal/mapper"
	"github.com/agentrq/agentrq-pro/imports/internal/model"
	"github.com/agentrq/agentrq/backend/addon"
)

const (
	// MaxUnpacked is the most an upload may unpack to: the JSON core reads.
	MaxUnpacked = 64 << 20
	// window is the stretch the daily cap counts over.
	window = 24 * time.Hour
)

// What the endpoint answers an upload it will not take.
const (
	msgNotGzip  = "Upload the .json.gz file that Export my data downloads"
	msgCorrupt  = "The file is not a readable .json.gz file; download it again with Export my data"
	msgTooLarge = "The file unpacks to more than 64 MiB, the most an import takes"
	msgBusy     = "An import is already running; you'll get an email when it's done"
)

// gzipMagic starts every gzip file.
var gzipMagic = []byte{0x1f, 0x8b}

// Controller takes imports and runs them.
type Controller interface {
	// Import checks gz, an account's data export as Export my data
	// downloads it, against userID's account: what it would bring in, what
	// it leaves as it is, and what it leaves out and why, for the person to
	// approve. Only once confirm says they did is it queued: the import
	// itself runs later, on whichever node claims it. A file or account
	// that cannot take it now is an *entity.ImportError.
	Import(ctx context.Context, userID int64, gz []byte, confirm bool) (entity.Import, error)
	// Start runs the worker until ctx ends or Stop.
	Start(ctx context.Context) error
	// Stop ends the worker and waits for it, within ctx.
	Stop(ctx context.Context) error
}

// Repository is what the controller reads and writes.
type Repository interface {
	CreateJob(ctx context.Context, j model.Job) error
	DeleteJob(ctx context.Context, id int64) error
	ActiveJobIDs(ctx context.Context, userID int64) ([]int64, error)
	JobTimesSince(ctx context.Context, userID int64, since time.Time) ([]time.Time, error)
	ClaimJob(ctx context.Context, now, staleBefore time.Time) (model.Job, bool, error)
	FinishJob(ctx context.Context, id int64, attempts int, status int16, result string, now time.Time) (bool, error)
	RequeueJob(ctx context.Context, id int64, attempts int, now time.Time) (bool, error)
	HeartbeatJob(ctx context.Context, id int64, attempts int, now time.Time) error
}

// The add-on's telemetry actions.
const (
	ActionQueued   = "queued"
	ActionImported = "imported"
	ActionRefused  = "refused"
	ActionFailed   = "failed"
)

// Telemetry lists the actions for the add-on's registration.
var Telemetry = []addon.TelemetryAction{
	{Name: ActionQueued}, {Name: ActionImported}, {Name: ActionRefused}, {Name: ActionFailed},
}

// Settings are the add-on's config, as the controller takes it.
type Settings struct {
	// MaxImportsPerDay is how many imports one account may start in any 24
	// hours; 0 is no cap.
	MaxImportsPerDay int
}

// Params are a controller's dependencies.
type Params struct {
	Repository Repository
	// Host is the server: its import, ids, mail and telemetry.
	Host     addon.Host
	Settings Settings
	// Now is the clock; nil is time.Now.
	Now func() time.Time
	// Tick is how often the worker looks for a job no kick told it of; 0
	// is tick.
	Tick time.Duration
}

type controller struct {
	repo     Repository
	host     addon.Host
	settings Settings
	now      func() time.Time
	tick     time.Duration
	// kick wakes the worker for a job just queued.
	kick chan struct{}

	mu     sync.Mutex
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// New returns the controller on p.
func New(p Params) Controller {
	c := &controller{repo: p.Repository, host: p.Host, settings: p.Settings, now: p.Now, tick: p.Tick, kick: make(chan struct{}, 1)}
	if c.now == nil {
		c.now = time.Now
	}
	if c.tick <= 0 {
		c.tick = tick
	}
	return c
}

func (c *controller) Import(ctx context.Context, userID int64, gz []byte, confirm bool) (entity.Import, error) {
	if userID == 0 {
		return entity.Import{}, entity.ErrNotFound
	}
	file, err := unpack(gz)
	if err != nil {
		c.count(ctx, ActionRefused, userID, "human")
		return entity.Import{}, err
	}
	if active, err := c.repo.ActiveJobIDs(ctx, userID); err != nil {
		return entity.Import{}, err
	} else if len(active) > 0 {
		return entity.Import{}, busy()
	}
	now := c.now().UTC()
	if err := c.underCap(ctx, userID, now); err != nil {
		return entity.Import{}, err
	}
	counts, err := c.host.CheckAccountImport(ctx, userID, file)
	if err != nil {
		var refusal *addon.Refusal
		if errors.As(err, &refusal) {
			c.count(ctx, ActionRefused, userID, "human")
			return entity.Import{}, &entity.ImportError{Status: refusal.Status, Message: refusal.Message, Reasons: refusal.Reasons}
		}
		return entity.Import{}, err
	}
	if !confirm {
		// Nothing is kept of a file not yet approved.
		return entity.Import{Counts: counts}, nil
	}
	j := model.Job{ID: c.host.NextID(), UserID: userID, CreatedAt: now, UpdatedAt: now, Status: model.JobQueued, File: gz}
	if err := c.repo.CreateJob(ctx, j); err != nil {
		return entity.Import{}, err
	}
	// Two uploads at once both found no active job. This one goes when
	// any other is there now: at worst both go, and the person tries
	// again; a file is never imported twice. Ids alone cannot decide, as
	// the nodes' clocks may differ.
	active, err := c.repo.ActiveJobIDs(ctx, userID)
	if err == nil && slices.ContainsFunc(active, func(id int64) bool { return id != j.ID }) {
		err = busy()
	}
	if err != nil {
		if derr := c.repo.DeleteJob(context.WithoutCancel(ctx), j.ID); derr != nil {
			err = errors.Join(err, derr)
		}
		return entity.Import{}, err
	}
	c.count(ctx, ActionQueued, userID, "human")
	c.wake()
	return entity.Import{ID: j.ID, Status: mapper.FromJobStatusModelToEntity(j.Status), Counts: counts}, nil
}

func busy() error { return &entity.ImportError{Status: http.StatusConflict, Message: msgBusy} }

// unpack is gz unzipped, or the *entity.ImportError an upload that is not
// an export, or is too large, is answered with.
func unpack(gz []byte) ([]byte, error) {
	if !bytes.HasPrefix(gz, gzipMagic) {
		return nil, &entity.ImportError{Status: http.StatusUnprocessableEntity, Message: msgNotGzip}
	}
	zr, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		return nil, &entity.ImportError{Status: http.StatusUnprocessableEntity, Message: msgCorrupt}
	}
	file, err := io.ReadAll(io.LimitReader(zr, MaxUnpacked+1))
	if err != nil {
		return nil, &entity.ImportError{Status: http.StatusUnprocessableEntity, Message: msgCorrupt}
	}
	if len(file) > MaxUnpacked {
		return nil, &entity.ImportError{Status: http.StatusUnprocessableEntity, Message: msgTooLarge}
	}
	return file, nil
}

// underCap refuses an import past the account's daily cap, saying when the
// next is taken: once all but cap-1 of those in the window have aged out.
func (c *controller) underCap(ctx context.Context, userID int64, now time.Time) error {
	limit := c.settings.MaxImportsPerDay
	if limit <= 0 {
		return nil
	}
	times, err := c.repo.JobTimesSince(ctx, userID, now.Add(-window))
	if err != nil || len(times) < limit {
		return err
	}
	return &entity.ImportError{
		Status:  http.StatusTooManyRequests,
		Message: fmt.Sprintf("You can import %s a day", plural(limit, "time")),
		RetryAt: times[len(times)-limit].Add(window),
	}
}

// RetryAfter is how long until at, in whole seconds rounded up, and 1 at
// least: a Retry-After of 0 would invite a retry that is refused again.
func RetryAfter(at, now time.Time) int {
	return max(1, int(math.Ceil(at.Sub(now).Seconds())))
}

// plural is n of what, with an s when it is not one.
func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

// count counts one of the add-on's actions; actor is empty for the
// server's own.
func (c *controller) count(ctx context.Context, action string, userID int64, actor string) {
	c.host.Count(ctx, addon.Count{Action: action, UserID: userID, Actor: actor})
}
