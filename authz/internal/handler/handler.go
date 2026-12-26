// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package handler answers the server's questions.
package handler

import (
	"context"

	"github.com/agentrq/agentrq-pro/authz/internal/controller"
	"github.com/agentrq/agentrq-pro/authz/internal/mapper"
	"github.com/agentrq/agentrq/backend/addon"
)

// Check is addon.Authz.Check, answered by c.
func Check(c controller.Controller) func(ctx context.Context, r addon.AuthzRequest) (bool, error) {
	return func(ctx context.Context, r addon.AuthzRequest) (bool, error) {
		return c.Check(ctx, mapper.RequestToEntity(r))
	}
}
