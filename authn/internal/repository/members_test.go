// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/authn/internal/model"
	"github.com/agentrq/agentrq-pro/internal/limit"
)

func invitationRow(id, organization int64, email string) model.Invitation {
	return model.Invitation{ID: id, CreatedAt: at, ExpiresAt: time.Now().UTC().Add(time.Hour), InvitedBy: 7, OrganizationID: organization, Email: email, Role: model.RoleMember}
}

func TestMembers(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		s.must(s.CreateOrganizations(ctx, []model.Organization{organizationRow(70), organizationRow(80)}))
		s.must(s.CreateMembers(ctx, []model.Member{memberRow(7, 70, 7, model.RoleAdmin), memberRow(8, 80, 8, model.RoleAdmin), memberRow(3, 70, 8, model.RoleMember)}))
		role := func(organization, user int64, want model.Role) {
			t.Helper()
			got, err := s.GetMember(ctx, organization, user)
			if got.Role != want || (want == 0) != errors.Is(err, ErrNotFound) || want != 0 && (err != nil || got.OrganizationID != organization || got.UserID != user) {
				t.Errorf("%d in %d is %+v, %v", user, organization, got, err)
			}
		}
		role(70, 8, model.RoleMember)
		role(80, 7, 0)
		s.must(s.SaveRole(ctx, 70, 8, model.RoleAdmin))
		role(70, 8, model.RoleAdmin)
		role(70, 7, model.RoleAdmin)

		// A new name is that organization's alone.
		s.must(s.SaveName(ctx, 70, "Engine Works"))
		for id, want := range map[int64]string{70: "Engine Works", 80: organizationRow(80).Name} {
			if got, err := s.GetOrganization(ctx, id); err != nil || got.Name != want {
				t.Errorf("%d is called %q, %v", id, got.Name, err)
			}
		}
		s.must(s.SaveName(ctx, 70, organizationRow(70).Name))

		for _, i := range []struct {
			row  model.Invitation
			made bool
		}{
			{invitationRow(1, 70, "cy@example.com"), true},
			{invitationRow(2, 70, "cy@example.com"), false}, // in no organization twice
			{invitationRow(3, 80, "cy@example.com"), true},
			{invitationRow(4, 70, "di@example.com"), true},
		} {
			if made, err := s.CreateInvitation(ctx, i.row); made != i.made || err != nil {
				t.Errorf("invitation %d: %v, %v", i.row.ID, made, err)
			}
		}
		people := func(organization, want int64) {
			t.Helper()
			if n, err := s.CountPeople(ctx, organization); n != want || err != nil {
				t.Errorf("%d people in %d, %v, want %d", n, organization, err, want)
			}
		}
		people(70, 4)
		people(80, 2)
		people(90, 0)
		listed := func(is []model.Invitation, err error, want ...int64) {
			t.Helper()
			var ids []int64
			for _, i := range is {
				ids = append(ids, i.ID)
			}
			if !slices.Equal(ids, want) || err != nil {
				t.Errorf("invitations %v, %v, want %v", ids, err, want)
			}
		}
		is, err := s.ListInvitations(ctx, 70)
		listed(is, err, 1, 4)
		if len(is) == 2 && (is[0].Email != "cy@example.com" || is[0].Role != model.RoleMember || !is[0].CreatedAt.Equal(at)) {
			t.Errorf("read %+v", is[0])
		}
		offered := func(email string, want ...string) {
			t.Helper()
			var got []string
			offers, err := s.ListOffersTo(ctx, email)
			for _, o := range offers {
				got = append(got, fmt.Sprint(o.Invitation.ID, " ", o.Invitation.OrganizationID, " ", o.AccountID, " ", o.Name, " ", o.Invitation.Email, " ", o.Invitation.Role, " ", o.Invitation.InvitedBy, " ", o.Invitation.AskedAt != nil))
			}
			if !slices.Equal(got, want) || err != nil {
				t.Errorf("offers to %s %q, %v, want %q", email, got, err, want)
			}
		}
		offered("cy@example.com", "1 70 7 Personal cy@example.com 2 7 false", "3 80 8 Personal cy@example.com 2 7 false")
		if emails, err := s.ListInvitedEmails(ctx); !slices.Equal(emails, []string{"cy@example.com", "di@example.com"}) || err != nil {
			t.Errorf("%v, %v", emails, err)
		}
		// One made without room keeps nothing, unless another keeps it.
		for id, email := range map[int64]string{21: "none@example.com", 22: "di@example.com"} {
			row := invitationRow(id, 80, email)
			row.Unreserved = true
			if made, err := s.CreateInvitation(ctx, row); !made || err != nil {
				t.Errorf("unreserved: %v, %v", made, err)
			}
		}
		if emails, err := s.ListInvitedEmails(ctx); !slices.Equal(emails, []string{"cy@example.com", "di@example.com"}) || err != nil {
			t.Errorf("kept for %v, %v", emails, err)
		}
		s.must(s.db.Where("unreserved = ?", true).Delete(&model.Invitation{}).Error)
		// One past its end counts nowhere, and makes way for a new one.
		past := invitationRow(5, 80, "old@example.com")
		past.ExpiresAt = time.Now().UTC().Add(-time.Second)
		s.must(s.db.Create(&past).Error)
		people(80, 2)
		is, err = s.ListInvitations(ctx, 80)
		listed(is, err, 3)
		offered("old@example.com")
		if emails, err := s.ListInvitedEmails(ctx); len(emails) != 2 || err != nil {
			t.Errorf("%v, %v", emails, err)
		}
		s.must(s.DeleteExpired(ctx, 70))
		if made, err := s.CreateInvitation(ctx, invitationRow(6, 80, "old@example.com")); made || err != nil {
			t.Errorf("another organization's sweep: %v, %v", made, err)
		}
		s.must(s.DeleteExpired(ctx, 80))
		if made, err := s.CreateInvitation(ctx, invitationRow(6, 80, "old@example.com")); !made || err != nil {
			t.Errorf("%v, %v", made, err)
		}
		// Who made them: 7, then 9, who then has none to 80.
		s.must(s.SaveInviter(ctx, 8, 1))
		s.must(s.SaveInviter(ctx, 7, 9))
		s.must(s.DeleteInvitationsBy(ctx, 80, 7))
		people(80, 3)
		s.must(s.DeleteInvitationsBy(ctx, 80, 9))
		people(80, 1)
		people(70, 4)
		if made, err := s.CreateInvitation(ctx, invitationRow(3, 80, "cy@example.com")); !made || err != nil {
			t.Errorf("%v, %v", made, err)
		}
		s.must(s.DeleteInvitationsFrom(ctx, 7))
		people(80, 1)
		people(70, 4)
		// Another organization's is not there to be taken back.
		for _, d := range []struct {
			organization, id int64
			there            bool
		}{{80, 1, false}, {70, 1, true}, {70, 1, false}} {
			if there, err := s.DeleteInvitation(ctx, d.organization, d.id); there != d.there || err != nil {
				t.Errorf("%+v: %v, %v", d, there, err)
			}
		}
		// Nor is one used by who says yes after its end.
		for _, ends := range []time.Duration{-time.Second, time.Hour} {
			i := invitationRow(9, 80, "late@example.com")
			i.ExpiresAt = time.Now().UTC().Add(ends)
			if _, err := s.CreateInvitation(ctx, i); err != nil {
				t.Fatal(err)
			}
			for organization, want := range map[int64]bool{70: false, 80: ends > 0} {
				if used, err := s.UseInvitation(ctx, organization, 9); used != want || err != nil {
					t.Errorf("ends in %v, of %d: %v, %v", ends, organization, used, err)
				}
			}
			_, err := s.DeleteInvitation(ctx, 80, 9)
			s.must(err)
		}
		s.must(s.DeleteInvitationsTo(ctx, "cy@example.com"))
		people(80, 1)
		people(70, 3)
		s.must(s.DeleteInvitationsOf(ctx, 70))
		people(70, 2)
		s.must(s.DeleteMember(ctx, 70, 8))
		role(70, 8, 0)
		role(80, 8, model.RoleAdmin)
		people(70, 1)
	})
}

func TestOffers(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		s.must(s.CreateOrganizations(ctx, []model.Organization{organizationRow(70), organizationRow(80)}))
		s.must(s.CreateMembers(ctx, []model.Member{memberRow(7, 70, 7, model.RoleAdmin), memberRow(8, 80, 8, model.RoleAdmin), memberRow(3, 70, 8, model.RoleAdmin)}))
		first, other := invitationRow(1, 70, "cy@example.com"), invitationRow(2, 80, "di@example.com")
		first.TokenHash, other.TokenHash = "one", "two"
		for _, i := range []model.Invitation{first, other} {
			if made, err := s.CreateInvitation(ctx, i); !made || err != nil {
				t.Fatal(made, err)
			}
		}
		by := func(hash string, want int64) {
			t.Helper()
			o, err := s.GetOffer(ctx, hash)
			if o.Invitation.ID != want || (want == 0) != errors.Is(err, ErrNotFound) || want == 1 && (o.AccountID != 7 || o.Name != "Personal" || o.Invitation.Email != "cy@example.com") {
				t.Errorf("by %q: %+v, %v, want %d", hash, o, err, want)
			}
		}
		by("one", 1)
		by("two", 2)
		by("three", 0)
		end := time.Now().UTC().Add(time.Hour).Truncate(time.Second)
		save := func(id int64, end time.Time, want bool) {
			t.Helper()
			if there, err := s.SaveSent(ctx, model.Invitation{ID: id, TokenHash: "three", ExpiresAt: end, Unreserved: true}); there != want || err != nil {
				t.Errorf("another link for %d: %v, %v", id, there, err)
			}
		}
		save(1, end, true)
		save(9, end, false)
		if is, err := s.ListInvitations(ctx, 70); err != nil || len(is) != 1 || !is[0].Unreserved || is[0].Email != "cy@example.com" {
			t.Errorf("sent again: %+v, %v", is, err)
		}
		open := func(id int64, want bool) {
			t.Helper()
			if is, err := s.HasInvitation(ctx, id); is != want || err != nil {
				t.Errorf("open %d: %v, %v", id, is, err)
			}
		}
		open(1, true)
		open(9, false)
		by("one", 0)
		by("three", 1)
		by("two", 2)
		s.must(s.SaveAsked(ctx, "cy@example.com", at))
		for email, asked := range map[string]bool{"cy@example.com": true, "di@example.com": false} {
			if o, err := s.ListOffersTo(ctx, email); err != nil || len(o) != 1 || (o[0].Invitation.AskedAt != nil) != asked || asked && !o[0].Invitation.ExpiresAt.Equal(end) {
				t.Errorf("%s: %+v, %v", email, o, err)
			}
		}
		save(1, time.Now().UTC().Add(-time.Second), true)
		by("three", 0)
		open(1, false)

		// A day's sends begin with the first, and each organization has its own.
		for _, c := range []struct {
			organization int64
			after        time.Duration
			want         int64
		}{{70, 0, 1}, {70, time.Hour, 2}, {80, time.Hour, 1}, {70, 24*time.Hour - time.Second, 3}, {70, 24 * time.Hour, 1}, {70, 25 * time.Hour, 2}, {90, 0, 0}} {
			if n, err := s.CountSend(ctx, c.organization, at.Add(c.after)); n != c.want || err != nil {
				t.Errorf("%+v: %d, %v", c, n, err)
			}
		}
	})
}

// The emails to an address count for a day from the first, however many send
// at once.
func TestCountEmail(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		for _, c := range []struct {
			hash  string
			after time.Duration
			want  int64
		}{{"a", 0, 1}, {"a", time.Hour, 2}, {"b", time.Hour, 1}, {"a", 24*time.Hour - time.Second, 3}, {"a", 24 * time.Hour, 1}, {"b", 24 * time.Hour, 2}, {"c", 50 * time.Hour, 1}} {
			if n, err := s.CountEmail(ctx, c.hash, at.Add(c.after)); n != c.want || err != nil {
				t.Errorf("%+v: %d, %v", c, n, err)
			}
		}
		var kept int64
		s.must(s.db.Model(&model.InvitationEmails{}).Count(&kept).Error)
		if kept != 1 {
			t.Errorf("%d addresses are kept", kept)
		}
		s.must(s.DeleteEmails(ctx, "a"))
		for hash, want := range map[string]int64{"a": 1, "c": 2} {
			if n, err := s.CountEmail(ctx, hash, at.Add(50*time.Hour)); n != want || err != nil {
				t.Errorf("%s, once a's are gone: %d, %v", hash, n, err)
			}
		}
		var wg sync.WaitGroup
		counted := make([]int64, 6)
		for i := range counted {
			on := s.again()
			wg.Go(func() { counted[i], _ = on.CountEmail(ctx, "d", at.Add(50*time.Hour)) })
		}
		wg.Wait()
		slices.Sort(counted)
		if !slices.Equal(counted, []int64{1, 2, 3, 4, 5, 6}) {
			t.Errorf("six at once: %v", counted)
		}
	})
	s := newSQLite(t)
	s.fail("delete", 1)
	if n, err := s.CountEmail(ctx, "a", at); n != 0 || !errors.Is(err, errDown) {
		t.Errorf("not counted: %d, %v", n, err)
	}
}

func TestMembersNotRead(t *testing.T) {
	s := newSQLite(t)
	s.fail("query", 1)
	s.fail("row", 1)
	s.fail("update", 1)
	for name, read := range map[string]func() error{
		"a member":    func() error { _, err := s.GetMember(ctx, 70, 7); return err },
		"how many":    func() error { _, err := s.CountPeople(ctx, 70); return err },
		"held or not": func() error { _, err := s.HoldOrganization(ctx, 70); return err },
		"by a link":   func() error { _, err := s.GetOffer(ctx, "one"); return err },
		"a send":      func() error { _, err := s.CountSend(ctx, 70, at); return err },
	} {
		if err := read(); !errors.Is(err, errDown) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for op, nth := range map[string]int{"update": 2, "query": 1} {
		s := newSQLite(t)
		s.fail(op, nth)
		if n, err := s.CountSend(ctx, 70, at); n != 0 || !errors.Is(err, errDown) {
			t.Errorf("a send, %s %d: %d, %v", op, nth, n, err)
		}
	}
}

func TestCountPlaces(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		s.must(s.CreateOrganization(ctx, organizationRow(70)))
		s.must(s.CreateMembers(ctx, []model.Member{memberRow(7, 70, 7, model.RoleAdmin), memberRow(1, 70, 8, model.RoleMember), memberRow(9, 71, 9, model.RoleAdmin)}))
		if _, err := s.CreateInvitation(ctx, invitationRow(1, 70, "e@example.com")); err != nil {
			t.Fatal(err)
		}
		late := invitationRow(2, 70, "f@example.com")
		late.ExpiresAt = time.Now().UTC().Add(-time.Hour)
		if _, err := s.CreateInvitation(ctx, late); err != nil {
			t.Fatal(err)
		}
		if in, invited, err := s.CountPlaces(ctx, 70); in != 2 || invited != 1 || err != nil {
			t.Errorf("%d and %d, %v", in, invited, err)
		}
	})
}

// Who waits for an organization that somebody else keeps is told after HoldWait,
// and so is who waits for another row once they have it. Nothing they did stays.
func TestHoldingEnds(t *testing.T) {
	before := HoldWait
	t.Cleanup(func() { HoldWait = before })
	HoldWait = 200 * time.Millisecond
	onEach(t, func(t *testing.T, s *store) {
		if s.db.Name() != "postgres" {
			t.Skip("SQLite has its own time for it")
		}
		s.must(s.CreateOrganization(ctx, organizationRow(70)))
		s.must(s.CreateOrganization(ctx, organizationRow(80)))
		s.must(s.CreateMembers(ctx, []model.Member{memberRow(8, 80, 8, model.RoleAdmin)}))
		other := s.again()
		for name, theirs := range map[string]string{
			"the organization": "UPDATE addon_authn_organizations SET plan = plan WHERE id = 70",
			"a row after it":   "UPDATE addon_authn_members SET role = role WHERE id = 8",
		} {
			tx := other.db.Begin()
			s.must(tx.Exec(theirs).Error)
			began := time.Now()
			err := s.Transaction(ctx, func(r Repository) error {
				if _, err := r.HoldOrganization(ctx, 70); err != nil {
					return err
				}
				if err := r.SaveName(ctx, 70, "Mine"); err != nil {
					return err
				}
				return r.SaveRole(ctx, 80, 8, model.RoleMember)
			})
			if took := time.Since(began); !errors.Is(err, ErrBusy) || !LockedOut(err) || took > 3*time.Second {
				t.Errorf("%s: %v after %v", name, err, took)
			}
			s.must(tx.Rollback().Error)
			var name70 string
			s.must(s.db.Raw("SELECT name FROM addon_authn_organizations WHERE id = 70").Scan(&name70).Error)
			if name70 == "Mine" {
				t.Errorf("%s: half of it stays", name)
			}
		}
	})
}

// Two instances each fill a place in an organization that has one left: one
// of them does.
func TestTheLastSeat(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		s.must(s.CreateOrganization(ctx, organizationRow(70)))
		s.must(s.CreateMembers(ctx, []model.Member{memberRow(7, 70, 7, model.RoleAdmin)}))
		full := errors.New("full")
		for round := range int64(5) {
			seats := round + 2
			var wg sync.WaitGroup
			outcomes := make([]error, 4)
			for i := range outcomes {
				on := s.again()
				wg.Go(func() {
					r := New(Params{
						DB: func(context.Context) *gorm.DB { return on.db },
						Plan: func(_ *gorm.DB, account int64) (limit.Plan, error) {
							return limit.Plan{Seats: seats * account / 7}, nil
						},
					})
					outcomes[i] = r.Transaction(ctx, func(tx Repository) error {
						if there, err := tx.HoldOrganization(ctx, 70); err != nil || !there {
							return fmt.Errorf("held: %v, %w", there, err)
						}
						if _, err := tx.CreateInvitation(ctx, invitationRow(round*10+int64(i)+1, 70, fmt.Sprint(round, i, "@example.com"))); err != nil {
							return err
						}
						time.Sleep(20 * time.Millisecond) // the others are at it too, unless they wait
						plan, err := tx.PlanOf(ctx, 7)
						if err != nil {
							return err
						}
						if n, err := tx.CountPeople(ctx, 70); err != nil || n > plan.Seats {
							return errors.Join(err, full)
						}
						return nil
					})
				})
			}
			wg.Wait()
			made := 0
			for _, err := range outcomes {
				if err == nil {
					made++
				} else if !errors.Is(err, full) || err.Error() != "full" {
					t.Errorf("round %d: %v", round, err)
				}
			}
			if n, err := s.CountPeople(ctx, 70); made != 1 || n != seats || err != nil {
				t.Errorf("round %d: %d made, %d people, %v, want %d", round, made, n, err, seats)
			}
		}
		if there, err := s.HoldOrganization(ctx, 71); there || err != nil {
			t.Errorf("holds one that is not there: %v, %v", there, err)
		}
	})
}
