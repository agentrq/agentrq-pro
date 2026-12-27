// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamskill

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq-pro/teams/teamentity"
	"github.com/agentrq/agentrq/backend/addon"
)

// err is an agreed error.
type err string

func (e err) Error() string { return string(e) }

// ErrInvalidRequest refuses a workspace request that names no account or no
// workspace.
const ErrInvalidRequest err = "invalid request"

// Owner resolves a workspace request for its team skills, as the server's own
// skill routes resolve one: the account, by the check canOpen, which the
// server's routes make, and the workspace whose skills it uses, its parent
// for a fork. A workspace the caller does not own is addon.ErrNotFound, not
// a refusal: answering otherwise would tell them it is there.
func Owner(canOpen func(ctx context.Context, userID string, workspaceID int64) error, workspace func(ctx context.Context, id int64) (addon.Workspace, error)) func(ctx context.Context, workspaceID int64, userID string) (int64, int64, error) {
	return func(ctx context.Context, workspaceID int64, userID string) (int64, int64, error) {
		uid := monoflake.IDFromBase62(userID).Int64()
		if uid == 0 || workspaceID == 0 {
			return 0, 0, ErrInvalidRequest
		}
		if err := canOpen(ctx, userID, workspaceID); err != nil {
			if errors.Is(err, addon.ErrNotFound) {
				return 0, 0, addon.ErrNotFound
			}
			return 0, 0, fmt.Errorf("check workspace access: %w", err)
		}
		w, err := workspace(ctx, workspaceID)
		if err != nil {
			return 0, 0, fmt.Errorf("resolve workspace: %w", err)
		}
		if w.UserID != uid {
			return 0, 0, fmt.Errorf("resolve workspace: %w", addon.ErrNotFound)
		}
		if w.ForkOfID != 0 {
			return uid, w.ForkOfID, nil
		}
		return uid, w.ID, nil
	}
}

// mcpOrigin is the Caller origin of a change an agent makes over MCP.
const mcpOrigin = "mcp"

// Changed tells of a change to a team skill: it counts action, one of the
// team skill counts, by the person who made it, and tells the team's
// teammates of it, which tell does without keeping the change waiting.
//
// An agent's change, over MCP, is not counted: the skills tool call that
// made it is counted already, as the server's own skill changes are not
// counted twice.
func Changed(caller func(ctx context.Context) addon.Caller, count func(ctx context.Context, c addon.Count), tell func(action string, teamID, skillID int64)) func(ctx context.Context, action string, userID, workspaceID, teamID, skillID int64) {
	return func(ctx context.Context, action string, userID, workspaceID, teamID, skillID int64) {
		if !slices.Contains(teamentity.Telemetry, action) {
			return
		}
		if caller(ctx).Origin != mcpOrigin {
			count(ctx, addon.Count{Action: action, UserID: userID, WorkspaceID: workspaceID, Actor: "human"})
		}
		tell(action, teamID, skillID)
	}
}
