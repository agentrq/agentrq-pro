// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package model

import "time"

// Lead is what the server's admins wrote down about an organization without a
// subscription. That it is on their list is read from the other tables, so a
// row stays once it has subscribed, and is there only where there is anything to
// keep.
type Lead struct {
	OrganizationID int64     `gorm:"primaryKey;autoIncrement:false"`
	CreatedAt      time.Time `gorm:"not null"`
	UpdatedAt      time.Time `gorm:"not null"`
	Note           string    `gorm:"type:text;not null"`
	// ContactedAt is when an admin last wrote to the person, null for never, and
	// ContactedUserID who that was. ContactedAdminID and DoneAdminID are admins, which are
	// no accounts.
	ContactedAt      *time.Time
	ContactedUserID  int64 `gorm:"not null;index:idx_addon_stripe_leads_contacted_user_id"`
	ContactedAdminID int64 `gorm:"not null"`
	// DoneAt is when an admin was done with it; null for not.
	DoneAt      *time.Time
	DoneAdminID int64 `gorm:"not null"`
	// Revision goes up with each save.
	Revision int64 `gorm:"not null"`
}

// TableName is the leads' table.
func (Lead) TableName() string { return "addon_stripe_leads" }

// LeadReason is why an organization is on the list, as stored: appended, never
// renumbered.
type LeadReason int16

const (
	LeadNoPlan     LeadReason = 1
	LeadPayment    LeadReason = 2
	LeadTrialEnds  LeadReason = 3
	LeadTrialIdle  LeadReason = 4
	LeadReasonLast            = LeadTrialIdle
)

// LeadTold is that the admin was told by email of an organization for a reason.
// It goes once the reason is over, so that the next time is told anew.
type LeadTold struct {
	OrganizationID int64      `gorm:"primaryKey;autoIncrement:false"`
	Reason         LeadReason `gorm:"primaryKey;autoIncrement:false"`
	CreatedAt      time.Time  `gorm:"not null"`
}

// TableName is their table.
func (LeadTold) TableName() string { return "addon_stripe_lead_tolds" }

// LeadAlert is the pace of those emails, in its one row. The times are in
// seconds.
type LeadAlert struct {
	ID        int16     `gorm:"primaryKey;autoIncrement:false"`
	CreatedAt time.Time `gorm:"not null"`
	// NextAt is from when on the next one may go. It is also the claim of the
	// server that sends it.
	NextAt int64 `gorm:"not null"`
	// SeenAt is when a server last looked: none does while they are off.
	SeenAt int64 `gorm:"not null"`
}

// LeadAlertID is its row's.
const LeadAlertID int16 = 1

// TableName is its table.
func (LeadAlert) TableName() string { return "addon_stripe_lead_alerts" }

// Unsubscribe is an address that gets no more emails from the admins' list. It
// is of the address and not of an account, which it outlives, and has no more of
// it than a hash made with MailKey.
type Unsubscribe struct {
	Hash      string    `gorm:"type:varchar(64);primaryKey"`
	CreatedAt time.Time `gorm:"not null"`
	// How is how it was. A server that knows only the links writes none.
	How Unsubscribing `gorm:"not null;default:0"`
}

// TableName is the unsubscribes' table.
func (Unsubscribe) TableName() string { return "addon_stripe_unsubscribes" }

// Unsubscribing is how somebody was unsubscribed, as stored: appended, never
// renumbered.
type Unsubscribing int16

const (
	ByLink     Unsubscribing = 0
	BySettings Unsubscribing = 1
	ByAdmin    Unsubscribing = 2
	// ByNews is that they had turned the news off in AgentRQ itself.
	ByNews Unsubscribing = 3
)

// Named is somebody, or an organization, which has no address.
type Named struct {
	ID          int64
	Name, Email string
}

// MailPerson is what is kept of a person whom the admins can write to, and goes
// with their account. It is not where it says that they are unsubscribed: that is
// an Unsubscribe.
type MailPerson struct {
	UserID int64 `gorm:"primaryKey;autoIncrement:false"`
	// CreatedAt is from when on they could be written to.
	CreatedAt time.Time `gorm:"not null"`
	// OnAt is when the person turned the emails on again, and OffAt and OffHow are
	// of the Unsubscribe that went with it; null for never.
	OnAt, OffAt *time.Time
	OffHow      Unsubscribing `gorm:"not null"`
	// ContactedAt is when an admin last wrote to one who founded no organization,
	// null for never: of everybody else a Lead says it.
	ContactedAt      *time.Time
	ContactedAdminID int64 `gorm:"not null"`
}

// TableName is their table.
func (MailPerson) TableName() string { return "addon_stripe_mail_people" }

// Founded is an organization, and whose it is.
type Founded struct{ OrganizationID, UserID int64 }

// MailKey is what the hashes and the unsubscribe links are made with, in its one
// row. Another one would know no hash and no link any more.
type MailKey struct {
	ID        int16     `gorm:"primaryKey;autoIncrement:false"`
	CreatedAt time.Time `gorm:"not null"`
	// Secret is sealed with the server's key.
	Secret string `gorm:"type:varchar(255);not null"`
}

// MailKeyID is its row's.
const MailKeyID int16 = 1

// TableName is its table.
func (MailKey) TableName() string { return "addon_stripe_mail_keys" }

// LeadRow is what is read of an organization that may be on the list, with what
// was written down about it. UserID is whose organization it is, and OpenedAt
// when its last payment page was made; null for none.
type LeadRow struct {
	OrganizationID, UserID                  int64
	Status                                  Status
	CreatedAt                               time.Time
	BeganAt, EndedAt, PaidUntil             *time.Time
	PayableUntil, OpenedAt                  *time.Time
	CheckoutPlanID                          int16
	Note                                    string
	ContactedAt, DoneAt                     *time.Time
	ContactedAdminID, DoneAdminID, Revision int64
}

// LeadAgents is what an organization's accounts say of its agents: Counted is
// whether the server kept any statistics of them, and Connected whether one of
// its agents ever connected.
type LeadAgents struct {
	OrganizationID     int64
	Counted, Connected bool
}

// The server's own actions that only an agent does, as its telemetries have
// them: a tool call, and a connection by MCP or by ACP. Their numbers are
// stored, and AgentRQ only ever adds to them.
const (
	ActionToolCall   = 10
	ActionMCPConnect = 19
	ActionACPConnect = 75
)

// AgentActions are all of them.
var AgentActions = []int{ActionToolCall, ActionMCPConnect, ActionACPConnect}

// Telemetry is what is read of the server's telemetries.
type Telemetry struct {
	UserID int64
	Action int
}

// TableName is the telemetries' table.
func (Telemetry) TableName() string { return "telemetries" }
