// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/mustafaturan/monoflake"
	"github.com/rs/zerolog"

	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/authn/internal/mapper"
	"github.com/agentrq/agentrq-pro/authn/internal/model"
	"github.com/agentrq/agentrq-pro/authn/internal/repository"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/audit"
)

const (
	// ErrInvitingOff is an invitation on a server where nobody is invited.
	ErrInvitingOff err = "inviting people is off on this server"
	// ErrNotAdmin is a change of an organization by somebody who is no admin
	// of it.
	ErrNotAdmin err = "only an admin of the organization can do this"
	// ErrEmail and ErrRole are an invitation or a change that is not one.
	ErrEmail err = "that is not an email address"
	ErrRole  err = "a role is admin or member"
	// ErrName is a name an organization may not have, and ErrUnnamed an
	// invitation from one that has none of its own.
	ErrName    err = "a name is 1 to 60 characters, not Personal or AgentRQ, without a web address or hidden characters"
	ErrUnnamed err = "name your organization before you invite anybody"
	// ErrAlreadyIn and ErrAlreadyInvited are an address that has its place.
	ErrAlreadyIn      err = "this person is in the organization already"
	ErrAlreadyInvited err = "this address is invited already"
	// ErrNoSeat is an organization whose plan has no seat left.
	ErrNoSeat err = "every seat of the organization is taken or invited"
	// ErrNotNow is a yes to an organization that has no seat for one more, no
	// plan that runs, or seats that nobody can say the number of. It says none
	// of that: who is invited is not in, and what was bought is not theirs to
	// know. NOT_NOW in words.js is the same.
	ErrNotNow err = "you can’t join right now: ask the person who invited you whether there is a free seat. Your invitation stays open"
	// ErrBusy is an organization that others are changing.
	ErrBusy = repository.ErrBusy
	// ErrTooManyOpen is an organization with as many open invitations as it
	// may have.
	ErrTooManyOpen err = "too many invitations are open: take some back, or wait until somebody joins"
	// ErrFounder is a change that would leave an organization without the one
	// whose account it is.
	ErrFounder err = "the account belongs to this person, who stays its admin"
	// ErrNoMember and ErrNoInvitation are one that is not there.
	ErrNoMember     err = "nobody with this id is in the organization"
	ErrNoInvitation err = "no such invitation"
	// ErrGone is a link that is of no use: one answer for every reason, as
	// whoever has it may be anybody.
	ErrGone err = "this invitation is no longer valid: ask for a new one"
	// ErrSentRecently and ErrTooManySends are an invitation not sent now.
	ErrSentRecently err = "this invitation was sent a moment ago: wait a minute"
	ErrTooManySends err = "the organization has sent as many invitations as it may in a day"
	// ErrOthersIn is an account that cannot be deleted yet.
	ErrOthersIn err = "other people work in your organization: remove them first, then delete your account"
)

// The actions the trail has a line of.
const (
	AuditInvitationCreate  audit.Action = "organization.invitation.create"
	AuditInvitationSend    audit.Action = "organization.invitation.send"
	AuditInvitationRevoke  audit.Action = "organization.invitation.revoke"
	AuditInvitationAccept  audit.Action = "organization.invitation.accept"
	AuditInvitationDecline audit.Action = "organization.invitation.decline"
	AuditMemberUpdate      audit.Action = "organization.member.update"
	AuditMemberRemove      audit.Action = "organization.member.remove"
	AuditLeave             audit.Action = "organization.leave"
	AuditRename            audit.Action = "organization.rename"
)

// The actions of it that are counted.
const (
	ActionInvitationCreate = "organization_invitation_create"
	ActionInvitationAccept = "organization_invitation_accept"
	ActionMemberRemove     = "organization_member_remove"
	ActionRename           = "organization_rename"
)

type (
	// Members changes who is in an organization. Only its admins do, but for
	// leaving. The founder, whose account it is, always stays an admin of it,
	// so there is always one.
	Members interface {
		Invitees
		// Organization is the one by works on, with its people and places, as
		// they are shown it.
		Organization(ctx context.Context, by entity.Acting) (entity.Organization, error)
		// Rename gives the organization by works on a name, as entity.CleanName
		// takes it; ErrName for one it does not.
		Rename(ctx context.Context, by entity.Acting, name string) error
		// Invitations are those of the organization by works on.
		Invitations(ctx context.Context, by entity.Acting) (entity.Invitations, error)
		// Invite keeps a place for whoever has the address, and sends them the
		// link. The refusals are the errors above.
		Invite(ctx context.Context, by entity.Acting, email string, role entity.Role) (entity.Sent, error)
		// SendAgain sends an open invitation with a new link and end. The link
		// before is of no use then.
		SendAgain(ctx context.Context, by entity.Acting, id int64) (entity.Sent, error)
		// TakeBack takes an invitation back.
		TakeBack(ctx context.Context, by entity.Acting, id int64) error
		// SetRole gives a member a role.
		SetRole(ctx context.Context, by entity.Acting, userID int64, role entity.Role) error
		// Remove has a member work there no longer; by themselves, they leave.
		// renew are the connections the one who removes was shown, which alone
		// may renew; it says nothing of one who leaves.
		Remove(ctx context.Context, by entity.Acting, userID int64, renew []addon.Connection) error
		// Waiting is how much is paused when a member works there no longer:
		// their schedules, and their agents' tasks not begun. An admin asks it
		// of anybody, a member of themselves.
		Waiting(ctx context.Context, by entity.Acting, userID int64) (int64, error)
		// ReservedEmails are the invited addresses, which hold a seat of the
		// server's license.
		ReservedEmails(ctx context.Context, now time.Time) ([]string, error)
	}

	// MembersParams are what NewMembers makes a Members from.
	MembersParams struct {
		Repository    repository.Repository
		Organizations Organizations
		People        People
		// Inviting is whether anybody is invited, and joins, on this server.
		Inviting bool
		// Origin is the web app's address, which the links are at.
		Origin string
		// Mail is addon.Host's.
		Mail func(ctx context.Context, to, subject, body string) error
		// Leavers is told of whoever leaves.
		Leavers *Leavers
		// NextID, Count, Seats and UserByEmail are the server's, as addon.Host
		// has them.
		NextID      func() int64
		Count       func(ctx context.Context, c addon.Count)
		Seats       func(ctx context.Context) (addon.Seats, error)
		UserByEmail func(ctx context.Context, email string) (addon.User, error)
		// ToPause and Paused are its CountWorkToPause and CountPausedWork.
		ToPause func(ctx context.Context, accountID, personID int64) (int64, error)
		Paused  func(ctx context.Context, accountID int64) (int64, error)
	}

	members struct{ MembersParams }
)

// NewMembers is a Members on p.
func NewMembers(p MembersParams) Members { return &members{p} }

// change runs steps on the organization by works on, which is held until they
// are done: whatever they read, nobody changes meanwhile.
func (m *members) change(ctx context.Context, by entity.Acting, steps func(tx repository.Repository, organizationID int64) error) (int64, error) {
	id, err := m.Organizations.IDOf(ctx, by.AccountID)
	if err != nil {
		return 0, err
	}
	return id, m.Repository.Transaction(ctx, func(tx repository.Repository) error {
		there, err := tx.HoldOrganization(ctx, id)
		if err != nil {
			return err
		}
		if !there {
			return ErrNoAccount
		}
		return steps(tx, id)
	})
}

// admin is ErrNotAdmin unless the person is an admin of the organization.
func admin(ctx context.Context, r repository.Repository, organizationID, personID int64) error {
	role, err := r.GetRole(ctx, organizationID, personID)
	if errors.Is(err, repository.ErrNotFound) || err == nil && mapper.RoleToEntity(role) != entity.RoleAdmin {
		return ErrNotAdmin
	}
	return err
}

// line starts the trail's line of a change of the organization.
func line(ctx context.Context, a audit.Action, organizationID int64) *zerolog.Event {
	return audit.SuccessFromContext(ctx, a).Str("organization_id", monoflake.ID(organizationID).String())
}

func (m *members) Organization(ctx context.Context, by entity.Acting) (entity.Organization, error) {
	org, err := m.Organizations.Of(ctx, by.AccountID)
	if err != nil {
		return entity.Organization{}, err
	}
	org.Inviting = m.Inviting
	// Before whoever looks is told another's by their founder's name.
	org.Unnamed = org.Name == entity.PersonalName
	if org.Places, err = m.places(ctx, org.ID, by.AccountID); err != nil {
		return entity.Organization{}, err
	}
	if org.IsAdmin(by.PersonID) {
		if org.PausedWork, err = m.Paused(ctx, by.AccountID); err != nil {
			return entity.Organization{}, err
		}
	}
	return org.NamedFor(by.PersonID, by.AccountID), nil
}

func (m *members) Waiting(ctx context.Context, by entity.Acting, userID int64) (int64, error) {
	organizationID, err := m.Organizations.IDOf(ctx, by.AccountID)
	if err != nil {
		return 0, err
	}
	if userID != by.PersonID {
		if err := admin(ctx, m.Repository, organizationID, by.PersonID); err != nil {
			return 0, err
		}
	}
	if _, err := roleOf(ctx, m.Repository, organizationID, userID); err != nil {
		return 0, err
	}
	return m.ToPause(ctx, by.AccountID, userID)
}

// places are how many are in the organization or invited to it, and how many
// may be, 0 for no limit.
func (m *members) places(ctx context.Context, organizationID, accountID int64) (entity.Places, error) {
	in, invited, err := m.Repository.CountPlaces(ctx, organizationID)
	if err != nil {
		return entity.Places{}, err
	}
	plan, err := m.Repository.PlanOf(ctx, accountID)
	if err != nil {
		return entity.Places{}, err
	}
	return entity.Places{In: in, Invited: invited, Seats: plan.Seats, Ordered: plan.Ordered, SeatsUnknown: plan.SeatsUnknown}, nil
}

func (m *members) Rename(ctx context.Context, by entity.Acting, typed string) error {
	name, ok := entity.CleanName(typed)
	if !ok {
		return ErrName
	}
	id, err := m.change(ctx, by, func(tx repository.Repository, id int64) error {
		if err := admin(ctx, tx, id, by.PersonID); err != nil {
			return err
		}
		return tx.SaveName(ctx, id, name)
	})
	if err != nil {
		return err
	}
	m.Count(ctx, addon.Count{Action: ActionRename, UserID: by.PersonID, Actor: "human"})
	line(ctx, AuditRename, id).Msg("an organization was renamed")
	return nil
}

func (m *members) Invitations(ctx context.Context, by entity.Acting) (entity.Invitations, error) {
	none := entity.Invitations{}
	id, err := m.Organizations.IDOf(ctx, by.AccountID)
	if err != nil {
		return none, err
	}
	if err := admin(ctx, m.Repository, id, by.PersonID); err != nil {
		return none, err
	}
	rows, err := m.Repository.ListInvitations(ctx, id)
	if err != nil {
		return none, err
	}
	places, err := m.places(ctx, id, by.AccountID)
	if err != nil {
		return none, err
	}
	return entity.Invitations{On: m.Inviting, Places: places, Open: mapper.InvitationsToEntity(rows)}, nil
}

func (m *members) Invite(ctx context.Context, by entity.Acting, typed string, role entity.Role) (entity.Sent, error) {
	none := entity.Sent{}
	if !m.Inviting {
		return none, ErrInvitingOff
	}
	// Root works on its own account alone, and is in no table of accounts.
	email, ok := entity.CleanEmail(typed)
	if !ok || email == repository.RootEmail {
		return none, ErrEmail
	}
	if role == entity.RoleUnknown {
		return none, ErrRole
	}
	id, err := m.Organizations.IDOf(ctx, by.AccountID)
	if err != nil {
		return none, err
	}
	if err := admin(ctx, m.Repository, id, by.PersonID); err != nil {
		return none, err
	}
	// Before the transaction: these are read on a connection of their own.
	invitee, err := m.accountAt(ctx, email)
	if err != nil {
		return none, err
	}
	room, err := m.licenseRoom(ctx, email)
	if err != nil {
		return none, err
	}
	now, token := time.Now().UTC(), entity.NewToken()
	inv := entity.Invitation{
		ID: m.NextID(), OrganizationID: id, Email: email, Role: role, InvitedBy: by.PersonID,
		CreatedAt: now, ExpiresAt: now.Add(entity.InvitationTTL), TokenHash: entity.HashToken(token), Unreserved: !room,
	}
	_, err = m.change(ctx, by, func(tx repository.Repository, _ int64) error { return invite(ctx, tx, by, invitee, inv) })
	if err != nil {
		return none, err
	}
	m.Count(ctx, addon.Count{Action: ActionInvitationCreate, UserID: by.PersonID, Actor: "human"})
	line(ctx, AuditInvitationCreate, id).Str("invitation_id", monoflake.ID(inv.ID).String()).Str("role", role.String()).
		Msg("an address was invited to an organization")
	return m.send(ctx, inv, token), nil
}

// invite stores inv, for the account invitee when there is one, in the
// transaction that holds its organization: of two for the last seat, the
// second counts the first.
func invite(ctx context.Context, tx repository.Repository, by entity.Acting, invitee int64, inv entity.Invitation) error {
	// Again: they may have been removed since.
	if err := admin(ctx, tx, inv.OrganizationID, by.PersonID); err != nil {
		return err
	}
	// The invited would be told of one called as their own is.
	org, err := tx.GetOrganization(ctx, inv.OrganizationID)
	if err != nil {
		return err
	}
	if org.Name == entity.PersonalName {
		return ErrUnnamed
	}
	if _, err := tx.GetRole(ctx, inv.OrganizationID, invitee); err == nil {
		return ErrAlreadyIn
	} else if !errors.Is(err, repository.ErrNotFound) {
		return err
	}
	if err := tx.DeleteExpired(ctx, inv.OrganizationID); err != nil {
		return err
	}
	made, err := tx.CreateInvitation(ctx, mapper.InvitationToModel(inv))
	if err != nil {
		return err
	}
	if !made {
		return ErrAlreadyInvited
	}
	if err := countSend(ctx, tx, inv); err != nil {
		return err
	}
	plan, err := tx.PlanOf(ctx, by.AccountID)
	if err != nil {
		return err
	}
	if plan.Seats == 0 {
		open, err := tx.ListInvitations(ctx, inv.OrganizationID)
		if err == nil && len(open) > entity.MaxOpen {
			err = ErrTooManyOpen
		}
		return err
	}
	people, err := tx.CountPeople(ctx, inv.OrganizationID)
	if err != nil {
		return err
	}
	if people > plan.Seats {
		return ErrNoSeat
	}
	return nil
}

// accountAt is the id of the account with the address, or 0.
func (m *members) accountAt(ctx context.Context, email string) (int64, error) {
	u, err := m.UserByEmail(ctx, email)
	if errors.Is(err, addon.ErrNotFound) {
		return 0, nil
	}
	return u.ID, err
}

// licenseRoom is whether the server's license has an account left for the
// address: not when they are all taken, or kept for invited addresses. It does
// not ask whether the address has one already, which then needs none, and the
// admin is not told: either would tell which addresses have an account.
// Somebody new who finds no room is told as they sign in.
func (m *members) licenseRoom(ctx context.Context, email string) (bool, error) {
	seats, err := m.Seats(ctx)
	if err != nil {
		return false, err
	}
	if seats.Max <= 0 {
		return true, nil
	}
	invited, err := m.Repository.ListInvitedEmails(ctx)
	if err != nil {
		return false, err
	}
	free := int64(seats.Max) - seats.Taken
	// One that has an account by now holds no other seat. They are looked up
	// one by one, and only while those left could fill the license.
	invited = slices.DeleteFunc(invited, func(e string) bool { return e == email })
	for ; free > 0 && int64(len(invited)) >= free; invited = invited[1:] {
		id, err := m.accountAt(ctx, invited[0])
		if err != nil {
			return false, err
		}
		if id == 0 {
			free--
		}
	}
	return free > 0, nil
}

func (m *members) TakeBack(ctx context.Context, by entity.Acting, id int64) error {
	organizationID, err := m.change(ctx, by, func(tx repository.Repository, organizationID int64) error {
		if err := admin(ctx, tx, organizationID, by.PersonID); err != nil {
			return err
		}
		there, err := tx.DeleteInvitation(ctx, organizationID, id)
		if err != nil {
			return err
		}
		if !there {
			return ErrNoInvitation
		}
		return nil
	})
	if err != nil {
		return err
	}
	line(ctx, AuditInvitationRevoke, organizationID).Str("invitation_id", monoflake.ID(id).String()).Msg("an invitation to an organization was taken back")
	return nil
}

// roleOf is a member's role in the transaction tx; ErrNoMember for nobody.
func roleOf(ctx context.Context, tx repository.Repository, organizationID, userID int64) (entity.Role, error) {
	role, err := tx.GetRole(ctx, organizationID, userID)
	if errors.Is(err, repository.ErrNotFound) {
		return entity.RoleUnknown, ErrNoMember
	}
	return mapper.RoleToEntity(role), err
}

func (m *members) SetRole(ctx context.Context, by entity.Acting, userID int64, role entity.Role) error {
	if role == entity.RoleUnknown {
		return ErrRole
	}
	var was entity.Role
	organizationID, err := m.change(ctx, by, func(tx repository.Repository, organizationID int64) (err error) {
		if err := admin(ctx, tx, organizationID, by.PersonID); err != nil {
			return err
		}
		if userID == by.AccountID {
			return ErrFounder
		}
		if was, err = roleOf(ctx, tx, organizationID, userID); err != nil || was == role {
			return err
		}
		if err := tx.SaveRole(ctx, organizationID, userID, mapper.RoleToModel(role)); err != nil || role == entity.RoleAdmin {
			return err
		}
		return tx.DeleteInvitationsBy(ctx, organizationID, userID)
	})
	if err != nil || was == role {
		return err
	}
	line(ctx, AuditMemberUpdate, organizationID).Str("member_id", monoflake.ID(userID).String()).Str("role", role.String()).Msg("a member of an organization got another role")
	return nil
}

func (m *members) Remove(ctx context.Context, by entity.Acting, userID int64, renew []addon.Connection) error {
	leaves := userID == by.PersonID
	// Who removes somebody has only what they were shown renew. The machines
	// are the account's, so whoever leaves says nothing of them.
	shown := &renew
	if leaves {
		shown = nil
	}
	organizationID, err := m.change(ctx, by, func(tx repository.Repository, organizationID int64) error {
		if !leaves {
			if err := admin(ctx, tx, organizationID, by.PersonID); err != nil {
				return err
			}
		}
		if userID == by.AccountID {
			return ErrFounder
		}
		if _, err := roleOf(ctx, tx, organizationID, userID); err != nil {
			return err
		}
		if err := tx.DeleteMember(ctx, organizationID, userID); err != nil {
			return err
		}
		// They may have copied a token, and have work waiting here.
		if err := tx.MemberLeft(ctx, addon.MemberLeft{AccountID: by.AccountID, PersonID: userID, Renew: shown}); err != nil {
			return err
		}
		// Or they come back by one they made to another address of theirs.
		return tx.DeleteInvitationsBy(ctx, organizationID, userID)
	})
	if err != nil {
		return err
	}
	m.Count(ctx, addon.Count{Action: ActionMemberRemove, UserID: by.PersonID, Actor: "human"})
	if leaves {
		line(ctx, AuditLeave, organizationID).Msg("a member left an organization")
		m.Leavers.Tell(ctx, by.AccountID, by.PersonID, "")
		return nil
	}
	line(ctx, AuditMemberRemove, organizationID).Str("member_id", monoflake.ID(userID).String()).Msg("a member was removed from an organization")
	return nil
}

// join puts member in the place of the invitation, and reports whether it did:
// not when that was taken back or ended meanwhile, or its organization is gone.
// Without a seat for them in the plan of accountID, which the organization is
// worked on as, it is ErrNotNow, and nothing changes.
func join(ctx context.Context, r repository.Repository, accountID, invitationID int64, member model.Member) (joined bool, err error) {
	err = r.Transaction(ctx, func(tx repository.Repository) error {
		there, err := tx.HoldOrganization(ctx, member.OrganizationID)
		if err != nil {
			return err
		}
		invited, err := tx.UseInvitation(ctx, member.OrganizationID, invitationID)
		if err != nil || !invited || !there {
			return err
		}
		if joined, err = tx.CreateMember(ctx, member); err != nil {
			return err
		}
		// Who was in already takes no seat more.
		if joined {
			if err := hasSeat(ctx, tx, accountID, member.OrganizationID); err != nil {
				return err
			}
			if err := tx.MemberAdded(ctx, accountID, member.UserID); err != nil {
				return err
			}
		}
		// A guest has answered then, and needs none of their own.
		if err := tx.SaveDecided(ctx, member.UserID); err != nil {
			return err
		}
		// One deleted while they signed in would keep a seat for nobody.
		accounts, err := tx.CountAccounts(ctx, member.UserID)
		if err == nil && accounts == 0 {
			err = ErrNoAccount
		}
		return err
	})
	return joined && err == nil, err
}

// hasSeat is whether everybody who is in has a seat, asked once one more is and
// in the transaction that holds the organization: whatever the plan is by then
// counts, all of it as read once. Invitations are not counted: the first of
// them to say yes has the seat.
func hasSeat(ctx context.Context, tx repository.Repository, accountID, organizationID int64) error {
	plan, err := tx.PlanOf(ctx, accountID)
	if err != nil {
		return err
	}
	if plan.Closed || plan.SeatsUnknown {
		return ErrNotNow
	}
	// Who is about to pay has no seats yet, and is asked to pay for these.
	seats := cmp.Or(plan.Seats, plan.Ordered)
	if seats == 0 {
		return nil
	}
	in, _, err := tx.CountPlaces(ctx, organizationID)
	if err == nil && in > seats {
		err = ErrNotNow
	}
	return err
}

func (m *members) ReservedEmails(ctx context.Context, _ time.Time) ([]string, error) {
	if !m.Inviting {
		return nil, nil
	}
	return m.Repository.ListInvitedEmails(ctx)
}

// BeforeDelete runs in the transaction that marks the account userID as
// deleted, before the rest of it goes: ErrOthersIn while somebody else works
// in its organization, whose work would go with it. It is the last to know
// the address, which no invitation keeps, and whom they leave: the memberships
// go later, but what they had waiting on those accounts, and the tokens of
// their agents, which they may have copied, end with this. gone is called for
// each account of another they leave.
func BeforeDelete(ctx context.Context, r repository.Repository, userID int64, email string, gone func(accountID int64)) error {
	id, err := r.GetPersonalID(ctx, userID)
	if err != nil && !errors.Is(err, repository.ErrNotFound) {
		return err
	}
	if err == nil {
		// Whoever is joining is in by then, or finds no invitation any more.
		if _, err := r.HoldOrganization(ctx, id); err != nil {
			return err
		}
		if err := alone(ctx, r, id, userID); err != nil {
			return err
		}
		if err := r.DeleteInvitationsOf(ctx, id); err != nil {
			return err
		}
	}
	joined, err := r.ListJoined(ctx, userID)
	if err != nil {
		return err
	}
	// In one order, or two who leave the same accounts wait for each other.
	slices.SortFunc(joined, func(a, b model.Joined) int { return cmp.Compare(a.AccountID, b.AccountID) })
	for _, j := range joined {
		if j.AccountID == userID {
			continue
		}
		if err := r.MemberLeft(ctx, addon.MemberLeft{AccountID: j.AccountID, PersonID: userID}); err != nil {
			return err
		}
		gone(j.AccountID)
	}
	email = entity.FoldEmail(email)
	if err := r.DeleteInvitationsTo(ctx, email); err != nil {
		return err
	}
	return r.DeleteEmails(ctx, entity.HashToken(email))
}

// alone is ErrOthersIn while anybody else with an account is in the
// organization.
func alone(ctx context.Context, r repository.Repository, organizationID, userID int64) error {
	rows, err := r.ListMembers(ctx, organizationID)
	if err != nil {
		return err
	}
	for _, m := range rows {
		if m.UserID == userID {
			continue
		}
		accounts, err := r.CountAccounts(ctx, m.UserID)
		if err != nil {
			return err
		}
		if accounts > 0 {
			return ErrOthersIn
		}
	}
	return nil
}
