// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package model

import "time"

// Invitation is a place an organization keeps for an address, until whoever
// has it says yes or no, or it is taken back. It is no membership, and gives nobody
// anything: what reads the members, an older server's too, must not find it
// there.
type Invitation struct {
	ID        int64     `gorm:"primaryKey;autoIncrement:false"`
	CreatedAt time.Time `gorm:"not null"`
	// ExpiresAt is when it counts for nothing any more, though the row stays.
	ExpiresAt time.Time `gorm:"not null"`
	// InvitedBy is the account of the admin whose invitation it is.
	InvitedBy      int64 `gorm:"not null;index:idx_addon_authn_invitations_invited_by"`
	OrganizationID int64 `gorm:"not null;uniqueIndex:uk_addon_authn_invitations_organization_id_email,priority:1"`
	// Email is in lower case.
	Email string `gorm:"type:varchar(320);not null;uniqueIndex:uk_addon_authn_invitations_organization_id_email,priority:2;index:idx_addon_authn_invitations_email"`
	Role  Role   `gorm:"not null"`
	// TokenHash is entity.HashToken of the link's token; empty for one made
	// before there were links.
	TokenHash string `gorm:"type:varchar(64);not null;default:'';index:idx_addon_authn_invitations_token_hash"`
	// AskedAt is when the person said they would answer later: signing in does
	// not ask them again.
	AskedAt *time.Time
}

// Offer is an invitation with the organization it is to: AccountID is the
// account whose Personal organization that is.
type Offer struct {
	Invitation Invitation `gorm:"embedded"`
	AccountID  int64
	Name       string
}

// TableName is the invitations' table.
func (Invitation) TableName() string { return "addon_authn_invitations" }
