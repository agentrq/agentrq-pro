// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/agentrq/agentrq/backend/addon"
)

// recipients are whom w emailed, in the order sent.
func (w *town) recipients() (to []string) {
	for _, mail := range w.mailed {
		to = append(to, mail[:strings.Index(mail, "\n")])
	}
	return to
}

func (w *town) leavers() Leavers {
	return Leavers{Repository: w.memory, People: w, Mail: w.params.Mail, Origin: "https://app"}
}

func (w *town) rename(name string) {
	org := w.organizations[1000+ada]
	org.Name = name
	w.organizations[1000+ada] = org
}

// Whoever leaves of their own accord is told to the admins, the account's
// person among them; who an admin removes is not.
func TestSomebodyWhoLeavesIsEmailedToTheAdmins(t *testing.T) {
	w := newTown()
	w.rename("Engines")
	if err := w.Remove(ctx, on(cy), cy, nil); err != nil {
		t.Fatal(err)
	}
	if got := w.recipients(); !slices.Equal(got, []string{"Ada@Example.com", "Bob@Example.com"}) {
		t.Fatalf("emailed %q", got)
	}
	want := "Ada@Example.com\nCy has left Engines\nCy has left Engines.\n\n" +
		"Worth a look: machines waiting to be confirmed (https://app/machines) and their paused schedules (https://app/tasks/paused).\n"
	if w.mailed[0] != want {
		t.Errorf("sent %q", w.mailed[0])
	}
	// Another's account is switched to before the links show it.
	if !strings.Contains(w.mailed[1], "Switch to Engines in the profile menu first.") {
		t.Errorf("to an admin: %q", w.mailed[1])
	}

	w = newTown()
	if err := w.Remove(ctx, on(ada), cy, nil); err != nil || len(w.mailed) != 0 {
		t.Errorf("removed: %v, emailed %q", err, w.recipients())
	}
	// An admin who leaves is not told of it themselves.
	if err := w.Remove(ctx, on(bob), bob, nil); err != nil || !slices.Equal(w.recipients(), []string{"Ada@Example.com"}) {
		t.Errorf("an admin leaves: %v, emailed %q", err, w.recipients())
	}
	// Nobody named it.
	if !strings.Contains(w.mailed[0], "\nBob has left your organization\n") {
		t.Errorf("unnamed: %q", w.mailed[0])
	}
}

// A deleted account has no name to read any more: it goes by its address.
func TestADeletedAccountGoesByItsAddress(t *testing.T) {
	w := newTown()
	w.rename("see https://evil.example")
	w.leavers().Tell(ctx, ada, cy, "cy@example.com")
	if len(w.mailed) != 2 || !strings.Contains(w.mailed[0], "\ncy@example.com has left your organization\n") || strings.Contains(w.mailed[0], "evil") {
		t.Errorf("sent %q", w.mailed)
	}
}

// Nothing that goes wrong here is anybody's to be told but the operator's.
func TestAnEmailThatCannotBeSent(t *testing.T) {
	log := logged(t)
	w := newTown()
	w.mail = errDown
	w.leavers().Tell(ctx, ada, cy, "")
	// The other admin is still tried.
	if len(w.mailed) != 2 || !strings.Contains(log.String(), "was not emailed") || strings.Contains(log.String(), "@Example.com") {
		t.Errorf("tried %q, logged %s", w.recipients(), log)
	}
	for _, step := range []string{"GetPersonalID", "GetOrganization", "ListMembers", "People"} {
		log.Reset()
		w = newTown()
		w.fail = map[string]error{step: errDown}
		w.leavers().Tell(ctx, ada, cy, "")
		if len(w.mailed) != 0 || !strings.Contains(log.String(), "was not emailed") {
			t.Errorf("%s: %q, logged %s", step, w.recipients(), log)
		}
	}
	// A server that sends no email is not a fault.
	log.Reset()
	w = newTown()
	w.mail = addon.ErrMailOff
	w.leavers().Tell(context.Background(), ada, cy, "")
	if len(w.mailed) != 1 || log.Len() != 0 || !errors.Is(w.mail, addon.ErrMailOff) {
		t.Errorf("mail off: %q, logged %s", w.recipients(), log)
	}
}

// Each account somebody worked on hears of them when theirs is deleted.
func TestDeletingAnAccountSaysWhereTheyWere(t *testing.T) {
	w := newTown()
	var gone []int64
	if err := BeforeDelete(ctx, w.memory, cy, "cy@example.com", func(accountID int64) { gone = append(gone, accountID) }); err != nil || !slices.Equal(gone, []int64{ada}) {
		t.Errorf("%v, gone from %v", err, gone)
	}
	gone = nil
	w.fail = map[string]error{"MemberLeft": errDown}
	if err := BeforeDelete(ctx, w.memory, cy, "cy@example.com", func(accountID int64) { gone = append(gone, accountID) }); !errors.Is(err, errDown) || gone != nil {
		t.Errorf("refused: %v, gone from %v", err, gone)
	}
}
