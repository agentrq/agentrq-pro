// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package handler

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v3"

	"github.com/agentrq/agentrq-pro/stripe/internal/controller"
	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
)

type fake struct {
	controller.Controller
	body, signature string
	err             error
}

func (f *fake) Webhook(_ context.Context, body []byte, signature string) error {
	f.body, f.signature = string(body), signature
	return f.err
}

func TestWebhook(t *testing.T) {
	f := &fake{}
	app := fiber.New()
	Public(Params{Controller: f, Request: func(c fiber.Ctx) (context.Context, context.CancelFunc) { return context.WithCancel(c.Context()) }})(app)
	post := func(body, encoding string) int {
		t.Helper()
		rq := httptest.NewRequest(http.MethodPost, "/webhook", bytes.NewBufferString(body))
		rq.Header.Set("Stripe-Signature", "signed")
		if encoding != "" {
			rq.Header.Set("Content-Encoding", encoding)
		}
		res, err := app.Test(rq)
		if err != nil {
			t.Fatal(err)
		}
		return res.StatusCode
	}
	if status := post("{ }", ""); status != http.StatusNoContent || f.body != "{ }" || f.signature != "signed" {
		t.Errorf("%d for %q signed %q", status, f.body, f.signature)
	}
	// As it was sent, or its signature would not fit.
	if status := post("not packed", "gzip"); status != http.StatusNoContent || f.body != "not packed" {
		t.Errorf("%d for %q", status, f.body)
	}
	f.err = entity.ErrForged
	if status := post("{}", ""); status != http.StatusBadRequest {
		t.Errorf("forged: %d", status)
	}
	f.err = errors.New("down")
	if status := post("{}", ""); status != http.StatusServiceUnavailable {
		t.Errorf("to be sent again: %d", status)
	}
	f.body = ""
	if status := post(strings.Repeat("a", largest+1), ""); status != http.StatusRequestEntityTooLarge || f.body != "" {
		t.Errorf("too large: %d", status)
	}
}
