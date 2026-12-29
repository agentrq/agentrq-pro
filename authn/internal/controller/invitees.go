// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/mustafaturan/monoflake"
	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/authn/internal/mapper"
	"github.com/agentrq/agentrq-pro/authn/internal/model"
	"github.com/agentrq/agentrq-pro/authn/internal/repository"
	"github.com/agentrq/agentrq/backend/addon"
)

// InvitationPage is where an invitation's link goes, in the web app.
const InvitationPage = "/organization-invitation"

// Invitees is the side of whom an invitation is to. Nobody is in an
// organization before they said yes, and only somebody who signed in with the
// invited address can: having the link is not enough.
type Invitees interface {
	// Read is the invitation whose link has the token, for anybody; ErrGone
	// for none.
	Read(ctx context.Context, token string) (entity.Invited, error)
	// ReadAs is it for a person, and whether it is to them.
	ReadAs(ctx context.Context, personID int64, token string) (entity.Invited, bool, error)
	// InvitedTo are the open invitations to a person, the oldest first.
	InvitedTo(ctx context.Context, personID int64) ([]entity.Invited, error)
	// Accept is a person's yes, and answers their account in the organization.
	// Decline is their no, which ends the invitation. ErrNoInvitation when it
	// is not to them, or not open; ErrFull and ErrSeatsChange for a yes that
	// has to wait for a seat.
	Accept(ctx context.Context, personID, id int64) (accountID int64, err error)
	Decline(ctx context.Context, personID, id int64) error
	// Later has signing in not ask about the open ones again. By this and by a
	// no, somebody new gets their own organization.
	Later(ctx context.Context, personID int64) error
	// AcceptSigningIn is the yes of a person who signs in, with an address a
	// provider verified, to the first of the tokens that is an invitation's;
	// ErrGone when that is none, or to another address.
	AcceptSigningIn(ctx context.Context, userID int64, email string, tokens []string) (accountID int64, err error)
	// Asks is the invitation somebody who signs in is to answer: that of the
	// first token that has one, to whomever it is, else one to them that they
	// were not asked about. 0 is none.
	Asks(ctx context.Context, email string, tokens []string) (invitationID int64, err error)
}

// described are the offers as whom they are to sees them.
func (m *members) described(ctx context.Context, offers []model.Offer) ([]entity.Invited, error) {
	var ids []int64
	for _, o := range offers {
		ids = append(ids, o.AccountID, o.Invitation.InvitedBy)
	}
	slices.Sort(ids)
	people, err := m.People.People(ctx, slices.Compact(ids))
	if err != nil {
		return nil, err
	}
	out := make([]entity.Invited, len(offers))
	for i, o := range offers {
		out[i] = mapper.OfferToEntity(o, people)
	}
	return out, nil
}

// offer is the open invitation with the token, or ErrGone.
func (m *members) offer(ctx context.Context, token string) (model.Offer, error) {
	if !m.Inviting {
		return model.Offer{}, ErrGone
	}
	o, err := m.Repository.GetOffer(ctx, entity.HashToken(token))
	if errors.Is(err, repository.ErrNotFound) {
		err = ErrGone
	}
	return o, err
}

func (m *members) Read(ctx context.Context, token string) (entity.Invited, error) {
	o, err := m.offer(ctx, token)
	if err != nil {
		return entity.Invited{}, err
	}
	out, err := m.described(ctx, []model.Offer{o})
	if err != nil {
		return entity.Invited{}, err
	}
	return out[0], nil
}

func (m *members) ReadAs(ctx context.Context, personID int64, token string) (entity.Invited, bool, error) {
	o, err := m.offer(ctx, token)
	if err != nil {
		return entity.Invited{}, false, err
	}
	email, err := m.emailOf(ctx, personID)
	if err != nil {
		return entity.Invited{}, false, err
	}
	out, err := m.described(ctx, []model.Offer{o})
	if err != nil {
		return entity.Invited{}, false, err
	}
	return out[0], email == o.Invitation.Email, nil
}

// emailOf is a person's address, which a provider verified as they signed in.
func (m *members) emailOf(ctx context.Context, personID int64) (string, error) {
	people, err := m.People.People(ctx, []int64{personID})
	if err != nil {
		return "", err
	}
	if people[personID].Email == "" {
		return "", ErrNoAccount
	}
	return entity.FoldEmail(people[personID].Email), nil
}

// offersTo are the open invitations to a person.
func (m *members) offersTo(ctx context.Context, personID int64) ([]model.Offer, error) {
	if !m.Inviting {
		return nil, nil
	}
	email, err := m.emailOf(ctx, personID)
	if err != nil {
		return nil, err
	}
	return m.Repository.ListOffersTo(ctx, email)
}

func (m *members) InvitedTo(ctx context.Context, personID int64) ([]entity.Invited, error) {
	offers, err := m.offersTo(ctx, personID)
	if err != nil {
		return nil, err
	}
	return m.described(ctx, offers)
}

// mine is the open invitation id to a person, or ErrNoInvitation.
func (m *members) mine(ctx context.Context, personID, id int64) (model.Offer, error) {
	offers, err := m.offersTo(ctx, personID)
	if err != nil {
		return model.Offer{}, err
	}
	for _, o := range offers {
		if o.Invitation.ID == id {
			return o, nil
		}
	}
	return model.Offer{}, ErrNoInvitation
}

func (m *members) Accept(ctx context.Context, personID, id int64) (int64, error) {
	o, err := m.mine(ctx, personID, id)
	if err != nil {
		return 0, err
	}
	account, err := m.accept(ctx, personID, o)
	if err == nil && account == 0 {
		err = ErrNoInvitation
	}
	return account, err
}

// accept has a person be in the organization of the invitation o, which is to
// them, and answers their account there: 0 when it was taken back meanwhile.
func (m *members) accept(ctx context.Context, personID int64, o model.Offer) (int64, error) {
	i := o.Invitation
	account, again, err := join(ctx, m.Repository, o.AccountID, i.ID, model.Member{ID: m.NextID(), CreatedAt: time.Now().UTC(), OrganizationID: i.OrganizationID, UserID: personID, Role: i.Role})
	if errors.Is(err, ErrBusy) {
		zlog.Warn().Err(err).Int64("organization_id", i.OrganizationID).Msg("[authn] a person could not join, as others held the organization")
		return 0, ErrNotNow
	}
	if err != nil {
		return 0, err
	}
	if account == 0 {
		// They may have been in already.
		member, err := m.Repository.GetMember(ctx, i.OrganizationID, personID)
		if errors.Is(err, repository.ErrNotFound) {
			return 0, nil
		}
		return member.ID, err
	}
	if again {
		m.closedChanged(ctx)
	}
	m.Count(ctx, addon.Count{Action: ActionInvitationAccept, UserID: personID, Actor: "human"})
	line(ctx, AuditInvitationAccept, i.OrganizationID).Str("user_id", monoflake.ID(personID).String()).
		Str("invitation_id", monoflake.ID(i.ID).String()).Msg("an invited person joined an organization")
	return account, nil
}

func (m *members) Decline(ctx context.Context, personID, id int64) error {
	o, err := m.mine(ctx, personID, id)
	if err != nil {
		return err
	}
	// First, as a no is not said twice.
	if err := m.Organizations.Settle(ctx, personID); err != nil {
		return err
	}
	err = m.Repository.Transaction(ctx, func(tx repository.Repository) error {
		// Held, so that it is not sent again meanwhile.
		if _, err := tx.HoldOrganization(ctx, o.Invitation.OrganizationID); err != nil {
			return err
		}
		there, err := tx.DeleteInvitation(ctx, o.Invitation.OrganizationID, id)
		if err == nil && !there {
			err = ErrNoInvitation
		}
		return err
	})
	if err != nil {
		return err
	}
	line(ctx, AuditInvitationDecline, o.Invitation.OrganizationID).Str("user_id", monoflake.ID(personID).String()).
		Str("invitation_id", monoflake.ID(id).String()).Msg("an invited person declined to join an organization")
	return nil
}

func (m *members) Later(ctx context.Context, personID int64) error {
	email, err := m.emailOf(ctx, personID)
	if err != nil {
		return err
	}
	if err := m.Organizations.Settle(ctx, personID); err != nil {
		return err
	}
	return m.Repository.SaveAsked(ctx, email, time.Now().UTC())
}

func (m *members) AcceptSigningIn(ctx context.Context, userID int64, email string, tokens []string) (int64, error) {
	for _, token := range tokens {
		o, err := m.offer(ctx, token)
		if errors.Is(err, ErrGone) {
			continue
		}
		if err != nil {
			return 0, err
		}
		if o.Invitation.Email != entity.FoldEmail(email) {
			continue
		}
		account, err := m.accept(ctx, userID, o)
		if err != nil || account != 0 {
			return account, err
		}
	}
	return 0, ErrGone
}

func (m *members) Asks(ctx context.Context, email string, tokens []string) (int64, error) {
	if !m.Inviting {
		return 0, nil
	}
	for _, token := range tokens {
		if o, err := m.offer(ctx, token); !errors.Is(err, ErrGone) {
			return o.Invitation.ID, err
		}
	}
	offers, err := m.Repository.ListOffersTo(ctx, entity.FoldEmail(email))
	for _, o := range offers {
		if o.Invitation.AskedAt == nil {
			return o.Invitation.ID, err
		}
	}
	return 0, err
}

func (m *members) SendAgain(ctx context.Context, by entity.Acting, id int64) (entity.Sent, error) {
	if !m.Inviting {
		return entity.Sent{}, ErrInvitingOff
	}
	room, err := m.roomNow(ctx, by, id)
	if err != nil {
		return entity.Sent{}, err
	}
	now, token := time.Now().UTC(), entity.NewToken()
	var inv entity.Invitation
	organizationID, err := m.change(ctx, by, func(tx repository.Repository, organizationID int64) error {
		if err := admin(ctx, tx, organizationID, by.PersonID); err != nil {
			return err
		}
		rows, err := tx.ListInvitations(ctx, organizationID)
		if err != nil {
			return err
		}
		open := mapper.InvitationsToEntity(rows)
		i := slices.IndexFunc(open, func(i entity.Invitation) bool { return i.ID == id })
		if i < 0 {
			return ErrNoInvitation
		}
		inv = open[i]
		if now.Sub(inv.ExpiresAt.Add(-entity.InvitationTTL)) < entity.SendAgainAfter {
			return ErrSentRecently
		}
		inv.ExpiresAt, inv.TokenHash = now.Add(entity.InvitationTTL), entity.HashToken(token)
		inv.Unreserved = inv.Unreserved && !room
		if err := countSend(ctx, tx, inv); err != nil {
			return err
		}
		there, err := tx.SaveSent(ctx, mapper.InvitationToModel(inv))
		if err == nil && !there {
			err = ErrNoInvitation
		}
		return err
	})
	if err != nil {
		return entity.Sent{}, err
	}
	line(ctx, AuditInvitationSend, organizationID).Str("invitation_id", monoflake.ID(id).String()).Msg("an invitation was sent again")
	return m.send(ctx, inv, token), nil
}

// roomNow is whether the license has an account by now for the invitation id,
// which was made while it had none. It is read before the transaction, on
// another connection.
func (m *members) roomNow(ctx context.Context, by entity.Acting, id int64) (bool, error) {
	organizationID, err := m.Organizations.IDOf(ctx, by.AccountID)
	if err != nil {
		return false, err
	}
	rows, err := m.Repository.ListInvitations(ctx, organizationID)
	if err != nil {
		return false, err
	}
	i := slices.IndexFunc(rows, func(i model.Invitation) bool { return i.ID == id && i.Unreserved })
	if i < 0 {
		return false, nil
	}
	return m.licenseRoom(ctx, rows[i].Email)
}

// countSend is ErrTooManySends when the organization has sent its day's.
func countSend(ctx context.Context, tx repository.Repository, inv entity.Invitation) error {
	n, err := tx.CountSend(ctx, inv.OrganizationID, time.Now().UTC())
	if err == nil && n > entity.MaxSends {
		err = ErrTooManySends
	}
	return err
}

// mailTimeout is how long an invitation's email may take to be sent.
const mailTimeout = 10 * time.Second

// send mails the link of inv, stored already. When no email goes, the admin
// gets the link. It is in the fragment, which browsers send to no server, so
// no log has it.
func (m *members) send(ctx context.Context, inv entity.Invitation, token string) entity.Sent {
	link := m.Origin + InvitationPage + "#" + token
	inviter, organization, as := "Somebody", "an organization", "a member"
	if inv.Role == entity.RoleAdmin {
		as = "an admin"
	}
	if i, err := m.Read(ctx, token); err == nil {
		inviter, organization = named(i.InvitedByName, inviter), named(i.OrganizationName, organization)
		// One nobody named goes by its founder's name, who usually invites.
		if i.OrganizationName == i.InvitedByName {
			organization = "their organization"
		}
	}
	// A proxy waits a minute at most, and the admin needs the answer.
	ctx, cancel := context.WithTimeout(ctx, mailTimeout)
	defer cancel()
	sends, err := m.Repository.CountEmail(ctx, entity.HashToken(inv.Email), time.Now().UTC())
	if err == nil && sends > entity.MaxEmails {
		zlog.Info().Int64("invitation_id", inv.ID).Msg("[authn] an address had its invitation emails for today: the admin gets the link")
		return entity.Sent{Invitation: inv, Link: link}
	}
	if err == nil {
		err = m.Mail(ctx, inv.Email, fmt.Sprintf("%s invites you to join %s on AgentRQ", inviter, organization), fmt.Sprintf(
			"%s invites you to join %s on AgentRQ as %s.\n\nOpen this link to answer, and sign in with this email address:\n\n%s\n\n"+
				"The link expires in 7 days. If you do not want to join, you need not do anything.\n", inviter, organization, as, link))
	}
	if err == nil {
		return entity.Sent{Invitation: inv}
	}
	if !errors.Is(err, addon.ErrMailOff) {
		zlog.Warn().Err(err).Int64("invitation_id", inv.ID).Msg("[authn] an invitation's email was not sent: the admin gets the link")
	}
	return entity.Sent{Invitation: inv, Link: link}
}

// named is a name people chose, fit for one line of an email, or none: one that
// has an address would have the server send a link of their choice.
func named(name, none string) string {
	const longest = 60
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		if unicode.Is(unicode.Cf, r) {
			return -1 // unseen, such as one that turns the text around
		}
		return r
	}, name))
	if name == "" || entity.HasAddress(name) {
		return none
	}
	if r := []rune(name); len(r) > longest {
		return string(r[:longest]) + "..."
	}
	return name
}
