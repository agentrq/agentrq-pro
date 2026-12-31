// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package entity

import "time"

// PersonalName is the name of the organization everyone has of their own.
const PersonalName = "Personal"

// MaxOwn is the most organizations one person may have of their own, their
// Personal one among them.
const MaxOwn = 10

// Called is what the organization of the person owner is called to anybody else,
// and by itself where it is not theirs to look at: Personal tells nobody whose.
func Called(name, owner string) string {
	if name != PersonalName || owner == "" {
		return name
	}
	return owner + "’s organization"
}

// Plan is an organization's plan.
type Plan uint8

const (
	PlanUnknown Plan = iota
	PlanFree
	// PlanLicensed is the server's own license, which is what everybody works
	// on where no add-on has plans. It is told, never stored.
	PlanLicensed
)

// String is the plan as the API names it.
func (p Plan) String() string {
	switch p {
	case PlanFree:
		return "free"
	case PlanLicensed:
		return "licensed"
	}
	return "unknown"
}

// LicenseType is the type of the license key the add-on runs on.
type LicenseType uint8

const (
	LicenseUnknown LicenseType = iota
	LicenseCommercial
	LicenseNoncommercial
)

// String is the type as the API names it, which leaves an unknown one out.
func (t LicenseType) String() string {
	switch t {
	case LicenseCommercial:
		return "commercial"
	case LicenseNoncommercial:
		return "noncommercial"
	}
	return ""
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
	ID   int64
	Name string
	Plan Plan
	// Unnamed is one still called PersonalName, whatever Name says to whom it
	// is shown.
	Unnamed bool
	// LicenseType goes with PlanLicensed.
	LicenseType LicenseType
	CreatedAt   time.Time
	// Members are its people, the first to join first.
	Members []Member
	// Deletable is whether the person who asks may delete it.
	Deletable bool
	// Inviting is whether anybody can be invited on this server now.
	Inviting bool
	Places
}

// Places are how many are in an organization, and how many are invited to it.
type Places struct {
	In, Invited int64
	// Seats is how many may be, 0 for no limit. SeatsUnknown is that nobody can
	// say it now, and nobody joins.
	Seats        int64
	SeatsUnknown bool
	// Ordered are the seats of an order that nobody has paid yet, 0 for none:
	// no more people can join meanwhile.
	Ordered int64
}

// NamedFor is o as the person personID is shown it: another's Personal
// organization goes by the name of its owner.
func (o Organization) NamedFor(personID int64) Organization {
	for _, m := range o.Members {
		if m.Founder {
			o.Name = Workplace{Name: o.Name}.NamedFor(m.Account.ID == personID, m.Account).Name
		}
	}
	return o
}

// Member is a person in an organization. Account is empty but for its ID when
// the account is gone.
type Member struct {
	Account  Account
	Role     Role
	JoinedAt time.Time
	// Founder is whose organization it is.
	Founder bool
}

// Workplace is an account a person can work on: their own, or theirs in an
// organization they joined.
type Workplace struct {
	AccountID int64
	// Name is the organization's.
	Name string
	Role Role
	// Founder is whether the organization is their own, and goes with their
	// account.
	Founder bool
}

// NamedFor is w as a person is shown it, theirs whether its organization is
// their own. Everyone's organization begins as Personal, which tells nobody
// whose it is, so another's goes by its owner.
func (w Workplace) NamedFor(theirs bool, owner Account) Workplace {
	if theirs || w.Name != PersonalName {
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
		Members: []Member{{Account: Account{ID: userID}, Role: RoleAdmin, Founder: true}},
	}
}
