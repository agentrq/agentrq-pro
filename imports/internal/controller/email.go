// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	_ "embed"
	"fmt"
	"strings"
	"text/template"

	"github.com/agentrq/agentrq-pro/imports/internal/entity"
	"github.com/agentrq/agentrq-pro/imports/internal/model"
	zlog "github.com/rs/zerolog/log"
)

const (
	doneSubject   = "Your AgentRQ import is done"
	failedSubject = "Your AgentRQ import failed"
)

var (
	//go:embed import_done.txt.tmpl
	doneText string
	//go:embed import_refused.txt.tmpl
	refusedText string
	//go:embed import_failed.txt.tmpl
	failedText string

	doneTemplate    = template.Must(template.New("importDone").Parse(doneText))
	refusedTemplate = template.Must(template.New("importRefused").Parse(refusedText))
	failedTemplate  = template.Must(template.New("importFailed").Parse(failedText))
)

type doneData struct {
	Counts []string
	// Unchanged and Skipped are what was left as it was, and what was left
	// out and why.
	Unchanged int
	Skipped   []string
}

type refusedData struct {
	Reasons []string
}

// countLines are what an import brought in, a line each.
func countLines(c entity.Counts) []string {
	return []string{
		fmt.Sprintf("Workspaces: %d", c.Workspaces),
		fmt.Sprintf("Tasks: %d", c.Tasks),
		fmt.Sprintf("Messages: %d", c.Messages),
		fmt.Sprintf("Memories: %d", c.Memories),
		fmt.Sprintf("Presets: %d", c.Presets),
		fmt.Sprintf("Pano docs: %d", c.PanoDocs),
		fmt.Sprintf("Settings: %d", c.Settings),
	}
}

// email tells j's account how its import ended, in plain text, when the
// server sends email; a failure is logged.
func (c *controller) email(ctx context.Context, j model.Job, subject string, t *template.Template, data any) {
	var body strings.Builder
	_ = t.Execute(&body, data) // strings only: it cannot fail
	ctx, cancel := context.WithTimeout(ctx, emailTimeout)
	defer cancel()
	if err := c.host.Email(ctx, j.UserID, subject, body.String()); err != nil {
		zlog.Error().Err(err).Int64("jobID", j.ID).Msg("[imports] failed to email how an import ended")
	}
}
