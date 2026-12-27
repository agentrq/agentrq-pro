// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package model is how the Stripe add-on's tables hold its rows.
package model

import "time"

// Status is where an organization stands, as stored: appended, never
// renumbered.
type Status int16

const (
	StatusNone    Status = 1
	StatusFree    Status = 2
	StatusTrial   Status = 3
	StatusActive  Status = 4
	StatusPastDue Status = 5
	StatusUnpaid  Status = 6
	StatusEnded   Status = 7
)

// Subscription is an organization with what it bought. One with no row came
// while the add-on was off, and nobody has decided on it.
type Subscription struct {
	OrganizationID int64     `gorm:"primaryKey;autoIncrement:false"`
	CreatedAt      time.Time `gorm:"not null"`
	UpdatedAt      time.Time `gorm:"not null"`
	// CustomerID is Stripe's, kept after the end; null before a checkout.
	CustomerID     *string `gorm:"type:varchar(255);uniqueIndex:uk_addon_stripe_subscriptions_customer_id"`
	SubscriptionID string  `gorm:"type:varchar(255);not null"`
	Status         Status  `gorm:"not null"`
	Seats          int64   `gorm:"not null"`
	ExtraAgents    int64   `gorm:"not null"`
	TrialUsed      bool    `gorm:"not null"`
	EndedAt        *time.Time
	SyncedAt       *time.Time
	// NextSyncAt is from when on, in seconds, Stripe is asked again. It is
	// also the claim of whoever asks: one server changes it.
	NextSyncAt int64 `gorm:"not null;index:idx_addon_stripe_subscriptions_next_sync_at"`
	// Readings goes up with each save.
	Readings int64 `gorm:"not null"`
}

// Start is the first start with the add-on on: one row, or none before it.
type Start struct {
	ID        int64     `gorm:"primaryKey;autoIncrement:false"`
	CreatedAt time.Time `gorm:"not null"`
}

// TableName is the subscriptions' table.
func (Subscription) TableName() string { return "addon_stripe_subscriptions" }

// TableName is the first start's table.
func (Start) TableName() string { return "addon_stripe_starts" }
