// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/agentrq/agentrq-pro/authn/internal/entity"
)

// name is what Ada's organization is stored as.
func (w *town) name() string { return w.organizations[1000+ada].Name }

func (w *town) called(as string) {
	o := w.organizations[1000+ada]
	o.Name = as
	w.organizations[1000+ada] = o
}

func TestRename(t *testing.T) {
	log := logged(t)
	w := newTown()
	for _, by := range []int64{ada, bob} {
		if err := w.Rename(ctx, on(by), "  Acme "); err != nil || w.name() != "Acme" {
			t.Errorf("%d: %v, stored %q", by, err, w.name())
		}
		w.called(entity.PersonalName)
	}
	if !slices.Equal(w.counted, []string{"organization_rename 7", "organization_rename 8"}) {
		t.Errorf("counted %v", w.counted)
	}
	if n := strings.Count(log.String(), `"action":"organization.rename"`); n != 2 || strings.Contains(log.String(), "Acme") {
		t.Errorf("logged %s", log)
	}
	for why, c := range map[string]struct {
		by   int64
		name string
		want error
	}{
		"by a member":    {cy, "Acme", ErrNotAdmin},
		"by an outsider": {di, "Acme", ErrNotAdmin},
		"no name":        {ada, " ", ErrName},
		"a web address":  {ada, "acme.example", ErrName},
	} {
		if err := w.Rename(ctx, on(c.by), c.name); !errors.Is(err, c.want) || w.name() != entity.PersonalName {
			t.Errorf("%s: %v, stored %q, want %v", why, err, w.name(), c.want)
		}
	}
	for _, step := range []string{"GetMember", "SaveName"} {
		w = newTown()
		w.fail = map[string]error{step: errDown}
		if err := w.Rename(ctx, on(ada), "Acme"); !errors.Is(err, errDown) || len(w.counted) != 0 {
			t.Errorf("%s failing: %v", step, err)
		}
	}
}

func TestNobodyIsInvitedToAnOrganizationWithoutAName(t *testing.T) {
	w := newTown()
	w.called(entity.PersonalName)
	if _, err := w.Invite(ctx, on(ada), "e@example.com", entity.RoleMember); !errors.Is(err, ErrUnnamed) || len(w.invitations) != 0 || len(w.mailed) != 0 {
		t.Errorf("%v, %d invitations, %d mails", err, len(w.invitations), len(w.mailed))
	}
	// Whoever reads it is told it has none, however they are shown it.
	for _, by := range []int64{ada, bob} {
		org, err := w.Organization(ctx, on(by))
		if err != nil || !org.Unnamed {
			t.Errorf("%d is shown %+v, %v", by, org, err)
		}
	}
	if err := w.Rename(ctx, on(ada), "Acme"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Invite(ctx, on(ada), "e@example.com", entity.RoleMember); err != nil {
		t.Errorf("named: %v", err)
	}
	if org, err := w.Organization(ctx, on(bob)); err != nil || org.Unnamed || org.Name != "Acme" {
		t.Errorf("%+v, %v", org, err)
	}
	w.fail = map[string]error{"GetOrganization": errDown}
	if _, err := w.Invite(ctx, on(ada), "f@example.com", entity.RoleMember); !errors.Is(err, errDown) {
		t.Errorf("unread: %v", err)
	}
}
