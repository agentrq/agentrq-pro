// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agentrq/agentrq/backend/addon"
	"github.com/glebarez/sqlite"
	"github.com/mustafaturan/fq"
	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/internal/columns/columnstest"
	entity "github.com/agentrq/agentrq-pro/webhook/internal/entity"
	"github.com/agentrq/agentrq-pro/webhook/internal/model"
	"github.com/agentrq/agentrq-pro/webhook/internal/repository"
)

const (
	owner    = int64(7)
	stranger = int64(8)
	wsID     = int64(1000)
	forkID   = int64(1001)
	otherWS  = int64(1002)
	origin   = "https://app.example.com"
)

var errDown = errors.New("database down")

// repo is the add-on's repository, with a failure to inject per method.
type repo struct {
	Repository
	db   *gorm.DB
	mu   sync.Mutex
	fail map[string]error
	// counts are what the next CountWebhooks return, before the real count.
	counts []int64
	// stale is what the next GetWebhook returns: a read made before a
	// change that raced it.
	stale *model.Webhook
	// lost is what the next CreateWebhookDeliveries answers though it stored
	// them: the connection ended after the commit.
	lost error
	// listed runs once, after the next ListWebhooks read.
	listed func()
}

// read makes the next GetWebhook return w, as read before a change.
func (r *repo) read(w model.Webhook) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stale = &w
}

func (r *repo) GetWebhook(ctx context.Context, id, ws int64) (model.Webhook, error) {
	r.mu.Lock()
	stale := r.stale
	r.stale = nil
	r.mu.Unlock()
	if stale != nil {
		return *stale, nil
	}
	if err := r.err("GetWebhook"); err != nil {
		return model.Webhook{}, err
	}
	return r.Repository.GetWebhook(ctx, id, ws)
}

func (r *repo) err(name string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.fail[name]
}

func (r *repo) failOn(name string, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.fail[name] = err
}

func (r *repo) CreateWebhook(ctx context.Context, w model.Webhook) error {
	if err := r.err("CreateWebhook"); err != nil {
		return err
	}
	return r.Repository.CreateWebhook(ctx, w)
}

func (r *repo) CountWebhooks(ctx context.Context, id int64) (int64, error) {
	if err := r.err("CountWebhooks"); err != nil {
		return 0, err
	}
	r.mu.Lock()
	if len(r.counts) > 0 {
		n := r.counts[0]
		r.counts = r.counts[1:]
		r.mu.Unlock()
		return n, nil
	}
	r.mu.Unlock()
	return r.Repository.CountWebhooks(ctx, id)
}

func (r *repo) GetWebhookByID(ctx context.Context, id int64) (model.Webhook, error) {
	if err := r.err("GetWebhookByID"); err != nil {
		return model.Webhook{}, err
	}
	return r.Repository.GetWebhookByID(ctx, id)
}

func (r *repo) ListWebhooks(ctx context.Context, id int64) ([]model.Webhook, error) {
	if err := r.err("ListWebhooks"); err != nil {
		return nil, err
	}
	rows, err := r.Repository.ListWebhooks(ctx, id)
	r.mu.Lock()
	listed := r.listed
	r.listed = nil
	r.mu.Unlock()
	if listed != nil {
		listed()
	}
	return rows, err
}

func (r *repo) UpdateWebhook(ctx context.Context, id, ws int64, ch model.WebhookChange) error {
	if err := r.err("UpdateWebhook"); err != nil {
		return err
	}
	return r.Repository.UpdateWebhook(ctx, id, ws, ch)
}

func (r *repo) RotateWebhookSecret(ctx context.Context, id, ws int64, from, to string, until, at time.Time) error {
	if err := r.err("RotateWebhookSecret"); err != nil {
		return err
	}
	return r.Repository.RotateWebhookSecret(ctx, id, ws, from, to, until, at)
}

func (r *repo) DeleteWebhook(ctx context.Context, id, ws int64) error {
	if err := r.err("DeleteWebhook"); err != nil {
		return err
	}
	return r.Repository.DeleteWebhook(ctx, id, ws)
}

func (r *repo) RecordWebhookAttempt(ctx context.Context, id int64, at time.Time, ok bool, before, stale time.Time, reason string) (bool, error) {
	if err := r.err("RecordWebhookAttempt"); err != nil {
		return false, err
	}
	return r.Repository.RecordWebhookAttempt(ctx, id, at, ok, before, stale, reason)
}

func (r *repo) CreateWebhookDeliveries(ctx context.Context, ds []model.WebhookDelivery) error {
	if err := r.err("CreateWebhookDeliveries"); err != nil {
		return err
	}
	r.mu.Lock()
	lost := r.lost
	r.lost = nil
	r.mu.Unlock()
	if err := r.Repository.CreateWebhookDeliveries(ctx, ds); err != nil {
		return err
	}
	return lost
}

func (r *repo) WebhookDeliveryPayload(ctx context.Context, id int64) ([]byte, error) {
	if err := r.err("WebhookDeliveryPayload"); err != nil {
		return nil, err
	}
	return r.Repository.WebhookDeliveryPayload(ctx, id)
}

func (r *repo) SetWebhookDeliveryStatus(ctx context.Context, id int64, status int16, done bool) error {
	if err := r.err("SetWebhookDeliveryStatus"); err != nil {
		return err
	}
	return r.Repository.SetWebhookDeliveryStatus(ctx, id, status, done)
}

func (r *repo) ListWebhookDeliveries(ctx context.Context, id, before int64, limit int) ([]model.WebhookDelivery, error) {
	if err := r.err("ListWebhookDeliveries"); err != nil {
		return nil, err
	}
	return r.Repository.ListWebhookDeliveries(ctx, id, before, limit)
}

func (r *repo) DeleteWebhookDeliveriesBefore(ctx context.Context, before time.Time) error {
	if err := r.err("DeleteWebhookDeliveriesBefore"); err != nil {
		return err
	}
	return r.Repository.DeleteWebhookDeliveriesBefore(ctx, before)
}

func (r *repo) HasWebhookDelivery(ctx context.Context, id int64) (bool, error) {
	if err := r.err("HasWebhookDelivery"); err != nil {
		return false, err
	}
	return r.Repository.HasWebhookDelivery(ctx, id)
}

func (r *repo) QuietWorkspaces(ctx context.Context, quietSince time.Time) ([]int64, error) {
	if err := r.err("QuietWorkspaces"); err != nil {
		return nil, err
	}
	return r.Repository.QuietWorkspaces(ctx, quietSince)
}

func (r *repo) WebhookWorkspaces(ctx context.Context) ([]int64, error) {
	if err := r.err("WebhookWorkspaces"); err != nil {
		return nil, err
	}
	return r.Repository.WebhookWorkspaces(ctx)
}

func (r *repo) MoveWorkspaceWebhooks(ctx context.Context, oldID, newID int64) error {
	if err := r.err("MoveWorkspaceWebhooks"); err != nil {
		return err
	}
	return r.Repository.MoveWorkspaceWebhooks(ctx, oldID, newID)
}

func (r *repo) SaveWorkspaceOwner(ctx context.Context, workspaceID, userID int64) error {
	if err := r.err("SaveWorkspaceOwner"); err != nil {
		return err
	}
	return r.Repository.SaveWorkspaceOwner(ctx, workspaceID, userID)
}

// repoInTx is repo in a transaction, with the failures to inject there.
type repoInTx struct {
	Repository
	out *repo
}

func (r *repo) Transaction(ctx context.Context, steps func(Repository) error) error {
	return r.Repository.Transaction(ctx, func(in Repository) error { return steps(repoInTx{in, r}) })
}

func (r repoInTx) MoveWorkspaceWebhooks(ctx context.Context, oldID, newID int64) error {
	return errors.Join(r.out.err("MoveWorkspaceWebhooks"), r.Repository.MoveWorkspaceWebhooks(ctx, oldID, newID))
}

func (r repoInTx) ListWebhooks(ctx context.Context, id int64) ([]model.Webhook, error) {
	rows, err := r.Repository.ListWebhooks(ctx, id)
	return rows, errors.Join(r.out.err("ListWebhooks"), err)
}

func (r repoInTx) UpdateWebhook(ctx context.Context, id, ws int64, ch model.WebhookChange) error {
	return errors.Join(r.out.err("UpdateWebhook"), r.Repository.UpdateWebhook(ctx, id, ws, ch))
}

func (r *repo) DeleteWorkspaceWebhooks(ctx context.Context, id int64) error {
	if err := r.err("DeleteWorkspaceWebhooks"); err != nil {
		return err
	}
	return r.Repository.DeleteWorkspaceWebhooks(ctx, id)
}

func (r *repo) AccountWebhooks(ctx context.Context, accountID int64) ([]model.Webhook, error) {
	if err := r.err("AccountWebhooks"); err != nil {
		return nil, err
	}
	return r.Repository.AccountWebhooks(ctx, accountID)
}

func (r *repo) OwnWorkspaces(ctx context.Context, accountID int64) ([]model.OwnWorkspace, error) {
	if err := r.err("OwnWorkspaces"); err != nil {
		return nil, err
	}
	return r.Repository.OwnWorkspaces(ctx, accountID)
}

// email is one the host was asked to send.
type email struct {
	userID        int64
	subject, body string
}

// host is the server as the add-on sees it, recording what it is asked.
type host struct {
	mu         sync.Mutex
	workspaces map[int64]addon.Workspace
	wsErr      error
	resets     []addon.WorkspaceIDReset
	resetsErr  error
	// next runs once, after the next workspace read.
	next      func(h *host)
	events    chan addon.Event
	eventsErr error
	snapErr   error
	snapEmpty bool
	snapBad   bool
	sealErr   error
	emailErr  error
	emails    []email
	counts    []addon.Count
	n         int64
	options   []addon.HTTPOptions
}

func newHost() *host {
	return &host{
		workspaces: map[int64]addon.Workspace{
			wsID:    {ID: wsID, UserID: owner, Name: "main"},
			forkID:  {ID: forkID, UserID: owner, Name: "fork", ForkOfID: wsID},
			otherWS: {ID: otherWS, UserID: stranger, Name: "theirs"},
		},
		events: make(chan addon.Event),
		n:      100,
	}
}

// set changes the host under its lock.
func (h *host) set(f func(h *host)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	f(h)
}

// remove deletes a workspace.
func (h *host) remove(id int64) { h.set(func(h *host) { delete(h.workspaces, id) }) }

func (h *host) counted(action string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for _, c := range h.counts {
		if c.Action == action {
			n++
		}
	}
	return n
}

func (h *host) sent() []email {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]email(nil), h.emails...)
}

func (h *host) addon() addon.Host {
	return addon.Host{
		Origin: origin,
		NextID: func() int64 {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.n++
			return h.n
		},
		Workspace: func(_ context.Context, id int64) (addon.Workspace, error) {
			h.mu.Lock()
			defer h.mu.Unlock()
			if h.wsErr != nil {
				return addon.Workspace{}, h.wsErr
			}
			w, ok := h.workspaces[id]
			if next := h.next; next != nil {
				h.next = nil
				next(h)
			}
			if !ok {
				return addon.Workspace{}, addon.ErrNotFound
			}
			return w, nil
		},
		WorkspaceIDResets: func(context.Context, time.Time) ([]addon.WorkspaceIDReset, error) {
			h.mu.Lock()
			defer h.mu.Unlock()
			if h.resetsErr != nil {
				return nil, h.resetsErr
			}
			return slices.Clone(h.resets), nil
		},
		// Events closes its channel when ctx ends, as the server's does.
		Events: func(ctx context.Context) (<-chan addon.Event, error) {
			h.mu.Lock()
			in, err := h.events, h.eventsErr
			h.mu.Unlock()
			if err != nil {
				return nil, err
			}
			out := make(chan addon.Event)
			go func() {
				defer close(out)
				for {
					select {
					case <-ctx.Done():
						return
					case ev, ok := <-in:
						if !ok {
							return
						}
						select {
						case out <- ev:
						case <-ctx.Done():
							return
						}
					}
				}
			}()
			return out, nil
		},
		Snapshot: func(_ context.Context, e addon.Event) (string, any, error) {
			h.mu.Lock()
			defer h.mu.Unlock()
			switch {
			case h.snapErr != nil:
				return "", nil, h.snapErr
			case h.snapEmpty:
				return "", nil, nil
			case h.snapBad:
				return "bad", make(chan int), nil
			}
			return "thing", map[string]any{"id": e.ResourceID}, nil
		},
		Email: func(_ context.Context, userID int64, subject, body string) error {
			h.mu.Lock()
			defer h.mu.Unlock()
			if h.emailErr != nil {
				return h.emailErr
			}
			h.emails = append(h.emails, email{userID, subject, body})
			return nil
		},
		Seal: func(plain string) (string, error) {
			h.mu.Lock()
			defer h.mu.Unlock()
			if h.sealErr != nil {
				return "", h.sealErr
			}
			return "sealed:" + hex.EncodeToString([]byte(plain)), nil
		},
		Open: func(sealed string) (string, error) {
			plain, ok := strings.CutPrefix(sealed, "sealed:")
			b, err := hex.DecodeString(plain)
			if !ok || err != nil {
				return "", errors.New("not sealed")
			}
			return string(b), nil
		},
		HTTPClient: func(o addon.HTTPOptions) *http.Client {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.options = append(h.options, o)
			return &http.Client{}
		},
		Count: func(_ context.Context, c addon.Count) {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.counts = append(h.counts, c)
		},
	}
}

// clock is a settable time.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// limiter allows every check, or none.
type limiter struct{ allow bool }

func (l limiter) AllowWebhookVerification(int64) bool { return l.allow }
func (limiter) sweep(time.Time)                       {}

type fixture struct {
	c     *controller
	repo  *repo
	host  *host
	clock *clock
	queue fq.FileQueue
}

func setup(t *testing.T) fixture {
	t.Helper()
	db, err := columnstest.Open(sqlite.Open("file::memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	// Every pooled connection to ":memory:" is a database of its own.
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.Webhook{}, &model.WebhookDelivery{}); err != nil {
		t.Fatal(err)
	}
	q, err := fq.New(fq.Params{Path: t.TempDir(), Queues: Queues})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { q.Close(context.Background()) })
	r := &repo{Repository: repository.New(func(context.Context) *gorm.DB { return db }), db: db, fail: map[string]error{}}
	h := newHost()
	clk := &clock{t: time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)}
	c := New(Params{
		Repository: r, Host: h.addon(), Queue: q, Held: t.TempDir(), Limiter: limiter{allow: true},
		Settings: Settings{AllowPrivateNetworks: true}, Now: clk.now,
	}).(*controller)
	// Every host but the test's own servers is an endpoint that verifies.
	c.client = &http.Client{Transport: echoTransport{}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	// Waits are instant: the clock is what moves.
	c.sleep = func(ctx context.Context, d time.Duration) bool {
		if d > 0 {
			clk.add(d)
		}
		return ctx.Err() == nil
	}
	return fixture{c: c, repo: r, host: h, clock: clk, queue: q}
}

// dispatch queues the deliveries of an event that comes now.
func (f fixture) dispatch(ctx context.Context, ev addon.Event) error {
	return f.c.dispatch(ctx, ctx, waiting{ev, f.clock.now()})
}

func ptr[T any](v T) *T { return &v }

// receiverHost names the test's own servers. A webhook may not name
// loopback, so they are addressed by it, and echoTransport takes it there.
const receiverHost = "receiver.test"

// asReceiver is a test server's URL, by receiverHost.
func asReceiver(u string) string {
	return strings.Replace(u, "127.0.0.1", receiverHost, 1)
}

// echoTransport answers a check with its challenge, and anything else with
// 204, except to receiverHost, which it reaches on loopback.
type echoTransport struct{}

func (echoTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Hostname() == receiverHost {
		local := req.Clone(req.Context())
		local.URL.Host = "127.0.0.1:" + req.URL.Port()
		return http.DefaultTransport.RoundTrip(local)
	}
	return echo(req), nil
}

// echo answers a request as an endpoint that verifies does.
func echo(req *http.Request) *http.Response {
	var body struct {
		Type string            `json:"type"`
		Data map[string]string `json:"data"`
	}
	b, _ := io.ReadAll(req.Body)
	_ = json.Unmarshal(b, &body)
	if body.Type != VerificationEventType {
		return &http.Response{StatusCode: 204, Body: io.NopCloser(strings.NewReader("")), Header: http.Header{}, Request: req}
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"challenge":"` + body.Data["challenge"] + `"}`)), Header: http.Header{}, Request: req}
}

// create adds a webhook to the owner's workspace.
func (f fixture) create(t *testing.T, url string, events ...string) entity.Webhook {
	t.Helper()
	w, err := f.c.Create(context.Background(), owner, wsID, entity.WebhookRequest{URL: &url, Events: &events})
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func (f fixture) delivery(t *testing.T, id int64) model.WebhookDelivery {
	t.Helper()
	var d model.WebhookDelivery
	if err := f.repo.db.First(&d, id).Error; err != nil {
		t.Fatal(err)
	}
	return d
}

func (f fixture) webhook(t *testing.T, id int64) model.Webhook {
	t.Helper()
	w, err := f.repo.Repository.GetWebhookByID(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// pop takes the next job off a tier's queue.
func (f fixture) pop(t *testing.T, tier int) (job, bool) {
	t.Helper()
	b, err := f.queue.Pop(context.Background(), uint8(tier+1))
	if errors.Is(err, fq.ErrEmpty) {
		return job{}, false
	}
	if err != nil {
		t.Fatal(err)
	}
	j, ok := decodeJob(b)
	if !ok {
		t.Fatalf("bad job %x", b)
	}
	return j, true
}
