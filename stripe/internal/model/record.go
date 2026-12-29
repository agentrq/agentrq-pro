// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package model

import "time"

// Record is what stays of a subscription whose organization is gone, or has
// another customer in Stripe now: what tax law has to be found again, and
// nothing of a person.
type Record struct {
	SubscriptionID string    `gorm:"type:varchar(255);primaryKey"`
	CreatedAt      time.Time `gorm:"not null"`
	OrganizationID int64     `gorm:"not null"`
	StripeAccount  string    `gorm:"type:varchar(255);not null"`
	CustomerID     string    `gorm:"type:varchar(255);not null"`
	// PlanID is the last plan it was for, called PlanName then; 0 for none
	// known here. Period is how it was paid; 0 for not known.
	PlanID   int16  `gorm:"not null"`
	PlanName string `gorm:"type:varchar(64);not null"`
	PriceID  string `gorm:"type:varchar(255);not null"`
	Period   Period `gorm:"not null"`
	// BeganAt is nil where Stripe could not be asked any more. EndedAt is
	// CreatedAt then, if no end was known. The record is deleted a number of
	// years after it.
	BeganAt *time.Time
	EndedAt time.Time `gorm:"not null"`
	// Trial is whether it began with one, and where Stripe could not be asked
	// whether its organization had one.
	Trial bool `gorm:"not null"`
}

// Trial is a person who had their trial, in whatever organization. It goes with
// their account.
type Trial struct {
	UserID    int64     `gorm:"primaryKey;autoIncrement:false"`
	CreatedAt time.Time `gorm:"not null"`
}

// Consent is what somebody agreed to before they were sent to Stripe's page
// CheckoutID to pay, and what they were shown. It stays as long as the records
// of the organization do, and names the person by their id alone.
type Consent struct {
	CheckoutID     string    `gorm:"type:varchar(255);primaryKey"`
	CreatedAt      time.Time `gorm:"not null"`
	OrganizationID int64     `gorm:"not null;index:idx_addon_stripe_consents_organization_id"`
	UserID         int64     `gorm:"not null"`
	// TermsURL is where the terms were, and TermsVersion which they were; ''
	// for a server that has none.
	TermsURL     string `gorm:"type:varchar(255);not null"`
	TermsVersion string `gorm:"type:varchar(64);not null"`
	// Refunds is what stood beside the terms of getting money back; '' for
	// nothing. Of terms accepted before this column was there it is '' too, and
	// "Payments are not refunded." stood there.
	Refunds       string `gorm:"type:varchar(255);not null;default:''"`
	AgreedToRenew bool   `gorm:"not null"`
	// Renewal is what they agreed to of that, word for word; '' for one from
	// before this column was there, which was: "I agree that this renews by
	// itself every month, and that I pay for it each time, until I cancel.", or
	// every year.
	Renewal string `gorm:"type:varchar(255);not null;default:''"`
	// NewPrice and Reminders are what they were promised to be told before the
	// price changes and before they pay; '' for nothing, or from before these
	// columns were there.
	NewPrice  string `gorm:"type:varchar(255);not null;default:''"`
	Reminders string `gorm:"type:varchar(512);not null;default:''"`
	// RemindersShown is what the page showed of Reminders, which is less where
	// it took them to live outside the United Kingdom; null for all of it.
	RemindersShown *string `gorm:"type:varchar(512)"`
	PlanID         int16   `gorm:"not null"`
	PlanName       string  `gorm:"type:varchar(64);not null"`
	Period         Period  `gorm:"not null"`
	Seats          int64   `gorm:"not null"`
	// SeatAmount and AgentAmount are for one of each, in cents of a US dollar.
	SeatAmount  int64 `gorm:"not null"`
	AgentAmount int64 `gorm:"not null"`
	TrialDays   int   `gorm:"not null"`
	// AddsTax is whether they were told that tax comes on top.
	AddsTax bool `gorm:"not null"`
}

// TableName is the consents' table.
func (Consent) TableName() string { return "addon_stripe_consents" }

// TableName is the records' table.
func (Record) TableName() string { return "addon_stripe_records" }

// TableName is the trials' table.
func (Trial) TableName() string { return "addon_stripe_trials" }
