// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package entity

import "time"

// PersonalName is the name of the organization everyone has of their own.
const PersonalName = "Personal"

// Plan is an organization's plan.
type Plan uint8

const (
	PlanUnknown Plan = iota
	PlanFree
)

// String is the plan as the API names it.
func (p Plan) String() string {
	if p == PlanFree {
		return "free"
	}
	return "unknown"
}

// Role is what a member may do in an organization.
type Role uint8

const (
	RoleUnknown Role = iota
	RoleAdmin
	RoleMember
)

// String is the role as the API names it.
func (r Role) String() string {
	switch r {
	case RoleAdmin:
		return "admin"
	case RoleMember:
		return "member"
	}
	return "unknown"
}

// Organization is an organization with its people.
type Organization struct {
	ID        int64
	Name      string
	Plan      Plan
	CreatedAt time.Time
	// Members are its people, the first to join first.
	Members []Member
}

// Member is a person in an organization. Account is empty but for its ID when
// the account is gone.
type Member struct {
	Account Account
	Role    Role
}

// Workplace is an account a person can work on: their own, or that of an
// organization they are in.
type Workplace struct {
	AccountID int64
	// Name is the organization's.
	Name string
	Role Role
}

// NamedFor is w as the person userID is shown it. Everyone's organization
// begins as Personal, which tells nobody whose it is, so another's goes by
// owner, whose account it is.
func (w Workplace) NamedFor(userID int64, owner Account) Workplace {
	if w.AccountID == userID || w.Name != PersonalName {
		return w
	}
	w.Name = owner.Name
	if w.Name == "" {
		w.Name = owner.Email
	}
	return w
}

// NewPersonal is the Personal organization of the account userID, on the free
// plan, with them as its admin.
func NewPersonal(id, userID int64, at time.Time) Organization {
	return Organization{
		ID: id, Name: PersonalName, Plan: PlanFree, CreatedAt: at,
		Members: []Member{{Account: Account{ID: userID}, Role: RoleAdmin}},
	}
}
