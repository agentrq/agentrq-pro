// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	zlog "github.com/rs/zerolog/log"

	entity "github.com/agentrq/agentrq-pro/webhook/internal/entity"
	"github.com/agentrq/agentrq-pro/webhook/internal/mapper"
	"github.com/agentrq/agentrq-pro/webhook/internal/model"
)

// receiver is an endpoint that records what it is sent and answers with
// the next status of its script, then its last.
type receiver struct {
	*httptest.Server
	mu       sync.Mutex
	statuses []int
	got      []*http.Request
	bodies   [][]byte
}

func newReceiver(t *testing.T, statuses ...int) *receiver {
	r := &receiver{statuses: statuses}
	r.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		b, _ := io.ReadAll(req.Body)
		if strings.Contains(string(b), `"type":"`+VerificationEventType+`"`) {
			var v struct {
				Data struct {
					Challenge string `json:"challenge"`
				} `json:"data"`
			}
			_ = json.Unmarshal(b, &v)
			_, _ = w.Write([]byte(v.Data.Challenge))
			return
		}
		r.mu.Lock()
		r.got = append(r.got, req)
		r.bodies = append(r.bodies, b)
		status := r.statuses[0]
		if len(r.statuses) > 1 {
			r.statuses = r.statuses[1:]
		}
		r.mu.Unlock()
		if status >= 300 && status < 400 {
			w.Header().Set("Location", "https://elsewhere.example")
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte("answer " + strconv.Itoa(status)))
	}))
	t.Cleanup(r.Close)
	r.URL = asReceiver(r.URL)
	return r
}

func (r *receiver) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.got)
}

// run drives every queued job through attempt, as the workers would, until
// the queues are empty.
func (f fixture) run(t *testing.T) {
	t.Helper()
	for progress := true; progress; {
		progress = false
		for tier := range tiers {
			if j, ok := f.pop(t, tier); ok {
				f.c.sleep(context.Background(), j.due.Sub(f.clock.now()))
				f.c.attempt(context.Background(), j)
				progress = true
			}
		}
	}
}

func TestADeliveryIsSignedAsStandardWebhooksSays(t *testing.T) {
	f, ctx := setup(t), context.Background()
	rcv := newReceiver(t, 204)
	w := f.create(t, rcv.URL+"/in", "*")
	d, err := f.c.Test(ctx, owner, wsID, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	if d.MessageID != "msg_"+idString(d.ID) || d.EventType != TestEventType || d.Status != 0 || !d.CreatedAt.Equal(f.clock.now()) {
		t.Fatalf("queued = %+v", d)
	}
	f.run(t)
	if rcv.count() != 1 {
		t.Fatalf("sent %d", rcv.count())
	}
	req, body := rcv.got[0], rcv.bodies[0]
	ts, _ := strconv.ParseInt(req.Header.Get(headerTimestamp), 10, 64)
	want, _ := signature(w.Secret, d.MessageID, ts, body)
	if req.Method != http.MethodPost || req.Header.Get(headerID) != d.MessageID || req.Header.Get(headerSignature) != want ||
		req.Header.Get("Content-Type") != "application/json" || req.Header.Get("User-Agent") != userAgent ||
		!strings.Contains(string(body), `"type":"`+TestEventType+`"`) || ts != f.clock.now().Unix() {
		t.Fatalf("request %v %v: %s", req.Method, req.Header, body)
	}
	if got := f.delivery(t, d.ID); got.Status != 204 || got.EventType != codes[TestEventType] || got.WebhookID != w.ID {
		t.Errorf("delivery = %+v", got)
	}
	row := f.webhook(t, w.ID)
	if row.LastStatus != model.WebhookDeliverySucceeded || row.LastDeliveryAt == nil || row.FailingSince != nil {
		t.Errorf("webhook = %+v", row)
	}
	if f.host.counted(ActionDeliverSucceeded) != 1 || f.host.counted(ActionDeliverFailed) != 0 {
		t.Errorf("counted %v", f.host.counts)
	}
}

func TestAFailingDeliveryIsRetriedOnTheScheduleWithTheSameMessage(t *testing.T) {
	f, ctx := setup(t), context.Background()
	rcv := newReceiver(t, 500, 500, 502)
	w := f.create(t, rcv.URL, "*")
	start := f.clock.now()
	d, _ := f.c.Test(ctx, owner, wsID, w.ID)
	var at []time.Time
	for progress := true; progress; {
		progress = false
		for tier := range tiers {
			if j, ok := f.pop(t, tier); ok {
				f.c.sleep(ctx, j.due.Sub(f.clock.now()))
				at = append(at, f.clock.now())
				f.c.attempt(ctx, j)
				progress = true
			}
		}
	}
	if rcv.count() != len(tiers) {
		t.Fatalf("sent %d", rcv.count())
	}
	var total time.Duration
	for i := range at {
		total += tiers[i]
		if !at[i].Equal(start.Add(total)) {
			t.Errorf("attempt %d at %v, want %v", i+1, at[i], start.Add(total))
		}
		if rcv.got[i].Header.Get(headerID) != d.MessageID || string(rcv.bodies[i]) != string(rcv.bodies[0]) {
			t.Errorf("attempt %d sent another message", i+1)
		}
	}
	// The status is the last answer's.
	if got := f.delivery(t, d.ID); got.Status != 502 {
		t.Errorf("delivery = %+v", got)
	}
	if n := f.host.counted(ActionDeliverFailed); n != len(tiers) {
		t.Errorf("counted %d failures", n)
	}
	// The last attempt is under 18 hours in, so the webhook stays on.
	if row := f.webhook(t, w.ID); !row.Enabled || row.FailingSince == nil || !row.FailingSince.Equal(start) || row.LastStatus != model.WebhookDeliveryFailed {
		t.Errorf("webhook = %+v", row)
	}
}

func TestAWebhookFailingForADayIsTurnedOffOnce(t *testing.T) {
	logged := &syncBuffer{}
	old := zlog.Logger
	t.Cleanup(func() { zlog.Logger = old })
	zlog.Logger = zerolog.New(logged)
	f, ctx := setup(t), context.Background()
	rcv := newReceiver(t, 503)
	w := f.create(t, rcv.URL, "*")
	if _, err := f.c.Test(ctx, owner, wsID, w.ID); err != nil {
		t.Fatal(err)
	}
	f.run(t)
	f.clock.add(7 * time.Hour) // past a day since its first failure
	d, _ := f.c.Test(ctx, owner, wsID, w.ID)
	f.run(t)
	if got := f.delivery(t, d.ID); got.Status != 503 || rcv.count() != len(tiers)+1 {
		t.Fatalf("sent %d; delivery = %+v", rcv.count(), got)
	}
	row := f.webhook(t, w.ID)
	if row.Enabled || row.DisabledReason != DisabledFailing {
		t.Fatalf("webhook = %+v", row)
	}
	f.c.Wait() // the email goes out in the background
	if n := f.host.counted(ActionDisable); n != 1 {
		t.Errorf("disabled %d times: %v", n, f.host.counts)
	}
	// The server turning it off is in the audit trail, once.
	var lines []map[string]any
	for _, l := range logged.audit() {
		if l["action"] == "workspace.webhook.disable" {
			lines = append(lines, l)
		}
	}
	if len(lines) != 1 || lines[0]["actor"] != "system" ||
		lines[0]["request_source"] != "internal" || lines[0]["user_id"] != idString(owner) || lines[0]["workspace_id"] != idString(wsID) ||
		lines[0]["webhook_id"] != idString(w.ID) {
		t.Errorf("audit lines = %v", lines)
	}
	if sent := f.host.sent(); len(sent) != 1 || sent[0].userID != owner || sent[0].subject != webhookDisabledSubject ||
		!strings.Contains(sent[0].body, "Last answer: HTTP 503 Service Unavailable") {
		t.Errorf("emailed %+v", sent)
	}
	entity, _ := f.c.Get(ctx, owner, wsID, w.ID)
	if entity.DisabledReason != DisabledFailing || entity.FailingSince == nil {
		t.Errorf("entity = %+v", entity)
	}
}

func TestADeliveryOfAWebhookTurnedOffIsNotSent(t *testing.T) {
	f, ctx := setup(t), context.Background()
	rcv := newReceiver(t, 200)
	w := f.create(t, rcv.URL, "*")
	d, _ := f.c.Test(ctx, owner, wsID, w.ID)
	if _, err := f.c.Update(ctx, owner, wsID, w.ID, entity.WebhookRequest{Enabled: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	f.run(t)
	if got := f.delivery(t, d.ID); rcv.count() != 0 || got.Status != model.WebhookDeliverySkipped {
		t.Errorf("sent %d; delivery = %+v", rcv.count(), got)
	}
}

func TestADeliveryWithNoAnswerSaysSo(t *testing.T) {
	f, ctx := setup(t), context.Background()
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	w := f.create(t, "https://x.io", "*")
	f.repo.db.Model(&model.Webhook{}).Where("id = ?", w.ID).Update("url", asReceiver(closed.URL))
	d, _ := f.c.Test(ctx, owner, wsID, w.ID)
	j, _ := f.pop(t, 0)
	f.c.attempt(ctx, j)
	if got := f.delivery(t, d.ID); got.Status != model.WebhookDeliveryNoAnswer {
		t.Errorf("delivery = %+v", got)
	}
	if j, ok := f.pop(t, 1); !ok || j.id != d.ID || j.attempts != 1 {
		t.Errorf("retry = %+v, %v", j, ok)
	}
}

func TestAttemptKeepsItsAttemptsWhileItCannotRead(t *testing.T) {
	ctx := context.Background()
	for name, read := range map[string]func(f fixture, err error){
		"the webhook": func(f fixture, err error) { f.repo.failOn("GetWebhookByID", err) },
		"the message": func(f fixture, err error) { f.repo.failOn("WebhookDeliveryPayload", err) },
		"the resets":  func(f fixture, err error) { f.host.resetsErr = err },
	} {
		f := setup(t)
		rcv := newReceiver(t, 200)
		w := f.create(t, rcv.URL, "*")
		d, _ := f.c.Test(ctx, owner, wsID, w.ID)
		read(f, errDown)
		j, _ := f.pop(t, 0)
		// The last attempt too: nothing was sent, so it is not spent.
		for _, attempts := range []int16{0, int16(len(tiers) - 1)} {
			j.attempts = attempts
			if !f.c.attempt(ctx, j) {
				t.Fatalf("%s: not done with", name)
			}
			r, ok := f.pop(t, 1)
			if !ok || r.id != d.ID || r.attempts != attempts || !r.due.Equal(f.clock.now().Add(tiers[1])) {
				t.Fatalf("%s: queued again = %+v, %v", name, r, ok)
			}
			j = r
		}
		if rcv.count() != 0 || f.delivery(t, d.ID).Payload == nil {
			t.Fatalf("%s unread: sent %d, delivery %+v", name, rcv.count(), f.delivery(t, d.ID))
		}
		read(f, nil)
		if !f.c.attempt(ctx, j) || rcv.count() != 1 || f.delivery(t, d.ID).Status != 200 {
			t.Errorf("%s read again: sent %d, delivery %+v", name, rcv.count(), f.delivery(t, d.ID))
		}
	}

	// A webhook deleted while its delivery waited: nothing is sent, and no
	// message stays.
	f := setup(t)
	rcv := newReceiver(t, 200)
	w := f.create(t, rcv.URL, "*")
	d, _ := f.c.Test(ctx, owner, wsID, w.ID)
	f.repo.db.Delete(&model.Webhook{}, w.ID)
	f.run(t)
	if rcv.count() != 0 || f.delivery(t, d.ID).Payload != nil {
		t.Errorf("deleted: sent %d, delivery %+v", rcv.count(), f.delivery(t, d.ID))
	}
}

func TestAnOutcomeThatCannotBeWrittenStillRetries(t *testing.T) {
	f, ctx := setup(t), context.Background()
	rcv := newReceiver(t, 500, 200)
	w := f.create(t, rcv.URL, "*")
	d, _ := f.c.Test(ctx, owner, wsID, w.ID)
	f.repo.failOn("SetWebhookDeliveryStatus", errDown)
	f.repo.failOn("RecordWebhookAttempt", errDown)
	f.run(t)
	if got := f.delivery(t, d.ID); rcv.count() != 2 || got.Status != 0 {
		t.Errorf("sent %d; delivery = %+v", rcv.count(), got)
	}
}

func TestADeliveryThatCannotBeLoggedIsNotQueued(t *testing.T) {
	f, ctx := setup(t), context.Background()
	w := f.create(t, "https://x.io", "*")
	f.repo.failOn("CreateWebhookDeliveries", errDown)
	if _, err := f.c.Test(ctx, owner, wsID, w.ID); !errors.Is(err, errDown) {
		t.Errorf("err = %v", err)
	}
	if _, ok := f.pop(t, 0); ok {
		t.Error("queued")
	}
}

func TestSendDescribesWhatWentWrong(t *testing.T) {
	f, ctx := setup(t), context.Background()
	redirect := newReceiver(t, 302)
	w := f.create(t, redirect.URL, "*")
	row := mapper.FromWebhookModelToStoredEntity(f.webhook(t, w.ID))
	m := message{id: 1, webhookID: w.ID, payload: []byte(`{}`)}
	if r := f.c.send(ctx, row, m, f.clock.now(), requestTimeout); r.ok || r.status != 302 || !strings.Contains(r.err, "redirects are not followed") {
		t.Errorf("redirect: %+v", r)
	}
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	row.URL = asReceiver(closed.URL)
	if r := f.c.send(ctx, row, m, f.clock.now(), requestTimeout); r.ok || r.status != 0 || !strings.Contains(r.err, "refused") {
		t.Errorf("closed: %+v", r)
	}
	row.URL = "http://exa mple.com"
	if r := f.c.send(ctx, row, m, f.clock.now(), requestTimeout); r.err != "the URL is not valid" {
		t.Errorf("bad URL: %+v", r)
	}
	bad := row
	bad.SealedSecret = "zz:zz" // not sealed
	if r := f.c.send(ctx, bad, m, f.clock.now(), requestTimeout); r.err != "the signing secret could not be read" {
		t.Errorf("bad seal: %+v", r)
	}
	sealed, _ := f.c.seal("whsec_!!")
	bad.SealedSecret = sealed
	if r := f.c.send(ctx, bad, m, f.clock.now(), requestTimeout); r.err != "the signing secret could not be read" {
		t.Errorf("bad secret: %+v", r)
	}
	if got := describe(context.DeadlineExceeded, time.Second); got != "no answer within 1s" {
		t.Errorf("describe = %q", got)
	}
	if got := describe(errors.New("plain"), time.Second); got != "plain" {
		t.Errorf("describe = %q", got)
	}
}

func TestStartSendsWhatTheQueueHolds(t *testing.T) {
	f := setup(t)
	f.c.sleep = sleepCtx
	rcv := newReceiver(t, 200)
	w := f.create(t, rcv.URL, "*")
	// Queued before a restart: the queue is on disk, with each message.
	if _, err := f.c.Test(context.Background(), owner, wsID, w.ID); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if err := f.c.Start(ctx); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for rcv.count() < 1 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	f.c.Wait()
	if rcv.count() != 1 {
		t.Fatalf("sent %d", rcv.count())
	}
}

// heldFiles lists the held folder.
func (f fixture) heldFiles(t *testing.T) []string {
	t.Helper()
	es, err := os.ReadDir(f.c.held.dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range es {
		out = append(out, e.Name())
	}
	return out
}

// firstAttempt queues a delivery of a test event for webhook w, and returns its
// first attempt's job, off its queue.
func (f fixture) firstAttempt(t *testing.T, w entity.Webhook) job {
	t.Helper()
	if _, err := f.c.Test(context.Background(), owner, wsID, w.ID); err != nil {
		t.Fatal(err)
	}
	j, ok := f.pop(t, 0)
	if !ok {
		t.Fatal("nothing queued")
	}
	return j
}

func TestAStoppedWorkerLeavesItsJobHeldForTheNextStart(t *testing.T) {
	f := setup(t)
	rcv := newReceiver(t, 200)
	w := f.create(t, rcv.URL, "*")
	j := f.firstAttempt(t, w)
	j.attempts, j.due = 2, f.clock.now().Add(2*time.Hour)
	f.c.push(context.Background(), 2, j)
	ctx, cancel := context.WithCancel(context.Background())
	f.c.sleep = func(context.Context, time.Duration) bool { cancel(); return false }
	f.c.work(ctx, 2)
	if _, ok := f.pop(t, 2); ok {
		t.Error("pushed back on its queue")
	}
	if got := f.heldFiles(t); !slices.Equal(got, []string{heldName(j)}) {
		t.Fatalf("held %v", got)
	}

	// The next start sends it at its own due time, then lets it go.
	f.c.held = newHeld(f.c.held.dir)
	var mu sync.Mutex
	var waits []time.Duration
	f.c.sleep = func(ctx context.Context, d time.Duration) bool {
		if d == sweepEvery {
			return sleepCtx(ctx, d)
		}
		mu.Lock()
		waits = append(waits, d)
		mu.Unlock()
		f.clock.add(d)
		return true
	}
	ctx, cancel = context.WithCancel(context.Background())
	if err := f.c.Start(ctx); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for f.delivery(t, j.id).Status == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	f.c.Wait()
	mu.Lock()
	defer mu.Unlock()
	if rcv.count() != 1 || f.delivery(t, j.id).Status != 200 || len(waits) != 1 || waits[0] != 2*time.Hour {
		t.Errorf("sent %d, waited %v, delivery %+v", rcv.count(), waits, f.delivery(t, j.id))
	}
	if got := f.heldFiles(t); len(got) != 0 {
		t.Errorf("still held %v", got)
	}
}

func TestAWorkerSkipsAMalformedJobOneHeldAlreadyAndWaitsOnAnEmptyQueue(t *testing.T) {
	f := setup(t)
	w := f.create(t, "https://x.io", "*")
	j := f.firstAttempt(t, w)
	if !f.c.held.hold(j) || f.c.held.hold(j) {
		t.Fatal("a job was held twice")
	}
	ctx, cancel := context.WithCancel(context.Background())
	// A crash can leave a job both held and on its queue: it goes once.
	f.c.push(ctx, 0, j)
	if err := f.queue.Push(ctx, 1, []byte("junk")); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { f.c.work(ctx, 0); close(done) }()
	time.Sleep(50 * time.Millisecond)
	f.c.wake[0] <- struct{}{}
	time.Sleep(20 * time.Millisecond)
	cancel()
	<-done
	if _, ok := f.pop(t, 0); ok {
		t.Error("a job is still queued")
	}
	f.c.lanesMu.Lock()
	defer f.c.lanesMu.Unlock()
	if len(f.c.lanes) != 0 {
		t.Errorf("lanes %v", f.c.lanes)
	}
}

func TestHeldOnDisk(t *testing.T) {
	f := setup(t)
	j := job{message: message{id: 9, webhookID: 3, payload: []byte(`{}`)}, attempts: 1, due: f.clock.now()}
	dir := f.c.held.dir

	// A last run left a job, half a job, a stray file and a folder.
	enc, _ := j.encode()
	if err := os.WriteFile(filepath.Join(dir, heldName(j)), enc, 0o600); err != nil {
		t.Fatal(err)
	}
	for name, b := range map[string][]byte{
		"8-0.job" + tmpSuffix: enc,
		"7-0.job":             []byte("short"),
		"stray":               enc,
		"6-0.job":             enc, // not this job's name
	} {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	got, err := f.c.held.load()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].id != 9 || got[0].attempts != 1 || string(got[0].payload) != "{}" {
		t.Fatalf("loaded %+v", got)
	}
	if files := f.heldFiles(t); !slices.Equal(files, []string{heldName(j)}) {
		t.Errorf("left %v", files)
	}
	if f.c.held.hold(j) {
		t.Error("a loaded job was held again")
	}

	// A file that cannot be written or removed is logged; the job goes on.
	f.c.held.done(j)
	if err := os.MkdirAll(filepath.Join(dir, heldName(j), "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	if !f.c.held.hold(j) {
		t.Error("an unwritable job was not held")
	}
	f.c.held.done(j)

	missing := newHeld(filepath.Join(dir, "missing"))
	if got, err := missing.load(); got != nil || err == nil {
		t.Errorf("loaded %v from a missing folder, %v", got, err)
	}
}

// A full lane sends a job later with the attempt it has left: none was
// made.
// A message waits in its delivery's row, never in the queue's or the held
// files, until its last attempt: deleting the webhook deletes it.
func TestAMessageWaitsInTheDatabaseAlone(t *testing.T) {
	f, ctx := setup(t), context.Background()
	rcv := newReceiver(t, 500, 204)
	w := f.create(t, rcv.URL, "*")
	d, err := f.c.Test(ctx, owner, wsID, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	j, _ := f.pop(t, 0)
	if len(j.payload) != 0 || len(f.delivery(t, d.ID).Payload) == 0 {
		t.Fatalf("queued with %q", j.payload)
	}
	// Failed, it is kept for the retry, which sends the same one.
	if !f.c.attempt(ctx, j) || len(f.delivery(t, d.ID).Payload) == 0 {
		t.Fatal("the message is gone before its retry")
	}
	f.run(t)
	if rcv.count() != 2 || len(rcv.bodies[0]) == 0 || string(rcv.bodies[0]) != string(rcv.bodies[1]) {
		t.Fatalf("sent %q", rcv.bodies)
	}
	if got := f.delivery(t, d.ID); got.Payload != nil || got.Status != 204 {
		t.Errorf("sent, delivery = %+v", got)
	}
	// A crash before its held file went: it is not sent again.
	if !f.c.attempt(ctx, j) || rcv.count() != 2 {
		t.Errorf("sent %d times", rcv.count())
	}
}

// What cannot be read is read ever less often, and logged once until it is
// read again.
func TestUnreadReadsSlowDownAndAreLoggedOnce(t *testing.T) {
	logged := &bytes.Buffer{}
	old := zlog.Logger
	t.Cleanup(func() { zlog.Logger = old })
	f, ctx := setup(t), context.Background()
	rcv := newReceiver(t, 500)
	w := f.create(t, rcv.URL, "*")
	_, _ = f.c.Test(ctx, owner, wsID, w.ID)
	j, _ := f.pop(t, 0)
	zlog.Logger = zerolog.New(logged)
	said := func() int { return strings.Count(logged.String(), "failed to read a webhook") }
	fails := func(tier int) {
		t.Helper()
		if !f.c.attempt(ctx, j) {
			t.Fatal("not done with")
		}
		r, ok := f.pop(t, tier)
		if !ok || !r.due.Equal(f.clock.now().Add(tiers[tier])) {
			t.Fatalf("not on tier %d: %+v, %v", tier, r, ok)
		}
		j = r
	}
	f.repo.failOn("GetWebhookByID", errDown)
	for n := 1; n <= soonReads+laterReads+2; n++ {
		switch {
		case n > soonReads+laterReads:
			fails(3)
		case n > soonReads:
			fails(2)
		default:
			fails(1)
		}
	}
	if said() != 1 {
		t.Errorf("logged %d times", said())
	}
	// Read again, it is sent, and the count starts over.
	f.repo.failOn("GetWebhookByID", nil)
	fails(1) // the receiver's 500: the delivery's own first retry
	f.repo.failOn("GetWebhookByID", errDown)
	fails(1)
	if rcv.count() != 1 || j.attempts != 1 || said() != 2 {
		t.Errorf("sent %d, attempts %d, logged %d times", rcv.count(), j.attempts, said())
	}
}

// The sweep ends what can never be read.
func TestAnUnreadJobEndsWithItsRow(t *testing.T) {
	logged := &bytes.Buffer{}
	old := zlog.Logger
	t.Cleanup(func() { zlog.Logger = old })
	f, ctx := setup(t), context.Background()
	rcv := newReceiver(t, 200)
	w := f.create(t, rcv.URL, "*")
	_, _ = f.c.Test(ctx, owner, wsID, w.ID)
	f.repo.failOn("GetWebhookByID", errDown)
	j, _ := f.pop(t, 0)
	zlog.Logger = zerolog.New(logged)
	gone := func() int { return strings.Count(logged.String(), "is gone, never sent") }
	if !f.c.attempt(ctx, j) || gone() != 0 {
		t.Fatalf("not done with, or said gone %d times", gone())
	}
	j, _ = f.pop(t, 1)
	if err := f.repo.DeleteWebhookDeliveriesBefore(ctx, f.clock.now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if !f.c.attempt(ctx, j) {
		t.Fatal("not done with")
	}
	if r, ok := f.pop(t, 1); ok || rcv.count() != 0 || gone() != 1 {
		t.Errorf("queued again %v %+v, sent %d, said gone %d times", ok, r, rcv.count(), gone())
	}
	// One that was never held back by a read is done with without a word.
	if !f.c.attempt(ctx, j) || gone() != 1 {
		t.Errorf("said gone %d times", gone())
	}
	// One sent before is not said to be never sent.
	logged.Reset()
	j.attempts = 1
	f.repo.failOn("WebhookDeliveryPayload", errDown)
	if !f.c.attempt(ctx, j) {
		t.Fatal("not done with")
	}
	j, _ = f.pop(t, 1)
	f.repo.failOn("WebhookDeliveryPayload", nil)
	if !f.c.attempt(ctx, j) || gone() != 0 || strings.Count(logged.String(), "is gone, not retried") != 1 {
		t.Errorf("logged %s", logged)
	}
}

// One that carries its message cannot be ended by reading it, so it is by
// its row: while the row is there it is read again, then dropped.
func TestAJobThatCarriesItsMessageEndsWithItsRow(t *testing.T) {
	logged := &bytes.Buffer{}
	old := zlog.Logger
	t.Cleanup(func() { zlog.Logger = old })
	f, ctx := setup(t), context.Background()
	rcv := newReceiver(t, 200)
	w := f.create(t, rcv.URL, "*")
	row := model.WebhookDelivery{ID: 1, WebhookID: w.ID, EventType: codes[TestEventType], CreatedAt: f.clock.now()}
	if err := f.repo.Repository.CreateWebhookDeliveries(ctx, []model.WebhookDelivery{row}); err != nil {
		t.Fatal(err)
	}
	f.c.push(ctx, 0, job{message: message{id: 1, webhookID: w.ID, payload: []byte(`{"old":1}`)}, due: f.clock.now()})
	f.repo.failOn("GetWebhookByID", errDown)
	j, _ := f.pop(t, 0)
	zlog.Logger = zerolog.New(logged)
	if !f.c.attempt(ctx, j) {
		t.Fatal("not done with")
	}
	j, ok := f.pop(t, 1)
	if !ok || string(j.payload) != `{"old":1}` {
		t.Fatalf("while its row is there: queued %v %+v", ok, j)
	}
	if err := f.repo.DeleteWebhookDeliveriesBefore(ctx, f.clock.now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	// Not known to be gone, it is kept.
	f.repo.failOn("HasWebhookDelivery", errDown)
	if !f.c.attempt(ctx, j) {
		t.Fatal("not done with")
	}
	if j, ok = f.pop(t, 1); !ok {
		t.Fatal("dropped without knowing its row is gone")
	}
	// The reads are back, and its row is gone all the same: it is not sent.
	f.repo.failOn("HasWebhookDelivery", nil)
	f.repo.failOn("GetWebhookByID", nil)
	if !f.c.attempt(ctx, j) {
		t.Fatal("not done with")
	}
	if r, ok := f.pop(t, 1); ok || rcv.count() != 0 || strings.Count(logged.String(), "is gone, never sent") != 1 {
		t.Errorf("queued again %v %+v, sent %d, logged %s", ok, r, rcv.count(), logged)
	}
	// Nor after a restart, which forgets the failed reads.
	if !f.c.attempt(ctx, j) || rcv.count() != 0 {
		t.Errorf("sent %d", rcv.count())
	}
}

// Whatever ends a delivery deletes its message.
func TestAMessageIsDeletedWithItsLastAttempt(t *testing.T) {
	ctx := context.Background()
	for name, end := range map[string]func(f fixture, j job){
		"its attempts used up": func(f fixture, j job) {
			j.attempts = int16(len(tiers) - 1)
			f.c.attempt(ctx, j)
		},
		"its webhook off": func(f fixture, j job) {
			f.repo.db.Model(&model.Webhook{}).Where("id = ?", j.webhookID).Update("enabled", false)
			f.c.attempt(ctx, j)
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			w := f.create(t, newReceiver(t, 500).URL, "*")
			d, _ := f.c.Test(ctx, owner, wsID, w.ID)
			j, _ := f.pop(t, 0)
			end(f, j)
			if _, ok := f.pop(t, len(tiers)-1); ok || f.delivery(t, d.ID).Payload != nil {
				t.Errorf("retried %v, delivery %+v", ok, f.delivery(t, d.ID))
			}
		})
	}
}

// One queued before messages waited in the database is sent as it is.
func TestAJobThatCarriesItsMessageIsSent(t *testing.T) {
	f := setup(t)
	rcv := newReceiver(t, 500, 204)
	w := f.create(t, rcv.URL, "*")
	// An older server logged the delivery before it queued the job.
	row := model.WebhookDelivery{ID: 1, WebhookID: w.ID, EventType: codes[TestEventType], CreatedAt: f.clock.now()}
	if err := f.repo.Repository.CreateWebhookDeliveries(context.Background(), []model.WebhookDelivery{row}); err != nil {
		t.Fatal(err)
	}
	f.c.push(context.Background(), 0, job{message: message{id: 1, webhookID: w.ID, payload: []byte(`{"old":1}`)}, due: f.clock.now()})
	f.run(t)
	if rcv.count() != 2 || string(rcv.bodies[1]) != `{"old":1}` {
		t.Errorf("sent %q", rcv.bodies)
	}
}

// A message over maxPayload is never queued, nor held: its delivery says
// it was never answered.
func TestAMessageTooLargeIsNotQueued(t *testing.T) {
	f := setup(t)
	w := f.create(t, "https://x.io", "*")
	j := f.firstAttempt(t, w)
	big := job{message: message{id: j.id, webhookID: w.ID, payload: make([]byte, maxPayload+1)}}
	if _, err := big.encode(); !errors.Is(err, errTooLarge) {
		t.Fatalf("encode = %v", err)
	}
	if err := f.c.enqueue(context.Background(), []message{{id: f.c.host.NextID(), webhookID: w.ID, payload: big.payload}}, f.clock.now()); err != nil {
		t.Fatal(err)
	}
	var stored []model.WebhookDelivery
	f.repo.db.Where("id <> ?", j.id).Find(&stored)
	if len(stored) != 1 || stored[0].Payload != nil || stored[0].Status != model.WebhookDeliveryNoAnswer {
		t.Errorf("stored %d, the first with %d bytes", len(stored), len(stored[0].Payload))
	}
	if _, ok := f.pop(t, 0); ok {
		t.Error("queued")
	}
	if !f.c.held.hold(big) {
		t.Error("not held in memory")
	}
	if files := f.heldFiles(t); len(files) != 0 {
		t.Errorf("held on disk %v", files)
	}
}

func TestAFullLaneSendsItsJobLater(t *testing.T) {
	f := setup(t)
	w := f.create(t, "https://x.io", "*")
	j := f.firstAttempt(t, w)
	f.c.held.hold(j)
	f.c.lanes[w.ID] = &lane{jobs: make([]job, laneDepth), senders: laneSends}
	f.c.toLane(context.Background(), j)
	if r, ok := f.pop(t, 1); !ok || r.id != j.id || r.attempts != 0 || !r.due.Equal(f.clock.now().Add(tiers[1])) {
		t.Errorf("later = %+v, %v", r, ok)
	}
	if files := f.heldFiles(t); len(files) != 0 {
		t.Errorf("still held %v", files)
	}
	j.attempts = 3
	f.c.held.hold(j)
	f.c.toLane(context.Background(), j)
	if r, ok := f.pop(t, 3); !ok || r.attempts != 3 || !r.due.Equal(f.clock.now().Add(tiers[3])) {
		t.Errorf("later = %+v, %v", r, ok)
	}
	// Not queued, it stays held for the next start.
	f.queue.Close(context.Background())
	f.c.held.hold(j)
	f.c.toLane(context.Background(), j)
	if files := f.heldFiles(t); !slices.Equal(files, []string{heldName(j)}) {
		t.Errorf("held %v", files)
	}
}

// A failed attempt whose retry cannot be queued, as when the queue closed
// at a shutdown, stays held, and is not marked unanswered.
func TestAJobWhoseRetryCannotBeQueuedStaysHeld(t *testing.T) {
	f := setup(t)
	rcv := newReceiver(t, 500)
	w := f.create(t, rcv.URL, "*")
	j := f.firstAttempt(t, w)
	f.c.held.hold(j)
	f.queue.Close(context.Background())
	f.c.toLane(context.Background(), j)
	f.c.Wait()
	if files := f.heldFiles(t); rcv.count() != 1 || !slices.Equal(files, []string{heldName(j)}) {
		t.Errorf("sent %d, held %v", rcv.count(), files)
	}
	if got := f.delivery(t, j.id); got.Status != 500 {
		t.Errorf("delivery = %+v", got)
	}
}

// A sender waiting for a slot at a shutdown sends nothing more.
func TestALaneWaitingForASlotStopsWithItsContext(t *testing.T) {
	f := setup(t)
	rcv := newReceiver(t, 200)
	w := f.create(t, rcv.URL, "*")
	j := f.firstAttempt(t, w)
	f.c.held.hold(j)
	for range maxSends {
		f.c.sends <- struct{}{}
	}
	ctx, cancel := context.WithCancel(context.Background())
	f.c.toLane(ctx, j)
	time.Sleep(20 * time.Millisecond)
	cancel()
	f.c.Wait()
	if files := f.heldFiles(t); rcv.count() != 0 || !slices.Equal(files, []string{heldName(j)}) {
		t.Errorf("sent %d, held %v", rcv.count(), files)
	}
}

// One slow endpoint holds up only its own deliveries, two at a time.
func TestASlowEndpointHoldsUpOnlyItsOwnLane(t *testing.T) {
	f := setup(t)
	release := make(chan struct{})
	var mu sync.Mutex
	inFlight, most := 0, 0
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if strings.Contains(string(b), VerificationEventType) {
			var v struct {
				Data struct {
					Challenge string `json:"challenge"`
				} `json:"data"`
			}
			_ = json.Unmarshal(b, &v)
			_, _ = w.Write([]byte(v.Data.Challenge))
			return
		}
		mu.Lock()
		inFlight++
		most = max(most, inFlight)
		mu.Unlock()
		<-release
		mu.Lock()
		inFlight--
		mu.Unlock()
		w.WriteHeader(204)
	}))
	t.Cleanup(slow.Close)
	fast := newReceiver(t, 204)
	a := f.create(t, asReceiver(slow.URL), "*")
	b := f.create(t, fast.URL, "*")
	ctx := context.Background()
	var slowJobs []job
	for range 5 {
		slowJobs = append(slowJobs, f.firstAttempt(t, a))
	}
	for _, j := range slowJobs {
		f.c.toLane(ctx, j)
	}
	f.c.toLane(ctx, f.firstAttempt(t, b))
	deadline := time.Now().Add(10 * time.Second)
	atSlow := func() int {
		mu.Lock()
		defer mu.Unlock()
		return inFlight
	}
	// Released sooner, the slow lane may not have had both attempts out yet.
	for (fast.count() < 1 || atSlow() < laneSends) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	held := atSlow()
	close(release)
	if fast.count() != 1 {
		t.Fatal("the fast endpoint waited on the slow one")
	}
	if held != laneSends {
		t.Errorf("%d in flight to the slow endpoint, want %d", held, laneSends)
	}
	f.c.Wait()
	mu.Lock()
	defer mu.Unlock()
	if most != laneSends {
		t.Errorf("at most %d at once to one endpoint", most)
	}
	for _, j := range slowJobs {
		if got := f.delivery(t, j.id); got.Status != 204 {
			t.Errorf("delivery = %+v", got)
		}
	}
	f.c.lanesMu.Lock()
	defer f.c.lanesMu.Unlock()
	if len(f.c.lanes) != 0 {
		t.Errorf("lanes left %v", f.c.lanes)
	}
}

// A lane stops at a shutdown, and what it had not sent stays held.
func TestALaneStopsWithItsContext(t *testing.T) {
	f := setup(t)
	w := f.create(t, "https://x.io", "*")
	j := f.firstAttempt(t, w)
	f.c.held.hold(j)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	f.c.toLane(ctx, j)
	f.c.Wait()
	if files := f.heldFiles(t); !slices.Equal(files, []string{heldName(j)}) {
		t.Errorf("held %v", files)
	}
}

func TestAQueueThatCannotBeUsedIsLogged(t *testing.T) {
	f := setup(t)
	w := f.create(t, "https://x.io", "*")
	f.queue.Close(context.Background())
	// The delivery is logged, but it cannot be queued: it says so.
	d, err := f.c.Test(context.Background(), owner, wsID, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := f.delivery(t, d.ID); got.Status != model.WebhookDeliveryNoAnswer {
		t.Errorf("delivery = %+v", got)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { f.c.work(ctx, 0); close(done) }()
	time.Sleep(20 * time.Millisecond)
	cancel()
	<-done
}

func TestSweepDeletesOldDeliveriesAndOrphans(t *testing.T) {
	f := setup(t)
	w := f.create(t, "https://x.io", "*")
	now := f.clock.now()
	old := model.WebhookDelivery{ID: 1, WebhookID: w.ID, EventType: codes[TestEventType], Status: 200, CreatedAt: now.Add(-deliveryRetention - time.Minute)}
	recent := model.WebhookDelivery{ID: 2, WebhookID: w.ID, EventType: codes[TestEventType], Status: 200, CreatedAt: now.Add(-deliveryRetention + time.Minute)}
	if err := f.repo.Repository.CreateWebhookDeliveries(context.Background(), []model.WebhookDelivery{old, recent}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	f.c.sleep = func(context.Context, time.Duration) bool { cancel(); return false }
	f.c.sweep(ctx)
	var left []int64
	f.repo.db.Model(&model.WebhookDelivery{}).Pluck("id", &left)
	if len(left) != 1 || left[0] != 2 {
		t.Errorf("left %v", left)
	}
	f.repo.failOn("DeleteWebhookDeliveriesBefore", errDown)
	f.repo.failOn("QuietWorkspaces", errDown)
	f.c.sweep(context.Background()) // logs both, and stops at the canceled sleep
}

// A delivery still to be sent keeps a gone workspace's webhook past the
// quiet day, until the log's retention ends the delivery.
func TestAWaitingDeliveryKeepsAGoneWorkspacesWebhook(t *testing.T) {
	f, ctx := setup(t), context.Background()
	w := f.create(t, "https://x.io", "*")
	d, err := f.c.Test(ctx, owner, wsID, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	f.host.remove(wsID)
	f.c.sleep = func(context.Context, time.Duration) bool { return false }
	hooks := func() (n int64) {
		f.repo.db.Model(&model.Webhook{}).Count(&n)
		return n
	}
	f.clock.add(disableAfter + time.Hour)
	f.c.sweep(ctx)
	if hooks() != 1 || len(f.delivery(t, d.ID).Payload) == 0 {
		t.Fatalf("with a delivery waiting: %d webhooks", hooks())
	}
	f.clock.add(deliveryRetention)
	f.c.sweep(ctx)
	if hooks() != 0 {
		t.Errorf("past retention: %d webhooks", hooks())
	}
}

func TestDeleteOrphansRemovesTheWebhooksOfWorkspacesGone(t *testing.T) {
	f, ctx := setup(t), context.Background()
	now := f.clock.now()
	hook := func(id, ws int64) {
		if err := f.repo.Repository.CreateWebhook(ctx, model.Webhook{ID: id, WorkspaceID: ws, UserID: owner, URL: "https://x.io", Events: `["*"]`, Secret: "s"}); err != nil {
			t.Fatal(err)
		}
	}
	hook(1, wsID)    // its workspace is there
	hook(2, otherWS) // gone, and quiet
	hook(3, 4242)    // gone, but a delivery may still be retried
	if err := f.repo.Repository.CreateWebhookDeliveries(ctx, []model.WebhookDelivery{
		{ID: 10, WebhookID: 2, EventType: 1, CreatedAt: now.Add(-disableAfter - time.Minute)},
		{ID: 11, WebhookID: 3, EventType: 1, CreatedAt: now.Add(-time.Hour)},
	}); err != nil {
		t.Fatal(err)
	}
	f.host.remove(otherWS)
	if err := f.c.deleteOrphans(ctx); err != nil {
		t.Fatal(err)
	}
	var hooks, deliveries []int64
	f.repo.db.Model(&model.Webhook{}).Order("id").Pluck("id", &hooks)
	f.repo.db.Model(&model.WebhookDelivery{}).Order("id").Pluck("id", &deliveries)
	if len(hooks) != 2 || hooks[0] != 1 || hooks[1] != 3 || len(deliveries) != 1 || deliveries[0] != 11 {
		t.Errorf("left webhooks %v, deliveries %v", hooks, deliveries)
	}

	f.clock.add(disableAfter) // webhook 3 is quiet now too
	f.repo.failOn("DeleteWorkspaceWebhooks", errDown)
	if err := f.c.deleteOrphans(ctx); !errors.Is(err, errDown) {
		t.Errorf("delete: err = %v", err)
	}
	f.repo.failOn("QuietWorkspaces", errDown)
	if err := f.c.deleteOrphans(ctx); !errors.Is(err, errDown) {
		t.Errorf("quiet: err = %v", err)
	}
	f.repo.failOn("QuietWorkspaces", nil)
	f.repo.failOn("DeleteWorkspaceWebhooks", nil)
	f.host.set(func(h *host) { h.wsErr = errDown })
	if err := f.c.deleteOrphans(ctx); !errors.Is(err, errDown) {
		t.Errorf("workspace: err = %v", err)
	}
	f.repo.db.Model(&model.Webhook{}).Pluck("id", &hooks)
	if len(hooks) != 2 {
		t.Errorf("deleted on an error: %v", hooks)
	}
}

func TestSleepCtx(t *testing.T) {
	if !sleepCtx(context.Background(), 0) || !sleepCtx(context.Background(), time.Millisecond) {
		t.Error("a sleep was cut short")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if sleepCtx(ctx, time.Hour) || sleepCtx(ctx, 0) {
		t.Error("a canceled sleep slept")
	}
}
