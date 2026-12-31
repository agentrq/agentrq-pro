// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/agentrq/agentrq/backend/addon"
	"github.com/mustafaturan/fq"
	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/internal/workspaceid"
	"github.com/agentrq/agentrq-pro/webhook/internal/audits"
	entity "github.com/agentrq/agentrq-pro/webhook/internal/entity"
	"github.com/agentrq/agentrq-pro/webhook/internal/model"
)

// tiers are the delays before each attempt, as Standard Webhooks suggests,
// cut to end within the day after which a failing webhook is turned off:
// the first attempt at once, the last about 17.6 hours after it. Each has
// a queue of its own, so every job in one waits as long, and the queue is
// due in the order it was filled. A job taken off it is held on disk until
// it is done, never pushed back, so that order holds across restarts.
var tiers = [...]time.Duration{0, 5 * time.Second, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 5 * time.Hour, 10 * time.Hour}

// Queues are the fq queues a controller's Queue must have: one per tier.
var Queues = func() []fq.QueueConfig {
	qs := make([]fq.QueueConfig, len(tiers))
	for i := range tiers {
		qs[i] = fq.QueueConfig{ID: uint8(i + 1), Name: "webhook-" + strconv.Itoa(i)}
	}
	return qs
}()

// streakGap is the longest two attempts of a failing webhook can be apart
// and still be one stretch of failures: longer than the longest wait
// between retries, so a webhook failing every delivery never restarts its
// clock.
var streakGap = tiers[len(tiers)-1] + 2*time.Hour

const (
	// workers take the first attempts off their queue; retryWorkers each
	// later tier's, waiting until each is due. Neither sends: a lane does.
	workers      = 8
	retryWorkers = 2
	// laneSends are the attempts a webhook may have in flight at once, and
	// laneDepth the deliveries it may have waiting for one: one slow
	// endpoint holds up only its own. maxSends caps attempts server-wide.
	laneSends = 2
	laneDepth = 256
	maxSends  = 64
	// poll is how often an idle worker looks at its queue when nothing
	// woke it: for jobs another process pushed, and as a fallback.
	poll           = time.Second
	requestTimeout = 15 * time.Second
	// maxResponseRead is how much of an answer is read, so the connection
	// can be reused; maxBodyKept how much the endpoint check looks at.
	maxBodyKept     = 2 << 10
	maxResponseRead = 64 << 10
	maxErrorKept    = 512
	// maxPayload is the largest message a delivery sends: an event's
	// snapshot is far smaller, never a conversation or a document.
	maxPayload = 1 << 20
	// deliveryRetention is how long a delivery stays in a webhook's log:
	// its status, its message being deleted after the last attempt.
	deliveryRetention = 3 * 24 * time.Hour
	sweepEvery        = time.Hour
	userAgent         = "AgentRQ-Webhooks/1.0"
	jobHeader         = 28
)

// message is what a delivery sends.
type message struct {
	// id is the delivery's, and the webhook-id header is msg_ and its base62.
	id        int64
	webhookID int64
	event     int16
	// payload waits in the delivery's row, not in its job, so deleting the
	// webhook deletes it. A job queued before that was so carries its own.
	payload []byte
}

// messageID is a message's webhook-id header, the same on every attempt
// so a receiver can drop one it has seen.
func (m message) messageID() string { return "msg_" + idString(m.id) }

// job is a queued attempt of a message: the attempts made before it, and
// when it is due.
type job struct {
	message
	attempts int16
	due      time.Time
}

// encode is a job as its queue and its held file keep it.
func (j job) encode() ([]byte, error) {
	if len(j.payload) > maxPayload {
		return nil, errTooLarge
	}
	b := make([]byte, jobHeader+len(j.payload))
	binary.BigEndian.PutUint64(b, uint64(j.id))
	binary.BigEndian.PutUint64(b[8:], uint64(j.webhookID))
	binary.BigEndian.PutUint16(b[16:], uint16(j.event))
	binary.BigEndian.PutUint16(b[18:], uint16(j.attempts))
	binary.BigEndian.PutUint64(b[20:], uint64(j.due.UnixNano()))
	copy(b[jobHeader:], j.payload)
	return b, nil
}

func decodeJob(b []byte) (job, bool) {
	if len(b) < jobHeader {
		return job{}, false
	}
	return job{
		message: message{
			id:        int64(binary.BigEndian.Uint64(b)),
			webhookID: int64(binary.BigEndian.Uint64(b[8:])),
			event:     int16(binary.BigEndian.Uint16(b[16:])),
			payload:   b[jobHeader:],
		},
		attempts: int16(binary.BigEndian.Uint16(b[18:])),
		due:      time.Unix(0, int64(binary.BigEndian.Uint64(b[20:]))),
	}, true
}

// httpDoer sends a request; *http.Client is one.
type httpDoer interface {
	Do(req *http.Request) (*http.Response, error)
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// enqueue stores messages as deliveries not yet sent, then queues their
// first attempts. It may be called again with the same messages after it
// failed: none is queued before all are stored.
func (c *controller) enqueue(ctx context.Context, ms []message, at time.Time) error {
	ds := make([]model.WebhookDelivery, len(ms))
	for i, m := range ms {
		ds[i] = model.WebhookDelivery{ID: m.id, WebhookID: m.webhookID, EventType: m.event, Status: model.WebhookDeliveryNotSent, Payload: m.payload, CreatedAt: at}
		if len(m.payload) > maxPayload {
			zlog.Error().Err(errTooLarge).Int64("deliveryID", m.id).Msg("[webhook] failed to queue a delivery")
			ds[i].Status, ds[i].Payload = model.WebhookDeliveryNoAnswer, nil
		}
	}
	if err := c.repo.CreateWebhookDeliveries(ctx, ds); err != nil {
		return err
	}
	for i, m := range ms {
		if ds[i].Status == model.WebhookDeliveryNoAnswer {
			continue
		}
		m.payload = nil
		// Not queued, it is not held anywhere: it says it was never answered.
		if !c.push(ctx, 0, job{message: m, due: at}) {
			c.setStatus(ctx, m.id, model.WebhookDeliveryNoAnswer, true)
		}
	}
	return nil
}

// push queues a job on a tier's queue, on disk, so a job outlives a
// restart, and reports whether it could.
func (c *controller) push(ctx context.Context, tier int, j job) bool {
	b, err := j.encode()
	if err == nil {
		err = c.queue.Push(context.WithoutCancel(ctx), uint8(tier+1), b)
	}
	if err != nil {
		zlog.Error().Err(err).Int64("deliveryID", j.id).Msg("[webhook] failed to queue a delivery")
		return false
	}
	select {
	case c.wake[tier] <- struct{}{}:
	default:
	}
	return true
}

func (c *controller) Start(ctx context.Context) error {
	// Before the first event, which would not find a webhook left under a
	// workspace's former id. A failure is tried again by the sweep.
	if err := c.followResets(ctx); err != nil {
		zlog.Error().Err(err).Msg("[webhook] failed to follow the reset workspace ids")
	}
	// What the last run held, and what servers that are gone left, before a
	// worker reads a queue, which may have some of it again.
	held, err := c.held.load()
	if err != nil {
		zlog.Error().Err(err).Msg("[webhook] failed to read the held deliveries: they are read again")
	}
	unread := err != nil
	c.resume(ctx, append(held, c.adopt(ctx)...))
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		c.watch(ctx, unread)
	}()
	for tier := range tiers {
		n := retryWorkers
		if tier == 0 {
			n = workers
		}
		for range n {
			c.wg.Add(1)
			go func() {
				defer c.wg.Done()
				c.work(ctx, tier)
			}()
		}
	}
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		c.sweep(ctx)
	}()
	return c.subscribe(ctx)
}

// work runs one worker of a tier until ctx ends: it takes each job off the
// queue, holds it on disk, and hands it to its webhook's lane once due.
func (c *controller) work(ctx context.Context, tier int) {
	for ctx.Err() == nil {
		b, err := c.queue.Pop(ctx, uint8(tier+1))
		if err != nil {
			if !errors.Is(err, fq.ErrEmpty) && ctx.Err() == nil {
				zlog.Error().Err(err).Int("tier", tier).Msg("[webhook] failed to read the queue")
			}
			select {
			case <-ctx.Done():
				return
			case <-c.wake[tier]:
			case <-time.After(poll):
			}
			continue
		}
		j, ok := decodeJob(b)
		if !ok || !c.held.hold(j) {
			continue
		}
		if !c.sleep(ctx, j.due.Sub(c.now())) {
			return // stopping: the next start has it, held
		}
		c.toLane(ctx, j)
	}
}

// lane is a webhook's deliveries waiting to be sent, and how many of its
// senders run.
type lane struct {
	jobs    []job
	senders int
}

// toLane hands a due job to its webhook's lane, starting a sender if the
// lane has fewer than laneSends. A lane that is full takes the job as a
// failed attempt, so an endpoint that cannot keep up is retried later.
func (c *controller) toLane(ctx context.Context, j job) {
	c.lanesMu.Lock()
	l := c.lanes[j.webhookID]
	if l == nil {
		l = &lane{}
		c.lanes[j.webhookID] = l
	}
	if len(l.jobs) >= laneDepth {
		c.lanesMu.Unlock()
		// Sent later, with the attempt it has left: it was never made.
		tier := max(int(j.attempts), 1)
		if c.push(ctx, tier, job{message: j.message, attempts: j.attempts, due: c.now().Add(tiers[tier])}) {
			c.held.done(j)
		}
		return
	}
	l.jobs = append(l.jobs, j)
	start := l.senders < laneSends
	if start {
		l.senders++
	}
	c.lanesMu.Unlock()
	if start {
		c.wg.Add(1)
		go func() {
			defer c.wg.Done()
			c.drain(ctx, j.webhookID)
		}()
	}
}

// drain sends a lane's jobs in turn until it is empty or ctx ends; what it
// leaves stays held for the next start.
func (c *controller) drain(ctx context.Context, webhookID int64) {
	for {
		c.lanesMu.Lock()
		l := c.lanes[webhookID]
		if len(l.jobs) == 0 || ctx.Err() != nil {
			l.senders--
			if l.senders == 0 {
				delete(c.lanes, webhookID)
			}
			c.lanesMu.Unlock()
			return
		}
		j := l.jobs[0]
		l.jobs = l.jobs[1:]
		c.lanesMu.Unlock()
		// Sent in maintenance, its outcome could not be written, and the next
		// start would send it again.
		end, ok := addon.Round(ctx)
		if !ok {
			continue // it stays held; the top of the loop stops
		}
		select {
		case c.sends <- struct{}{}:
		case <-ctx.Done():
			end()
			continue
		}
		release := ctx.Err() == nil && c.attempt(ctx, j)
		<-c.sends
		end()
		if release {
			c.held.done(j)
		}
	}
}

// retry queues a job's next attempt, which its caller has seen it has. It
// reports false when the attempt could not be queued: the job is then kept
// held, for the next start.
func (c *controller) retry(ctx context.Context, j job, at time.Time) bool {
	next := j.attempts + 1
	return c.push(ctx, int(next), job{message: j.message, attempts: next, due: at.Add(tiers[next])})
}

// A delivery that cannot be read is read again 5s later for about the first
// minute, then every 5 minutes for about an hour, then every 30 minutes.
const soonReads, laterReads = 12, 12

// unsent queues a job whose delivery or webhook could not be read, for the
// failed-th time in a row: nothing was sent this time, so it keeps the
// attempts it has, and is read again for as long as its row is there. Only
// the first failure is logged. It reports whether the job is done with, as
// attempt does.
func (c *controller) unsent(ctx context.Context, j job, failed int, err error, what string) bool {
	if failed == 1 {
		zlog.Error().Err(err).Int64("deliveryID", j.id).Int64("webhookID", j.webhookID).Msg("[webhook] failed to read " + what)
	}
	c.unread.Store(j.id, failed)
	tier := 1
	switch {
	case failed > soonReads+laterReads:
		tier = 3
	case failed > soonReads:
		tier = 2
	}
	return c.push(ctx, tier, job{message: j.message, attempts: j.attempts, due: c.now().Add(tiers[tier])})
}

// gone says that a job held back by failed reads ends, its row no longer
// there.
func gone(j job) {
	end := "never sent"
	if j.attempts > 0 {
		end = "not retried"
	}
	zlog.Warn().Int64("deliveryID", j.id).Int64("webhookID", j.webhookID).
		Msg("[webhook] a delivery that could not be read is gone, " + end + ": its log entry was removed, or its webhook deleted")
}

// attempt makes one attempt of a delivery, and queues the next if it failed
// and has one left. It reports whether the job is done with: false keeps it
// held, when its next attempt could not be queued.
func (c *controller) attempt(ctx context.Context, j job) bool {
	ctx = context.WithoutCancel(ctx)
	// Forgotten here, and kept by unsent if a read fails once more.
	failed := 1
	if before, ok := c.unread.LoadAndDelete(j.id); ok {
		failed += before.(int)
	}
	// The delivery first: once its row is swept, a job ends here, unsent, even
	// if its webhook can never be read. A job that carries its message asks
	// only whether the row is there.
	m := j.message
	var kept bool
	var err error
	if len(m.payload) == 0 {
		m.payload, err = c.repo.WebhookDeliveryPayload(ctx, j.id)
		kept = len(m.payload) > 0
	} else {
		kept, err = c.repo.HasWebhookDelivery(ctx, j.id)
	}
	if err != nil {
		return c.unsent(ctx, j, failed, err, "a delivery")
	}
	if !kept {
		// Done already, or deleted. After failed reads, say it ends.
		if failed > 1 {
			gone(j)
		}
		return true
	}
	w, err := c.stored(c.repo.GetWebhookByID(ctx, j.webhookID))
	if isNotFound(err) {
		// Deleted, with its log, unless this was logged just behind that.
		c.setStatus(ctx, j.id, model.WebhookDeliveryNoAnswer, true)
		return true
	}
	if err != nil {
		return c.unsent(ctx, j, failed, err, "a webhook")
	}
	// One that a newer webhook replaced still sends what waited: the newer was
	// not there for it.
	if !w.Enabled && w.DisabledReason != DisabledReplaced {
		c.setStatus(ctx, j.id, model.WebhookDeliverySkipped, true)
		return true
	}
	resets, err := c.resets(ctx)
	if err != nil {
		return c.unsent(ctx, j, failed, err, "the workspace id resets")
	}
	m.payload = withIDsNow(m.payload, w.UserID, resets)
	at := c.now()
	res := c.send(ctx, w, m, at, requestTimeout)
	disabled, err := c.repo.RecordWebhookAttempt(ctx, w.ID, at, res.ok, at.Add(-disableAfter), at.Add(-streakGap), DisabledFailing)
	if err != nil {
		zlog.Error().Err(err).Int64("webhookID", w.ID).Msg("[webhook] failed to record an attempt")
	}
	status := model.WebhookDeliveryNoAnswer
	if res.status != 0 {
		status = int16(res.status)
	}
	last := res.ok || disabled || int(j.attempts)+1 >= len(tiers)
	c.setStatus(ctx, j.id, status, last)
	done := true
	if !last {
		done = c.retry(ctx, j, at)
	}
	if disabled {
		// The server turns it off: no client in ctx, so the line is its own.
		audited(ctx, audits.Disable, w).Msg("webhook turned off after a day failing")
		c.cache.forget(w.WorkspaceID)
		c.count(ctx, ActionDisable, w, "system")
		c.wg.Add(1)
		go func() {
			defer c.wg.Done()
			c.notifyDisabled(ctx, w, status)
		}()
	}
	outcome := ActionDeliverFailed
	if res.ok {
		outcome = ActionDeliverSucceeded
	}
	c.count(ctx, outcome, w, "system")
	return done
}

// setStatus writes a delivery's status, for its log, and deletes its message
// when it is done.
func (c *controller) setStatus(ctx context.Context, id int64, status int16, done bool) {
	if err := c.repo.SetWebhookDeliveryStatus(context.WithoutCancel(ctx), id, status, done); err != nil {
		zlog.Error().Err(err).Int64("deliveryID", id).Msg("[webhook] failed to record a delivery")
	}
}

// result is an attempt's outcome. Only the endpoint check reads its body.
type result struct {
	ok     bool
	status int32
	body   string
	err    string
}

// send POSTs a message, signed, to a webhook.
func (c *controller) send(ctx context.Context, w entity.StoredWebhook, m message, at time.Time, timeout time.Duration) result {
	secrets, err := c.secrets(w)
	if err != nil {
		return result{err: "the signing secret could not be read"}
	}
	ts := at.Unix()
	sig, err := signatures(secrets, m.messageID(), ts, m.payload)
	if err != nil {
		return result{err: "the signing secret could not be read"}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.URL, bytes.NewReader(m.payload))
	if err != nil {
		return result{err: "the URL is not valid"}
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req = req.WithContext(ctx)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set(headerID, m.messageID())
	req.Header.Set(headerTimestamp, strconv.FormatInt(ts, 10))
	req.Header.Set(headerSignature, sig)
	resp, err := c.client.Do(req)
	if err != nil {
		return result{err: truncate(describe(err, timeout), maxErrorKept)}
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxBodyKept))
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxResponseRead))
	r := result{status: int32(resp.StatusCode), body: truncate(string(body), maxBodyKept)}
	r.ok = resp.StatusCode >= 200 && resp.StatusCode < 300
	if !r.ok {
		r.err = fmt.Sprintf("the endpoint answered %d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
		if resp.StatusCode >= 300 && resp.StatusCode < 400 {
			r.err += "; redirects are not followed"
		}
	}
	return r
}

// describe says what went wrong with a request, without Go's wrapping.
func describe(err error, timeout time.Duration) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Sprintf("no answer within %s", timeout)
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err.Error()
	}
	return err.Error()
}

// truncate cuts s to at most n bytes, at a rune's start.
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// sweep deletes, hourly, deliveries past their retention and the webhooks
// of deleted workspaces.
func (c *controller) sweep(ctx context.Context) {
	for {
		c.sweepOnce(ctx)
		if !c.sleep(ctx, sweepEvery) {
			return
		}
	}
}

func (c *controller) sweepOnce(ctx context.Context) {
	end, ok := addon.Round(ctx)
	if !ok {
		return
	}
	defer end()
	if err := c.repo.DeleteWebhookDeliveriesBefore(ctx, c.now().Add(-deliveryRetention)); err != nil && ctx.Err() == nil {
		zlog.Error().Err(err).Msg("[webhook] failed to delete old deliveries")
	}
	c.checks.sweep(c.now())
	c.limiter.sweep(c.now())
	if err := c.followResets(ctx); err != nil && ctx.Err() == nil {
		zlog.Error().Err(err).Msg("[webhook] failed to follow the reset workspace ids")
	}
	if err := c.deleteOrphans(ctx); err != nil && ctx.Err() == nil {
		zlog.Error().Err(err).Msg("[webhook] failed to delete the webhooks of deleted workspaces")
	}
}

// deleteOrphans removes the webhooks of workspaces that are gone, with their
// logs, once they have had no delivery for a day and have none waiting to be
// sent: one still being retried needs its webhook. The sweep deletes a
// delivery after deliveryRetention, so none waits longer. A workspace's
// delete leaves its webhooks, so they are sent the workspace.deleted event.
// One that is gone because its id was reset is moved instead.
func (c *controller) deleteOrphans(ctx context.Context) error {
	ids, err := c.repo.QuietWorkspaces(ctx, c.now().Add(-disableAfter))
	if err != nil {
		return err
	}
	for _, id := range ids {
		_, err := c.host.Workspace(ctx, id)
		if !isNotFound(err) {
			if err != nil {
				return err
			}
			continue
		}
		// Read once it is known gone: a reset is logged as it is made, so
		// none, from an instance without the add-on either, is missed.
		resets, err := c.host.WorkspaceIDResets(ctx, time.Time{})
		if err != nil {
			return err
		}
		if now := workspaceid.Latest(workspaceid.Next(resets), id); now != id {
			if err := c.moveWebhooks(ctx, id, now); err != nil {
				return err
			}
			continue
		}
		if err := c.repo.DeleteWorkspaceWebhooks(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

// count is the add-on's telemetry: an action on a webhook.
func (c *controller) count(ctx context.Context, action string, w entity.StoredWebhook, actor string) {
	c.host.Count(ctx, addon.Count{Action: action, UserID: w.UserID, WorkspaceID: w.WorkspaceID, Actor: actor})
}
