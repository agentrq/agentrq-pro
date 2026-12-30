// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package mapper turns what one layer of the sign-in add-on holds into what
// the next one takes.
package mapper

import (
	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/authn/internal/license"
	"github.com/agentrq/agentrq-pro/authn/internal/model"
	"github.com/agentrq/agentrq-pro/authn/internal/view"
)

// PlanToModel is how the plan is stored; 0, which no plan is, for an unknown
// one.
func PlanToModel(p entity.Plan) model.Plan {
	switch p {
	case entity.PlanFree:
		return model.PlanFree
	}
	return 0
}

// PlanToEntity is the plan a row holds.
func PlanToEntity(p model.Plan) entity.Plan {
	switch p {
	case model.PlanFree:
		return entity.PlanFree
	}
	return entity.PlanUnknown
}

// LicenseTypeToEntity is the type a license key names.
func LicenseTypeToEntity(t string) entity.LicenseType {
	switch t {
	case license.Commercial:
		return entity.LicenseCommercial
	case license.NonCommercial:
		return entity.LicenseNoncommercial
	}
	return entity.LicenseUnknown
}

// RoleToModel is how the role is stored; 0, which no role is, for an unknown
// one.
func RoleToModel(r entity.Role) model.Role {
	switch r {
	case entity.RoleAdmin:
		return model.RoleAdmin
	case entity.RoleMember:
		return model.RoleMember
	}
	return 0
}

// RoleToEntity is the role a row holds.
func RoleToEntity(r model.Role) entity.Role {
	switch r {
	case model.RoleAdmin:
		return entity.RoleAdmin
	case model.RoleMember:
		return entity.RoleMember
	}
	return entity.RoleUnknown
}

// PersonalToModel is how a Personal organization with its one member is
// stored: the membership under the account's own id, which marks it as the
// person's default.
func PersonalToModel(o entity.Organization) model.Personal {
	owner := o.Members[0]
	return model.Personal{
		Organization: model.Organization{ID: o.ID, CreatedAt: o.CreatedAt, UpdatedAt: o.CreatedAt, Name: o.Name, Plan: PlanToModel(o.Plan)},
		Member:       model.Member{ID: owner.Account.ID, CreatedAt: o.CreatedAt, OrganizationID: o.ID, UserID: owner.Account.ID, Role: RoleToModel(owner.Role)},
	}
}

// FoundedToModel is how an organization somebody makes beside their Personal
// one is stored: the membership under an account of its own, marked as the
// founder's.
func FoundedToModel(o entity.Organization, accountID int64) model.Personal {
	row := PersonalToModel(o)
	row.Member.ID, row.Member.Founded = accountID, true
	return row
}

// OrganizationToEntity is an organization and its members, each with the
// account accounts has for them.
func OrganizationToEntity(o model.Organization, members []model.Member, accounts map[int64]entity.Account) entity.Organization {
	out := entity.Organization{ID: o.ID, Name: o.Name, Plan: PlanToEntity(o.Plan), CreatedAt: o.CreatedAt, Members: make([]entity.Member, len(members))}
	for i, m := range members {
		a := accounts[m.UserID]
		a.ID = m.UserID
		out.Members[i] = entity.Member{Account: a, Role: RoleToEntity(m.Role), JoinedAt: m.CreatedAt, Founder: m.ID == m.UserID || m.Founded}
	}
	return out
}

// OrganizationToView is an organization as the API answers it.
func OrganizationToView(o entity.Organization) view.OrganizationResponse {
	out := view.Organization{
		ID: monoflake.ID(o.ID).String(), Name: o.Name, Unnamed: o.Unnamed, Plan: o.Plan.String(), LicenseType: o.LicenseType.String(),
		InvitePeople: o.Inviting, People: o.In + o.Invited, Invited: o.Invited, Seats: o.Seats, SeatsUnknown: o.SeatsUnknown, Ordered: o.Ordered, Members: make([]view.Member, len(o.Members)),
		Deletable: o.Deletable,
	}
	for i, m := range o.Members {
		out.Members[i] = view.Member{
			UserID: monoflake.ID(m.Account.ID).String(), Name: m.Account.Name, Email: m.Account.Email,
			Picture: m.Account.Picture, Role: m.Role.String(), Founder: m.Founder, JoinedAt: m.JoinedAt.UTC(),
		}
	}
	return view.OrganizationResponse{Organization: out}
}

// JoinedToEntity is the account that a membership has a person work on.
func JoinedToEntity(j model.Joined) entity.Workplace {
	return entity.Workplace{AccountID: j.AccountID, Name: j.Name, Role: RoleToEntity(j.Role)}
}

// WorkplacesToView are the accounts a person can work on as the API answers
// them.
func WorkplacesToView(ws []entity.Workplace) view.WorkplacesResponse {
	out := view.WorkplacesResponse{Accounts: make([]view.Workplace, len(ws))}
	for i, w := range ws {
		out.Accounts[i] = view.Workplace{AccountID: monoflake.ID(w.AccountID).String(), Name: w.Name, Role: w.Role.String(), Founder: w.Founder}
	}
	return out
}

// UnsubscribedToView is the organization w, which gets a subscription at url;
// nil for none.
func UnsubscribedToView(w entity.Workplace, url string) *view.Unsubscribed {
	if w.AccountID == 0 {
		return nil
	}
	return &view.Unsubscribed{AccountID: monoflake.ID(w.AccountID).String(), Name: w.Name, URL: url}
}

// PersonalsToModel maps Personal organizations to the rows of each, in turn.
func PersonalsToModel(personals []entity.Organization) ([]model.Organization, []model.Member) {
	organizations, members := make([]model.Organization, len(personals)), make([]model.Member, len(personals))
	for i, p := range personals {
		row := PersonalToModel(p)
		organizations[i], members[i] = row.Organization, row.Member
	}
	return organizations, members
}
