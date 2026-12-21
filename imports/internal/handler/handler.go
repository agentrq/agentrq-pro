// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package handler serves the imports add-on's REST route.
package handler

import (
	"bytes"
	"context"
	"errors"
	"strconv"
	"time"

	importsctrl "github.com/agentrq/agentrq-pro/imports/internal/controller"
	"github.com/agentrq/agentrq-pro/imports/internal/entity"
	"github.com/agentrq/agentrq-pro/imports/internal/mapper"
	"github.com/gofiber/fiber/v3"
	"github.com/mustafaturan/monoflake"
	zlog "github.com/rs/zerolog/log"
)

const (
	_headerContentType = fiber.HeaderContentType
	_mimeJSON          = fiber.MIMEApplicationJSON
	// requestTimeout bounds the check, which reads the whole file against
	// the account.
	requestTimeout = 60 * time.Second
)

type handler struct {
	imports importsctrl.Controller
	userID  func(c fiber.Ctx) string
	now     func() time.Time
}

// Routes adds the import's route to the server's API, whose routes have
// signed the person in; userID names who.
func Routes(imports importsctrl.Controller, userID func(c fiber.Ctx) string) func(r fiber.Router) {
	return func(r fiber.Router) {
		h := &handler{imports: imports, userID: userID, now: time.Now}
		r.Post("/account/import", h.importAccount())
	}
}

// importAccount takes the body, the .json.gz file Export my data downloads,
// and checks it at once: 200 with what it would bring in, leave as it is and
// leave out, for the person to approve. With ?confirm=true, which they send
// once they have, it is checked again and queued: 202.
func (h *handler) importAccount() fiber.Handler {
	return func(c fiber.Ctx) error {
		ctx, cancel := context.WithTimeout(c.Context(), requestTimeout)
		defer cancel()
		// The body's buffer is the server's again once the handler returns.
		user := monoflake.IDFromBase62(h.userID(c)).Int64()
		confirm := c.Query("confirm") == "true"
		imp, err := h.imports.Import(ctx, user, bytes.Clone(c.Body()), confirm)
		c.Set(_headerContentType, _mimeJSON)
		if err != nil {
			b, status := mapper.FromErrorToHTTPResponse(err)
			if status >= fiber.StatusInternalServerError {
				zlog.Error().Err(err).Msg("[imports] import")
			}
			var ie *entity.ImportError
			if errors.As(err, &ie) && !ie.RetryAt.IsZero() {
				c.Set(fiber.HeaderRetryAfter, strconv.Itoa(importsctrl.RetryAfter(ie.RetryAt, h.now())))
			}
			return c.Status(status).Send(b)
		}
		status := fiber.StatusOK
		if confirm {
			status = fiber.StatusAccepted
		}
		return c.Status(status).Send(mapper.FromImportEntityToHTTPResponse(imp))
	}
}
