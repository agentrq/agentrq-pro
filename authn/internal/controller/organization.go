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
	// ErrRootOne is another organization for root, who could not work in it.
	ErrRootOne err = "root works on its own account alone, so it has one organization"
)

// Unsubscribed is another organization for somebody who has one without a
// plan, while one can be bought.
type Unsubscribed struct {
	AccountID int64
	Name      string
}

func (u Unsubscribed) Error() string {
	return fmt.Sprintf("your organization %q has no subscription: subscribe for it, or delete it, before you create another", u.Name)
}

// ErrTooManyOwn is one more organization for somebody who has as many as a
// person may.
var ErrTooManyOwn = err(fmt.Sprintf("you have %d organizations of your own, the most one user may have: delete one to create another", entity.MaxOwn))

const (
	// ActionOrganizationCreate counts a person's organization made as they
	// sign in or work; those a start makes are in its log line.
	ActionOrganizationCreate = "organization_create"
	// AuditOrganizationCreate is its audit line.
	AuditOrganizationCreate audit.Action = "organization.create"
)

// Telemetry are the actions the add-on counts.
var Telemetry = []addon.TelemetryAction{{Name: ActionOrganizationCreate}, {Name: ActionInvitationCreate}, {Name: ActionInvitationAccept}, {Name: ActionMemberRemove}, {Name: ActionRename}, {Name: ActionOrganizationDelete}, {Name: ActionWorkspaceMove}}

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
		// Create makes a person an organization, and answers it with their
		// account in it. With no name it is their own, made when they have
		// none. With one it is that too for whoever has none, and else another
		// beside it: ErrName, ErrInvitingOff, ErrRootOne or ErrTooManyOwn.
		Create(ctx context.Context, personID int64, name string) (accountID int64, org entity.Organization, err error)
		// CanCreate is whether a person may make one now, and when one of theirs
		// without a plan is why not, that one. IDOf is asked before
		// it, which makes their own when one is due.
		CanCreate(ctx context.Context, personID int64) (bool, entity.Workplace, error)
		// StartsIn is the account a person starts on as they sign in: their
		// own if it can work, else the first they joined that can.
		StartsIn(ctx context.Context, personID int64) (accountID int64, err error)
		// Workplaces are the accounts a person can work on, their Personal one
		// first.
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
// admin. Another organization begins as one, with a name.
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
		id, _, err := o.create(ctx, userID, "", func(repository.Repository) error { return nil })
		return id, err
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
	id, _, err := o.create(ctx, userID, "", func(tx repository.Repository) error {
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
// called name unless that is "". It answers its id, and whether this made it.
func (o *organizations) create(ctx context.Context, userID int64, name string, first func(tx repository.Repository) error) (int64, bool, error) {
	p := o.personal(userID)
	p.Name = cmp.Or(name, p.Name)
	created, err := createPersonal(ctx, o.Repository, p, first)
	if errors.Is(err, repository.ErrNotFound) {
		return 0, false, ErrNoAccount
	}
	if err != nil {
		return 0, false, err
	}
	// Read again: another request may have made it first.
	id, err := o.Repository.GetPersonalID(ctx, userID)
	if err != nil {
		return 0, false, err
	}
	if created {
		o.made(ctx, userID, id, "a Personal organization was created")
	}
	return id, created, nil
}

// made counts an organization a person made, with what the log says of it.
func (o *organizations) made(ctx context.Context, userID, id int64, says string) {
	o.Count(ctx, addon.Count{Action: ActionOrganizationCreate, UserID: userID, Actor: "human"})
	audit.SuccessFromContext(ctx, AuditOrganizationCreate).Str("user_id", monoflake.ID(userID).String()).
		Str("organization_id", monoflake.ID(id).String()).Msg(says)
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

func (o *organizations) Create(ctx context.Context, personID int64, typed string) (int64, entity.Organization, error) {
	none := entity.Organization{}
	name, ok := "", true
	if typed != "" {
		if name, ok = entity.CleanName(typed); !ok {
			return 0, none, ErrName
		}
	}
	accountID := personID
	_, err := o.Repository.GetPersonalID(ctx, personID)
	switch {
	case errors.Is(err, repository.ErrNotFound):
		var created bool
		// One whose Personal organization is gone may have others.
		_, created, err = o.create(ctx, personID, name, func(tx repository.Repository) error {
			// Before the count: SQLite refuses a write after a read that another
			// write has overtaken.
			if err := tx.HoldWrites(ctx); err != nil {
				return err
			}
			return mayOwn(ctx, tx, personID)
		})
		// Another request made their own meanwhile: this one is another then.
		if err == nil && !created && name != "" {
			accountID, err = o.found(ctx, personID, name)
		}
	case err == nil && name != "":
		accountID, err = o.found(ctx, personID, name)
	}
	if err != nil {
		return 0, none, err
	}
	org, err := o.Of(ctx, accountID)
	return accountID, org, err
}

// found makes a person another organization beside their Personal one, with an
// account of its own there, which it answers.
func (o *organizations) found(ctx context.Context, personID int64, name string) (int64, error) {
	if !o.Inviting {
		return 0, ErrInvitingOff
	}
	if personID == addon.RootAccountID {
		return 0, ErrRootOne
	}
	org := o.personal(personID)
	org.Name = name
	accountID := o.NextID()
	row := mapper.FoundedToModel(org, accountID)
	err := o.Repository.Transaction(ctx, func(tx repository.Repository) error {
		if err := tx.HoldWrites(ctx); err != nil {
			return err
		}
		own, err := tx.GetPersonalID(ctx, personID)
		if err != nil {
			return err
		}
		// Whoever else makes them one holds this too, and so does the deletion
		// of their account: the count below misses nothing.
		there, err := tx.HoldOrganization(ctx, own)
		if err != nil {
			return err
		}
		if !there {
			return ErrNoOrganization
		}
		accounts, err := tx.CountAccounts(ctx, personID)
		if err != nil {
			return err
		}
		if accounts == 0 {
			return ErrNoAccount
		}
		if err := mayOwn(ctx, tx, personID); err != nil {
			return err
		}
		if _, err := tx.CreateMember(ctx, row.Member); err != nil {
			return err
		}
		if err := tx.CreateOrganization(ctx, row.Organization); err != nil {
			return err
		}
		return tx.TellNew(ctx, row.Organization.ID)
	})
	if err != nil {
		return 0, err
	}
	o.made(ctx, personID, row.Organization.ID, "an organization was created")
	return accountID, nil
}

// mayOwn is nil when the person may make one organization of their own more:
// ErrTooManyOwn or Unsubscribed when not. In a transaction that holds them, of
// two who ask at once the second sees what the first made.
func mayOwn(ctx context.Context, r repository.Repository, personID int64) error {
	all, err := r.ListOwn(ctx, personID)
	if err != nil {
		return err
	}
	own := slices.DeleteFunc(all, func(o model.Own) bool { return o.Deleted })
	if len(own) >= entity.MaxOwn {
		return ErrTooManyOwn
	}
	for _, o := range own {
		none, err := r.IsUnsubscribed(ctx, o.AccountID)
		if err != nil {
			return err
		}
		if none {
			org, err := r.GetOrganization(ctx, o.OrganizationID)
			if err != nil {
				return err
			}
			return Unsubscribed{AccountID: o.AccountID, Name: org.Name}
		}
	}
	return nil
}

func (o *organizations) CanCreate(ctx context.Context, personID int64) (bool, entity.Workplace, error) {
	// Their own they can always make, inviting or not.
	none, err := o.Repository.HasNone(ctx, personID)
	if err != nil || !none && (!o.Inviting || personID == addon.RootAccountID) {
		return false, entity.Workplace{}, err
	}
	err = mayOwn(ctx, o.Repository, personID)
	var without Unsubscribed
	switch {
	case errors.As(err, &without):
		return false, entity.Workplace{AccountID: without.AccountID, Name: without.Name}, nil
	case errors.Is(err, ErrTooManyOwn):
		return false, entity.Workplace{}, nil
	}
	return err == nil, entity.Workplace{}, err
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
		ids[i] = j.OwnerID
	}
	owners, err := o.People.People(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]entity.Workplace, 0, len(joined))
	for _, j := range joined {
		// One whose owner is being deleted is no place to work any more.
		theirs := j.OwnerID == personID
		if owner, there := owners[j.OwnerID]; there || theirs {
			place := mapper.JoinedToEntity(j).NamedFor(theirs, owner)
			place.Founder = theirs
			out = append(out, place)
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
