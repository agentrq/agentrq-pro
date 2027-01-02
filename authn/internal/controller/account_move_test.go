// Copyright 2027 Contextual, Inc. https://agentrq.com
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
	"unicode/utf8"

	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/authn/internal/model"
	"github.com/agentrq/agentrq-pro/authn/internal/repository"
	"github.com/agentrq/agentrq/backend/addon"
)

// accountMovesOf is an AccountMoves over w, whose server notes what it moved in
// moved, and whose other add-ons refuse with why.
func accountMovesOf(w *town, moved *[]string, why ...string) AccountMoves {
	return NewAccountMoves(AccountMovesParams{
		Repository:    w.memory,
		Organizations: w.organizationsOf(),
		MoveAccount: func(_ context.Context, m entity.AccountMove, allowed func(repository.Repository) error) error {
			if err := allowed(w.memory); err != nil {
				return err
			}
			if err := w.call("MoveAccount"); err != nil {
				return err
			}
			*moved = append(*moved, fmt.Sprint(m.From, " ", m.To, " ", m.Supervisor, " ", m.Merges))
			return nil
		},
		AccountMove: func(_ context.Context, account int64) (entity.MoveStatus, error) {
			return entity.MoveStatus{State: addon.AccountMoveMoved, To: account + 1}, w.call("AccountMove")
		},
		Count: func(_ context.Context, c addon.Count) {
			w.counted = append(w.counted, fmt.Sprint(c.Action, " ", c.UserID))
		},
		Closed: func(context.Context) ([]int64, error) { return w.broke, w.call("Closed") },
		Stays: func(_ context.Context, from int64) ([]entity.Staying, error) {
			return []entity.Staying{{Title: "Teams", Names: []string{fmt.Sprint(from)}}}, w.call("Stays")
		},
		Merges: func(_ context.Context, from, to int64) ([]entity.Merge, []entity.Kept, error) {
			return []entity.Merge{{WorkspaceID: from, OtherID: to, Name: "api"}}, []entity.Kept{{Name: "web", Why: "Shared."}, {Name: "supervisor", Why: "Shared."}}, w.call("Merges")
		},
		Refuses: func(context.Context, int64, int64) ([]string, error) { return why, w.call("Refuses") },
	})
}

// Bob moves everything from his own organization to Ada's, whose name he
// types, and is told before what stays.
func TestEverythingIsMovedToAnotherOrganization(t *testing.T) {
	log := logged(t)
	w := newTown()
	w.organizations[1000+ada] = model.Organization{ID: 1000 + ada, Name: "Acme"}
	var moved []string
	m := accountMovesOf(w, &moved)
	by := entity.Acting{PersonID: bob, AccountID: bob}
	preview, err := m.Preview(ctx, by, bobThere)
	if err != nil || preview.Name != "Acme" || len(preview.Refusals) != 0 || fmt.Sprint(preview.Staying) != fmt.Sprintf("[{Teams [%d]}]", bob) || !preview.LosesGitLab {
		t.Fatalf("previewed %+v, %v", preview, err)
	}
	merges := fmt.Sprintf("[{%d %d api 0 false []}]", bob, bobThere)
	if fmt.Sprint(preview.Merges, preview.Apart) != merges+" [{web Shared. } {supervisor Shared. Supervisor (Acme)}]" {
		t.Errorf("would merge %+v, and not %+v", preview.Merges, preview.Apart)
	}
	if err := m.Start(ctx, by, bobThere, preview.Name+"x", preview.Merges); !errors.Is(err, ErrNameNotTyped) || len(moved) != 0 {
		t.Errorf("another name: %v, moved %q", err, moved)
	}
	w.calls = nil
	if err := m.Start(ctx, by, bobThere, " "+preview.Name+" ", preview.Merges); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(w.calls, " "); !strings.HasSuffix(got, "HoldOrganization HoldOrganization GetMembershipPlace GetMembershipPlace MoveAccount") {
		t.Errorf("asked %s", got)
	}
	if want := fmt.Sprint(bob, " ", bobThere, " Supervisor (", preview.Name, ") ", merges); !slices.Equal(moved, []string{want}) {
		t.Errorf("moved %q, want %q", moved, want)
	}
	if want := fmt.Sprint(ActionAccountMove, " ", bob); !slices.Equal(w.counted, []string{want}) {
		t.Errorf("counted %q", w.counted)
	}
	if got := log.String(); !strings.Contains(got, `"action":"organization.account.move"`) || !strings.Contains(got, `"to_organization_id"`) || !strings.Contains(got, `"merges":1`) {
		t.Errorf("logged %s", got)
	}
	if s, err := m.Status(ctx, by); err != nil || s.State != addon.AccountMoveMoved || s.To != bob+1 {
		t.Errorf("status %+v, %v", s, err)
	}
}

func TestEverythingIsNotMoved(t *testing.T) {
	refusal := func(err error, text string) bool {
		var r *addon.Refusal
		return errors.As(err, &r) && r.Status == 409 && r.Message == text
	}
	for name, c := range map[string]struct {
		change   func(w *town)
		person   int64
		from, to int64
		why      []string
		want     error
		refused  string
	}{
		"to where it is":               {person: bob, from: bob, to: bob, want: ErrSameAccount},
		"to somebody else's account":   {person: bob, from: bob, to: cyThere, want: ErrNoAccount},
		"from somebody else's account": {person: bob, from: cyThere, to: bob, want: ErrNoAccount},
		"to one without a plan":        {change: func(w *town) { w.broke = []int64{bobThere} }, person: bob, from: bob, to: bobThere, refused: ErrClosedOrganization.Error()},
		"past its limits":              {person: bob, from: bob, to: bobThere, why: []string{"One.", "Two."}, refused: "One. Two."},
		"removed meanwhile":            {change: func(w *town) { w.held = func() { delete(w.members, bobThere) } }, person: bob, from: bob, to: bobThere, want: ErrNoAccount},
	} {
		w := newTown()
		name0 := ""
		if p, err := accountMovesOf(w, new([]string)).Preview(ctx, entity.Acting{PersonID: c.person, AccountID: c.from}, c.to); err == nil {
			name0 = p.Name
		}
		if c.change != nil {
			c.change(w)
		}
		var moved []string
		m := accountMovesOf(w, &moved, c.why...)
		by := entity.Acting{PersonID: c.person, AccountID: c.from}
		if c.refused != "" {
			p, err := m.Preview(ctx, by, c.to)
			if err != nil || strings.Join(p.Refusals, " ") != c.refused || len(p.Merges) != 0 {
				t.Errorf("%s: previewed %q, %v", name, p.Refusals, err)
			}
		}
		err := m.Start(ctx, by, c.to, name0, nil)
		if c.refused == "" && !errors.Is(err, c.want) || c.refused != "" && !refusal(err, c.refused) || len(moved) != 0 || len(w.counted) != 0 {
			t.Errorf("%s: %v, moved %q, counted %q", name, err, moved, w.counted)
		}
	}
	w := newTown()
	var moved []string
	m := accountMovesOf(w, &moved)
	by := entity.Acting{PersonID: bob, AccountID: bob}
	p, err := m.Preview(ctx, by, bobThere)
	if err != nil {
		t.Fatal(err)
	}
	w.failing(t, func() error { return m.Start(ctx, by, bobThere, p.Name, nil) },
		"ListJoined", "Closed", "Refuses", "GetMembershipPlace", "HoldOrganization", "MoveAccount")
	w.failing(t, func() error { _, err := m.Preview(ctx, by, bobThere); return err }, "ListJoined", "Closed", "Refuses", "Stays", "HaveGitLab", "Merges")
	if len(moved) != 0 {
		t.Errorf("moved %q", moved)
	}
}

// Root's account is the server's own.
func TestRootsAccountIsNotMoved(t *testing.T) {
	w := newTown()
	why, err := accountMovesOf(w, new([]string)).(*accountMoves).refusals(ctx, entity.Acting{PersonID: addon.RootAccountID, AccountID: addon.RootAccountID}, bob)
	if err != nil || !slices.Equal(why, []string{ErrRootMove.Error()}) {
		t.Errorf("refused %q, %v", why, err)
	}
}

// The supervisor that was there is named after its organization, in what a
// workspace's name has room for.
func TestSupervisorOf(t *testing.T) {
	if got := supervisorOf(" Acme "); got != "Supervisor (Acme)" {
		t.Error(got)
	}
	if got := supervisorOf(strings.Repeat("é", 300)); utf8.RuneCountInString(got) != maxWorkspaceName || !strings.HasSuffix(got, "é)") {
		t.Error(got)
	}
}
