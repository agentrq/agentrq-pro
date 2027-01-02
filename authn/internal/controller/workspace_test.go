// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/authn/internal/repository"
	"github.com/agentrq/agentrq/backend/addon"
)

func (m *memory) GetMembershipPlace(_ context.Context, userID, accountID int64) (int64, error) {
	if err := m.call("GetMembershipPlace"); err != nil {
		return 0, err
	}
	if row, there := m.members[accountID]; there && row.UserID == userID {
		return row.OrganizationID, nil
	}
	return 0, repository.ErrNotFound
}

// HaveGitLab is of Bob's two accounts.
func (m *memory) HaveGitLab(_ context.Context, accounts ...int64) (bool, error) {
	return slices.Equal(accounts, []int64{bob, bobThere}), m.call("HaveGitLab")
}

// moves is a Workspaces over w, whose server notes what it moved in moved.
func moves(w *town, moved *[]string) Workspaces {
	return NewWorkspaces(WorkspacesParams{
		Repository: w.memory,
		MoveWorkspace: func(_ context.Context, workspaceID, from, to int64, allowed func(repository.Repository) error) error {
			if err := allowed(w.memory); err != nil {
				return err
			}
			if err := w.call("MoveWorkspace"); err != nil {
				return err
			}
			*moved = append(*moved, fmt.Sprint(workspaceID, " ", from, " ", to))
			return nil
		},
		Count: func(_ context.Context, c addon.Count) {
			w.counted = append(w.counted, fmt.Sprint(c.Action, " ", c.UserID, " ", c.WorkspaceID))
		},
		Closed: func(context.Context) ([]int64, error) { return w.broke, w.call("Closed") },
	})
}

// Bob moves a workspace of his own organization's to Ada's, where he is a
// member, and back.
func TestAWorkspaceIsMovedToAnotherOrganization(t *testing.T) {
	log := logged(t)
	w := newTown()
	var moved []string
	m := moves(w, &moved)
	for _, way := range [][2]int64{{bob, bobThere}, {bobThere, bob}} {
		w.calls = nil
		if err := m.Move(ctx, entity.Acting{PersonID: bob, AccountID: way[0]}, 5, way[1]); err != nil {
			t.Fatal(err)
		}
		// Both are held before the memberships are read again.
		if got := strings.Join(w.calls, " "); !strings.HasSuffix(got, "HoldOrganization HoldOrganization GetMembershipPlace GetMembershipPlace MoveWorkspace") {
			t.Errorf("asked %s", got)
		}
	}
	if want := []string{fmt.Sprint("5 ", bob, " ", bobThere), fmt.Sprint("5 ", bobThere, " ", bob)}; !slices.Equal(moved, want) {
		t.Errorf("moved %q, want %q", moved, want)
	}
	if want := fmt.Sprint(ActionWorkspaceMove, " ", bob, " 5"); !slices.Equal(w.counted, []string{want, want}) {
		t.Errorf("counted %q", w.counted)
	}
	if n := strings.Count(log.String(), `"action":"organization.workspace.move"`); n != 2 || !strings.Contains(log.String(), `"to_organization_id"`) {
		t.Errorf("logged %s", log)
	}
}

func TestAWorkspaceIsNotMoved(t *testing.T) {
	for name, c := range map[string]struct {
		change   func(w *town)
		person   int64
		from, to int64
		want     error
	}{
		"to where it is":               {person: bob, from: bob, to: bob, want: ErrSameOrganization},
		"to somebody else's account":   {person: bob, from: bob, to: cyThere, want: ErrNoAccount},
		"to no account":                {person: bob, from: bob, to: 0, want: ErrNoAccount},
		"from somebody else's account": {person: bob, from: cyThere, to: bob, want: ErrNoAccount},
		"to one without a plan":        {change: func(w *town) { w.broke = []int64{bobThere} }, person: bob, from: bob, to: bobThere, want: ErrClosedOrganization},
		"removed meanwhile":            {change: func(w *town) { w.held = func() { delete(w.members, bobThere) } }, person: bob, from: bob, to: bobThere, want: ErrNoAccount},
		"deleted meanwhile":            {change: func(w *town) { delete(w.organizations, 1000+ada) }, person: bob, from: bob, to: bobThere, want: ErrNoAccount},
	} {
		w := newTown()
		if c.change != nil {
			c.change(w)
		}
		var moved []string
		if err := moves(w, &moved).Move(ctx, entity.Acting{PersonID: c.person, AccountID: c.from}, 5, c.to); !errors.Is(err, c.want) || len(moved) != 0 || len(w.counted) != 0 {
			t.Errorf("%s: %v, moved %q, counted %q", name, err, moved, w.counted)
		}
	}
	w := newTown()
	var moved []string
	m := moves(w, &moved)
	w.failing(t, func() error { return m.Move(ctx, entity.Acting{PersonID: bob, AccountID: bob}, 5, bobThere) },
		"GetMembershipPlace", "Closed", "HoldOrganization", "MoveWorkspace")
	if len(moved) != 0 {
		t.Errorf("moved %q", moved)
	}
}
