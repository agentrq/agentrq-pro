// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package model

import "time"

// PlanKind and PlanState are a plan's, as stored: appended, never renumbered.
type (
	PlanKind  int16
	PlanState int16
)

const (
	PlanGiven PlanKind = 1
	PlanSold  PlanKind = 2

	PlanDraft   PlanState = 1
	PlanOnSale  PlanState = 2
	PlanOffSale PlanState = 3
	PlanDeleted PlanState = 4
)

// Plan is what an organization can have.
type Plan struct {
	// ID is the plan of addon_limits_limits too, whose 0 is no plan's.
	ID             int16     `gorm:"primaryKey;autoIncrement:false"`
	CreatedAt      time.Time `gorm:"not null"`
	UpdatedAt      time.Time `gorm:"not null"`
	Name           string    `gorm:"type:varchar(64);not null"`
	Description    string    `gorm:"type:varchar(255);not null"`
	Kind           PlanKind  `gorm:"not null"`
	State          PlanState `gorm:"not null"`
	Position       int       `gorm:"not null"`
	TrialDays      int       `gorm:"not null"`
	AgentsIncluded int64     `gorm:"not null"`
	AgentsMost     int64     `gorm:"not null"`
	// The prices, in cents; 0 for one that is not offered.
	SeatMonth  int64 `gorm:"not null"`
	SeatYear   int64 `gorm:"not null"`
	AgentMonth int64 `gorm:"not null"`
	AgentYear  int64 `gorm:"not null"`
	// SeenAt is when, in seconds, a server ran with the add-on on last: of the
	// Free plan alone, 0 for the others.
	SeenAt int64 `gorm:"not null;default:0"`
	// AwaySince is since when, in seconds, Stripe has not answered, and AwayAt
	// when it did not last, both 0 while it does: of the Free plan alone, as well.
	AwaySince int64 `gorm:"not null;default:0"`
	AwayAt    int64 `gorm:"not null;default:0"`
	// Revision goes up with each save.
	Revision int64 `gorm:"not null;default:0"`
}

// Away is since when Stripe has not answered, and when it did not last. It has
// no table.
type Away struct{ AwaySince, AwayAt int64 }

// PlanCount is how many organizations are on a plan. It has no table.
type PlanCount struct {
	PlanID        int16
	Organizations int64
}

// Item is what a price is paid for, and Period how often, as stored.
type (
	Item   int16
	Period int16
)

const (
	ItemSeat  Item = 1
	ItemAgent Item = 2

	PeriodMonth Period = 1
	PeriodYear  Period = 2
)

// Product is what the prices of a plan are for in Stripe.
type Product struct {
	// ID is made here, and stored before Stripe is asked for the product.
	ID            string    `gorm:"type:varchar(64);primaryKey"`
	StripeAccount string    `gorm:"type:varchar(255);not null;uniqueIndex:uk_addon_stripe_products_plan,priority:1"`
	PlanID        int16     `gorm:"not null;uniqueIndex:uk_addon_stripe_products_plan,priority:2"`
	Item          Item      `gorm:"not null;uniqueIndex:uk_addon_stripe_products_plan,priority:3"`
	CreatedAt     time.Time `gorm:"not null"`
}

// Price is a price that was made in Stripe for a plan. One that a newer took
// the place of stays, as who bought at it goes on paying it.
type Price struct {
	// ID is Stripe's.
	ID string `gorm:"type:varchar(255);primaryKey"`
	// StripeAccount is the account in Stripe, sandbox or live, that has it.
	StripeAccount string    `gorm:"type:varchar(255);not null"`
	CreatedAt     time.Time `gorm:"not null"`
	// OfferedAt is when its plan was last saved with it: of two for the same,
	// the later one is sold.
	OfferedAt time.Time `gorm:"not null"`
	PlanID    int16     `gorm:"not null;index:idx_addon_stripe_prices_plan_id"`
	Item      Item      `gorm:"not null"`
	Period    Period    `gorm:"not null"`
	// Amount is in cents.
	Amount int64 `gorm:"not null"`
	// AgentAmount is, for a person's price, what an extra agent cost with it;
	// 0 for none.
	AgentAmount int64 `gorm:"not null;default:0"`
}

// TableName is the plans' table.
func (Plan) TableName() string { return "addon_stripe_plans" }

// TableName is the products' table.
func (Product) TableName() string { return "addon_stripe_products" }

// TableName is the prices' table.
func (Price) TableName() string { return "addon_stripe_prices" }
