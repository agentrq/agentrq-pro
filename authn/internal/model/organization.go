// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package model is how the sign-in add-on's tables hold its rows.
package model

import "time"

// Plan is an organization's plan, as stored: appended, never renumbered.
type Plan int16

// PlanFree is the plan every organization starts on.
const PlanFree Plan = 1

// Role is what a member may do in an organization, as stored: appended,
// never renumbered.
type Role int16

const (
	RoleAdmin  Role = 1
	RoleMember Role = 2
)

// Organization is what people work in, together or alone.
type Organization struct {
	ID        int64     `gorm:"primaryKey;autoIncrement:false"`
	CreatedAt time.Time `gorm:"not null"`
	UpdatedAt time.Time `gorm:"not null"`
	Name      string    `gorm:"type:varchar(255);not null"`
	Plan      Plan      `gorm:"not null"`
	// DeletedAt is when its founder deleted it, null while it is there. The
	// row and the founder's membership stay, so that no start or sign-in makes
	// another. Not gorm's DeletedAt: every read says which it means.
	DeletedAt *time.Time `gorm:"index:idx_addon_authn_organizations_deleted_at"`
	// EmptiedAt is when the account of a deleted one was emptied for the last
	// time, nil until a while after the deletion.
	EmptiedAt *time.Time
	// Sends are the invitations sent since SendsSince, for the most there may
	// be in a day.
	Sends      int64 `gorm:"not null;default:0"`
	SendsSince *time.Time
}

// Member is a person in an organization.
//
// The membership of a person's Personal organization, their default one, has
// the person's account id for its own ID, and every other membership an ID of
// its own, from the server's generator that account ids come from too. So the
// default is found by primary key, and nobody can have two of those. The
// organizations a person makes beside it are told by Founded.
type Member struct {
	ID             int64     `gorm:"primaryKey;autoIncrement:false"`
	CreatedAt      time.Time `gorm:"not null"`
	OrganizationID int64     `gorm:"not null;uniqueIndex:uk_addon_authn_members_organization_id_user_id,priority:1"`
	UserID         int64     `gorm:"not null;uniqueIndex:uk_addon_authn_members_organization_id_user_id,priority:2;index:idx_addon_authn_members_user_id"`
	Role           Role      `gorm:"not null"`
	// Founded is set on the founder's membership of an organization that is not
	// their Personal one.
	Founded bool `gorm:"not null;default:false"`
}

// Frozen is the account of somebody who is out of an organization, removed or
// left: kept, and theirs again when they join once more. It is no membership,
// and gives nobody anything: what reads the members must not find it there.
type Frozen struct {
	// ID is the account, which the membership had.
	ID             int64     `gorm:"primaryKey;autoIncrement:false"`
	CreatedAt      time.Time `gorm:"not null"`
	OrganizationID int64     `gorm:"not null;uniqueIndex:uk_addon_authn_frozen_organization_id_user_id,priority:1"`
	UserID         int64     `gorm:"not null;uniqueIndex:uk_addon_authn_frozen_organization_id_user_id,priority:2;index:idx_addon_authn_frozen_user_id"`
}

// TableName is the frozen accounts' table.
func (Frozen) TableName() string { return "addon_authn_frozen" }

// Guest is a person without an organization of their own, on purpose: who has
// neither one nor a row here is given one. A row beside one's own organization
// says nothing.
type Guest struct {
	// ID is the person's account.
	ID        int64     `gorm:"primaryKey;autoIncrement:false"`
	CreatedAt time.Time `gorm:"not null"`
	// InvitationID is the invitation they came with and have not answered, 0
	// for none. They get their own unless they join, once it is gone at the
	// latest.
	InvitationID int64 `gorm:"not null"`
}

// An add-on's tables are addon_<add-on>_<table>.

// TableName is the guests' table.
func (Guest) TableName() string { return "addon_authn_guests" }

// TableName is the organizations' table.
func (Organization) TableName() string { return "addon_authn_organizations" }

// TableName is the memberships' table.
func (Member) TableName() string { return "addon_authn_members" }

// Personal is a person's Personal organization with their membership of it,
// whose ID is the account's.
type Personal struct {
	Organization Organization
	Member       Member
}

// Joined is a person's membership with the organization it is of: AccountID is
// the account it has them work on, the membership's id, and OwnerID the person
// whose organization it is.
type Joined struct {
	AccountID, OwnerID int64
	Name               string
	Role               Role
}

// Own is an organization a person is the founder of, with their account in it.
type Own struct {
	OrganizationID, AccountID int64
	Deleted                   bool
}

// Deleted is a deleted organization with the account it was of.
type Deleted struct {
	OrganizationID, AccountID int64
	// DeletedAt is when, where it was asked for.
	DeletedAt time.Time
}

// Counts are the accounts but for the guests, those that are the admin of their own Personal
// organization, and those organizations.
type Counts struct {
	Accounts, Members, Organizations int64
}

// AccountPlace is an account, whose it is and the organization it is in, as a
// member's or frozen. It has no table.
type AccountPlace struct{ ID, UserID, OrganizationID int64 }
