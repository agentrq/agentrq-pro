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
			if got, err := s.GetRole(ctx, organization, user); got != want || (want == 0) != errors.Is(err, ErrNotFound) || want != 0 && err != nil {
				t.Errorf("%d in %d is %d, %v", user, organization, got, err)
			}
		}
		role(70, 8, model.RoleMember)
		role(80, 7, 0)
		s.must(s.SaveRole(ctx, 70, 8, model.RoleAdmin))
		role(70, 8, model.RoleAdmin)
		role(70, 7, model.RoleAdmin)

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
			n, err := s.CountPeople(ctx, organization)
			if again, err2 := CountPeople(s.db, organization); n != want || again != want || err != nil || err2 != nil {
				t.Errorf("%d people in %d, %d, %v, %v, want %d", n, organization, again, err, err2, want)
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
		is, err = s.ListInvitationsTo(ctx, "cy@example.com")
		listed(is, err, 1, 3)
		if emails, err := s.ListInvitedEmails(ctx); !slices.Equal(emails, []string{"cy@example.com", "di@example.com"}) || err != nil {
			t.Errorf("%v, %v", emails, err)
		}
		// One past its end counts nowhere, and makes way for a new one.
		past := invitationRow(5, 80, "old@example.com")
		past.ExpiresAt = time.Now().UTC().Add(-time.Second)
		s.must(s.db.Create(&past).Error)
		people(80, 2)
		is, err = s.ListInvitations(ctx, 80)
		listed(is, err, 3)
		is, err = s.ListInvitationsTo(ctx, "old@example.com")
		listed(is, err)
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

func TestMembersNotRead(t *testing.T) {
	s := newSQLite(t)
	s.fail("query", 1)
	s.fail("row", 1)
	s.fail("update", 1)
	for name, read := range map[string]func() error{
		"the role":    func() error { _, err := s.GetRole(ctx, 70, 7); return err },
		"how many":    func() error { _, err := s.CountPeople(ctx, 70); return err },
		"held or not": func() error { _, err := s.HoldOrganization(ctx, 70); return err },
	} {
		if err := read(); !errors.Is(err, errDown) {
			t.Errorf("%s: %v", name, err)
		}
	}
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
						DB:    func(context.Context) *gorm.DB { return on.db },
						Seats: func(_ *gorm.DB, account int64) (int64, error) { return seats * account / 7, nil },
					})
					outcomes[i] = r.Transaction(ctx, func(tx Repository) error {
						if there, err := tx.HoldOrganization(ctx, 70); err != nil || !there {
							return fmt.Errorf("held: %v, %w", there, err)
						}
						if _, err := tx.CreateInvitation(ctx, invitationRow(round*10+int64(i)+1, 70, fmt.Sprint(round, i, "@example.com"))); err != nil {
							return err
						}
						time.Sleep(20 * time.Millisecond) // the others are at it too, unless they wait
						seats, err := tx.CountSeats(ctx, 7)
						if err != nil {
							return err
						}
						if n, err := tx.CountPeople(ctx, 70); err != nil || n > seats {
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
