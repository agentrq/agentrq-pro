// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teams

import (
	"context"
	"encoding/json"

	"github.com/agentrq/agentrq-pro/teams/teamgit"
	"github.com/agentrq/agentrq-pro/teams/teamlive"
	"github.com/agentrq/agentrq-pro/teams/teamskill"
	"github.com/agentrq/agentrq/backend/addon"
)

// hostReads are the host's reads as the team code takes them: accounts and
// the license's seats, a workspace's tasks, memory and Pano docs as their
// owner reads them, and a task made as a person makes one.
type hostReads struct{ h addon.Host }

func (r hostReads) Users(ctx context.Context, ids []int64) (map[int64]addon.User, error) {
	return r.h.Users(ctx, ids)
}

func (r hostReads) UserByEmail(ctx context.Context, email string) (addon.User, error) {
	return r.h.UserByEmail(ctx, email)
}

func (r hostReads) Seats(ctx context.Context) (addon.Seats, error) { return r.h.Seats(ctx) }

func (r hostReads) PostTask(ctx context.Context, t addon.NewTask) (addon.PostedTask, error) {
	return r.h.PostTask(ctx, t)
}

func (r hostReads) Tasks(ctx context.Context, q addon.TaskQuery) ([]json.RawMessage, error) {
	return r.h.Tasks(ctx, q)
}

func (r hostReads) Task(ctx context.Context, workspaceID, taskID int64) (json.RawMessage, error) {
	return r.h.Task(ctx, workspaceID, taskID)
}

func (r hostReads) TaskPlan(ctx context.Context, workspaceID, taskID int64) (json.RawMessage, error) {
	return r.h.TaskPlan(ctx, workspaceID, taskID)
}

func (r hostReads) Attachment(ctx context.Context, workspaceID, taskID int64, attachmentID string) (addon.File, error) {
	return r.h.Attachment(ctx, workspaceID, taskID, attachmentID)
}

func (r hostReads) TaskStats(ctx context.Context, q addon.StatsQuery) (json.RawMessage, error) {
	return r.h.TaskStats(ctx, q)
}

func (r hostReads) Memories(ctx context.Context, workspaceID int64) (json.RawMessage, error) {
	return r.h.Memories(ctx, workspaceID)
}

func (r hostReads) Memory(ctx context.Context, workspaceID int64, name string) (json.RawMessage, error) {
	return r.h.Memory(ctx, workspaceID, name)
}

func (r hostReads) PanoDoc(ctx context.Context, userID, docID int64) (json.RawMessage, error) {
	return r.h.PanoDoc(ctx, userID, docID)
}

func (r hostReads) PanoFile(ctx context.Context, userID, docID, fileID int64) (addon.File, error) {
	return r.h.PanoFile(ctx, userID, docID, fileID)
}

// nextID is the host's NextID as the team controller takes it.
type nextID func() int64

func (f nextID) NextID() int64 { return f() }

// errInvalidRequest refuses a workspace request that names no account or no
// workspace.
const errInvalidRequest = teamskill.ErrInvalidRequest

// skillOwner is teamskill.Owner over the server's reads.
func skillOwner(h addon.Host) func(ctx context.Context, workspaceID int64, userID string) (int64, int64, error) {
	return teamskill.Owner(h.CanOpenWorkspace, h.Workspace)
}

// skillChanged is teamskill.Changed, telling the team's open pages.
func skillChanged(h addon.Host, store teamlive.Repository, live teamlive.Live) func(ctx context.Context, action string, userID, workspaceID, teamID, skillID int64) {
	return teamskill.Changed(h.Caller, h.Count, func(action string, teamID, skillID int64) {
		go teamlive.SkillChanged(context.Background(), store, live, action, teamID, skillID)
	})
}

// gitSyncPushed is teamgit.Pushed.
func gitSyncPushed(h addon.Host) func(ctx context.Context, userID, teamID int64, outcome string) {
	return teamgit.Pushed(h.Count)
}
