// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	entity "github.com/agentrq/agentrq-pro/webhook/internal/entity"
)

const (
	// VerificationEventType is the event that checks an endpoint before a
	// webhook is turned on: it must echo the event's challenge.
	VerificationEventType = "webhook.verification"
	// verifyTimeout is how long a check waits for the endpoint: a person
	// waits on it.
	verifyTimeout = 10 * time.Second
	// maxChecksPerHour is how many endpoint checks a workspace may make in
	// an hour, on top of its account's per-minute limit.
	maxChecksPerHour = 20
)

// Limiter caps an account's endpoint checks.
type Limiter interface {
	AllowWebhookVerification(userID int64) bool
	// sweep drops what no longer counts against anyone.
	sweep(now time.Time)
}

// perMinute is how many endpoint checks an account may make in a minute, at
// most one a second. Each makes the server call a URL the account chose and
// wait for it, so without a cap the server is a tool for calling someone
// else's endpoint.
const perMinute = 5

// accountLimiter keeps each account's last checks, oldest first.
type accountLimiter struct {
	now func() time.Time
	mu  sync.Mutex
	m   map[int64][]time.Time
}

func newAccountLimiter(now func() time.Time) *accountLimiter {
	return &accountLimiter{now: now, m: map[int64][]time.Time{}}
}

func (l *accountLimiter) AllowWebhookVerification(userID int64) bool {
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	last := l.m[userID]
	if n := len(last); n > 0 && now.Sub(last[n-1]) < time.Second {
		return false
	}
	if len(last) == perMinute {
		if now.Sub(last[0]) < time.Minute {
			return false
		}
		last = append(last[:0], last[1:]...)
	}
	l.m[userID] = append(last, now)
	return true
}

func (l *accountLimiter) sweep(now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for k, last := range l.m {
		if now.Sub(last[len(last)-1]) >= time.Minute {
			delete(l.m, k)
		}
	}
}

// hourly counts each workspace's checks in fixed hour windows. An entry
// lives an hour; the hourly sweep drops the spent ones.
type hourly struct {
	mu sync.Mutex
	m  map[int64]window
}

type window struct {
	start time.Time
	n     int
}

func (h *hourly) allow(key int64, now time.Time) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	w := h.m[key]
	if now.Sub(w.start) >= time.Hour {
		w = window{start: now}
	}
	if w.n >= maxChecksPerHour {
		return false
	}
	w.n++
	h.m[key] = w
	return true
}

func (h *hourly) sweep(now time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for k, w := range h.m {
		if now.Sub(w.start) >= time.Hour {
			delete(h.m, k)
		}
	}
}

// verify checks that a webhook's endpoint is its owner's before it is
// turned on: sent a signed webhook.verification event, it must answer 2xx
// with the event's challenge, as the body or as {"challenge": "..."}. An
// endpoint that answers 2xx to anything cannot, so a webhook cannot be
// pointed at someone else's.
func (c *controller) verify(ctx context.Context, userID int64, w entity.StoredWebhook) error {
	if !c.limiter.AllowWebhookVerification(userID) || !c.checks.allow(w.WorkspaceID, c.now()) {
		return &entity.WebhookError{Message: "too many endpoint checks; try again in a minute", Throttled: true}
	}
	b := make([]byte, 24)
	_, _ = rand.Read(b) // never fails
	challenge := base64.RawURLEncoding.EncodeToString(b)
	now := c.now()
	payload, _ := envelope(VerificationEventType, now, map[string]any{ // strings only: it cannot fail
		"workspaceId": idString(w.WorkspaceID), "webhookId": idString(w.ID), "challenge": challenge,
	})
	r := c.send(ctx, w, message{id: c.host.NextID(), payload: payload}, now, verifyTimeout)
	if !r.ok {
		return &entity.WebhookError{Message: "the endpoint did not verify: " + r.err}
	}
	if !echoes(r.body, challenge) {
		return &entity.WebhookError{Message: fmt.Sprintf(
			`the endpoint answered %d without the challenge: answer data.challenge, as the body or as {"challenge": "..."}`, r.status)}
	}
	return nil
}

// echoes reports whether an answer carries the challenge.
func echoes(body, challenge string) bool {
	if strings.TrimSpace(body) == challenge {
		return true
	}
	var v struct {
		Challenge string `json:"challenge"`
	}
	return json.Unmarshal([]byte(body), &v) == nil && v.Challenge == challenge
}
