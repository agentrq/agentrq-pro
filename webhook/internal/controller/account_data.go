// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/agentrq/agentrq/backend/addon"

	"github.com/agentrq/agentrq-pro/internal/accountdata"
	"github.com/agentrq/agentrq-pro/internal/workspaceid"
	entity "github.com/agentrq/agentrq-pro/webhook/internal/entity"
	"github.com/agentrq/agentrq-pro/webhook/internal/mapper"
	"github.com/agentrq/agentrq-pro/webhook/internal/model"
)

// DisabledImported is the DisabledReason of a webhook an import brought in:
// its receiver does not know its secret yet.
const DisabledImported = "imported"

func (c *controller) ExportAccountData(ctx context.Context, accountID int64) ([]entity.AccountWebhook, error) {
	rows, err := c.repo.AccountWebhooks(ctx, accountID)
	if err != nil {
		return nil, err
	}
	// Those of a workspace reset by an instance without the add-on are still
	// under its former id. They are only read there: the sweep moves them.
	resets, err := c.host.WorkspaceIDResets(ctx, time.Time{})
	if err != nil {
		return nil, err
	}
	if next := workspaceid.Next(resets); len(next) > 0 {
		own, err := c.repo.OwnWorkspaces(ctx, accountID)
		if err != nil {
			return nil, err
		}
		for former := range next {
			now := workspaceid.Latest(next, former)
			if !slices.ContainsFunc(own, func(w model.OwnWorkspace) bool { return w.ID == now }) {
				continue
			}
			left, err := c.repo.ListWebhooks(ctx, former)
			if err != nil {
				return nil, err
			}
			for _, w := range left {
				w.WorkspaceID = now
				rows = append(rows, w)
			}
		}
	}
	slices.SortFunc(rows, func(a, b model.Webhook) int {
		return cmp.Or(cmp.Compare(a.WorkspaceID, b.WorkspaceID), cmp.Compare(a.ID, b.ID))
	})
	out := make([]entity.AccountWebhook, len(rows))
	for i, w := range rows {
		out[i] = mapper.FromWebhookModelToAccountEntity(w)
	}
	return out, nil
}

func (c *controller) CheckAccountData(ctx context.Context, r Repository, in entity.AccountDataImport) (addon.AccountDataResult, error) {
	_, result, err := c.planAccountData(ctx, r, in)
	return result, err
}

func (c *controller) ImportAccountData(ctx context.Context, r Repository, in entity.AccountDataImport) (addon.AccountDataResult, error) {
	webhooks, result, err := c.planAccountData(ctx, r, in)
	if err != nil {
		return addon.AccountDataResult{}, err
	}
	for _, w := range webhooks {
		w.ID = c.host.NextID()
		if w.SealedSecret, err = c.seal(newSecret()); err != nil {
			return addon.AccountDataResult{}, err
		}
		if err := r.CreateWebhook(ctx, mapper.FromStoredWebhookEntityToModel(w)); err != nil {
			return addon.AccountDataResult{}, err
		}
	}
	return result, nil
}

// planAccountData is what in brings in, each webhook held to the rules for a
// typed one but the endpoint check, which turning it on makes: nothing here
// calls an endpoint. No sentence holds a URL, which may carry a token: the
// server emails them. Texts it only shows to whoever imports, and has a URL.
func (c *controller) planAccountData(ctx context.Context, r Repository, in entity.AccountDataImport) ([]entity.StoredWebhook, addon.AccountDataResult, error) {
	none := addon.AccountDataResult{}
	rows, err := r.OwnWorkspaces(ctx, in.AccountID)
	if err != nil {
		return nil, none, err
	}
	own := make(map[int64]model.OwnWorkspace, len(rows))
	for _, w := range rows {
		own[w.ID] = w
	}
	var (
		out    []entity.StoredWebhook
		result addon.AccountDataResult
		into   []string
		gone   int
		now    = c.now()
		number = map[int64]int{}
		here   = map[int64][]time.Time{} // when each workspace's here were made
		coming = map[int64]int{}
	)
	for _, w := range in.Webhooks {
		number[w.WorkspaceID]++
		if accountdata.Old(w.CreatedAt, in.Cutoff) {
			result.Unchanged++
			continue
		}
		ws, ok := own[in.Workspaces[w.WorkspaceID]]
		if ok && ws.ForkOfID != 0 {
			// A fork's webhooks are its parent's.
			ws, ok = own[ws.ForkOfID]
		}
		if !ok {
			gone++
			continue
		}
		if _, read := here[ws.ID]; !read {
			had, err := r.ListWebhooks(ctx, ws.ID)
			if err != nil {
				return nil, none, err
			}
			here[ws.ID] = make([]time.Time, len(had))
			for i, h := range had {
				here[ws.ID][i] = h.CreatedAt
			}
		}
		// It came with an earlier file, whose time is that of the export's
		// start: one made while it ran is newer than that. A database may
		// round a time to a microsecond.
		if slices.ContainsFunc(here[ws.ID], func(at time.Time) bool { return at.Sub(w.CreatedAt).Abs() < time.Millisecond }) {
			result.Unchanged++
			continue
		}
		stored := entity.StoredWebhook{UserID: in.AccountID, Webhook: entity.Webhook{
			WorkspaceID: ws.ID, DisabledReason: DisabledImported, CreatedAt: accountdata.At(w.CreatedAt, now), UpdatedAt: now,
		}}
		if why := c.refused(&stored, w, len(here[ws.ID])+coming[ws.ID]); why != "" {
			result.Skipped = append(result.Skipped, fmt.Sprintf("%s of the workspace %q is left out: %s", nameOf(w, number[w.WorkspaceID]), ws.Name, why))
			continue
		}
		if name := strconv.Quote(ws.Name); !slices.Contains(into, name) {
			into = append(into, name)
		}
		out = append(out, stored)
		result.Texts = append(result.Texts, agentText(stored.Webhook, ws.Name))
		coming[ws.ID]++
	}
	if gone > 0 {
		result.Skipped = append(result.Skipped, accountdata.Some(gone, "webhook is", "webhooks are")+" left out: the workspace did not come along")
	}
	if len(out) > 0 {
		result.Counts = []addon.AccountDataCount{{
			Label: fmt.Sprintf("Webhooks, switched off until you give each receiver its new signing secret and switch it on (in %s)", strings.Join(into, ", ")),
			N:     len(out),
		}}
	}
	return out, result, nil
}

// refused sets what w says on stored, or is why it may not come in, in words
// that hold nothing of the file. A workspace has n webhooks already.
func (c *controller) refused(stored *entity.StoredWebhook, w entity.AccountWebhook, n int) string {
	if n >= MaxPerWorkspace {
		return fmt.Sprintf("a workspace has up to %d webhooks", MaxPerWorkspace)
	}
	if accountdata.HasNUL(w.Description) {
		return "its description is not a text"
	}
	events, err := checkEvents(w.Events)
	if err != nil {
		return "this server does not have the events it is for"
	}
	stored.Events = events
	var refusal *entity.WebhookError
	if err := c.apply(stored, entity.WebhookRequest{URL: &w.URL, Description: &w.Description}); errors.As(err, &refusal) {
		return refusal.Message
	}
	return ""
}

// agentText is what the supervisor's tool answers of the webhook in the file's
// words.
func agentText(w entity.Webhook, workspace string) addon.DataText {
	return addon.DataText{Label: "Webhooks, which your supervisor can read", Title: strconv.Quote(workspace), Text: strings.TrimSpace(w.URL + "\n" + w.Description)}
}

// nameOf names a webhook by its place in its workspace's list and what it is
// for, never by its URL.
func nameOf(w entity.AccountWebhook, number int) string {
	if w.Description == "" {
		return fmt.Sprintf("webhook %d", number)
	}
	return fmt.Sprintf("webhook %d (%.80q)", number, w.Description)
}
