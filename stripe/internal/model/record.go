// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package model

import "time"

// Record is what stays of an organization that is gone and was a customer in
// Stripe: what tax law has to be found again, and nothing of a person.
type Record struct {
	OrganizationID int64 `gorm:"primaryKey;autoIncrement:false"`
	// CreatedAt is when Stripe had confirmed that nothing of it runs.
	CreatedAt      time.Time `gorm:"not null"`
	StripeAccount  string    `gorm:"type:varchar(255);not null"`
	CustomerID     string    `gorm:"type:varchar(255);not null"`
	SubscriptionID string    `gorm:"type:varchar(255);not null"`
	// PlanID is the last plan it had, called PlanName then, as a plan can be
	// deleted; 0 for none. Period is how it was paid; 0 for not at all.
	PlanID    int16  `gorm:"not null"`
	PlanName  string `gorm:"type:varchar(64);not null"`
	PriceID   string `gorm:"type:varchar(255);not null"`
	Period    Period `gorm:"not null"`
	PlanSince *time.Time
	// EndedAt is when the last subscription ended, or, where none ever began,
	// CreatedAt. The record is deleted a number of years after it.
	EndedAt   time.Time `gorm:"not null"`
	TrialUsed bool      `gorm:"not null"`
}

// Trial is a person who had their trial, in whatever organization. It goes with
// their account.
type Trial struct {
	UserID    int64     `gorm:"primaryKey;autoIncrement:false"`
	CreatedAt time.Time `gorm:"not null"`
}

// TableName is the records' table.
func (Record) TableName() string { return "addon_stripe_records" }

// TableName is the trials' table.
func (Trial) TableName() string { return "addon_stripe_trials" }
