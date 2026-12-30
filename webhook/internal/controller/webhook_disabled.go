// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	_ "embed"
	"fmt"
	"net/http"
	"strings"
	"text/template"

	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/internal/workspaceid"
	entity "github.com/agentrq/agentrq-pro/webhook/internal/entity"
	"github.com/agentrq/agentrq-pro/webhook/internal/model"
)

const webhookDisabledSubject = "A webhook was turned off"

//go:embed webhook_disabled.txt.tmpl
var webhookDisabledText string

var webhookDisabledTemplate = template.Must(template.New("webhookDisabled").Parse(webhookDisabledText))

type webhookDisabledData struct {
	Workspace string
	URL       string
	Error     string
	Link      string
}

// SettingsTab is the add-on's tab on a workspace's settings page.
const SettingsTab = "addon-webhook-webhooks"

// notifyDisabled emails the owner of a webhook the server turned off for
// failing, when the server sends email.
// status is the attempt that turned it off.
func (c *controller) notifyDisabled(ctx context.Context, w entity.StoredWebhook, status int16) {
	ws, err := c.host.Workspace(ctx, w.WorkspaceID)
	if isNotFound(err) {
		// Its id may have been reset while the delivery was being sent. With
		// the log unread the id stays, and the workspace not found.
		resets, readErr := c.resets(ctx)
		if readErr != nil {
			zlog.Error().Err(readErr).Int64("webhookID", w.ID).Msg("[webhook] failed to read the workspace id resets")
		}
		ws, err = c.host.Workspace(ctx, workspaceid.Latest(workspaceid.Next(resets), w.WorkspaceID))
	}
	if err != nil {
		zlog.Error().Err(err).Int64("workspaceID", w.WorkspaceID).Msg("[webhook] failed to get the workspace of a turned off webhook")
		return
	}
	var body strings.Builder
	_ = webhookDisabledTemplate.Execute(&body, webhookDisabledData{ // strings only: it cannot fail
		Workspace: ws.Name, URL: w.URL, Error: answerOf(status),
		Link: c.host.Origin + "/workspaces/" + idString(ws.ID) + "/settings?tab=" + SettingsTab + "&webhook=" + idString(w.ID),
	})
	ctx, cancel := context.WithTimeout(ctx, emailTimeout)
	defer cancel()
	if err := c.host.Email(ctx, w.UserID, webhookDisabledSubject, body.String()); err != nil {
		zlog.Error().Err(err).Int64("webhookID", w.ID).Msg("[webhook] failed to email that a webhook was turned off")
	}
}

// answerOf says what an endpoint last answered, from a delivery's status.
func answerOf(status int16) string {
	switch status {
	case model.WebhookDeliveryNotSent, model.WebhookDeliverySkipped:
		return ""
	case model.WebhookDeliveryNoAnswer:
		return "no answer"
	}
	return fmt.Sprintf("HTTP %d %s", status, http.StatusText(int(status)))
}
