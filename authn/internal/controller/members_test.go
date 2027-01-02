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

func (m *memory) GetMember(_ context.Context, organizationID, userID int64) (model.Member, error) {
	if err := m.call("GetMember"); err != nil {
		return model.Member{}, err
	}
	for _, member := range m.members {
		if member.OrganizationID == organizationID && member.UserID == userID {
			return member, nil
		}
	}
	return model.Member{}, repository.ErrNotFound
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
			found = append(found, model.Offer{Invitation: i, AccountID: i.OrganizationID - 1000, OwnerID: i.OrganizationID - 1000, Name: o.Name})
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

// The people of these tests: Ada's organization, which Bob is in as an admin
// and Cy as a member, each with an account of their own there. Di has an
// account alone, and nobody else has one.
const ada, bob, cy, di = 7, 8, 9, 10

// bobThere and cyThere are their accounts in Ada's organization.
const bobThere, cyThere = 100, 101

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
	// closings is how often the server was told to read the closed accounts
	// again, each of which closing is the answer to.
	closings int
	closing  error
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
	w.members[bobThere] = model.Member{ID: bobThere, OrganizationID: 1000 + ada, UserID: bob, Role: model.RoleAdmin}
	w.members[cyThere] = model.Member{ID: cyThere, OrganizationID: 1000 + ada, UserID: cy, Role: model.RoleMember}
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
		ClosedChanged: func(ctx context.Context) error {
			// Also when who asked has gone meanwhile.
			w.closings++
			return errors.Join(w.closing, ctx.Err())
		},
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

// role is what userID is in Ada's organization, "" for nothing.
func (w *town) role(userID int64) string {
	for _, m := range w.memory.members {
		if m.OrganizationID == 1000+ada && m.UserID == userID {
			return map[model.Role]string{model.RoleAdmin: "admin", model.RoleMember: "member"}[m.Role]
		}
	}
	return ""
}

// on is a person working on their account in Ada's organization; whoever has
// none there names hers.
func on(personID int64) entity.Acting {
	account, in := map[int64]int64{bob: bobThere, cy: cyThere}[personID]
	if !in {
		account = ada
	}
	return entity.Acting{PersonID: personID, AccountID: account}
}

// there is userID's account in Ada's organization, 0 for none.
func (w *town) there(userID int64) int64 {
	for id, m := range w.memory.members {
		if m.OrganizationID == 1000+ada && m.UserID == userID {
			return id
		}
	}
	return 0
}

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
	for _, step := range []string{"GetPersonalID", "GetMember", "GetMember 1", "GetMember 2", "UserByEmail", "Seats", "Transaction", "HoldOrganization", "DeleteExpired", "CreateInvitation", "PlanOf", "CountPeople", "ListInvitations"} {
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
	for _, step := range []string{"GetPersonalID", "GetMember", "ListInvitations", "CountPlaces", "PlanOf"} {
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
	for _, step := range []string{"GetPersonalID", "HoldOrganization", "GetMember", "DeleteInvitation"} {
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
	for _, step := range []string{"GetMember", "GetMember 1", "SaveRole"} {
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
		if err := w.Remove(ctx, on(c.by), c.user); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	for id, by := range map[int64]int64{1: bob, 2: cy, 3: ada} {
		w.invitations[id] = model.Invitation{ID: id, OrganizationID: 1000 + ada, Email: fmt.Sprint(id), InvitedBy: by}
	}
	for _, step := range []string{"GetMember", "GetMember 1", "DeleteMember", "SaveFrozen", "DeleteInvitationsBy"} {
		name, _, again := strings.Cut(step, " ")
		w.fail = map[string]error{name: errDown}
		if again {
			w.skip[name] = 1
		}
		if err := w.Remove(ctx, on(ada), cy); !errors.Is(err, errDown) || w.role(cy) != "member" || len(w.frozen) != 0 || len(w.counted) != 0 || w.closings != 0 || log.Len() != 0 {
			t.Errorf("%s: %v", step, err)
		}
	}
	w.fail = nil
	if err := w.Remove(ctx, on(cy), cy); err != nil || w.role(cy) != "" || w.closings != 1 {
		t.Errorf("leaves: %v, told %d times", err, w.closings)
	}
	// Who asked has gone meanwhile, and the server cannot read the list: it is
	// out all the same.
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if err := w.Remove(gone, on(ada), bob); err != nil || w.role(bob) != "" || w.closings != 2 || log.Len() == 0 || strings.Contains(log.String(), "only when the list is next read") {
		t.Errorf("removed: %v, told %d times, logged %s", err, w.closings, log)
	}
	for _, want := range []string{`"action":"organization.leave"`, `"action":"organization.member.remove"`, `"member_id":"00000000008"`} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("logged %s, want %s", log, want)
		}
	}
	if !slices.Equal(w.counted, []string{"organization_member_remove 9", "organization_member_remove 7"}) {
		t.Errorf("counted %v", w.counted)
	}
	// Their accounts there are kept, under the ids they had.
	for id, person := range map[int64]int64{bobThere: bob, cyThere: cy} {
		if f := w.frozen[id]; f.ID != id || f.UserID != person || f.OrganizationID != 1000+ada || f.CreatedAt.IsZero() {
			t.Errorf("account %d: frozen %+v", id, f)
		}
	}
	// Their open invitations went with them, or Bob is back by one of his own.
	if len(w.invitations) != 1 || w.invitations[3].InvitedBy != ada {
		t.Errorf("open: %v", w.invitations)
	}
	// Each has their own still.
	if len(w.memory.members) != 4 || len(w.frozen) != 2 {
		t.Errorf("%v, frozen %v", w.memory.members, w.frozen)
	}
	// The organization is gone meanwhile.
	delete(w.organizations, 1000+ada)
	if err := w.Remove(ctx, on(ada), cy); !errors.Is(err, ErrNoAccount) {
		t.Errorf("no organization: %v", err)
	}
}

// Who is out and invited again has the account they had, and the server hears
// that it is open.
func TestRejoin(t *testing.T) {
	log := logged(t)
	w := newTown()
	if err := w.Remove(ctx, on(ada), cy); err != nil {
		t.Fatal(err)
	}
	w.invitations[1] = model.Invitation{ID: 1, OrganizationID: 1000 + ada, Email: "cy@example.com", Role: model.RoleMember, ExpiresAt: time.Now().Add(time.Hour)}
	w.failing(t, func() error {
		_, err := w.Accept(ctx, cy, 1)
		if len(w.frozen) != 1 || w.closings != 1 {
			t.Errorf("thawed: %v, told %d times", w.frozen, w.closings)
		}
		return err
	}, "GetFrozen", "CreateMember", "DeleteFrozen", "PlanOf")
	w.closing = errDown
	if account, err := w.Accept(ctx, cy, 1); err != nil || account != cyThere || w.role(cy) != "member" || len(w.frozen) != 0 || w.closings != 2 {
		t.Errorf("%d, %v, %q, frozen %v, told %d times", account, err, w.role(cy), w.frozen, w.closings)
	}
	if !strings.Contains(log.String(), "only when the list is next read") {
		t.Errorf("logged %s", log)
	}
}

// Who is in already has the account they have, and a read that failed is no
// answer.
func TestJoinTakenBackMeanwhile(t *testing.T) {
	w := newTown()
	account, again, err := join(ctx, w.memory, ada, 1, model.Member{ID: 300, OrganizationID: 1000 + ada, UserID: di, Role: model.RoleAdmin})
	if account != 0 || again || err != nil || w.role(di) != "" {
		t.Errorf("%d, %v, %v, %q", account, again, err, w.role(di))
	}
	w.organizations[1000+ada] = model.Organization{ID: 1000 + ada, Name: "Acme"}
	w.invitations[1] = model.Invitation{ID: 1, OrganizationID: 1000 + ada, Email: "di@example.com", ExpiresAt: time.Now().Add(time.Hour)}
	ended := w.invitations[1]
	ended.ExpiresAt = time.Now().Add(-time.Second)
	w.held = func() { w.invitations[1] = ended }
	w.fail = map[string]error{"GetMember": errDown}
	if account, err := w.Accept(ctx, di, 1); !errors.Is(err, errDown) || account != 0 {
		t.Errorf("%d, %v", account, err)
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
	if err := BeforeDelete(ctx, w.memory, ada, "Ada@example.com"); !errors.Is(err, ErrOthersIn) || len(w.invitations) != 3 {
		t.Errorf("others are in: %v", err)
	}
	w.accounts = []int64{ada, di} // those of the others are gone
	for _, step := range []string{"GetPersonalID", "HoldOrganization", "ListMembers", "CountAccounts", "DeleteInvitationsOf", "DeleteInvitationsTo", "DeleteEmails"} {
		m := newTown()
		m.accounts = []int64{ada}
		m.fail[step] = errDown
		if err := BeforeDelete(ctx, m.memory, ada, "ada@example.com"); !errors.Is(err, errDown) {
			t.Errorf("%s: %v", step, err)
		}
	}
	w.emails = map[string]int64{entity.HashToken("ada@example.com"): 3, entity.HashToken("e@example.com"): 1}
	if err := BeforeDelete(ctx, w.memory, ada, "Ada@example.com"); err != nil || !slices.Equal(slices.Collect(maps.Keys(w.invitations)), []int64{3}) {
		t.Errorf("%v, %v", err, w.invitations)
	}
	if len(w.emails) != 1 || w.emails[entity.HashToken("e@example.com")] != 1 {
		t.Errorf("emails are counted for %v", w.emails)
	}
	if err := BeforeDelete(ctx, w.memory, 99, "e@example.com"); err != nil || len(w.invitations) != 0 {
		t.Errorf("no organization of their own: %v, %v", err, w.invitations)
	}
}

func (m *memory) ListJoined(_ context.Context, userID int64) (out []model.Joined, err error) {
	for _, id := range slices.Sorted(maps.Keys(m.members)) {
		if row := m.members[id]; row.UserID == userID {
			out = append(out, model.Joined{AccountID: id, OwnerID: row.OrganizationID - 1000, Name: m.organizations[row.OrganizationID].Name, Role: row.Role})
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
		if org.Name != name || !org.Inviting || org.In != 3 || org.Invited != 1 || org.Seats != 5 || len(org.Members) != 3 {
			t.Errorf("person %d: %q, inviting %v, %+v, %d members", person, org.Name, org.Inviting, org.Places, len(org.Members))
		}
		for _, m := range org.Members {
			if m.Founder != (m.Account.ID == ada) {
				t.Errorf("person %d: %d is the founder: %v", person, m.Account.ID, m.Founder)
			}
		}
	}
	for _, step := range []string{"GetOrganization", "CountPlaces", "PlanOf"} {
		w.fail = map[string]error{step: errDown}
		if _, err := w.Organization(ctx, on(ada)); !errors.Is(err, errDown) {
			t.Errorf("%s broken: %v", step, err)
		}
	}
}
