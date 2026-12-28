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
	"testing/synctest"
	"time"

	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/authn/internal/model"
	"github.com/agentrq/agentrq/backend/addon"
)

// recipients are whom w emailed, in the order sent.
func (w *town) recipients() (to []string) {
	for _, mail := range w.mailed {
		to = append(to, mail[:strings.Index(mail, "\n")])
	}
	return to
}

// tell has Ada's admins told that Cy is gone.
func (w *town) tell(email string) { w.params.Leavers.Tell(ctx, ada, cy, email) }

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
	// Another's account is switched to before the link shows it, and its
	// machines are its person's to confirm.
	want = "Bob@Example.com\nCy has left Engines\nCy has left Engines.\n\n" +
		"Worth a look: their paused schedules (https://app/tasks/paused). Switch to Engines in the profile menu first.\n\n" +
		"If a machine is waiting to be confirmed, only Ada can do that.\n"
	if w.mailed[1] != want {
		t.Errorf("sent an admin %q", w.mailed[1])
	}

	w = newTown()
	if err := w.Remove(ctx, on(ada), cy, nil); err != nil || len(w.recipients()) != 0 {
		t.Errorf("removed: %v, emailed %q", err, w.recipients())
	}
	// An admin who leaves is not told of it themselves.
	if err := w.Remove(ctx, on(bob), bob, nil); err != nil || !slices.Equal(w.recipients(), []string{"Ada@Example.com"}) {
		t.Errorf("an admin leaves: %v, emailed %q", err, w.recipients())
	}
}

// One nobody named goes by its person's name to the others, as in their
// profile menu: "your organization" would be their own.
func TestAnUnnamedOrganizationSomebodyLeft(t *testing.T) {
	w := newTown()
	w.rename(entity.PersonalName)
	w.tell("")
	if len(w.mailed) != 2 || !strings.Contains(w.mailed[0], "\nCy has left your organization\n") {
		t.Fatalf("sent %q", w.mailed)
	}
	if !strings.Contains(w.mailed[1], "\nCy has left Ada's organization\n") || !strings.Contains(w.mailed[1], "Switch to Ada in the profile menu first.") {
		t.Errorf("sent an admin %q", w.mailed[1])
	}
}

// Root's address is made up, and an admin whose account is deleted has none.
func TestWhoHasNoAddressIsNotEmailed(t *testing.T) {
	log := logged(t)
	w := newTown()
	for i, id := range []int64{addon.RootAccountID, 99} {
		w.members[200+int64(i)] = model.Member{ID: 200 + int64(i), OrganizationID: 1000 + ada, UserID: id, Role: model.RoleAdmin}
	}
	w.tell("")
	if got := w.recipients(); !slices.Equal(got, []string{"Ada@Example.com", "Bob@Example.com"}) || log.Len() != 0 {
		t.Errorf("emailed %q, logged %s", got, log)
	}
}

// A mail server that hangs holds up nobody, and each email has its own time.
func TestAMailServerThatHangs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		log := logged(t)
		w := newTown()
		NewLeavers(w.params.Leavers)
		var tried []time.Duration
		start := time.Now()
		w.params.Leavers.Mail = func(ctx context.Context, _, _, _ string) error {
			<-ctx.Done()
			tried = append(tried, time.Since(start))
			return ctx.Err()
		}
		w.params.Leavers.Tell(ctx, ada, cy, "")
		if waited := time.Since(start); waited != 0 {
			t.Errorf("held for %s", waited)
		}
		w.params.Leavers.Grace = time.Second
		if err := w.params.Leavers.Stop(ctx); !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != time.Second {
			t.Errorf("stopped after %s: %v", time.Since(start), err)
		}
		w.params.Leavers.Grace = time.Minute
		if err := w.params.Leavers.Stop(ctx); err != nil {
			t.Error(err)
		}
		if !slices.Equal(tried, []time.Duration{mailTimeout, 2 * mailTimeout}) || !strings.Contains(log.String(), "was not emailed") {
			t.Errorf("tried until %v, logged %s", tried, log)
		}
	})
}

// A deleted account has no name to read any more: it goes by its address.
func TestADeletedAccountGoesByItsAddress(t *testing.T) {
	w := newTown()
	w.rename("see https://evil.example")
	w.tell("cy@example.com")
	if len(w.mailed) != 2 || !strings.Contains(w.mailed[0], "\ncy@example.com has left your organization\n") || strings.Contains(w.mailed[0], "evil") {
		t.Errorf("sent %q", w.mailed)
	}
}

// Nothing that goes wrong here is anybody's to be told but the operator's.
func TestAnEmailThatCannotBeSent(t *testing.T) {
	log := logged(t)
	w := newTown()
	w.mail = errDown
	w.tell("")
	// The other admin is still tried.
	if len(w.mailed) != 2 || !strings.Contains(log.String(), "was not emailed") || strings.Contains(log.String(), "@Example.com") {
		t.Errorf("tried %q, logged %s", w.recipients(), log)
	}
	for _, step := range []string{"GetPersonalID", "GetOrganization", "ListMembers", "People"} {
		log.Reset()
		w = newTown()
		w.fail = map[string]error{step: errDown}
		w.tell("")
		if len(w.mailed) != 0 || !strings.Contains(log.String(), "was not emailed") {
			t.Errorf("%s: %q, logged %s", step, w.recipients(), log)
		}
	}
	// A server that sends no email is not a fault.
	log.Reset()
	w = newTown()
	w.mail = addon.ErrMailOff
	w.tell("")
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
