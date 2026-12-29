// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/authn/internal/model"
	"github.com/agentrq/agentrq-pro/authn/internal/repository"
	"github.com/agentrq/agentrq/backend/addon"
)

// What memory keeps of a person's own organizations.

func (m *memory) ListOwn(_ context.Context, userID int64) (out []model.Own, err error) {
	for _, id := range slices.Sorted(maps.Keys(m.members)) {
		if row := m.members[id]; row.UserID == userID && founder(row) {
			out = append(out, model.Own{OrganizationID: row.OrganizationID, AccountID: id, Deleted: slices.Contains(m.deleted, row.OrganizationID)})
		}
	}
	return out, m.call("ListOwn")
}

func (m *memory) IsUnsubscribed(_ context.Context, accountID int64) (bool, error) {
	return m.unsubscribed[accountID], m.call("IsUnsubscribed")
}

func (m *memory) DeleteOthers(_ context.Context, organizationID, accountID int64) error {
	if err := m.call("DeleteOthers"); err != nil {
		return err
	}
	maps.DeleteFunc(m.members, func(id int64, member model.Member) bool {
		return member.OrganizationID == organizationID && id != accountID
	})
	return nil
}

func (m *memory) SaveDeleted(_ context.Context, organizationID int64, _ time.Time) (bool, error) {
	if err := m.call("SaveDeleted"); err != nil || slices.Contains(m.deleted, organizationID) {
		return false, err
	}
	m.deleted = append(m.deleted, organizationID)
	return true, nil
}

func (m *memory) TellDeleted(context.Context, int64) error { return m.call("TellDeleted") }

func (m *memory) TellClosed(_ context.Context, accountID int64) error {
	m.closed = append(m.closed, accountID)
	return m.call("TellClosed")
}

// ownTown is ada with her Personal organization, on a server where people are
// invited.
func ownTown(t *testing.T) (*town, Organizations) {
	t.Helper()
	w := newTown()
	o := w.organizationsOf()
	o.(*organizations).Inviting = true
	return w, o
}

func TestAnotherOrganizationIsMade(t *testing.T) {
	ctx := context.Background()
	w, o := ownTown(t)
	var counted []addon.Count
	o.(*organizations).Count = func(_ context.Context, c addon.Count) { counted = append(counted, c) }
	before := len(w.members)
	account, org, err := o.Create(ctx, ada, "  Acme  ")
	if err != nil {
		t.Fatal(err)
	}
	row, there := w.members[account]
	if !there || account == ada || row.UserID != ada || !row.Founded || row.Role != model.RoleAdmin || len(w.members) != before+1 {
		t.Fatalf("the account %d is %+v among %+v", account, row, w.members)
	}
	if org.Name != "Acme" || len(org.Members) != 1 || !org.Members[0].Founder || org.Members[0].Account.ID != ada || w.organizations[row.OrganizationID].Name != "Acme" {
		t.Errorf("answered %+v", org)
	}
	if !slices.Contains(w.told, row.OrganizationID) || len(counted) != 1 || counted[0].Action != ActionOrganizationCreate {
		t.Errorf("told %v, counted %+v", w.told, counted)
	}
	// The first one is what it was.
	if id, err := o.IDOf(ctx, ada); err != nil || w.organizations[id].Name == "Acme" {
		t.Errorf("their own is %d, %v", id, err)
	}
	// With no name it is their own that is answered, and nothing is made.
	if same, org, err := o.Create(ctx, ada, ""); err != nil || same != ada || org.ID == row.OrganizationID || len(w.members) != before+1 {
		t.Errorf("their own: %d, %+v, %v", same, org, err)
	}
}

func TestAnotherOrganizationIsRefused(t *testing.T) {
	ctx := context.Background()
	for name, c := range map[string]struct {
		typed  string
		change func(w *town, o *organizations)
		who    int64
		want   error
	}{
		"a name it may not have": {typed: "Personal", want: ErrName},
		"a name of space":        {typed: "   ", want: ErrName},
		"inviting is off":        {change: func(_ *town, o *organizations) { o.Inviting = false }, want: ErrInvitingOff},
		"root": {who: addon.RootAccountID, change: func(w *town, _ *organizations) {
			w.members[addon.RootAccountID] = model.Member{ID: addon.RootAccountID, UserID: addon.RootAccountID, OrganizationID: 1001}
		}, want: ErrRootOne},
		"their own deleted":  {change: func(w *town, _ *organizations) { delete(w.organizations, 1000+ada) }, want: ErrNoOrganization},
		"their account gone": {change: func(w *town, _ *organizations) { w.accounts = nil }, want: ErrNoAccount},
	} {
		t.Run(name, func(t *testing.T) {
			w, o := ownTown(t)
			if c.change != nil {
				c.change(w, o.(*organizations))
			}
			who := c.who
			if who == 0 {
				who = ada
			}
			typed := c.typed
			if typed == "" {
				typed = "Acme"
			}
			before := len(w.members)
			if _, _, err := o.Create(ctx, who, typed); !errors.Is(err, c.want) {
				t.Errorf("answered %v, want %v", err, c.want)
			}
			if len(w.members) != before {
				t.Errorf("made %+v", w.members)
			}
		})
	}
}

// A person has at most ten of their own, their first among them; a deleted one
// is none.
func TestOwnOrganizationsAreCounted(t *testing.T) {
	ctx := context.Background()
	w, o := ownTown(t)
	var made []int64
	for range entity.MaxOwn - 1 {
		account, _, err := o.Create(ctx, ada, "Acme")
		if err != nil {
			t.Fatal(err)
		}
		made = append(made, w.members[account].OrganizationID)
	}
	if _, _, err := o.Create(ctx, ada, "Acme"); !errors.Is(err, ErrTooManyOwn) || err.Error() != "you have 10 organizations of your own, the most one user may have: delete one to create another" {
		t.Errorf("the eleventh: %v", err)
	}
	w.deleted = made[:1]
	if _, _, err := o.Create(ctx, ada, "Acme"); err != nil {
		t.Errorf("after one is deleted: %v", err)
	}
}

func TestEveryStepOfAnotherOrganizationCanFail(t *testing.T) {
	ctx := context.Background()
	w, o := ownTown(t)
	w.failing(t, func() error { _, _, err := o.Create(ctx, ada, "Acme"); return err },
		"GetPersonalID", "HoldWrites", "HoldOrganization", "CountAccounts", "ListOwn", "CreateMember", "CreateOrganization", "TellNew")
	// Read once more while the others are held back.
	w.skip = map[string]int{"GetPersonalID": 1}
	w.failing(t, func() error { _, _, err := o.Create(ctx, ada, "Acme"); return err }, "GetPersonalID")
}

// lateOwn finds no organization of a person's own the first time, as when
// another request makes it right then.
type lateOwn struct {
	repository.Repository
	asked *int
}

func (l lateOwn) GetPersonalID(ctx context.Context, userID int64) (int64, error) {
	if *l.asked++; *l.asked == 1 {
		return 0, repository.ErrNotFound
	}
	return l.Repository.GetPersonalID(ctx, userID)
}

// Making their Personal one anew counts theirs too, after holding writes.
func TestEveryStepOfAPersonalOneAnewCanFail(t *testing.T) {
	ctx := context.Background()
	w, o := ownTown(t)
	delete(w.members, ada)
	w.failing(t, func() error { _, _, err := o.Create(ctx, ada, ""); return err }, "HoldWrites", "ListOwn")
}

// Whoever asked for a name gets an organization of that name, though their own
// was made meanwhile.
func TestAnotherRequestMadeTheirOwn(t *testing.T) {
	w, o := ownTown(t)
	o.(*organizations).Repository = lateOwn{w.memory, new(int)}
	account, org, err := o.Create(context.Background(), ada, "Acme")
	if err != nil || account == ada || org.Name != "Acme" {
		t.Errorf("%d, %+v, %v", account, org, err)
	}
}

func TestWhoMayCreate(t *testing.T) {
	ctx := context.Background()
	w, o := ownTown(t)
	for who, want := range map[int64]bool{ada: true, addon.RootAccountID: false, eve: false} {
		if who == eve {
			// A guest, who has none of their own: theirs they can make.
			w.guests[eve], want = model.Guest{ID: eve}, true
		}
		if can, _, err := o.CanCreate(ctx, who); err != nil || can != want {
			t.Errorf("%d: %v, %v", who, can, err)
		}
	}
	o.(*organizations).Inviting = false
	if can, _, err := o.CanCreate(ctx, ada); err != nil || can {
		t.Errorf("with inviting off: %v, %v", can, err)
	}
	if can, _, err := o.CanCreate(ctx, eve); err != nil || !can {
		t.Errorf("a guest with inviting off: %v, %v", can, err)
	}
	o.(*organizations).Inviting = true
	w.failing(t, func() error { _, _, err := o.CanCreate(ctx, ada); return err }, "HasNone", "ListOwn", "IsUnsubscribed")
}

func (m *memory) CountElsewhere(_ context.Context, userID, organizationID int64) (n int64, err error) {
	for _, row := range m.members {
		if row.UserID == userID && row.OrganizationID != organizationID && !slices.Contains(m.deleted, row.OrganizationID) {
			n++
		}
	}
	return n, m.call("CountElsewhere")
}

// another is ada with one more organization, the account she has there and its
// id.
func another(t *testing.T) (w *town, o Organizations, account, id int64) {
	t.Helper()
	w, o = ownTown(t)
	account, _, err := o.Create(context.Background(), ada, "Acme")
	if err != nil {
		t.Fatal(err)
	}
	return w, o, account, w.members[account].OrganizationID
}

func TestAnotherOrganizationIsDeleted(t *testing.T) {
	ctx := context.Background()
	w, o, account, id := another(t)
	d := NewDeletions(DeletionsParams{
		Repository: w.memory, Organizations: o,
		Count:         func(context.Context, addon.Count) {},
		ClosedChanged: func(context.Context) error { return nil },
	})
	by := entity.Acting{PersonID: ada, AccountID: account}
	// From that organization alone.
	for who, from := range map[string]entity.Acting{"another account of theirs": {PersonID: ada, AccountID: bobThere}, "somebody else's": {PersonID: bob, AccountID: account}} {
		if can, err := d.Deletable(ctx, from); err != nil || can {
			t.Errorf("%s: deletable %v, %v", who, can, err)
		}
	}
	if err := d.Delete(ctx, entity.Acting{PersonID: bob, AccountID: account}, "Acme"); !errors.Is(err, ErrNotFounder) {
		t.Errorf("by somebody else: %v", err)
	}
	if can, err := d.Deletable(ctx, by); err != nil || !can {
		t.Fatalf("deletable %v, %v", can, err)
	}
	if err := d.Delete(ctx, by, "Acme"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(w.deleted, []int64{id}) || !slices.Equal(w.closed, []int64{account}) || !slices.Contains(w.calls, "TellDeleted") {
		t.Errorf("deleted %v, closed %v, calls %v", w.deleted, w.closed, w.calls)
	}
	w.failing(t, func() error { _, err := d.Deletable(ctx, by); return err }, "GetMember")
}

// Their account's deletion takes every organization they founded, and is
// refused while somebody else is in any of them.
func TestTheDeletionOfAnAccountTakesEveryOrganization(t *testing.T) {
	ctx := context.Background()
	w, o, account, id := another(t)
	gone, _, err := o.Create(ctx, ada, "Gone")
	if err != nil {
		t.Fatal(err)
	}
	w.deleted = []int64{w.members[gone].OrganizationID}
	// Out of the first one.
	delete(w.members, bobThere)
	delete(w.members, cyThere)
	w.members[900] = model.Member{ID: 900, OrganizationID: id, UserID: bob, Role: model.RoleMember}
	if err := BeforeDelete(ctx, w.memory, ada, "ada@example.com"); !errors.Is(err, ErrOthersIn) {
		t.Fatalf("with somebody in another of theirs: %v", err)
	}
	// Somebody whose own account is gone is nobody.
	w.accounts = slices.DeleteFunc(w.accounts, func(a int64) bool { return a == bob })
	w.invitations[5] = model.Invitation{ID: 5, OrganizationID: id, Email: "cy@example.com"}
	if err := BeforeDelete(ctx, w.memory, ada, "ada@example.com"); err != nil {
		t.Fatal(err)
	}
	if len(w.invitations) != 0 {
		t.Errorf("invitations stay: %+v", w.invitations)
	}
	w.closed = nil
	for range 2 { // the second finds nothing left to do
		if err := DeleteAccount(ctx, w.memory, ada); err != nil {
			t.Fatal(err)
		}
	}
	// What is emptied later stays, with her membership, and nothing else does.
	if _, there := w.members[ada]; there {
		t.Errorf("her own is left")
	}
	if _, there := w.members[900]; there || w.members[account].UserID != ada || w.members[gone].UserID != ada {
		t.Errorf("members %+v", w.members)
	}
	if len(w.deleted) != 2 || !slices.Contains(w.deleted, id) || !slices.Equal(w.closed, []int64{account}) {
		t.Errorf("deleted %v, closed %v", w.deleted, w.closed)
	}
	if _, frozen := w.frozen[account]; frozen {
		t.Errorf("her account there is kept as somebody removed: %+v", w.frozen)
	}
}

func TestEveryStepOfAnAccountsDeletionCanFail(t *testing.T) {
	ctx := context.Background()
	for _, step := range []string{"ListOwn", "DeleteOthers", "DeleteInvitationsOf", "SaveDeleted", "TellDeleted", "TellClosed"} {
		w, _, _, _ := another(t)
		delete(w.members, bobThere)
		delete(w.members, cyThere)
		// In the server's transaction, which takes back what was done.
		w.fail = map[string]error{step: errDown}
		if err := DeleteAccount(ctx, w.memory, ada); !errors.Is(err, errDown) {
			t.Errorf("%s: %v", step, err)
		}
	}
	w, _, _, _ := another(t)
	delete(w.members, bobThere)
	delete(w.members, cyThere)
	w.failing(t, func() error { return BeforeDelete(ctx, w.memory, ada, "ada@example.com") },
		"GetPersonalID", "HoldOrganization", "ListOwn", "ListMembers", "DeleteInvitationsOf")
	// Also the second time, for the other organization.
	w.skip = map[string]int{"HoldOrganization": 1}
	w.failing(t, func() error { return BeforeDelete(ctx, w.memory, ada, "ada@example.com") }, "HoldOrganization")
	w.fail, w.skip = map[string]error{"DeleteInvitationsOf": errDown}, map[string]int{"DeleteInvitationsOf": 1}
	if err := DeleteAccount(ctx, w.memory, ada); !errors.Is(err, errDown) {
		t.Errorf("the other organization's invitations: %v", err)
	}
}

// Who has an organization of their own without a subscription makes no other,
// and is told which: not one that was deleted, and not above the limit.
func TestOneWithoutASubscription(t *testing.T) {
	ctx := context.Background()
	w, o := ownTown(t)
	w.unsubscribed = map[int64]bool{ada: true}
	own := w.members[ada].OrganizationID
	row := w.organizations[own]
	row.Name = "Personal"
	w.organizations[own] = row
	refused := func(what string, name string) {
		t.Helper()
		before := len(w.members)
		var without Unsubscribed
		if _, _, err := o.Create(ctx, ada, name); !errors.As(err, &without) || without.AccountID != ada || without.Name != "Personal" || len(w.members) != before {
			t.Errorf("%s: %v", what, err)
		}
		if want := `your organization "Personal" has no subscription: subscribe for it, or delete it, before you create another`; without.Error() != want {
			t.Errorf("%s: %q", what, without.Error())
		}
	}
	refused("another", "Acme")
	if can, one, err := o.CanCreate(ctx, ada); err != nil || can || one != (entity.Workplace{AccountID: ada, Name: "Personal"}) {
		t.Errorf("may: %v, %+v, %v", can, one, err)
	}
	w.failing(t, func() error { _, _, err := o.CanCreate(ctx, ada); return err }, "GetOrganization")

	w.unsubscribed = nil
	account, _, err := o.Create(ctx, ada, "Acme")
	if err != nil {
		t.Fatal(err)
	}
	// A deleted one has no say.
	w.unsubscribed = map[int64]bool{account: true}
	w.deleted = append(w.deleted, w.members[account].OrganizationID)
	if can, one, err := o.CanCreate(ctx, ada); err != nil || !can || one != (entity.Workplace{}) {
		t.Errorf("deleted: %v, %+v, %v", can, one, err)
	}
	w.deleted = nil
	// Without their Personal one, they have others all the same.
	w.unsubscribed = map[int64]bool{account: true}
	delete(w.members, ada)
	var without Unsubscribed
	if _, _, err := o.Create(ctx, ada, ""); !errors.As(err, &without) || without.AccountID != account {
		t.Errorf("their Personal one anew: %v", err)
	}
	if _, there := w.members[ada]; there {
		t.Error("it was made")
	}
}

// Who has as many as one may is told no, and none of theirs is named: a
// subscription would not help.
func TestWhoHasTenMayNotCreate(t *testing.T) {
	ctx := context.Background()
	w, o := ownTown(t)
	for i := 1; i < entity.MaxOwn; i++ {
		if _, _, err := o.Create(ctx, ada, "Acme"); err != nil {
			t.Fatal(err)
		}
	}
	w.unsubscribed = map[int64]bool{ada: true}
	if can, one, err := o.CanCreate(ctx, ada); err != nil || can || one != (entity.Workplace{}) {
		t.Errorf("may: %v, %+v, %v", can, one, err)
	}
}
