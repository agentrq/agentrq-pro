// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/authn/internal/model"
	"github.com/agentrq/agentrq-pro/authn/internal/repository"
	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq/backend/addon"
)

// What memory keeps of invitations, and of roles.

func (m *memory) HoldOrganization(_ context.Context, id int64) (bool, error) {
	_, there := m.organizations[id]
	if m.held != nil {
		m.held()
	}
	return there, m.call("HoldOrganization")
}

func (m *memory) GetRole(_ context.Context, organizationID, userID int64) (model.Role, error) {
	if err := m.call("GetRole"); err != nil {
		return 0, err
	}
	for _, member := range m.members {
		if member.OrganizationID == organizationID && member.UserID == userID {
			return member.Role, nil
		}
	}
	return 0, repository.ErrNotFound
}

func (m *memory) CountPeople(_ context.Context, organizationID int64) (int64, error) {
	in, invited := m.places(organizationID)
	return in + invited, m.call("CountPeople")
}

func (m *memory) CountPlaces(_ context.Context, organizationID int64) (in, invited int64, err error) {
	in, invited = m.places(organizationID)
	return in, invited, m.call("CountPlaces")
}

func (m *memory) places(organizationID int64) (in, invited int64) {
	for _, member := range m.members {
		if member.OrganizationID == organizationID {
			in++
		}
	}
	for _, i := range m.invitations {
		if i.OrganizationID == organizationID {
			invited++
		}
	}
	return in, invited
}

func (m *memory) PlanOf(context.Context, int64) (limit.Plan, error) {
	return m.plan, m.call("PlanOf")
}

func (m *memory) SaveName(_ context.Context, organizationID int64, name string) error {
	if err := m.call("SaveName"); err != nil {
		return err
	}
	o := m.organizations[organizationID]
	o.Name = name
	m.organizations[organizationID] = o
	return nil
}

func (m *memory) SaveRole(_ context.Context, organizationID, userID int64, role model.Role) error {
	if err := m.call("SaveRole"); err != nil {
		return err
	}
	for id, member := range m.members {
		if member.OrganizationID == organizationID && member.UserID == userID {
			member.Role = role
			m.members[id] = member
		}
	}
	return nil
}

func (m *memory) DeleteMember(_ context.Context, organizationID, userID int64) error {
	if err := m.call("DeleteMember"); err != nil {
		return err
	}
	maps.DeleteFunc(m.members, func(_ int64, member model.Member) bool {
		return member.OrganizationID == organizationID && member.UserID == userID
	})
	return nil
}

func (m *memory) CreateInvitation(_ context.Context, i model.Invitation) (bool, error) {
	if err := m.call("CreateInvitation"); err != nil {
		return false, err
	}
	for _, other := range m.invitations {
		if other.OrganizationID == i.OrganizationID && other.Email == i.Email {
			return false, nil
		}
	}
	m.invitations[i.ID] = i
	return true, nil
}

// invited are the invitations is keeps, by id.
func (m *memory) invited(is func(model.Invitation) bool) (found []model.Invitation) {
	for _, id := range slices.Sorted(maps.Keys(m.invitations)) {
		if is(m.invitations[id]) {
			found = append(found, m.invitations[id])
		}
	}
	return found
}

func (m *memory) ListInvitations(_ context.Context, organizationID int64) ([]model.Invitation, error) {
	return m.invited(func(i model.Invitation) bool { return i.OrganizationID == organizationID }), m.call("ListInvitations")
}

// offers are the open ones is keeps, whose organization there is.
func (m *memory) offers(is func(model.Invitation) bool) (found []model.Offer) {
	for _, i := range m.invited(is) {
		if o, there := m.organizations[i.OrganizationID]; there && i.ExpiresAt.After(time.Now()) {
			found = append(found, model.Offer{Invitation: i, AccountID: i.OrganizationID - 1000, Name: o.Name})
		}
	}
	return found
}

func (m *memory) ListOffersTo(_ context.Context, email string) ([]model.Offer, error) {
	return m.offers(func(i model.Invitation) bool { return i.Email == email }), m.call("ListOffersTo")
}

func (m *memory) GetOffer(_ context.Context, hash string) (model.Offer, error) {
	if err := m.call("GetOffer"); err != nil {
		return model.Offer{}, err
	}
	if o := m.offers(func(i model.Invitation) bool { return i.TokenHash == hash }); len(o) > 0 {
		return o[0], nil
	}
	return model.Offer{}, repository.ErrNotFound
}

func (m *memory) SaveSent(_ context.Context, sent model.Invitation) (bool, error) {
	if err := m.call("SaveSent"); err != nil {
		return false, err
	}
	i, there := m.invitations[sent.ID]
	if !there {
		return false, nil
	}
	i.TokenHash, i.ExpiresAt, i.Unreserved = sent.TokenHash, sent.ExpiresAt, sent.Unreserved
	m.invitations[sent.ID] = i
	return true, nil
}

func (m *memory) SaveAsked(_ context.Context, email string, when time.Time) error {
	if err := m.call("SaveAsked"); err != nil {
		return err
	}
	for id, i := range m.invitations {
		if i.Email == email {
			i.AskedAt = &when
			m.invitations[id] = i
		}
	}
	return nil
}

func (m *memory) DeleteEmails(_ context.Context, hash string) error {
	delete(m.emails, hash)
	return m.call("DeleteEmails")
}

func (m *memory) CountEmail(_ context.Context, hash string, _ time.Time) (int64, error) {
	m.emails[hash]++
	return m.emails[hash], m.call("CountEmail")
}

func (m *memory) CountSend(context.Context, int64, time.Time) (int64, error) {
	m.sends++
	return m.sends, m.call("CountSend")
}

func (m *memory) ListInvitedEmails(context.Context) (emails []string, err error) {
	for _, i := range m.invitations {
		if !i.Unreserved {
			emails = append(emails, i.Email)
		}
	}
	slices.Sort(emails)
	return slices.Compact(emails), m.call("ListInvitedEmails")
}

func (m *memory) deleteInvitations(step string, of func(model.Invitation) bool) (bool, error) {
	if err := m.call(step); err != nil {
		return false, err
	}
	before := len(m.invitations)
	maps.DeleteFunc(m.invitations, func(_ int64, i model.Invitation) bool { return of(i) })
	return len(m.invitations) < before, nil
}

func (m *memory) UseInvitation(ctx context.Context, organizationID, id int64) (bool, error) {
	if i, there := m.invitations[id]; there && !i.ExpiresAt.After(time.Now()) {
		return false, nil
	}
	return m.DeleteInvitation(ctx, organizationID, id)
}

func (m *memory) DeleteInvitation(_ context.Context, organizationID, id int64) (bool, error) {
	return m.deleteInvitations("DeleteInvitation", func(i model.Invitation) bool { return i.ID == id && i.OrganizationID == organizationID })
}

func (m *memory) DeleteInvitationsOf(_ context.Context, organizationID int64) error {
	_, err := m.deleteInvitations("DeleteInvitationsOf", func(i model.Invitation) bool { return i.OrganizationID == organizationID })
	return err
}

func (m *memory) DeleteInvitationsBy(_ context.Context, organizationID, userID int64) error {
	_, err := m.deleteInvitations("DeleteInvitationsBy", func(i model.Invitation) bool { return i.OrganizationID == organizationID && i.InvitedBy == userID })
	return err
}

func (m *memory) DeleteInvitationsFrom(_ context.Context, userID int64) error {
	_, err := m.deleteInvitations("DeleteInvitationsFrom", func(i model.Invitation) bool { return i.InvitedBy == userID })
	return err
}

func (m *memory) DeleteExpired(_ context.Context, organizationID int64) error {
	_, err := m.deleteInvitations("DeleteExpired", func(i model.Invitation) bool {
		return i.OrganizationID == organizationID && !i.ExpiresAt.After(time.Now())
	})
	return err
}

func (m *memory) SaveInviter(_ context.Context, oldID, newID int64) error {
	if err := m.call("SaveInviter"); err != nil {
		return err
	}
	for id, i := range m.invitations {
		if i.InvitedBy == oldID {
			i.InvitedBy = newID
			m.invitations[id] = i
		}
	}
	return nil
}

func (m *memory) DeleteInvitationsTo(_ context.Context, email string) error {
	_, err := m.deleteInvitations("DeleteInvitationsTo", func(i model.Invitation) bool { return i.Email == email })
	return err
}

// The people of these tests: Ada's account, on which Bob works as an admin and
// Cy as a member. Di has an account alone, and nobody else has one.
const ada, bob, cy, di = 7, 8, 9, 10

// town is a Members on those people, with what it counted.
type town struct {
	*memory
	Members
	params  MembersParams
	counted []string
	license addon.Seats
	broke   []int64
	// mailed are the emails sent, unless mail is what sending fails with.
	mailed []string
	mail   error
}

// organizationsOf is what knows w's organizations. Those in broke are
// closed.
func (w *town) organizationsOf() Organizations {
	next := int64(2000)
	return NewOrganizations(OrganizationsParams{
		Repository: w.memory, People: w, NextID: func() int64 { next++; return next },
		Count: func(_ context.Context, c addon.Count) {
			w.counted = append(w.counted, fmt.Sprint(c.Action, " ", c.UserID))
		},
		HasPlans: func() bool { return true }, Inviting: true,
		Closed: func(context.Context) ([]int64, error) { return w.broke, w.call("Closed") },
	})
}

func newTown() *town {
	w := &town{memory: newMemory(ada, bob, cy, di)}
	for _, id := range w.accounts {
		w.personal(id)
	}
	w.members[100] = model.Member{ID: 100, OrganizationID: 1000 + ada, UserID: bob, Role: model.RoleAdmin}
	w.members[101] = model.Member{ID: 101, OrganizationID: 1000 + ada, UserID: cy, Role: model.RoleMember}
	emails := map[string]int64{"ada@example.com": ada, "bob@example.com": bob, "cy@example.com": cy, "di@example.com": di}
	next := int64(500)
	w.params = MembersParams{
		Repository: w.memory, Inviting: true, Origin: "https://app",
		Mail: func(_ context.Context, to, subject, body string) error {
			w.mailed = append(w.mailed, to+"\n"+subject+"\n"+body)
			return w.mail
		},
		Organizations: w.organizationsOf(),
		People:        w,
		NextID:        func() int64 { next++; return next },
		Count: func(_ context.Context, c addon.Count) {
			w.counted = append(w.counted, fmt.Sprint(c.Action, " ", c.UserID))
		},
		Seats: func(context.Context) (addon.Seats, error) { return w.license, w.call("Seats") },
		ToPause: func(_ context.Context, account, person int64) (int64, error) {
			return account*100 + person, w.call("ToPause")
		},
		Paused: func(_ context.Context, account int64) (int64, error) { return account * 10, w.call("Paused") },
		UserByEmail: func(_ context.Context, email string) (addon.User, error) {
			if err := w.call("UserByEmail"); err != nil {
				return addon.User{}, err
			}
			if id, ok := emails[email]; ok {
				return addon.User{ID: id}, nil
			}
			return addon.User{}, addon.ErrNotFound
		},
	}
	w.params.Leavers = &Leavers{Repository: w.memory, People: w, Mail: w.params.Mail, Origin: "https://app", Grace: time.Minute, run: func(f func()) { f() }}
	w.Members = NewMembers(w.params)
	return w
}

func (w *town) People(_ context.Context, ids []int64) (map[int64]entity.Account, error) {
	out := map[int64]entity.Account{}
	for id, name := range map[int64]string{ada: "Ada", bob: "Bob", cy: "Cy", di: "Di", eve: "E", addon.RootAccountID: "Root"} {
		if slices.Contains(ids, id) {
			out[id] = entity.Account{ID: id, Name: name, Email: name + "@Example.com"}
		}
	}
	return out, w.call("People")
}

// role is what userID is on Ada's account, "" for nothing.
func (w *town) role(userID int64) string {
	for _, m := range w.memory.members {
		if m.OrganizationID == 1000+ada && m.UserID == userID {
			return map[model.Role]string{model.RoleAdmin: "admin", model.RoleMember: "member"}[m.Role]
		}
	}
	return ""
}

func on(personID int64) entity.Acting { return entity.Acting{PersonID: personID, AccountID: ada} }

var ctx = context.Background()

func TestInvite(t *testing.T) {
	log := logged(t)
	w := newTown()
	for _, by := range []int64{ada, bob} {
		email := fmt.Sprint("New", by, "@example.com")
		sent, err := w.Invite(ctx, on(by), " "+email, entity.RoleAdmin)
		inv := sent.Invitation
		if want := w.invitations[inv.ID]; err != nil || want.Email != strings.ToLower(email) || want.Role != model.RoleAdmin || want.OrganizationID != 1007 || want.CreatedAt.IsZero() || want.ExpiresAt.Sub(want.CreatedAt) != 7*24*time.Hour || want.InvitedBy != by || inv.Email != want.Email {
			t.Errorf("%+v, %v, stored %+v", inv, err, want)
		}
	}
	if _, err := w.Invite(ctx, on(ada), "di@example.com", entity.RoleMember); err != nil {
		t.Errorf("somebody with an account: %v", err)
	}
	if !slices.Equal(w.counted, []string{"organization_invitation_create 7", "organization_invitation_create 8", "organization_invitation_create 7"}) {
		t.Errorf("counted %v", w.counted)
	}
	if n := strings.Count(log.String(), `"action":"organization.invitation.create"`); n != 3 || strings.Contains(log.String(), "@") || !strings.Contains(log.String(), `"organization_id":"000000000GF"`) {
		t.Errorf("logged %s", log)
	}
	before := len(w.invitations)
	for name, c := range map[string]struct {
		by    int64
		email string
		role  entity.Role
		want  error
	}{
		"by a member":     {cy, "e@example.com", entity.RoleMember, ErrNotAdmin},
		"by an outsider":  {di, "e@example.com", entity.RoleMember, ErrNotAdmin},
		"no address":      {ada, "e", entity.RoleMember, ErrEmail},
		"no role":         {ada, "e@example.com", entity.RoleUnknown, ErrRole},
		"root":            {ada, "Root@agentrq.local", entity.RoleMember, ErrEmail},
		"a member":        {ada, "Cy@example.com", entity.RoleMember, ErrAlreadyIn},
		"the founder":     {bob, "ada@example.com", entity.RoleMember, ErrAlreadyIn},
		"an invited one":  {bob, "new7@example.com", entity.RoleMember, ErrAlreadyInvited},
		"no such account": {99, "e@example.com", entity.RoleMember, ErrNotAdmin},
	} {
		if _, err := w.Invite(ctx, on(c.by), c.email, c.role); !errors.Is(err, c.want) || len(w.invitations) != before {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	w.params.Inviting = false
	if _, err := NewMembers(w.params).Invite(ctx, on(ada), "e@example.com", entity.RoleMember); !errors.Is(err, ErrInvitingOff) {
		t.Errorf("off: %v", err)
	}
}

// Nothing is stored when any step fails, and the failure is not an answer.
func TestInviteFails(t *testing.T) {
	for _, step := range []string{"GetPersonalID", "GetRole", "GetRole 1", "GetRole 2", "UserByEmail", "Seats", "Transaction", "HoldOrganization", "DeleteExpired", "CreateInvitation", "PlanOf", "CountPeople", "ListInvitations"} {
		w := newTown()
		if step == "CountPeople" {
			w.plan.Seats = 9 // counted where a plan says how many
		}
		name, skip, _ := strings.Cut(step, " ")
		w.fail[name], w.skip[name] = errDown, len(skip)
		if skip == "2" {
			w.skip[name] = 2
		}
		if _, err := w.Invite(ctx, on(ada), "e@example.com", entity.RoleMember); !errors.Is(err, errDown) || len(w.invitations) != 0 || len(w.counted) != 0 {
			t.Errorf("%s: %v", step, err)
		}
	}
}

// Joined and invited people take the plan's seats together.
func TestSeats(t *testing.T) {
	w := newTown()
	w.plan.Seats = 4 // three are in
	if _, err := w.Invite(ctx, on(ada), "e@example.com", entity.RoleMember); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Invite(ctx, on(ada), "f@example.com", entity.RoleMember); !errors.Is(err, ErrNoSeat) || len(w.invitations) != 1 {
		t.Errorf("%v, %v", err, w.invitations)
	}
	// Where none says how many, so many are open at once, and one past its end
	// is not.
	w.plan.Seats = 0
	for i := range 19 {
		if _, err := w.Invite(ctx, on(ada), fmt.Sprint("f", i, "@example.com"), entity.RoleMember); err != nil {
			t.Errorf("no limit, %d: %v", i, err)
		}
	}
	if _, err := w.Invite(ctx, on(ada), "g@example.com", entity.RoleMember); !errors.Is(err, ErrTooManyOpen) || len(w.invitations) != 20 {
		t.Errorf("%v, %d invitations", err, len(w.invitations))
	}
	for id, i := range w.invitations {
		if i.Email == "e@example.com" {
			i.ExpiresAt = time.Now()
			w.invitations[id] = i
		}
	}
	if _, err := w.Invite(ctx, on(ada), "e@example.com", entity.RoleMember); err != nil || len(w.invitations) != 20 {
		t.Errorf("again, once it ended: %v, %d invitations", err, len(w.invitations))
	}
}

// An invited address with no account keeps a seat of the server's license.
func TestTheLicensesSeats(t *testing.T) {
	w := newTown()
	// The answer is the same whether there is room or not, and whether the
	// address has an account or not.
	invite := func(email string, keeps bool) {
		t.Helper()
		sent, err := w.Invite(ctx, on(ada), email, entity.RoleMember)
		if err != nil || sent.Link != "" || w.invitations[sent.Invitation.ID].Unreserved == keeps {
			t.Errorf("%s: %+v, %v, stored %+v", email, sent, err, w.invitations[sent.Invitation.ID])
		}
	}
	w.license = addon.Seats{Max: 6, Taken: 4}
	invite("e@example.com", true)
	invite("di@example.com", true) // who has an account
	invite("f@example.com", true)
	invite("g@example.com", false)
	delete(w.invitations, slices.Max(slices.Collect(maps.Keys(w.invitations))))
	// Invited to another organization already, it has its seat.
	w.invitations[1] = model.Invitation{ID: 1, OrganizationID: 1000 + di, Email: "g@example.com"}
	w.license.Max = 7
	invite("g@example.com", true)
	w.license = addon.Seats{Max: 4, Taken: 4}
	invite("h@example.com", false)
	// Nor would it be looked up for the next one, which takes longer.
	maps.DeleteFunc(w.invitations, func(_ int64, i model.Invitation) bool { return i.Email == "di@example.com" })
	invite("di@example.com", false)
	invite("cy2@example.com", false)

	w.license = addon.Seats{Max: 6, Taken: 4}
	w.fail["UserByEmail"], w.skip["UserByEmail"] = errDown, 1
	if _, err := w.Invite(ctx, on(ada), "i@example.com", entity.RoleMember); !errors.Is(err, errDown) {
		t.Errorf("an account not read: %v", err)
	}
	w.fail = map[string]error{"ListInvitedEmails": errDown}
	if _, err := w.Invite(ctx, on(ada), "i@example.com", entity.RoleMember); !errors.Is(err, errDown) {
		t.Errorf("the invited not read: %v", err)
	}
}

func TestInvitationsAreListed(t *testing.T) {
	w := newTown()
	w.plan.Seats = 9
	sent, err := w.Invite(ctx, on(ada), "e@example.com", entity.RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	inv := sent.Invitation
	inv.TokenHash = "" // which nobody reads
	got, err := w.Invitations(ctx, on(bob))
	if err != nil || !got.On || got.In != 3 || got.Invited != 1 || got.Seats != 9 || !slices.Equal(got.Open, []entity.Invitation{inv}) {
		t.Errorf("%+v, %v", got, err)
	}
	if _, err := w.Invitations(ctx, on(cy)); !errors.Is(err, ErrNotAdmin) {
		t.Errorf("a member: %v", err)
	}
	for _, step := range []string{"GetPersonalID", "GetRole", "ListInvitations", "CountPlaces", "PlanOf"} {
		w.fail = map[string]error{step: errDown}
		if got, err := w.Invitations(ctx, on(ada)); !errors.Is(err, errDown) || got.Open != nil {
			t.Errorf("%s: %+v, %v", step, got, err)
		}
	}
}

func TestTakeBack(t *testing.T) {
	log := logged(t)
	w := newTown()
	sent, err := w.Invite(ctx, on(ada), "e@example.com", entity.RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	inv := sent.Invitation
	for by, want := range map[int64]error{cy: ErrNotAdmin, di: ErrNotAdmin} {
		if err := w.TakeBack(ctx, on(by), inv.ID); !errors.Is(err, want) {
			t.Errorf("by %d: %v", by, err)
		}
	}
	if err := w.TakeBack(ctx, entity.Acting{PersonID: di, AccountID: di}, inv.ID); !errors.Is(err, ErrNoInvitation) || len(w.invitations) != 1 {
		t.Errorf("another organization's: %v", err)
	}
	for _, step := range []string{"GetPersonalID", "HoldOrganization", "GetRole", "DeleteInvitation"} {
		w.fail = map[string]error{step: errDown}
		if err := w.TakeBack(ctx, on(ada), inv.ID); !errors.Is(err, errDown) {
			t.Errorf("%s: %v", step, err)
		}
	}
	w.fail = nil
	if err := w.TakeBack(ctx, on(bob), inv.ID); err != nil || len(w.invitations) != 0 {
		t.Errorf("%v, %v", err, w.invitations)
	}
	if strings.Count(log.String(), `"action":"organization.invitation.revoke"`) != 1 {
		t.Errorf("logged %s", log)
	}
}

func TestSetRole(t *testing.T) {
	log := logged(t)
	w := newTown()
	for name, c := range map[string]struct {
		by, user int64
		role     entity.Role
		want     error
	}{
		"by a member":     {cy, cy, entity.RoleAdmin, ErrNotAdmin},
		"by an outsider":  {di, cy, entity.RoleAdmin, ErrNotAdmin},
		"the founder":     {bob, ada, entity.RoleMember, ErrFounder},
		"nobody there":    {ada, di, entity.RoleMember, ErrNoMember},
		"no role":         {ada, cy, entity.RoleUnknown, ErrRole},
		"the one one has": {ada, cy, entity.RoleMember, nil},
	} {
		if err := w.SetRole(ctx, on(c.by), c.user, c.role); !errors.Is(err, c.want) || c.want == nil && err != nil {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	if log.Len() != 0 || w.role(cy) != "member" || w.role(ada) != "admin" {
		t.Errorf("logged %s", log)
	}
	for _, step := range []string{"GetRole", "GetRole 1", "SaveRole"} {
		name, _, again := strings.Cut(step, " ")
		w.fail = map[string]error{name: errDown}
		if again {
			w.skip[name] = 1
		}
		if err := w.SetRole(ctx, on(ada), cy, entity.RoleAdmin); !errors.Is(err, errDown) {
			t.Errorf("%s: %v", step, err)
		}
	}
	w.fail = nil
	if err := w.SetRole(ctx, on(bob), cy, entity.RoleAdmin); err != nil || w.role(cy) != "admin" {
		t.Errorf("%v, %s", err, w.role(cy))
	}
	// An admin made a member invites nobody any more, by what is open neither.
	w.invitations[1] = model.Invitation{ID: 1, OrganizationID: 1000 + ada, InvitedBy: cy}
	if err := w.SetRole(ctx, on(ada), cy, entity.RoleAdmin); err != nil || len(w.invitations) != 1 {
		t.Errorf("%v, open: %v", err, w.invitations)
	}
	if err := w.SetRole(ctx, on(ada), cy, entity.RoleMember); err != nil || w.role(cy) != "member" || len(w.invitations) != 0 {
		t.Errorf("%v, %s, open: %v", err, w.role(cy), w.invitations)
	}
	if !strings.Contains(log.String(), `"action":"organization.member.update"`) || !strings.Contains(log.String(), `"member_id":"00000000009","role":"admin"`) {
		t.Errorf("logged %s", log)
	}
}

func TestRemove(t *testing.T) {
	log := logged(t)
	w := newTown()
	for name, c := range map[string]struct {
		by, user int64
		want     error
	}{
		"by a member":    {cy, bob, ErrNotAdmin},
		"by an outsider": {di, cy, ErrNotAdmin},
		"the founder":    {bob, ada, ErrFounder},
		"founder leaves": {ada, ada, ErrFounder},
		"nobody there":   {ada, di, ErrNoMember},
		"not in, leaves": {di, di, ErrNoMember},
	} {
		if err := w.Remove(ctx, on(c.by), c.user, nil); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	for id, by := range map[int64]int64{1: bob, 2: cy, 3: ada} {
		w.invitations[id] = model.Invitation{ID: id, OrganizationID: 1000 + ada, Email: fmt.Sprint(id), InvitedBy: by}
	}
	for _, step := range []string{"DeleteMember", "MemberLeft", "DeleteInvitationsBy"} {
		w.fail = map[string]error{step: errDown}
		if err := w.Remove(ctx, on(ada), cy, nil); !errors.Is(err, errDown) || w.role(cy) != "member" || len(w.counted) != 0 || log.Len() != 0 {
			t.Errorf("%s: %v", step, err)
		}
	}
	w.fail, w.left = nil, nil
	// Whoever leaves says nothing of the machines: they are the account's.
	if err := w.Remove(ctx, on(cy), cy, []addon.Connection{{MachineID: 5}}); err != nil || w.role(cy) != "" {
		t.Errorf("leaves: %v", err)
	}
	if err := w.Remove(ctx, on(ada), bob, []addon.Connection{{MachineID: 5}, {MachineID: 6}}); err != nil || w.role(bob) != "" {
		t.Errorf("removed: %v", err)
	}
	for _, want := range []string{`"action":"organization.leave"`, `"action":"organization.member.remove"`, `"member_id":"00000000008"`} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("logged %s, want %s", log, want)
		}
	}
	if !slices.Equal(w.counted, []string{"organization_member_remove 9", "organization_member_remove 7"}) {
		t.Errorf("counted %v", w.counted)
	}
	// The server is told who left each time, to pause their work and end the
	// tokens of the account's agents.
	if !slices.Equal(w.left, []string{"9 left 7 no list", "8 left 7 [5 6]"}) {
		t.Errorf("told %q", w.left)
	}
	// Their open invitations went with them, or Bob is back by one of his own.
	if len(w.invitations) != 1 || w.invitations[3].InvitedBy != ada {
		t.Errorf("open: %v", w.invitations)
	}
	// Each has their own still.
	if len(w.memory.members) != 4 {
		t.Errorf("%v", w.memory.members)
	}
	// The organization is gone meanwhile.
	delete(w.organizations, 1000+ada)
	if err := w.Remove(ctx, on(ada), cy, nil); !errors.Is(err, ErrNoAccount) {
		t.Errorf("no organization: %v", err)
	}
}

// An invitation taken back between being read and being used lets nobody in.
func TestJoinTakenBackMeanwhile(t *testing.T) {
	w := newTown()
	joined, err := join(ctx, w.memory, ada, 1, model.Member{ID: 300, OrganizationID: 1000 + ada, UserID: di, Role: model.RoleAdmin})
	if joined || err != nil || w.role(di) != "" {
		t.Errorf("%v, %v, %q", joined, err, w.role(di))
	}
}

func TestReservedEmails(t *testing.T) {
	w := newTown()
	if _, err := w.Invite(ctx, on(ada), "e@example.com", entity.RoleMember); err != nil {
		t.Fatal(err)
	}
	if got, err := w.ReservedEmails(ctx, time.Now()); err != nil || !slices.Equal(got, []string{"e@example.com"}) {
		t.Errorf("%v, %v", got, err)
	}
	w.params.Inviting = false // nobody can join, so nothing is kept for them
	if got, err := NewMembers(w.params).ReservedEmails(ctx, time.Now()); err != nil || got != nil {
		t.Errorf("off: %v, %v", got, err)
	}
}

func TestBeforeDelete(t *testing.T) {
	w := newTown()
	w.invitations[1] = model.Invitation{ID: 1, OrganizationID: 1000 + ada, Email: "e@example.com"}
	w.invitations[2] = model.Invitation{ID: 2, OrganizationID: 1000 + di, Email: "ada@example.com"}
	w.invitations[3] = model.Invitation{ID: 3, OrganizationID: 1000 + di, Email: "e@example.com"}
	if err := BeforeDelete(ctx, w.memory, ada, "Ada@example.com", func(int64) {}); !errors.Is(err, ErrOthersIn) || len(w.invitations) != 3 {
		t.Errorf("others are in: %v", err)
	}
	w.accounts = []int64{ada, di} // those of the others are gone
	for _, step := range []string{"GetPersonalID", "HoldOrganization", "ListMembers", "CountAccounts", "DeleteInvitationsOf", "ListJoined", "MemberLeft", "DeleteInvitationsTo", "DeleteEmails"} {
		m := newTown()
		m.memory.members[102] = model.Member{ID: 102, OrganizationID: 1000 + di, UserID: ada, Role: model.RoleMember}
		m.accounts = []int64{ada}
		m.fail[step] = errDown
		if err := BeforeDelete(ctx, m.memory, ada, "ada@example.com", func(int64) {}); !errors.Is(err, errDown) {
			t.Errorf("%s: %v", step, err)
		}
	}
	w.emails = map[string]int64{entity.HashToken("ada@example.com"): 3, entity.HashToken("e@example.com"): 1}
	if err := BeforeDelete(ctx, w.memory, ada, "Ada@example.com", func(int64) {}); err != nil || !slices.Equal(slices.Collect(maps.Keys(w.invitations)), []int64{3}) {
		t.Errorf("%v, %v", err, w.invitations)
	}
	if len(w.emails) != 1 || w.emails[entity.HashToken("e@example.com")] != 1 {
		t.Errorf("emails are counted for %v", w.emails)
	}
	if err := BeforeDelete(ctx, w.memory, 99, "e@example.com", func(int64) {}); err != nil || len(w.invitations) != 0 {
		t.Errorf("no organization of their own: %v, %v", err, w.invitations)
	}
	// Only the accounts of others are left, in one order.
	if len(w.left) != 0 {
		t.Errorf("told %q", w.left)
	}
	w.memory.members[90] = model.Member{ID: 90, OrganizationID: 1000 + di, UserID: cy, Role: model.RoleMember}
	if err := BeforeDelete(ctx, w.memory, cy, "cy@example.com", func(int64) {}); err != nil || !slices.Equal(w.left, []string{"9 left 7 no list", "9 left 10 no list"}) {
		t.Errorf("a member: %v, told %q", err, w.left)
	}
}

func (m *memory) ListJoined(_ context.Context, userID int64) (out []model.Joined, err error) {
	for _, id := range slices.Sorted(maps.Keys(m.members)) {
		if row := m.members[id]; row.UserID == userID {
			out = append(out, model.Joined{AccountID: row.OrganizationID - 1000, Role: row.Role})
		}
	}
	return out, m.call("ListJoined")
}

// The organization is that of the account worked on, with what its page needs:
// whether anybody is invited, how many places are taken and there are, and a
// name that tells a member whose it is.
func TestTheOrganizationsPage(t *testing.T) {
	w := newTown()
	w.plan.Seats = 5
	if _, err := w.Invite(ctx, on(ada), "new@example.com", entity.RoleMember); err != nil {
		t.Fatal(err)
	}
	// One with people in and no name of its own, as an older server let be.
	w.organizations[1000+ada] = model.Organization{ID: 1000 + ada, Name: entity.PersonalName, Plan: model.PlanFree}
	for person, name := range map[int64]string{ada: "Personal", bob: "Ada", cy: "Ada"} {
		org, err := w.Organization(ctx, on(person))
		if err != nil {
			t.Fatal(err)
		}
		// Cy is no admin, and is not told of what waits for one.
		if want := map[int64]int64{ada: 70, bob: 70}[person]; org.PausedWork != want {
			t.Errorf("person %d is told of %d paused, want %d", person, org.PausedWork, want)
		}
		if org.Name != name || !org.Inviting || org.In != 3 || org.Invited != 1 || org.Seats != 5 || len(org.Members) != 3 {
			t.Errorf("person %d: %q, inviting %v, %+v, %d members", person, org.Name, org.Inviting, org.Places, len(org.Members))
		}
	}
	for _, step := range []string{"GetOrganization", "CountPlaces", "PlanOf", "Paused"} {
		w.fail = map[string]error{step: errDown}
		if _, err := w.Organization(ctx, on(ada)); !errors.Is(err, errDown) {
			t.Errorf("%s broken: %v", step, err)
		}
	}
}

// An admin asks what waits of anybody, a member of themselves alone.
func TestWaiting(t *testing.T) {
	w := newTown()
	for name, c := range map[string]struct {
		by, user, want int64
		err            error
	}{
		"an admin of a member":  {bob, cy, 709, nil},
		"a member of their own": {cy, cy, 709, nil},
		"a member of another":   {cy, bob, 0, ErrNotAdmin},
		"nobody there":          {ada, di, 0, ErrNoMember},
	} {
		if got, err := w.Waiting(ctx, on(c.by), c.user); got != c.want || !errors.Is(err, c.err) {
			t.Errorf("%s: %d, %v, want %d, %v", name, got, err, c.want, c.err)
		}
	}
	w.failing(t, func() error { _, err := w.Waiting(ctx, on(ada), cy); return err }, "GetPersonalID", "GetRole", "ToPause")
}
