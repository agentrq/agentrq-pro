// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/agentrq/agentrq-pro/internal/workspaceid"
	"github.com/agentrq/agentrq-pro/webhook/internal/audits"

	"github.com/agentrq/agentrq/backend/addon"
	"github.com/mustafaturan/fq"
	zlog "github.com/rs/zerolog/log"

	entity "github.com/agentrq/agentrq-pro/webhook/internal/entity"
	"github.com/agentrq/agentrq-pro/webhook/internal/mapper"
	"github.com/agentrq/agentrq-pro/webhook/internal/model"
	"github.com/agentrq/agentrq-pro/webhook/internal/repository"
	"github.com/agentrq/agentrq-pro/webhook/internal/repository/slots"
)

const (
	// MaxPerWorkspace is how many webhooks a workspace may have.
	MaxPerWorkspace = 10
	maxURLLength    = 2048
	maxDescription  = 255
	// rotationOverlap is how long a rotated-out secret still signs, so a
	// receiver can change to the new one without dropping a delivery.
	rotationOverlap = 24 * time.Hour
	// disableAfter is how long a webhook may fail every delivery before it
	// is turned off.
	disableAfter = 24 * time.Hour
	// emailTimeout bounds the email that a webhook was turned off, so a
	// slow mail server cannot hold up a shutdown.
	emailTimeout = 30 * time.Second
	// DisabledFailing is the DisabledReason of a webhook turned off for
	// failing.
	DisabledFailing = "failing"
)

// Controller manages a workspace's webhooks and sends them its events.
type Controller interface {
	// EventTypes lists the events a webhook may be sent.
	EventTypes() []entity.WebhookEventType
	List(ctx context.Context, userID, workspaceID int64) ([]entity.Webhook, error)
	Get(ctx context.Context, userID, workspaceID, id int64) (entity.Webhook, error)
	// Create returns the webhook with its secret, once its endpoint
	// answered a webhook.verification event with its challenge.
	Create(ctx context.Context, userID, workspaceID int64, req entity.WebhookRequest) (entity.Webhook, error)
	// Update changes the fields req sets. Turning a webhook on starts its
	// failure clock again; turning it on or moving it checks its endpoint
	// as Create does.
	Update(ctx context.Context, userID, workspaceID, id int64, req entity.WebhookRequest) (entity.Webhook, error)
	Delete(ctx context.Context, userID, workspaceID, id int64) error
	// RevealSecret returns the webhook with its secret.
	RevealSecret(ctx context.Context, userID, workspaceID, id int64) (entity.Webhook, error)
	// RotateSecret replaces the secret, still signing with the old one for
	// a day, and returns the webhook with the new one.
	RotateSecret(ctx context.Context, userID, workspaceID, id int64) (entity.Webhook, error)
	// Test sends a webhook.tested event, returning its delivery.
	Test(ctx context.Context, userID, workspaceID, id int64) (entity.WebhookDelivery, error)
	// DeliveryPageLimit is how many deliveries of a log a page holds, given
	// the number asked for, nil when none is. ok is false for a number no
	// page has.
	DeliveryPageLimit(asked *int) (limit int, ok bool)
	// ListDeliveries returns a page of a webhook's log, newest first.
	ListDeliveries(ctx context.Context, userID, workspaceID, id, beforeID int64, limit int) ([]entity.WebhookDelivery, error)
	// ExportAccountData are the webhooks of the account's workspaces, without
	// their secrets.
	ExportAccountData(ctx context.Context, accountID int64) ([]entity.AccountWebhook, error)
	// CheckAccountData is what ImportAccountData would bring in, and writes
	// nothing.
	CheckAccountData(ctx context.Context, r Repository, in entity.AccountDataImport) (addon.AccountDataResult, error)
	// ImportAccountData brings the webhooks of a file in through r, each off
	// and with a secret of its own.
	ImportAccountData(ctx context.Context, r Repository, in entity.AccountDataImport) (addon.AccountDataResult, error)
	// Start subscribes to the events and runs the delivery workers until
	// ctx ends.
	Start(ctx context.Context) error
	// Wait returns once what Start runs has stopped, after its ctx ended.
	Wait()
	// HandOver leaves this server's deliveries where the next to run finds
	// them, after Wait and once Queue is closed.
	HandOver(ctx context.Context)
}

// Repository is what the controller reads and writes.
type Repository = repository.Repository

// The add-on's telemetry actions: a person's changes are stored, and the
// deliveries, too many to store, are counted on Prometheus only.
const (
	ActionCreate           = "create"
	ActionUpdate           = "update"
	ActionDelete           = "delete"
	ActionDisable          = "disable"
	ActionDeliverSucceeded = "deliver_succeeded"
	ActionDeliverFailed    = "deliver_failed"
)

// Telemetry lists the actions for the add-on's registration.
var Telemetry = []addon.TelemetryAction{
	{Name: ActionCreate}, {Name: ActionUpdate}, {Name: ActionDelete}, {Name: ActionDisable},
	{Name: ActionDeliverSucceeded, NotStored: true}, {Name: ActionDeliverFailed, NotStored: true},
}

// Params are a controller's dependencies.
type Params struct {
	Repository Repository
	// Host is the server: its events, workspaces, mail, keys and clients.
	Host addon.Host
	// Queue holds the deliveries' jobs, on disk; its queues are Queues.
	Queue fq.FileQueue
	// Held is the folder for the jobs taken off Queue and not yet done.
	Held string
	// Slot is this server's place in the add-on's folder, which Queue and
	// Held are in, and OpenQueue opens the queue of another place, given its
	// folder. A nil Slot takes over no other server's deliveries.
	Slot      *slots.Slot
	OpenQueue func(dir string) (fq.FileQueue, error)
	// Limiter caps an account's endpoint checks; nil is one a second and
	// five a minute.
	Limiter  Limiter
	Settings Settings
	// Now is the clock; nil is time.Now.
	Now func() time.Time
}

type controller struct {
	repo     Repository
	host     addon.Host
	queue    fq.FileQueue
	settings Settings
	now      func() time.Time
	client   httpDoer
	cache    *hookCache
	limiter  Limiter
	checks   hourly
	// wake has a channel per queue, signalled when a job is pushed on it.
	wake [len(tiers)]chan struct{}
	held *held
	// slot and openQueue are how the deliveries of servers that are gone are
	// taken over.
	slot      *slots.Slot
	openQueue func(dir string) (fq.FileQueue, error)
	// failed are the places that could not be taken over, once logged.
	failed sync.Map
	// unread is how many times in a row each delivery could not be read.
	unread sync.Map
	// lanes are the webhooks with deliveries waiting to be sent, and sends
	// a slot for each attempt being made, server-wide.
	lanesMu sync.Mutex
	lanes   map[int64]*lane
	sends   chan struct{}
	// lines are the events not yet queued, by their workspace, each in the
	// order they came: room has a slot for each of them, and dispatching one
	// for each being worked on.
	linesMu     sync.Mutex
	lines       map[int64][]waiting
	room        chan struct{}
	dispatching chan struct{}
	// sleep waits for d or ctx; tests replace it.
	sleep func(ctx context.Context, d time.Duration) bool
	wg    sync.WaitGroup
}

// New returns a controller; Start runs it.
func New(p Params) Controller {
	now := p.Now
	if now == nil {
		now = time.Now
	}
	limiter := p.Limiter
	if limiter == nil {
		limiter = newAccountLimiter(now)
	}
	c := &controller{
		repo: p.Repository, host: p.Host, queue: p.Queue, settings: p.Settings, now: now,
		client:  p.Host.HTTPClient(addon.HTTPOptions{Timeout: requestTimeout, AllowPrivateNetworks: p.Settings.AllowPrivateNetworks}),
		sleep:   sleepCtx,
		limiter: limiter, checks: hourly{m: map[int64]window{}},
		held: newHeld(p.Held), lanes: map[int64]*lane{}, sends: make(chan struct{}, maxSends),
		slot: p.Slot, openQueue: p.OpenQueue,
		lines: map[int64][]waiting{}, room: make(chan struct{}, maxWaiting), dispatching: make(chan struct{}, dispatchers),
	}
	c.cache = newHookCache(cacheTTL, now, c.loadHooks)
	for i := range c.wake {
		c.wake[i] = make(chan struct{}, 1)
	}
	return c
}

func (c *controller) Wait() { c.wg.Wait() }

func (c *controller) EventTypes() []entity.WebhookEventType { return catalog }

// workspace returns the workspace whose webhooks a request reads and
// writes: the account's own, and a fork's parent for a fork, which shares
// its parent's settings. Any other is not found, never forbidden, so an id
// tells nothing about a workspace that is not the caller's.
func (c *controller) workspace(ctx context.Context, userID, workspaceID int64) (int64, error) {
	ws, err := c.host.Workspace(ctx, workspaceID)
	if err != nil {
		return 0, err
	}
	if ws.UserID != userID || userID == 0 {
		return 0, entity.ErrNotFound
	}
	id := ws.ID
	if ws.ForkOfID != 0 {
		id = ws.ForkOfID
	}
	// Reset by an instance without the add-on, its webhooks are still under a
	// former id: moved before they are listed or counted. One that cannot be
	// now is by the next sweep.
	resets, err := c.resets(ctx)
	had := false
	if err == nil {
		had, err = c.moveStragglers(ctx, id, resets)
	}
	if err != nil {
		zlog.Error().Err(err).Int64("workspaceID", id).Msg("[webhook] failed to follow a workspace's new id")
	}
	if had {
		c.cache.forget(id)
	}
	return id, nil
}

func (c *controller) List(ctx context.Context, userID, workspaceID int64) ([]entity.Webhook, error) {
	wsID, err := c.workspace(ctx, userID, workspaceID)
	if err != nil {
		return nil, err
	}
	rows, err := c.repo.ListWebhooks(ctx, wsID)
	if err != nil {
		return nil, err
	}
	out := make([]entity.Webhook, len(rows))
	for i, w := range rows {
		out[i] = mapper.FromWebhookModelToEntity(w)
	}
	return out, nil
}

func (c *controller) Get(ctx context.Context, userID, workspaceID, id int64) (entity.Webhook, error) {
	w, err := c.own(ctx, userID, workspaceID, id)
	if err != nil {
		return entity.Webhook{}, err
	}
	return w.Webhook, nil
}

// own returns one of the workspace's webhooks.
func (c *controller) own(ctx context.Context, userID, workspaceID, id int64) (entity.StoredWebhook, error) {
	wsID, err := c.workspace(ctx, userID, workspaceID)
	if err != nil {
		return entity.StoredWebhook{}, err
	}
	return c.stored(c.repo.GetWebhook(ctx, id, wsID))
}

// stored is a webhook read from the repository, or its error.
func (c *controller) stored(w model.Webhook, err error) (entity.StoredWebhook, error) {
	if err != nil {
		return entity.StoredWebhook{}, err
	}
	return mapper.FromWebhookModelToStoredEntity(w), nil
}

func (c *controller) Create(ctx context.Context, userID, workspaceID int64, req entity.WebhookRequest) (entity.Webhook, error) {
	wsID, err := c.workspace(ctx, userID, workspaceID)
	if err != nil {
		return entity.Webhook{}, err
	}
	if req.URL == nil || req.Events == nil {
		return entity.Webhook{}, &entity.WebhookError{Message: "url and events are required"}
	}
	w := entity.StoredWebhook{Webhook: entity.Webhook{ID: c.host.NextID(), WorkspaceID: wsID, Enabled: true}, UserID: userID}
	if err := c.apply(&w, req); err != nil {
		return entity.Webhook{}, err
	}
	n, err := c.repo.CountWebhooks(ctx, wsID)
	if err != nil {
		return entity.Webhook{}, err
	}
	if n >= MaxPerWorkspace {
		return entity.Webhook{}, &entity.WebhookError{Message: fmt.Sprintf("a workspace has up to %d webhooks; remove one first", MaxPerWorkspace)}
	}
	secret := newSecret()
	if w.SealedSecret, err = c.seal(secret); err != nil {
		return entity.Webhook{}, err
	}
	if err := c.verify(ctx, userID, w); err != nil {
		return entity.Webhook{}, err
	}
	now := c.now()
	w.CreatedAt, w.UpdatedAt = now, now
	if err := c.repo.CreateWebhook(ctx, mapper.FromStoredWebhookEntityToModel(w)); err != nil {
		return entity.Webhook{}, err
	}
	// The id may have been reset while the endpoint was checked, after the
	// reset's hook ran. One that cannot be moved now is by the next sweep.
	resets, err := c.resets(ctx)
	if now := workspaceid.Latest(workspaceid.Next(resets), wsID); err == nil && now != wsID {
		if err = c.moveWebhooks(ctx, wsID, now); err == nil {
			w.WorkspaceID, wsID = now, now
		}
	}
	if err != nil {
		zlog.Error().Err(err).Int64("webhookID", w.ID).Msg("[webhook] failed to follow a workspace's new id")
	}
	// Or the workspace moved to another account, whose webhook it then is: it
	// would go with the one it left.
	ws, err := c.host.Workspace(ctx, wsID)
	if err == nil && ws.UserID != userID {
		if err = c.repo.SaveWorkspaceOwner(ctx, wsID, ws.UserID); err == nil {
			w.UserID = ws.UserID
		}
	}
	if err != nil {
		zlog.Error().Err(err).Int64("webhookID", w.ID).Msg("[webhook] failed to follow a workspace's new account")
	}
	// Checked again once stored: two creates at once both passed the count
	// above. Ids grow, so the webhooks past the cap are the newest, and
	// each takes only itself back.
	if all, err := c.repo.ListWebhooks(ctx, wsID); err == nil && slices.IndexFunc(all, func(o model.Webhook) bool { return o.ID == w.ID }) >= MaxPerWorkspace {
		if err := c.repo.DeleteWebhook(ctx, w.ID, wsID); err != nil {
			return entity.Webhook{}, err
		}
		return entity.Webhook{}, &entity.WebhookError{Message: fmt.Sprintf("a workspace has up to %d webhooks; remove one first", MaxPerWorkspace)}
	}
	c.cache.forget(wsID)
	c.count(ctx, ActionCreate, w, "human")
	audited(ctx, audits.Create, w).Msg("webhook created")
	out := w.Webhook
	out.Secret = secret
	return out, nil
}

func (c *controller) Update(ctx context.Context, userID, workspaceID, id int64, req entity.WebhookRequest) (entity.Webhook, error) {
	w, err := c.own(ctx, userID, workspaceID, id)
	if err != nil {
		return entity.Webhook{}, err
	}
	wasEnabled, oldURL := w.Enabled, w.URL
	if err := c.apply(&w, req); err != nil {
		return entity.Webhook{}, err
	}
	// Turned on, or pointed elsewhere while on: the endpoint is checked.
	if w.Enabled && (!wasEnabled || w.URL != oldURL) {
		if err := c.verify(ctx, userID, w); err != nil {
			return entity.Webhook{}, err
		}
	}
	ch := entity.WebhookChange{UpdatedAt: c.now()}
	if req.URL != nil {
		ch.URL = &w.URL
	}
	if req.Description != nil {
		ch.Description = &w.Description
	}
	if req.Events != nil {
		ch.Events = &w.Events
	}
	if w.Enabled != wasEnabled {
		// Off by hand is not failing, and on again starts afresh.
		ch.Enabled, ch.DisabledReason, ch.ClearFailingSince = &w.Enabled, new(string), true
	}
	if err := c.repo.UpdateWebhook(ctx, w.ID, w.WorkspaceID, mapper.FromWebhookChangeEntityToModel(ch)); err != nil {
		return entity.Webhook{}, changeError(err)
	}
	// Read again: it says what the server did meanwhile, such as turn it off.
	if w, err = c.stored(c.repo.GetWebhook(ctx, w.ID, w.WorkspaceID)); err != nil {
		return entity.Webhook{}, err
	}
	c.cache.forget(w.WorkspaceID)
	c.count(ctx, ActionUpdate, w, "human")
	audited(ctx, audits.Update, w).Msg("webhook changed")
	return w.Webhook, nil
}

// changeError is a change's error as the add-on's callers know it.
func changeError(err error) error {
	if errors.Is(err, repository.ErrConflict) {
		return entity.ErrConflict
	}
	return err
}

// apply checks and sets the fields req sets.
func (c *controller) apply(w *entity.StoredWebhook, req entity.WebhookRequest) error {
	if req.URL != nil {
		u := strings.TrimSpace(*req.URL)
		if err := c.checkURL(u); err != nil {
			return err
		}
		w.URL = u
	}
	if req.Description != nil {
		d := strings.TrimSpace(*req.Description)
		if utf8.RuneCountInString(d) > maxDescription {
			return &entity.WebhookError{Message: fmt.Sprintf("description is longer than %d characters", maxDescription)}
		}
		w.Description = d
	}
	if req.Events != nil {
		list, err := checkEvents(*req.Events)
		if err != nil {
			return err
		}
		w.Events = list
	}
	if req.Enabled != nil {
		w.Enabled = *req.Enabled
	}
	return nil
}

// checkURL refuses a URL a delivery could not, or must not, be sent to.
// Its address is checked again on every connection, where it counts.
func (c *controller) checkURL(raw string) error {
	if raw == "" || len(raw) > maxURLLength {
		return &entity.WebhookError{Message: fmt.Sprintf("url must be 1 to %d characters", maxURLLength)}
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Hostname() == "" {
		return &entity.WebhookError{Message: "url is not a valid URL"}
	}
	if u.User != nil {
		return &entity.WebhookError{Message: "url must not carry a user name or password; check the signature instead"}
	}
	if u.Fragment != "" {
		return &entity.WebhookError{Message: "url must not have a fragment"}
	}
	if isLoopbackHost(u.Hostname()) {
		return &entity.WebhookError{Message: "url must not point at localhost or a loopback address: that is the server's own machine"}
	}
	switch {
	case u.Scheme == "https":
	case u.Scheme == "http" && c.settings.AllowPrivateNetworks:
	default:
		return &entity.WebhookError{Message: "url must start with https://"}
	}
	return nil
}

// checkEvents returns the subscription sorted and without repeats, or
// refuses an event no webhook is sent.
func checkEvents(list []string) ([]string, error) {
	if len(list) == 0 {
		return nil, &entity.WebhookError{Message: "pick at least one event"}
	}
	seen := make(map[string]bool, len(list))
	out := make([]string, 0, len(list))
	for _, e := range list {
		if !knownEvents[e] || e == TestEventType || e == VerificationEventType {
			return nil, &entity.WebhookError{Message: fmt.Sprintf("%q is not an event", e)}
		}
		if !seen[e] {
			seen[e] = true
			out = append(out, e)
		}
	}
	return out, nil
}

func (c *controller) Delete(ctx context.Context, userID, workspaceID, id int64) error {
	w, err := c.own(ctx, userID, workspaceID, id)
	if err != nil {
		return err
	}
	if err := c.repo.DeleteWebhook(ctx, w.ID, w.WorkspaceID); err != nil {
		return err
	}
	c.cache.forget(w.WorkspaceID)
	c.count(ctx, ActionDelete, w, "human")
	audited(ctx, audits.Delete, w).Msg("webhook deleted")
	return nil
}

func (c *controller) RevealSecret(ctx context.Context, userID, workspaceID, id int64) (entity.Webhook, error) {
	w, err := c.own(ctx, userID, workspaceID, id)
	if err != nil {
		return entity.Webhook{}, err
	}
	out := w.Webhook
	if out.Secret, err = c.open(w.SealedSecret); err != nil {
		return entity.Webhook{}, err
	}
	audited(ctx, audits.SecretReveal, w).Msg("webhook secret revealed")
	return out, nil
}

func (c *controller) RotateSecret(ctx context.Context, userID, workspaceID, id int64) (entity.Webhook, error) {
	w, err := c.own(ctx, userID, workspaceID, id)
	if err != nil {
		return entity.Webhook{}, err
	}
	secret := newSecret()
	sealed, err := c.seal(secret)
	if err != nil {
		return entity.Webhook{}, err
	}
	now := c.now()
	until := now.Add(rotationOverlap)
	if err := c.repo.RotateWebhookSecret(ctx, w.ID, w.WorkspaceID, w.SealedSecret, sealed, until, now); err != nil {
		return entity.Webhook{}, changeError(err)
	}
	w.SealedPrevSecret, w.PrevSecretUntil, w.SealedSecret, w.UpdatedAt = w.SealedSecret, &until, sealed, now
	c.count(ctx, ActionUpdate, w, "human")
	audited(ctx, audits.SecretRotate, w).Msg("webhook secret rotated")
	out := w.Webhook
	out.Secret = secret
	return out, nil
}

func (c *controller) seal(secret string) (string, error) {
	sealed, err := c.host.Seal(secret)
	if err != nil {
		return "", fmt.Errorf("webhook: seal secret: %w", err)
	}
	return sealed, nil
}

func (c *controller) open(stored string) (string, error) {
	s, err := c.host.Open(stored)
	if err != nil {
		return "", fmt.Errorf("webhook: open secret: %w", err)
	}
	return s, nil
}

// secrets are the ones a delivery is signed with now: the current one, and
// the one a rotation replaced until it retires.
func (c *controller) secrets(w entity.StoredWebhook) ([]string, error) {
	cur, err := c.open(w.SealedSecret)
	if err != nil {
		return nil, err
	}
	out := []string{cur}
	if w.SealedPrevSecret != "" && w.PrevSecretUntil != nil && c.now().Before(*w.PrevSecretUntil) {
		prev, err := c.open(w.SealedPrevSecret)
		if err != nil {
			return nil, err
		}
		out = append(out, prev)
	}
	return out, nil
}

func (c *controller) Test(ctx context.Context, userID, workspaceID, id int64) (entity.WebhookDelivery, error) {
	w, err := c.own(ctx, userID, workspaceID, id)
	if err != nil {
		return entity.WebhookDelivery{}, err
	}
	if !w.Enabled {
		return entity.WebhookDelivery{}, &entity.WebhookError{Message: "turn the webhook on to send it a test event"}
	}
	now := c.now()
	data := map[string]any{
		"workspaceId": idString(w.WorkspaceID),
		"webhookId":   idString(w.ID),
		"message":     "A test event from AgentRQ. Your endpoint received and can verify it.",
	}
	payload, _ := envelope(TestEventType, now, data) // strings only: it cannot fail
	m := message{id: c.host.NextID(), webhookID: w.ID, event: codes[TestEventType], payload: payload}
	if err := c.enqueue(ctx, []message{m}, now); err != nil {
		return entity.WebhookDelivery{}, err
	}
	return entity.WebhookDelivery{ID: m.id, MessageID: m.messageID(), EventType: eventNames[m.event], CreatedAt: now}, nil
}

func (c *controller) DeliveryPageLimit(asked *int) (int, bool) {
	limit := entity.DefaultDeliveryPage
	if asked != nil {
		limit = *asked
	}
	return limit, limit >= 1 && limit <= entity.MaxDeliveryPage
}

func (c *controller) ListDeliveries(ctx context.Context, userID, workspaceID, id, beforeID int64, limit int) ([]entity.WebhookDelivery, error) {
	w, err := c.own(ctx, userID, workspaceID, id)
	if err != nil {
		return nil, err
	}
	rows, err := c.repo.ListWebhookDeliveries(ctx, w.ID, beforeID, limit)
	if err != nil {
		return nil, err
	}
	out := make([]entity.WebhookDelivery, len(rows))
	for i, d := range rows {
		out[i] = toDeliveryEntity(d)
	}
	return out, nil
}

// isNotFound reports a row that is gone.
func isNotFound(err error) bool { return errors.Is(err, entity.ErrNotFound) }
