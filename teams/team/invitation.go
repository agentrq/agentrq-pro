// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package team

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/mail"
	"slices"
	"strings"
	"time"

	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq-pro/internal/people"
	"github.com/agentrq/agentrq-pro/teams/teamentity"
	"github.com/agentrq/agentrq-pro/teams/teammapper"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq-pro/teams/teamrepo"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/audit"
	zlog "github.com/rs/zerolog/log"
)

const (
	// InvitationTTL is how long an invitation can be accepted.
	InvitationTTL = teammodel.InvitationTTL
	// capWindow is the rolling window both invitation caps count in.
	capWindow = 24 * time.Hour
	// tokenBytes is an invitation token's randomness.
	tokenBytes = 32
	// maxEmail is the longest address an invitation goes to.
	maxEmail = 255
	// maxEmails is how many invitations are emailed to one address in a day at
	// most, from all teams. The inviter has the link of any more.
	maxEmails = 3
)

var errGone = teamErr(teamentity.TeamGone, "this invitation is no longer valid: ask for a new one")

// HashToken is how an invitation token is stored: its SHA-256, in hex.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// newToken is 32 random bytes, base64url without padding.
func newToken() string {
	b := make([]byte, tokenBytes)
	_, _ = rand.Read(b) // crypto/rand never fails
	return base64.RawURLEncoding.EncodeToString(b)
}

// cleanEmail is a bare address, as typed ("a@b.c", never "Name <a@b.c>"),
// folded as two are compared.
func cleanEmail(email string) (string, error) {
	email = strings.TrimSpace(email)
	a, err := mail.ParseAddress(email)
	if err != nil || a.Address != email || len(email) > maxEmail {
		return "", teamErr(teamentity.TeamInvalid, "%q is not an email address", email)
	}
	return people.FoldEmail(email), nil
}

// maskEmail keeps an address's first character and its domain:
// "bob@acme.com" is "b***@acme.com".
func maskEmail(email string) string {
	at := strings.LastIndex(email, "@")
	if at < 1 {
		return "***"
	}
	return email[:1] + "***" + email[at:]
}

// link is the page that accepts an invitation. The token is in the fragment,
// which browsers never send, so it stays out of every server's logs.
func (c *controller) link(token string) string {
	return c.baseURL + "/invite#" + token
}

// userName is the account's name, or "" when it cannot be read.
func (c *controller) userName(ctx context.Context, userID int64) string {
	us, _ := c.accounts.Users(ctx, []int64{userID})
	return us[userID].Name
}

// CreateInvitation leaves the caller's membership and the invitee check to
// the repository, which reads both under the team's lock.
func (c *controller) CreateInvitation(ctx context.Context, ch teamentity.TeamChange, email string) (teamentity.CreateTeamInvitationResponse, error) {
	if c.maxInvite <= 0 {
		return teamentity.CreateTeamInvitationResponse{}, teamErr(teamentity.TeamForbidden, "invitations are turned off on this server")
	}
	email, err := cleanEmail(email)
	if err != nil {
		return teamentity.CreateTeamInvitationResponse{}, err
	}
	// Before the change, which holds the database: someone who joins the team
	// meanwhile moves its version, and the change is refused.
	invitee, err := c.invitee(ctx, ch.TeamID, email)
	if err != nil {
		return teamentity.CreateTeamInvitationResponse{}, err
	}
	room, err := c.licenseRoom(ctx, email)
	if err != nil {
		return teamentity.CreateTeamInvitationResponse{}, err
	}
	team, err := c.repo.GetTeam(ctx, ch.TeamID)
	if err != nil {
		return teamentity.CreateTeamInvitationResponse{}, err
	}
	token, now := newToken(), c.now()
	imported, err := c.imported(ctx, ch.TeamID, email)
	if err != nil {
		return teamentity.CreateTeamInvitationResponse{}, err
	}
	inv := teammodel.TeamInvitation{
		ID: c.ids.NextID(), TeamID: ch.TeamID, Email: email, InvitedBy: ch.UserID,
		TokenHash: HashToken(token), ExpiresAt: now.Add(InvitationTTL), CreatedAt: now, Unreserved: !room,
	}
	next, err := c.repo.CreateTeamInvitation(ctx, inv, invitee, ch.Version, now.Add(-capWindow), int64(c.maxInvite), int64(c.maxByUser), c.activity())
	switch {
	case errors.Is(err, teamrepo.ErrAlreadyTeamMember):
		return teamentity.CreateTeamInvitationResponse{}, teamErr(teamentity.TeamConflict, "%s is already in this team", email)
	case errors.Is(err, teamrepo.ErrInvitationCapReached):
		return teamentity.CreateTeamInvitationResponse{}, teamErr(teamentity.TeamThrottled, "this team has reached its limit of %d invitations per day", c.maxInvite)
	case errors.Is(err, teamrepo.ErrUserInvitationCapReached):
		return teamentity.CreateTeamInvitationResponse{}, teamErr(teamentity.TeamThrottled, "you have reached your limit of %d invitations per day across all your teams", c.maxByUser)
	case errors.Is(err, teamrepo.ErrInvitationPending):
		return teamentity.CreateTeamInvitationResponse{}, teamErr(teamentity.TeamConflict, "%s already has a pending invitation to this team", email)
	case err != nil:
		return teamentity.CreateTeamInvitationResponse{}, fromRepo(err)
	}
	c.emit(ctx, teamentity.CountTeamInvite, ch.UserID, 0)
	inviter := c.userName(ctx, ch.UserID)
	rs := teamentity.CreateTeamInvitationResponse{Invitation: invitationEntity(inv, team.Name, inviter), Link: c.link(token), Version: next, Imported: imported}
	if c.mail != nil {
		sends, err := c.repo.CountInvitationEmail(ctx, email, now)
		if err == nil && sends > maxEmails {
			zlog.Info().Int64("invitation", inv.ID).Msg("an address had its team invitation emails for today: the inviter has only the link")
			return rs, nil
		}
		if err == nil {
			err = c.mail(ctx, email, inviteSubject(inviter, team.Name), c.inviteBody(team.Name, token))
		}
		if err == nil {
			rs.EmailSent = true
			c.emit(ctx, teamentity.CountTeamInviteEmailSent, ch.UserID, 0)
			return rs, nil
		}
		c.emit(ctx, teamentity.CountTeamInviteEmailFailed, ch.UserID, 0)
		zlog.Warn().Err(err).Int64("invitation", inv.ID).Msg("team invitation email not sent; the inviter has only the link")
	}
	return rs, nil
}

func inviteSubject(inviter, team string) string {
	if inviter == "" {
		inviter = "Someone"
	}
	return fmt.Sprintf("%s invited you to the %s team on AgentRQ", inviter, team)
}

func (c *controller) inviteBody(team, token string) string {
	return fmt.Sprintf("You are invited to join the %s team on AgentRQ.\n\n"+
		"Open this link and sign in with the account of this email address to accept:\n\n%s\n\n"+
		"The link works once and expires in 7 days.\n", team, c.link(token))
}

func invitationEntity(i teammodel.TeamInvitation, team, inviter string) teamentity.TeamInvitation {
	return teamentity.TeamInvitation{
		ID: i.ID, TeamID: i.TeamID, TeamName: team, Email: i.Email,
		InvitedBy: i.InvitedBy, InvitedByName: inviter, CreatedAt: i.CreatedAt, ExpiresAt: i.ExpiresAt,
	}
}

// invitationEntities names each invitation's team, reading each once, and
// inviter, reading them all at once; one who cannot be read has no name.
func (c *controller) invitationEntities(ctx context.Context, rows []teammodel.TeamInvitation) ([]teamentity.TeamInvitation, error) {
	teams, names, inviters := map[int64]string{}, make([]string, len(rows)), make([]people.Person, len(rows))
	for i, inv := range rows {
		inviters[i] = people.Person{ID: inv.InvitedBy, Name: &names[i]}
	}
	_ = c.users.Name(ctx, inviters)
	out := make([]teamentity.TeamInvitation, len(rows))
	for i, inv := range rows {
		if _, ok := teams[inv.TeamID]; !ok {
			t, err := c.repo.GetTeam(ctx, inv.TeamID)
			if err != nil {
				return nil, err
			}
			teams[inv.TeamID] = t.Name
		}
		out[i] = invitationEntity(inv, teams[inv.TeamID], names[i])
	}
	return out, nil
}

func (c *controller) ListTeamInvitations(ctx context.Context, userID, teamID int64) (teamentity.TeamInvitations, error) {
	if err := c.member(ctx, userID, teamID); err != nil {
		return teamentity.TeamInvitations{}, err
	}
	rows, err := c.repo.ListTeamInvitations(ctx, teamID, c.now())
	if err != nil {
		return teamentity.TeamInvitations{}, err
	}
	invs, err := c.invitationEntities(ctx, rows)
	if err != nil {
		return teamentity.TeamInvitations{}, err
	}
	from, err := c.repo.ListImportedMembers(ctx, teamID, c.now())
	if err != nil {
		return teamentity.TeamInvitations{}, err
	}
	imported := make([]teamentity.ImportedMember, len(from))
	for i, m := range from {
		imported[i] = teammapper.FromImportedMemberModelToEntity(m)
	}
	v, err := c.version(ctx, teamID)
	return teamentity.TeamInvitations{Invitations: invs, Imported: imported, Version: v}, err
}

// imported is who an imported file of the team says the address is.
func (c *controller) imported(ctx context.Context, teamID int64, email string) (teamentity.ImportedMember, error) {
	m, err := c.repo.ImportedMember(ctx, teamID, email, c.now())
	return teammapper.FromImportedMemberModelToEntity(m), err
}

// RevokeInvitation leaves the caller's membership to the repository, which
// reads it under the team's lock.
func (c *controller) RevokeInvitation(ctx context.Context, ch teamentity.TeamChange, invitationID int64) (int64, error) {
	next, err := c.repo.RevokeTeamInvitation(ctx, ch.TeamID, ch.UserID, ch.Version, invitationID, c.activity())
	if err != nil {
		return next, fromRepo(err)
	}
	c.emit(ctx, teamentity.CountTeamInviteRevoke, ch.UserID, 0)
	return next, nil
}

// expirySweepBatch is the most expired invitations one sweep counts; the
// next sweep takes the rest.
const expirySweepBatch = 500

// CountExpiredInvitations emits one team_invite_expire, as its inviter, for
// each invitation that reached its expiry unaccepted and not revoked before
// it. The repository marks each once, so instances sweeping together never
// count one twice.
func (c *controller) CountExpiredInvitations(ctx context.Context) (int, error) {
	total := 0
	for {
		rows, err := c.repo.MarkExpiredTeamInvitations(ctx, c.now(), expirySweepBatch)
		for _, inv := range rows {
			c.emit(ctx, teamentity.CountTeamInviteExpire, inv.InvitedBy, 0)
		}
		total += len(rows)
		if err != nil || len(rows) < expirySweepBatch {
			return total, err
		}
	}
}

// myEmail is the account's email, folded.
func (c *controller) myEmail(ctx context.Context, userID int64) (string, error) {
	us, err := c.accounts.Users(ctx, []int64{userID})
	if err != nil {
		return "", err
	}
	me, ok := us[userID]
	if !ok {
		return "", addon.ErrNotFound
	}
	return people.FoldEmail(me.Email), nil
}

// invited is whether the invitation, whose token the caller has, is to their
// folded address. One made before addresses were folded so has it in lower case.
func invited(inv teammodel.TeamInvitation, email string) bool {
	return email == inv.Email || people.LowerEmail(email) == inv.Email
}

func (c *controller) ListMyInvitations(ctx context.Context, userID int64) ([]teamentity.TeamInvitation, error) {
	email, err := c.myEmail(ctx, userID)
	if err != nil {
		return nil, err
	}
	if email == "" {
		return []teamentity.TeamInvitation{}, nil
	}
	rows, err := c.repo.ListInvitationsForEmail(ctx, email, c.now())
	if err != nil {
		return nil, err
	}
	out, err := c.invitationEntities(ctx, rows)
	for i := range out {
		if err == nil {
			out[i].Imported, err = c.imported(ctx, out[i].TeamID, email)
		}
	}
	return out, err
}

// open is nil when the invitation can still be accepted.
func (c *controller) open(inv teammodel.TeamInvitation) error {
	if inv.AcceptedAt != nil || inv.RevokedAt != nil || !c.now().Before(inv.ExpiresAt) {
		return errGone
	}
	return nil
}

// inviterIsMember is errGone when the inviter is no longer in the team, as
// accepting would find.
func (c *controller) inviterIsMember(ctx context.Context, inv teammodel.TeamInvitation) error {
	if err := c.member(ctx, inv.InvitedBy, inv.TeamID); !errors.Is(err, addon.ErrNotFound) {
		return err
	}
	return errGone
}

// byToken is the invitation the token belongs to; addon.ErrNotFound when none
// does.
func (c *controller) byToken(ctx context.Context, token string) (teammodel.TeamInvitation, error) {
	if token == "" {
		return teammodel.TeamInvitation{}, addon.ErrNotFound
	}
	return c.repo.GetTeamInvitationByTokenHash(ctx, HashToken(token))
}

func (c *controller) PreviewInvitation(ctx context.Context, userID int64, token string) (teamentity.TeamInvitationPreview, error) {
	inv, err := c.byToken(ctx, token)
	if err != nil {
		return teamentity.TeamInvitationPreview{}, err
	}
	if err := c.open(inv); err != nil {
		return teamentity.TeamInvitationPreview{}, err
	}
	if err := c.inviterIsMember(ctx, inv); err != nil {
		return teamentity.TeamInvitationPreview{}, err
	}
	team, err := c.repo.GetTeam(ctx, inv.TeamID)
	if err != nil {
		return teamentity.TeamInvitationPreview{}, err
	}
	email, err := c.myEmail(ctx, userID)
	if err != nil {
		return teamentity.TeamInvitationPreview{}, err
	}
	var imported teamentity.ImportedMember
	if invited(inv, email) {
		if imported, err = c.imported(ctx, inv.TeamID, inv.Email); err != nil {
			return teamentity.TeamInvitationPreview{}, err
		}
	}
	return teamentity.TeamInvitationPreview{
		Imported: imported,
		TeamID:   team.ID, TeamName: team.Name, InvitedByName: c.userName(ctx, inv.InvitedBy),
		Email: maskEmail(inv.Email), EmailMatches: invited(inv, email), ExpiresAt: inv.ExpiresAt,
	}, nil
}

func (c *controller) AcceptInvitation(ctx context.Context, userID int64, token string) (teamentity.Team, error) {
	inv, err := c.byToken(ctx, token)
	if err != nil {
		return teamentity.Team{}, err
	}
	if err := c.open(inv); err != nil {
		return teamentity.Team{}, err
	}
	email, err := c.myEmail(ctx, userID)
	if err != nil {
		return teamentity.Team{}, err
	}
	if !invited(inv, email) {
		return teamentity.Team{}, teamErr(teamentity.TeamForbidden, "this invitation is for %s: sign in with that account", maskEmail(inv.Email))
	}
	return c.accept(ctx, userID, inv)
}

// mine is the invitation to the account's email; addon.ErrNotFound when it is
// someone else's, or there is none.
func (c *controller) mine(ctx context.Context, userID, invitationID int64) (teammodel.TeamInvitation, error) {
	inv, err := c.repo.GetTeamInvitation(ctx, invitationID)
	if err != nil {
		return inv, err
	}
	email, err := c.myEmail(ctx, userID)
	if err != nil {
		return inv, err
	}
	if email != inv.Email {
		return inv, addon.ErrNotFound
	}
	return inv, nil
}

func (c *controller) AcceptInvitationByID(ctx context.Context, userID, invitationID int64) (teamentity.Team, error) {
	inv, err := c.mine(ctx, userID, invitationID)
	if err != nil {
		return teamentity.Team{}, err
	}
	if err := c.open(inv); err != nil {
		return teamentity.Team{}, err
	}
	return c.accept(ctx, userID, inv)
}

// accept joins the account to the invitation's team, unless already in it.
func (c *controller) accept(ctx context.Context, userID int64, inv teammodel.TeamInvitation) (teamentity.Team, error) {
	imported, err := c.imported(ctx, inv.TeamID, inv.Email)
	if err != nil {
		return teamentity.Team{}, err
	}
	act := c.activity()
	member := teammodel.TeamMember{ID: c.ids.NextID(), TeamID: inv.TeamID, UserID: userID, CreatedAt: act.CreatedAt, UpdatedAt: act.CreatedAt}
	if err := c.repo.AcceptTeamInvitation(ctx, inv.ID, member, act.CreatedAt, int64(c.maxTeams), act); err != nil {
		if errors.Is(err, teamrepo.ErrInvitationNotPending) {
			return teamentity.Team{}, errGone
		}
		return teamentity.Team{}, c.teamCap(err)
	}
	c.emit(ctx, teamentity.CountTeamJoin, userID, 0)
	// Audited here, once the membership is in, so a failed read below cannot
	// leave it unrecorded; by token or by id alike.
	auditInvitation(ctx, teamentity.AuditTeamInvitationAccept, inv, imported)
	return c.GetTeam(ctx, userID, inv.TeamID)
}

func (c *controller) DeclineInvitation(ctx context.Context, userID, invitationID int64) error {
	inv, err := c.mine(ctx, userID, invitationID)
	if err != nil {
		return err
	}
	if inv.AcceptedAt != nil || inv.RevokedAt != nil {
		return errGone
	}
	act := c.activity()
	act.ActorUserID = userID
	err = c.repo.DeclineTeamInvitation(ctx, inv.TeamID, inv.ID, act)
	if errors.Is(err, teamrepo.ErrInvitationNotPending) {
		return errGone
	}
	if err != nil {
		return err
	}
	c.emit(ctx, teamentity.CountTeamInviteDecline, userID, 0)
	auditInvitation(ctx, teamentity.AuditTeamInvitationDecline, inv, teamentity.ImportedMember{})
	return nil
}

// auditInvitation writes the audit line of the signed-in person's answer to
// inv, naming the team it opens or keeps shut, and the import that has their
// address, if any.
func auditInvitation(ctx context.Context, a audit.Action, inv teammodel.TeamInvitation, imported teamentity.ImportedMember) {
	line := audit.SuccessFromContext(ctx, a).Str("team_id", monoflake.ID(inv.TeamID).String()).
		Str("invitation_id", monoflake.ID(inv.ID).String())
	if imported.JobID != 0 {
		line = line.Str("job_id", monoflake.ID(imported.JobID).String())
	}
	line.Msg("team access changed")
}

// accountAt is the id of the account with the address, in any case, or 0.
func (c *controller) accountAt(ctx context.Context, email string) (int64, error) {
	u, err := c.accounts.UserByEmail(ctx, email)
	if errors.Is(err, addon.ErrNotFound) {
		return 0, nil
	}
	return u.ID, err
}

// invitee is the id of the account an invitation to the address is for, or 0.
// Two accounts may have one address in different cases: the one in the team is
// it, whichever the host answers.
func (c *controller) invitee(ctx context.Context, teamID int64, email string) (int64, error) {
	id, err := c.accountAt(ctx, email)
	if err != nil {
		return 0, err
	}
	// Read without an account too, or the time it takes would tell.
	members, err := c.repo.ListTeamMembers(ctx, teamID)
	if err != nil {
		return 0, fromRepo(err)
	}
	everyone := make([]people.Person, len(members))
	for i := range members {
		everyone[i] = people.Person{ID: members[i].UserID, Email: &members[i].Email}
	}
	if err := c.users.Name(ctx, everyone); err != nil {
		return 0, err
	}
	for _, m := range members {
		if strings.EqualFold(m.Email, email) {
			return m.UserID, nil
		}
	}
	return id, nil
}

// licenseRoom is whether the server's license has an account left for the
// address: not when they are all taken, or held by open invitations. It does
// not ask whether the address has one already, which then needs none, and the
// inviter is not told: either would tell which addresses have an account.
// Somebody new who finds no room is told as they sign in.
func (c *controller) licenseRoom(ctx context.Context, email string) (bool, error) {
	seats, err := c.accounts.Seats(ctx)
	if err != nil {
		return false, err
	}
	if seats.Max <= 0 {
		return true, nil
	}
	invited, err := c.repo.InvitedEmails(ctx, c.now())
	if err != nil {
		return false, fromRepo(err)
	}
	invited = slices.DeleteFunc(invited, func(e string) bool { return e == email })
	free := int64(seats.Max) - seats.Taken
	// An invited address that has an account by now holds no other seat.
	// They are looked up one by one, as the host reads them, and only while
	// those left could fill the license.
	for ; free > 0 && int64(len(invited)) >= free; invited = invited[1:] {
		id, err := c.accountAt(ctx, invited[0])
		if err != nil {
			return false, err
		}
		if id == 0 {
			free--
		}
	}
	return free > 0, nil
}
