// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/mustafaturan/monoflake"
	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/authn/internal/mapper"
	"github.com/agentrq/agentrq-pro/authn/internal/model"
	"github.com/agentrq/agentrq-pro/authn/internal/repository"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/audit"
)

const (
	// ErrNoAccount is a person whose account is not there, or was deleted.
	ErrNoAccount err = "no such account"
	// ErrReadResets is a start that could not read which accounts got a new
	// id.
	ErrReadResets err = "read the account id resets"
	// ErrMoveMembers is a start that could not move those accounts' rows.
	ErrMoveMembers err = "move the memberships by the account id resets"
	// ErrPersonal is a start that could not give everyone their organization.
	ErrPersonal err = "give every account its Personal organization"
	// ErrNoOrganization is a guest, who has no organization of their own.
	ErrNoOrganization err = "you have no organization of your own"
)

const (
	// ActionOrganizationCreate counts a person's organization made as they
	// sign in or work; those a start makes are in its log line.
	ActionOrganizationCreate = "organization_create"
	// AuditOrganizationCreate is its audit line.
	AuditOrganizationCreate audit.Action = "organization.create"
)

// Telemetry are the actions the add-on counts.
var Telemetry = []addon.TelemetryAction{{Name: ActionOrganizationCreate}, {Name: ActionInvitationCreate}, {Name: ActionInvitationAccept}, {Name: ActionMemberRemove}, {Name: ActionRename}, {Name: ActionOrganizationDelete}}

type (
	// Organizations knows which organization a person works in.
	Organizations interface {
		// IDOf is the id of the organization a person works in, their
		// Personal one, which is made when they have none: ErrNoAccount when
		// there is no such account, and ErrNoOrganization for a guest, who has
		// none on purpose.
		IDOf(ctx context.Context, userID int64) (int64, error)
		// Of is that organization, with its people.
		Of(ctx context.Context, userID int64) (entity.Organization, error)
		// WorksOn is whether personID may work on accountID, as the database
		// has it now: somebody removed may not at once. An error is no answer.
		WorksOn(ctx context.Context, personID, accountID int64) (bool, error)
		// Admin is whether they are an admin of its organization, read the
		// same way.
		Admin(ctx context.Context, personID, accountID int64) (bool, error)
		// Shared is whether anybody besides the account accountID can work on
		// it, as the database has it now: an invitation not yet answered is
		// nobody. An error is no answer.
		Shared(ctx context.Context, accountID int64) (bool, error)
		// Welcome gives who signs in their own organization. Somebody new who
		// comes with an invitation, if not 0, has none until they answer it.
		Welcome(ctx context.Context, personID, invitationID int64) error
		// Settle gives a guest who did not answer yet their own: they answered,
		// and joined nobody.
		Settle(ctx context.Context, personID int64) error
		// HasNone is whether a person has none of their own on purpose, and so
		// cannot work on their own account. IDOf is asked before it, which
		// makes one that is due.
		HasNone(ctx context.Context, personID int64) (bool, error)
		// Create gives a person their own when they have none, and answers it.
		Create(ctx context.Context, personID int64) (entity.Organization, error)
		// StartsIn is the account a person starts on as they sign in: their
		// own if it can work, else the first they joined that can.
		StartsIn(ctx context.Context, personID int64) (accountID int64, err error)
		// Workplaces are the accounts a person can work on, their own first.
		Workplaces(ctx context.Context, personID int64) ([]entity.Workplace, error)
		// CatchUp gives every account its Personal organization, once the
		// rows of an account that got another id have followed it. A start
		// that cannot must not go on.
		CatchUp(ctx context.Context) error
	}

	// People finds accounts by id; one that is not there is left out.
	People interface {
		People(ctx context.Context, ids []int64) (map[int64]entity.Account, error)
	}

	// OrganizationsParams are what NewOrganizations makes an Organizations
	// from.
	OrganizationsParams struct {
		Repository repository.Repository
		People     People
		// NextID, Count and AccountIDResets are the server's, as addon.Host
		// has them.
		NextID          func() int64
		Count           func(ctx context.Context, c addon.Count)
		AccountIDResets func(ctx context.Context, since time.Time) ([]addon.AccountIDReset, error)
		// LicenseType is the type of the license the add-on runs on.
		LicenseType entity.LicenseType
		// HasPlans is whether another add-on has the plans, which are not told
		// here then. Without one everybody works on the server's license. The
		// plan in the row is what everybody began with, and is never told.
		HasPlans func() bool
		// Inviting is whether anybody is invited on this server.
		Inviting bool
		// Closed are the accounts that cannot work for want of a plan.
		Closed func(ctx context.Context) ([]int64, error)
	}

	organizations struct{ OrganizationsParams }
)

// NewOrganizations is an Organizations on p.
func NewOrganizations(p OrganizationsParams) Organizations { return &organizations{p} }

// personal is a new Personal organization for the account, which is its
// admin.
func (o *organizations) personal(userID int64) entity.Organization {
	return entity.NewPersonal(o.NextID(), userID, time.Now().UTC())
}

func (o *organizations) IDOf(ctx context.Context, userID int64) (int64, error) {
	id, err := o.Repository.GetPersonalID(ctx, userID)
	if !errors.Is(err, repository.ErrNotFound) {
		return id, err
	}
	g, err := o.Repository.GetGuest(ctx, userID)
	if errors.Is(err, repository.ErrNotFound) {
		return o.create(ctx, userID, func(repository.Repository) error { return nil })
	}
	if err != nil {
		return 0, err
	}
	if g.InvitationID == 0 {
		return 0, ErrNoOrganization
	}
	if o.Inviting {
		if open, err := o.Repository.HasInvitation(ctx, g.InvitationID); err != nil || open {
			return 0, cmp.Or(err, error(ErrNoOrganization))
		}
	}
	return o.settle(ctx, userID)
}

// settle makes a guest's own, unless they said yes at the same moment.
func (o *organizations) settle(ctx context.Context, userID int64) (int64, error) {
	id, err := o.create(ctx, userID, func(tx repository.Repository) error {
		undecided, err := tx.DeleteUndecided(ctx, userID)
		if err == nil && !undecided {
			err = ErrNoOrganization
		}
		return err
	})
	if !errors.Is(err, ErrNoOrganization) {
		return id, err
	}
	// Another request may have made it first.
	id, err = o.Repository.GetPersonalID(ctx, userID)
	if errors.Is(err, repository.ErrNotFound) {
		err = ErrNoOrganization
	}
	return id, err
}

// create makes a person's own organization after first, in one transaction,
// and answers its id.
func (o *organizations) create(ctx context.Context, userID int64, first func(tx repository.Repository) error) (int64, error) {
	created, err := createPersonal(ctx, o.Repository, o.personal(userID), first)
	if errors.Is(err, repository.ErrNotFound) {
		return 0, ErrNoAccount
	}
	if err != nil {
		return 0, err
	}
	// Read again: another request may have made it first.
	id, err := o.Repository.GetPersonalID(ctx, userID)
	if err != nil {
		return 0, err
	}
	if created {
		o.Count(ctx, addon.Count{Action: ActionOrganizationCreate, UserID: userID, Actor: "human"})
		audit.SuccessFromContext(ctx, AuditOrganizationCreate).Str("user_id", monoflake.ID(userID).String()).
			Str("organization_id", monoflake.ID(id).String()).Msg("a Personal organization was created")
	}
	return id, nil
}

func (o *organizations) Welcome(ctx context.Context, personID, invitationID int64) error {
	if _, err := o.Repository.GetPersonalID(ctx, personID); !errors.Is(err, repository.ErrNotFound) {
		return err
	}
	if invitationID != 0 {
		return o.Repository.SaveGuest(ctx, model.Guest{ID: personID, CreatedAt: time.Now().UTC(), InvitationID: invitationID})
	}
	if err := o.Settle(ctx, personID); err != nil {
		return err
	}
	if _, err := o.IDOf(ctx, personID); !errors.Is(err, ErrNoOrganization) {
		return err
	}
	return nil
}

func (o *organizations) Settle(ctx context.Context, personID int64) error {
	g, err := o.Repository.GetGuest(ctx, personID)
	if errors.Is(err, repository.ErrNotFound) || err == nil && g.InvitationID == 0 {
		return nil
	}
	if err == nil {
		_, err = o.settle(ctx, personID)
	}
	if errors.Is(err, ErrNoOrganization) {
		return nil // they said yes meanwhile
	}
	return err
}

func (o *organizations) HasNone(ctx context.Context, personID int64) (bool, error) {
	return o.Repository.HasNone(ctx, personID)
}

func (o *organizations) Create(ctx context.Context, personID int64) (entity.Organization, error) {
	if _, err := o.create(ctx, personID, func(repository.Repository) error { return nil }); err != nil {
		return entity.Organization{}, err
	}
	return o.Of(ctx, personID)
}

func (o *organizations) StartsIn(ctx context.Context, personID int64) (int64, error) {
	places, err := o.Workplaces(ctx, personID)
	if err != nil {
		return 0, err
	}
	// Nowhere: it is for the server to say so, on their own account.
	if len(places) == 0 {
		return personID, nil
	}
	if len(places) == 1 {
		return places[0].AccountID, nil
	}
	closed, err := o.Closed(ctx)
	if err != nil {
		return 0, err
	}
	for _, p := range places {
		// The server never closes root's, whatever the list says.
		if p.AccountID == addon.RootAccountID || !slices.Contains(closed, p.AccountID) {
			return p.AccountID, nil
		}
	}
	return places[0].AccountID, nil
}

func (o *organizations) Of(ctx context.Context, userID int64) (entity.Organization, error) {
	id, err := o.IDOf(ctx, userID)
	if err != nil {
		return entity.Organization{}, err
	}
	org, err := o.Repository.GetOrganization(ctx, id)
	if errors.Is(err, repository.ErrNotFound) {
		return entity.Organization{}, ErrNoAccount // deleted
	}
	if err != nil {
		return entity.Organization{}, err
	}
	members, err := o.Repository.ListMembers(ctx, id)
	if err != nil {
		return entity.Organization{}, err
	}
	ids := make([]int64, len(members))
	for i, m := range members {
		ids[i] = m.UserID
	}
	people, err := o.People.People(ctx, ids)
	if err != nil {
		return entity.Organization{}, err
	}
	out := mapper.OrganizationToEntity(org, members, people)
	out.Plan, out.LicenseType = entity.PlanLicensed, o.LicenseType
	if o.HasPlans() {
		out.Plan, out.LicenseType = entity.PlanUnknown, entity.LicenseUnknown
	}
	return out, nil
}

func (o *organizations) WorksOn(ctx context.Context, personID, accountID int64) (bool, error) {
	return o.Repository.HasMember(ctx, personID, accountID)
}

func (o *organizations) Admin(ctx context.Context, personID, accountID int64) (bool, error) {
	return o.Repository.HasAdmin(ctx, personID, accountID)
}

func (o *organizations) Shared(ctx context.Context, accountID int64) (bool, error) {
	return o.Repository.HasOthers(ctx, accountID)
}

func (o *organizations) Workplaces(ctx context.Context, personID int64) ([]entity.Workplace, error) {
	// Their own is there from now on, should this be their first request.
	if _, err := o.IDOf(ctx, personID); err != nil && !errors.Is(err, ErrNoOrganization) {
		return nil, err
	}
	joined, err := o.Repository.ListJoined(ctx, personID)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, len(joined))
	for i, j := range joined {
		ids[i] = j.AccountID
	}
	owners, err := o.People.People(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]entity.Workplace, 0, len(joined))
	for _, j := range joined {
		// One whose account is being deleted is no place to work any more.
		if owner, there := owners[j.AccountID]; there || j.AccountID == personID {
			out = append(out, mapper.JoinedToEntity(j).NamedFor(personID, owner))
		}
	}
	return out, nil
}

func (o *organizations) CatchUp(ctx context.Context) error {
	resets, err := o.AccountIDResets(ctx, time.Time{})
	if err != nil {
		return fmt.Errorf("%w: %w", ErrReadResets, err)
	}
	if err := MoveAccounts(ctx, o.Repository, mapper.ResetsToEntity(resets)); err != nil {
		return fmt.Errorf("%w: %w", ErrMoveMembers, err)
	}
	c, err := CreateMissingPersonal(ctx, o.Repository, o.personal)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrPersonal, err)
	}
	zlog.Info().Int64("accounts", c.Accounts).Int64("organizations", c.Organizations).Int64("admins", c.Members).Int64("created", c.Created).
		Msg("[authn] every account but the guests has its Personal organization")
	return nil
}
