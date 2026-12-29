// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/authn/internal/license"
	"github.com/agentrq/agentrq-pro/authn/internal/model"
	"github.com/agentrq/agentrq-pro/authn/internal/repository"
	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq/backend/addon"
)

// memory stands in for the repository, without a database: accounts, the
// add-on's table of them, organizations and memberships.
type memory struct {
	repository.Repository // what these tests never ask for

	accounts, table []int64
	organizations   map[int64]model.Organization
	members         map[int64]model.Member
	invitations     map[int64]model.Invitation
	guests          map[int64]model.Guest
	// yes has a guest join before their own is made.
	yes bool
	// made has another request make Eve's own first.
	made bool
	// plan is every organization's.
	plan limit.Plan
	// unsubscribed are the accounts whose organization has no subscription.
	unsubscribed map[int64]bool
	// held runs once an organization is held, as what others did before that.
	held func()
	// sends are how many invitations were sent within the day.
	sends int64
	// emails are how many went to an address, by its hash.
	emails map[string]int64
	// fail is the error a step answers, after skip calls of it.
	fail  map[string]error
	skip  map[string]int
	calls []string
	// told are the organizations another add-on heard of.
	told []int64
	// frozen are the accounts of who is out, by id.
	frozen map[int64]model.Frozen
	// deleted are the organizations marked as deleted, and closed the accounts
	// that others were told of.
	deleted []int64
	closed  []int64
}

func newMemory(accounts ...int64) *memory {
	return &memory{
		accounts: accounts, organizations: map[int64]model.Organization{}, members: map[int64]model.Member{}, invitations: map[int64]model.Invitation{}, frozen: map[int64]model.Frozen{}, guests: map[int64]model.Guest{}, emails: map[string]int64{},
		fail: map[string]error{}, skip: map[string]int{},
	}
}

// personal gives the account a Personal organization of the id 1000 more.
func (m *memory) personal(userID int64) {
	m.organizations[userID+1000] = model.Organization{ID: userID + 1000, Plan: model.PlanFree}
	m.members[userID] = model.Member{ID: userID, OrganizationID: userID + 1000, UserID: userID, Role: model.RoleAdmin}
}

func organizationOf(userID int64) entity.Organization {
	return entity.NewPersonal(userID+1000, userID, time.Now())
}

func (m *memory) call(step string) error {
	m.calls = append(m.calls, step)
	err, ok := m.fail[step]
	if !ok {
		return nil
	}
	if m.skip[step] > 0 {
		m.skip[step]--
		return nil
	}
	return err
}

func (m *memory) transaction(step string, steps func(repository.Repository) error) error {
	if err := m.call(step); err != nil {
		return err
	}
	organizations, members, invitations, guests, frozen := maps.Clone(m.organizations), maps.Clone(m.members), maps.Clone(m.invitations), maps.Clone(m.guests), maps.Clone(m.frozen)
	err := steps(m)
	if err != nil {
		m.organizations, m.members, m.invitations, m.guests, m.frozen = organizations, members, invitations, guests, frozen
		if m.made {
			delete(m.guests, eve)
			m.members[eve] = model.Member{ID: eve, OrganizationID: 77, UserID: eve, Role: model.RoleAdmin}
		}
	}
	return err
}

func (m *memory) Transaction(_ context.Context, steps func(repository.Repository) error) error {
	return m.transaction("Transaction", steps)
}

func (m *memory) SnapshotTransaction(_ context.Context, steps func(repository.Repository) error) error {
	return m.transaction("SnapshotTransaction", steps)
}

func (m *memory) HoldPerson(context.Context, int64) error { return nil }

func (m *memory) HoldWrites(context.Context) error { return m.call("HoldWrites") }

func (m *memory) GetPersonalID(_ context.Context, userID int64) (int64, error) {
	if err := m.call("GetPersonalID"); err != nil {
		return 0, err
	}
	if member, ok := m.members[userID]; ok {
		return member.OrganizationID, nil
	}
	return 0, repository.ErrNotFound
}

func (m *memory) GetOrganization(_ context.Context, id int64) (model.Organization, error) {
	return m.organizations[id], m.call("GetOrganization")
}

func (m *memory) ListMembers(_ context.Context, organizationID int64) (members []model.Member, err error) {
	for _, id := range slices.Sorted(maps.Keys(m.members)) {
		if m.members[id].OrganizationID == organizationID {
			members = append(members, m.members[id])
		}
	}
	return members, m.call("ListMembers")
}

func (m *memory) CountMembers(_ context.Context, id int64) (int64, error) {
	if _, ok := m.members[id]; ok {
		return 1, m.call("CountMembers")
	}
	return 0, m.call("CountMembers")
}

func (m *memory) CountAccounts(_ context.Context, id int64) (int64, error) {
	if slices.Contains(m.accounts, id) {
		return 1, m.call("CountAccounts")
	}
	return 0, m.call("CountAccounts")
}

func (m *memory) ListAccountsWithoutPersonal(context.Context) ([]int64, error) {
	var ids []int64
	for _, id := range m.accounts {
		if _, ok := m.members[id]; !ok {
			ids = append(ids, id)
		}
	}
	return ids, m.call("ListAccountsWithoutPersonal")
}

func (m *memory) CountPersonal(context.Context) (c model.Counts, err error) {
	for _, id := range m.accounts {
		c.Accounts++
		if member, ok := m.members[id]; ok && member.UserID == id && member.Role == model.RoleAdmin {
			c.Members++
			if _, ok := m.organizations[member.OrganizationID]; ok {
				c.Organizations++
			}
		}
	}
	return c, m.call("CountPersonal")
}

func (m *memory) GetGuest(_ context.Context, userID int64) (model.Guest, error) {
	if err := m.call("GetGuest"); err != nil {
		return model.Guest{}, err
	}
	if g, ok := m.guests[userID]; ok {
		return g, nil
	}
	return model.Guest{}, repository.ErrNotFound
}

func (m *memory) HasNone(_ context.Context, userID int64) (bool, error) {
	_, guest := m.guests[userID]
	_, own := m.members[userID]
	return guest && !own, m.call("HasNone")
}

func (m *memory) SaveGuest(_ context.Context, g model.Guest) error {
	if before, ok := m.guests[g.ID]; !ok || before.InvitationID != 0 {
		m.guests[g.ID] = g
	}
	return m.call("SaveGuest")
}

func (m *memory) DeleteUndecided(_ context.Context, userID int64) (bool, error) {
	g, ok := m.guests[userID]
	if !ok || g.InvitationID == 0 || m.yes || m.made {
		return false, m.call("DeleteUndecided")
	}
	delete(m.guests, userID)
	return true, m.call("DeleteUndecided")
}

func (m *memory) HasInvitation(_ context.Context, id int64) (bool, error) {
	i, ok := m.invitations[id]
	return ok && i.ExpiresAt.After(time.Now()), m.call("HasInvitation")
}

func (m *memory) SaveDecided(_ context.Context, userID int64) error {
	if g, ok := m.guests[userID]; ok {
		g.InvitationID = 0
		m.guests[userID] = g
	}
	return m.call("SaveDecided")
}

func (m *memory) DeleteGuest(_ context.Context, userID int64) error {
	delete(m.guests, userID)
	return m.call("DeleteGuest")
}

func (m *memory) HasAccount(_ context.Context, id int64) (bool, error) {
	return slices.Contains(m.table, id), m.call("HasAccount")
}

func (m *memory) HasAccounts(context.Context) (bool, error) {
	return len(m.table) > 0, m.call("HasAccounts")
}

func (m *memory) CreateMember(_ context.Context, member model.Member) (bool, error) {
	if err := m.call("CreateMember"); err != nil {
		return false, err
	}
	for _, other := range m.members {
		if other.ID == member.ID || other.OrganizationID == member.OrganizationID && other.UserID == member.UserID {
			return false, nil
		}
	}
	m.members[member.ID] = member
	return true, nil
}

func (m *memory) CreateMembers(_ context.Context, ms []model.Member) error {
	if err := m.call("CreateMembers"); err != nil {
		return err
	}
	for _, member := range ms {
		m.members[member.ID] = member
	}
	return nil
}

func (m *memory) CreateOrganization(_ context.Context, o model.Organization) error {
	if err := m.call("CreateOrganization"); err != nil {
		return err
	}
	m.organizations[o.ID] = o
	return nil
}

func (m *memory) CreateOrganizations(_ context.Context, os []model.Organization) error {
	if err := m.call("CreateOrganizations"); err != nil {
		return err
	}
	for _, o := range os {
		m.organizations[o.ID] = o
	}
	return nil
}

func (m *memory) TellNew(_ context.Context, id int64) error {
	m.told = append(m.told, id)
	return m.call("TellNew")
}

func (m *memory) GetFrozen(_ context.Context, organizationID, userID int64) (int64, error) {
	if err := m.call("GetFrozen"); err != nil {
		return 0, err
	}
	for id, f := range m.frozen {
		if f.OrganizationID == organizationID && f.UserID == userID {
			return id, nil
		}
	}
	return 0, repository.ErrNotFound
}

func (m *memory) FreezeMemberships(_ context.Context, userID int64) error {
	if err := m.call("FreezeMemberships"); err != nil {
		return err
	}
	for id, member := range m.members {
		if member.UserID == userID && !member.Founded {
			m.frozen[id] = model.Frozen{ID: id, OrganizationID: member.OrganizationID, UserID: userID}
		}
	}
	return nil
}

func (m *memory) SaveFrozen(_ context.Context, f model.Frozen) error {
	if err := m.call("SaveFrozen"); err != nil {
		return err
	}
	m.frozen[f.ID] = f
	return nil
}

func (m *memory) DeleteFrozen(_ context.Context, accountID int64) error {
	if err := m.call("DeleteFrozen"); err != nil {
		return err
	}
	delete(m.frozen, accountID)
	return nil
}

func (m *memory) SaveMemberID(_ context.Context, oldID, newID int64) error {
	if err := m.call("SaveMemberID"); err != nil {
		return err
	}
	if member, ok := m.members[oldID]; ok {
		delete(m.members, oldID)
		member.ID = newID
		m.members[newID] = member
	}
	return nil
}

func (m *memory) SaveMemberUser(_ context.Context, oldID, newID int64) error {
	if err := m.call("SaveMemberUser"); err != nil {
		return err
	}
	for id, member := range m.members {
		if member.UserID == oldID {
			member.UserID = newID
			m.members[id] = member
		}
	}
	return nil
}

func (m *memory) DeleteMembersOf(_ context.Context, organizationID int64) error {
	if err := m.call("DeleteMembersOf"); err != nil {
		return err
	}
	maps.DeleteFunc(m.members, func(_ int64, member model.Member) bool { return member.OrganizationID == organizationID })
	return nil
}

func (m *memory) DeleteOrganization(_ context.Context, id int64) error {
	if err := m.call("DeleteOrganization"); err != nil {
		return err
	}
	delete(m.organizations, id)
	return nil
}

func (m *memory) DeleteMemberships(_ context.Context, userID int64) error {
	if err := m.call("DeleteMemberships"); err != nil {
		return err
	}
	maps.DeleteFunc(m.members, func(_ int64, member model.Member) bool { return member.UserID == userID && !member.Founded })
	return nil
}

// who are the memberships, as "id:account", and how many organizations there
// are.
func (m *memory) who() (ids []int64, organizations int) {
	return slices.Sorted(maps.Keys(m.members)), len(m.organizations)
}

func (m *memory) want(t *testing.T, organizations int, members ...int64) {
	t.Helper()
	if ids, n := m.who(); !slices.Equal(ids, members) || n != organizations {
		t.Errorf("memberships %v and %d organizations, want %v and %d", ids, n, members, organizations)
	}
}

func TestCreatePersonal(t *testing.T) {
	ctx := context.Background()
	m := newMemory(7)
	if made, err := CreatePersonal(ctx, m, organizationOf(7)); !made || err != nil {
		t.Errorf("%v, %v", made, err)
	}
	if made, err := CreatePersonal(ctx, m, organizationOf(7)); made || err != nil {
		t.Errorf("again: %v, %v", made, err)
	}
	m.want(t, 1, 7)
	if made, err := CreatePersonal(ctx, m, organizationOf(8)); made || !errors.Is(err, repository.ErrNotFound) {
		t.Errorf("no account: %v, %v", made, err)
	}
	m.want(t, 1, 7)
	// Another add-on hears of the one that was made, and of no other.
	if !slices.Equal(m.told, []int64{1007}) {
		t.Errorf("told of %v", m.told)
	}
	for _, step := range []string{"Transaction", "CreateMember", "CountAccounts", "CreateOrganization", "DeleteGuest", "TellNew"} {
		m := newMemory(7)
		m.fail[step] = errDown
		if made, err := CreatePersonal(ctx, m, organizationOf(7)); made || !errors.Is(err, errDown) {
			t.Errorf("%s: %v, %v", step, made, err)
		}
		m.want(t, 0)
	}
}

// postgres is how Postgres says that another transaction was first.
type postgres string

func (p postgres) Error() string    { return string(p) }
func (p postgres) SQLState() string { return string(p) }

func TestCreateMissingPersonal(t *testing.T) {
	ctx := context.Background()
	m := newMemory(7, 8, 9)
	m.personal(8)
	if c, err := CreateMissingPersonal(ctx, m, organizationOf); err != nil || c != (entity.Counts{Accounts: 3, Members: 3, Organizations: 3, Created: 2}) {
		t.Errorf("%+v, %v", c, err)
	}
	m.want(t, 3, 7, 8, 9)
	if c, err := CreateMissingPersonal(ctx, m, organizationOf); err != nil || c.Created != 0 || slices.Contains(m.calls[len(m.calls)-4:], "CreateMembers") {
		t.Errorf("again: %+v, %v", c, err)
	}
	for _, step := range []string{"SnapshotTransaction", "HoldWrites", "ListAccountsWithoutPersonal", "CreateMembers", "CreateOrganizations", "CountPersonal"} {
		m := newMemory(7)
		m.fail[step] = errDown
		if _, err := CreateMissingPersonal(ctx, m, organizationOf); !errors.Is(err, errDown) {
			t.Errorf("%s: %v", step, err)
		}
		m.want(t, 0)
	}
	// A membership that is not the account's own as its admin stops it.
	m = newMemory(7, 8)
	m.personal(8)
	member := m.members[8]
	member.Role = model.RoleMember
	m.members[8] = member
	if _, err := CreateMissingPersonal(ctx, m, organizationOf); !errors.Is(err, ErrCounts) || !strings.HasSuffix(err.Error(), "2 accounts, 1 admins of their own, 1 organizations") {
		t.Errorf("%v", err)
	}
	m.want(t, 1, 8)
	// It starts over from another transaction's doing only, and not for ever.
	for _, c := range []struct {
		err   error
		tries int
	}{{postgres("40001"), Attempts}, {postgres("23505"), 1}} {
		m := newMemory(7)
		m.fail["CreateMembers"] = c.err
		if _, err := CreateMissingPersonal(ctx, m, organizationOf); !errors.Is(err, c.err) || strings.Count(strings.Join(m.calls, " "), "SnapshotTransaction") != c.tries {
			t.Errorf("%v: %v, asked %q", c.err, err, m.calls)
		}
	}
	m = newMemory(7)
	if _, err := CreateMissingPersonal(context.Background(), m, organizationOf); err != nil || m.told != nil {
		t.Errorf("a start: %v, told of %v", err, m.told)
	}
}

func TestMoveAccounts(t *testing.T) {
	ctx := context.Background()
	m := newMemory(1, 42)
	m.personal(42)
	m.invitations[5] = model.Invitation{ID: 5, OrganizationID: 1042, InvitedBy: 42}
	moves := []entity.Move{{OldID: 0, NewID: 1}, {OldID: 1, NewID: 1}, {OldID: 42, NewID: 43}}
	if err := MoveAccounts(ctx, m, moves); err != nil {
		t.Fatal(err)
	}
	m.want(t, 1, 43)
	if m.members[43].UserID != 43 || m.invitations[5].InvitedBy != 43 {
		t.Errorf("%+v, %+v", m.members[43], m.invitations[5])
	}
	// Onto an account that has one already: that one stays.
	m = newMemory()
	m.personal(42)
	m.personal(1)
	if err := MoveAccounts(ctx, m, []entity.Move{{OldID: 42, NewID: 1}}); err != nil {
		t.Fatal(err)
	}
	m.want(t, 1, 1)
	// And onto one from an account that has none.
	if err := MoveAccounts(ctx, m, []entity.Move{{OldID: 9, NewID: 1}}); err != nil {
		t.Fatal(err)
	}
	m.want(t, 1, 1)
	for _, step := range []string{"Transaction", "HoldWrites", "CountMembers", "GetPersonalID", "DeleteMembersOf", "DeleteInvitationsOf", "DeleteOrganization", "SaveMemberID", "SaveMemberUser", "SaveInviter"} {
		m := newMemory()
		m.personal(42)
		m.personal(1)
		m.fail[step] = errDown
		if err := MoveAccounts(ctx, m, []entity.Move{{OldID: 42, NewID: 1}}); !errors.Is(err, errDown) {
			t.Errorf("%s: %v", step, err)
		}
		m.want(t, 2, 1, 42)
	}
}

func TestDeleteAccount(t *testing.T) {
	ctx := context.Background()
	m := newMemory()
	m.personal(7)
	m.personal(8)
	m.members[900] = model.Member{ID: 900, OrganizationID: 1008, UserID: 7}
	m.members[901] = model.Member{ID: 901, OrganizationID: 1007, UserID: 8}
	m.guests[7], m.guests[8] = model.Guest{ID: 7}, model.Guest{ID: 8}
	m.invitations[5] = model.Invitation{ID: 5, OrganizationID: 1008, InvitedBy: 7}
	m.invitations[6] = model.Invitation{ID: 6, OrganizationID: 1008, InvitedBy: 8}
	for range 2 {
		if err := DeleteAccount(ctx, m, 7); err != nil {
			t.Fatal(err)
		}
		m.want(t, 1, 8)
		// Their account in another's organization is kept, their own is not.
		if len(m.frozen) != 1 || m.frozen[900].UserID != 7 || m.frozen[900].OrganizationID != 1008 {
			t.Errorf("frozen %v", m.frozen)
		}
		if len(m.invitations) != 1 || m.invitations[6].InvitedBy != 8 || len(m.guests) != 1 || m.guests[8].ID != 8 {
			t.Errorf("invitations %v", m.invitations)
		}
	}
	for _, step := range []string{"GetPersonalID", "DeleteMembersOf", "DeleteInvitationsOf", "DeleteOrganization", "FreezeMemberships", "DeleteMemberships", "DeleteGuest", "DeleteInvitationsFrom"} {
		m := newMemory()
		m.personal(7)
		m.fail[step] = errDown
		if err := DeleteAccount(ctx, m, 7); !errors.Is(err, errDown) {
			t.Errorf("%s: %v", step, err)
		}
	}
}

// A sign-up beside the add-on's accounts is refused; root's never.
func TestCheckNew(t *testing.T) {
	ctx := context.Background()
	m := newMemory()
	if err := CheckNew(ctx, m, 9); err != nil {
		t.Errorf("nobody moved: %v", err)
	}
	m.table = []int64{7}
	for id, want := range map[int64]error{7: nil, 9: ErrAccountsElsewhere, addon.RootAccountID: nil} {
		if err := CheckNew(ctx, m, id); !errors.Is(err, want) || want == nil && err != nil {
			t.Errorf("%d: %v, want %v", id, err, want)
		}
	}
	for _, step := range []string{"HasAccount", "HasAccounts"} {
		m.fail = map[string]error{step: errDown}
		if err := CheckNew(ctx, m, 9); !errors.Is(err, errDown) {
			t.Errorf("%s: %v", step, err)
		}
	}
}

func TestLicensed(t *testing.T) {
	cover := func(_, key string, _ []string, _ time.Time) (license.License, error) {
		if key != "good" {
			return license.License{}, license.ErrNotThisServer
		}
		return license.License{Type: license.NonCommercial}, nil
	}
	if of, ended, err := Licensed(license.Choice{Keys: []string{"good"}, Now: time.Now(), Cover: cover}); of != entity.LicenseNoncommercial || ended || err != nil {
		t.Errorf("%s, %v, %v", of, ended, err)
	}
	of, _, err := Licensed(license.Choice{Keys: []string{"bad"}, Now: time.Now(), Cover: cover})
	if !errors.Is(err, addon.ErrNotLicensed) || !errors.Is(err, license.ErrNotThisServer) || !strings.Contains(err.Error(), "email license@agentrq.com") || of != entity.LicenseUnknown {
		t.Errorf("%s, %v", of, err)
	}
}

// The plan is told only while no other add-on has the plans: it is then the
// server's license, with its type.
func TestPlanOfAnOrganization(t *testing.T) {
	m := newMemory()
	m.personal(7)
	for has, want := range map[bool]entity.Plan{false: entity.PlanLicensed, true: entity.PlanUnknown} {
		org, err := NewOrganizations(OrganizationsParams{Repository: m, People: fakePeople{}, LicenseType: entity.LicenseCommercial, HasPlans: func() bool { return has }}).Of(context.Background(), 7)
		if err != nil || org.Plan != want || (org.LicenseType == entity.LicenseCommercial) == has {
			t.Errorf("with plans %v: %v %v, %v", has, org.Plan, org.LicenseType, err)
		}
	}
}

// An organization whose people cannot be read is answered as none.
func TestOfMembersNotRead(t *testing.T) {
	m := newMemory()
	m.personal(7)
	m.fail["ListMembers"] = errDown
	org, err := NewOrganizations(OrganizationsParams{Repository: m}).Of(context.Background(), 7)
	if !errors.Is(err, errDown) || org.ID != 0 {
		t.Errorf("%+v, %v", org, err)
	}
}

func (m *memory) HasMember(_ context.Context, userID, accountID int64) (bool, error) {
	return m.members[accountID].UserID == userID, m.call("HasMember")
}
