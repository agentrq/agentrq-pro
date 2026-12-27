// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamskill

import (
	"context"
	"errors"
	"fmt"
	"testing"

	entity "github.com/agentrq/agentrq-pro/teams/teamentity"
	"github.com/agentrq/agentrq/backend/addon"
)

func TestOwnerResolvesTheWorkspaceWhoseSkillsARequestUses(t *testing.T) {
	down := errors.New("down")
	for _, c := range []struct {
		name      string
		user      string
		workspace int64
		open      error
		read      addon.Workspace
		readErr   error
		uid, ws   int64
		is        error
		says      string
	}{
		{name: "no account", workspace: alpha, is: ErrInvalidRequest, says: "invalid request"},
		{name: "no workspace", user: uidStr(alice), is: ErrInvalidRequest},
		{name: "not there", user: uidStr(alice), workspace: alpha, open: fmt.Errorf("gone: %w", addon.ErrNotFound), is: addon.ErrNotFound, says: addon.ErrNotFound.Error()},
		{name: "access not read", user: uidStr(alice), workspace: alpha, open: down, is: down, says: "check workspace access: down"},
		{name: "not read", user: uidStr(alice), workspace: alpha, readErr: down, is: down, says: "resolve workspace: down"},
		{name: "another's", user: uidStr(alice), workspace: alpha, read: addon.Workspace{ID: alpha, UserID: bob}, is: addon.ErrNotFound},
		{name: "own", user: uidStr(alice), workspace: alpha, read: addon.Workspace{ID: alpha, UserID: alice}, uid: alice, ws: alpha},
		{name: "a fork", user: uidStr(alice), workspace: fork, read: addon.Workspace{ID: fork, UserID: alice, ForkOfID: alpha}, uid: alice, ws: alpha},
	} {
		owner := Owner(func(context.Context, string, int64) error { return c.open },
			func(context.Context, int64) (addon.Workspace, error) { return c.read, c.readErr })
		uid, ws, err := owner(context.Background(), c.workspace, c.user)
		if uid != c.uid || ws != c.ws || !errors.Is(err, c.is) || (c.says != "" && err.Error() != c.says) {
			t.Errorf("%s = %d, %d, %v", c.name, uid, ws, err)
		}
	}
}

func TestChangedCountsAPersonsChangeAndTellsOfEveryOne(t *testing.T) {
	action := entity.Telemetry[0]
	var counted []addon.Count
	var told []string
	origin := "web"
	changed := Changed(func(context.Context) addon.Caller { return addon.Caller{Origin: origin} },
		func(_ context.Context, c addon.Count) { counted = append(counted, c) },
		func(a string, teamID, skillID int64) { told = append(told, fmt.Sprint(a, teamID, skillID)) })
	changed(context.Background(), "not a team skill count", 1, 2, 3, 4)
	changed(context.Background(), action, 1, 2, 3, 4)
	origin = mcpOrigin
	changed(context.Background(), action, 1, 2, 3, 5)
	if want := (addon.Count{Action: action, UserID: 1, WorkspaceID: 2, Actor: "human"}); len(counted) != 1 || counted[0] != want {
		t.Errorf("counted %+v", counted)
	}
	if want := []string{fmt.Sprint(action, 3, 4), fmt.Sprint(action, 3, 5)}; fmt.Sprint(told) != fmt.Sprint(want) {
		t.Errorf("told of %v", told)
	}
}
