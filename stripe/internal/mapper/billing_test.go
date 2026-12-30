// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mapper

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/service"
	"github.com/agentrq/agentrq-pro/stripe/internal/view"
	"github.com/agentrq/agentrq/backend/addon"
)

func TestIdentityAndOrder(t *testing.T) {
	if got := IdentityToEntity(addon.Identity{UserID: 7, OrganizationID: 1, Email: "ada@example.com"}, "8"); got != (entity.Buyer{UserID: 7, AccountID: 8, Email: "ada@example.com"}) {
		t.Errorf("%+v", got)
	}
	if got := IdentityToEntity(addon.Identity{UserID: addon.RootAccountID, Email: "root@agentrq.local"}, "1"); got != (entity.Buyer{UserID: addon.RootAccountID, AccountID: addon.RootAccountID}) {
		t.Errorf("root: %+v", got)
	}
	for body, want := range map[string]entity.Order{
		`{"planId":2,"period":"year","seats":3,"seatAmount":20000,"agentAmount":1000,"trialDays":7,"planName":"Pro","addsTax":true,"terms":{"url":"https://a.example/terms","version":"v2"},"refunds":"None.","agreesToRenew":true,"renewal":"Yes.","knowsDeleted":true,"newPrice":"Soon.","reminders":"Often."}`: {PlanID: 2, Period: entity.PeriodYear, Seats: 3, SeatAmount: 20000, AgentAmount: 1000, TrialDays: 7, PlanName: "Pro", AddsTax: true, Terms: entity.Terms{URL: "https://a.example/terms", Version: "v2"}, Refunds: "None.", AgreesToRenew: true, Renewal: "Yes.", KnowsDeleted: true, Promises: entity.Promises{NewPrice: "Soon.", Reminders: "Often."}},
		`{"planId":2,"period":"month"}`: {PlanID: 2, Period: entity.PeriodMonth},
		`{"planId":2,"period":"week"}`:  {PlanID: 2},
	} {
		if got, ok := OrderRequestToEntity([]byte(body)); !ok || got != want {
			t.Errorf("%s: %+v, %v", body, got, ok)
		}
	}
	// How the page said the reminders, also when it said none of them.
	for body, want := range map[string]*string{`{}`: nil, `{"remindersShown":""}`: new(string)} {
		got, _ := OrderRequestToEntity([]byte(body))
		if said := got.RemindersShown; (said == nil) != (want == nil) || said != nil && *said != *want {
			t.Errorf("%s: %v", body, said)
		}
	}
	if _, ok := OrderRequestToEntity([]byte("{")); ok {
		t.Error("no JSON was read")
	}
}

func TestBilling(t *testing.T) {
	at := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	pro := entity.Plan{ID: 2, Name: "Pro", Description: "For work.", TrialDays: 7, AgentsIncluded: 10, AgentsMost: 500, SeatMonth: 2000, SeatYear: 20000, AgentMonth: 100, AgentYear: 1000, State: entity.PlanOnSale}
	const offer = `{"id":2,"name":"Pro","description":"For work.","trialDays":7,"agentsIncluded":10,"agentsMost":500,"seatMonth":2000,"seatYear":20000,"agentMonth":100,"agentYear":1000,"limits":{"data":"365","machines":"unlimited"}}`
	const offered = `{"id":2,"name":"Pro","description":"For work.","trialDays":7,"agentsIncluded":10,"agentsMost":500,"seatMonth":2000,"seatYear":20000,"agentMonth":100,"agentYear":1000,"limits":{"data":"365","machines":"unlimited"},"promises":{` +
		`"month":{"newPrice":"You are told 30 days before it changes.","reminders":"In the United Kingdom by email about every six months, 7 days before a payment.","remindersBritish":"By email about every six months, 7 days before a payment.","remindersElsewhere":""},` +
		`"year":{"newPrice":"You are told 30 days before it changes.","reminders":"By email 35 days before each later payment. In the United Kingdom also 7 days before each later one.","remindersBritish":"By email 35 days before each later payment. Also 7 days before each later one.","remindersElsewhere":"By email 35 days before each later payment."}}}`
	for want, b := range map[string]entity.Billing{
		`{"status":"undecided","organizationId":"00000000000","plan":null,"seats":0,"extraAgents":0,"people":0,"invited":0,"seatsMost":1000,"trialUsed":false,"canSubscribe":false,"hasCustomer":false,"billed":false,"changing":false,"closed":false,"unknownPrice":false,"seatAmount":0,"agentAmount":0,"addsTax":false,"renewals":{"month":"I agree that the subscription starts at once and renews by itself every month, and that I pay for it each time, until I cancel.","year":"I agree that the subscription starts at once and renews by itself every year, and that I pay for it each time, until I cancel."},"offers":[]}`: {ActiveAgents: -1},
		`{"status":"trial","organizationId":"00000000000","plan":` + offer + `,"period":"year","seats":2,"extraAgents":3,"people":4,"invited":4,"seatsMost":1000,"trialUsed":true,"canSubscribe":false,"hasCustomer":true,"billed":true,` +
			`"paidUntil":"2026-12-27T00:00:00Z","endsAt":"2026-12-28T00:00:00Z","endedAt":"2026-12-29T00:00:00Z","freeEndsAt":"2026-12-30T00:00:00Z","pendingUntil":"2026-12-27T00:00:00Z","changing":true,"seatsUnknown":true,"ordered":7,"closed":true,"unknownPrice":true,"seatAmount":1500,"agentAmount":90,"addsTax":true,"terms":{"url":"https://a.example/terms","version":"v2"},"refunds":"Payments are not refunded, except where the law gives you that right.","renewals":{"month":"I agree that the subscription starts at once and renews by itself every month, and that I pay for it each time, until I cancel.","year":"I agree that the subscription starts at once and renews by itself every year, and that I pay for it each time, until I cancel."},"next":{"from":"2026-12-27T00:00:00Z","priceId":"price_2","plan":` + offer + `,"period":"month","seats":1,"extraAgents":4},"offers":[` + offered + `],"british":false,"activeAgents":6}`: {
			Subscription: entity.Subscription{
				Status: entity.StatusTrial, CustomerID: "cus_1", BeganAt: at, Seats: 2, ExtraAgents: 3, TrialUsed: true, UnknownPrice: true,
				Next:    entity.Next{From: at, PlanID: 2, PriceID: "price_2", Seats: 1, ExtraAgents: 4},
				British: new(bool), PendingUntil: at, PaidUntil: at, EndsAt: at.AddDate(0, 0, 1), EndedAt: at.AddDate(0, 0, 2), FreeEndsAt: at.AddDate(0, 0, 3),
			},
			Plan: pro, Period: entity.PeriodYear, People: 4, Invited: 4, Offers: []entity.Plan{pro}, SeatAmount: 1500, AgentAmount: 90, AddsTax: true, Reminds: true, Terms: entity.Terms{URL: "https://a.example/terms", Version: "v2"}, NextPlan: pro, NextPeriod: entity.PeriodMonth, Changing: true, SeatsUnknown: true, Ordered: 7, Closed: true,
			Allowed: map[int16]map[string]int64{2: {"data": 365, "machines": -1}}, ActiveAgents: 6,
		},
	} {
		if got, err := json.Marshal(BillingToView(b)); err != nil || string(got) != want {
			t.Errorf("%s, %v, want %s", got, err, want)
		}
	}
}

// A change that was made in Stripe is of no plan here.
func TestAnUnknownChange(t *testing.T) {
	at := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	if got := BillingToView(entity.Billing{Subscription: entity.Subscription{Next: entity.Next{From: at}}}); got.Next == nil || got.Next.Plan != nil || !got.Next.From.Equal(at) {
		t.Errorf("%+v", got.Next)
	}
}

func TestChangeAndQuote(t *testing.T) {
	at := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	q := entity.Quote{AtOnce: true, Due: entity.Amount{Cents: 5, Taxed: true, Total: 6}, At: at, Recurring: entity.Amount{Cents: 6, Total: 7}, From: at, Seats: 7, People: 2, Invited: 1, AgentAmount: 8, Revision: 4}
	const shown = `{"atOnce":true,"due":5,"dueTaxed":true,"dueTotal":6,"at":"2026-12-27T00:00:00Z","recurring":6,"recurringTaxed":false,"recurringTotal":7,"from":"2026-12-27T00:00:00Z","seats":7,"people":2,"invited":1,"agentAmount":8,"revision":4}`
	if got, err := json.Marshal(QuoteToView(q)); err != nil || string(got) != shown {
		t.Errorf("%s, %v", got, err)
	}
	if got := PayerToEntity(service.Payer{Countries: []string{"GB"}, Paid: 5, Taxed: true, PaidAt: at}); len(got.Countries) != 1 || got.Paid != 5 || !got.Taxed || !got.PaidAt.Equal(at) {
		t.Errorf("who pays %+v", got)
	}
	if got := PaymentToView(entity.Payment{Amount: AmountToEntity(service.Amount{Cents: 8, Taxed: true}), Currency: "GBP"}); got != (view.Payment{Amount: 8, Taxed: true, Currency: "GBP"}) {
		t.Errorf("a payment as %+v", got)
	}
	// Each is missing without a discount or a code, as above.
	if got := PaymentToView(entity.Payment{Discounted: true}); !got.Discounted {
		t.Errorf("a discount as %+v", got)
	}
	if !QuoteToView(entity.Quote{Discounted: true}).Discounted || !BillingToView(entity.Billing{PromotionCodes: true}).PromotionCodes {
		t.Error("a discount, or that a code can be entered, is not shown")
	}
	ch, was, ok := ChangeRequestToEntity([]byte(`{"planId":2,"period":"year","seats":3,"extraAgents":4,"quote":` + shown + `}`))
	q.People, q.Invited = 0, 0 // which are shown, and nothing to agree to
	if !ok || ch != (entity.Change{PlanID: 2, Period: entity.PeriodYear, Seats: 3, ExtraAgents: 4}) || was != q {
		t.Errorf("%+v, %+v, %v", ch, was, ok)
	}
	if _, _, ok := ChangeRequestToEntity([]byte("{")); ok {
		t.Error("no JSON was read")
	}
}

func TestCustomerToModel(t *testing.T) {
	at := time.Unix(9, 0)
	got := CustomerToModel(entity.Subscription{OrganizationID: 1, StripeAccount: "acct_1", CustomerID: "cus_1", Readings: 4}, at)
	if got.OrganizationID != 1 || got.StripeAccount != "acct_1" || *got.CustomerID != "cus_1" || got.Readings != 4 || got.NextSyncAt != 9 || !got.UpdatedAt.Equal(at) {
		t.Errorf("%+v", got)
	}
}

func TestWaiting(t *testing.T) {
	at := time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)
	for body, want := range map[string]entity.Waiting{
		`{"pendingUntil":"2027-01-02T03:04:05Z"}`:                                       {PendingUntil: at},
		`{"from":"2027-01-02T03:04:05Z","priceId":"price_2","seats":3,"extraAgents":4}`: {Next: entity.Next{From: at, PriceID: "price_2", Seats: 3, ExtraAgents: 4}},
	} {
		if got, ok := WaitingRequestToEntity([]byte(body)); !ok || got != want {
			t.Errorf("%s: %+v, %v", body, got, ok)
		}
	}
	if _, ok := WaitingRequestToEntity([]byte("{")); ok {
		t.Error("read what is no JSON")
	}
}

func TestFounded(t *testing.T) {
	at := time.Date(2027, 2, 10, 0, 0, 0, 0, time.UTC)
	got := FoundedToView([]entity.Founded{
		{OrganizationID: 1, Name: "Acme", Standing: entity.StandingRuns, Trial: true, Until: at, Waits: true, DataDays: 14},
		{OrganizationID: 2, Standing: entity.StandingCanceled, Until: at}, {OrganizationID: 3, Standing: entity.StandingLate}, {OrganizationID: 4, Standing: entity.StandingByHand}, {OrganizationID: 5, Standing: entity.StandingElsewhere},
	})
	const want = `{"subscriptions":[{"organizationId":"00000000001","name":"Acme","standing":"runs","trial":true,"until":"2027-02-10T00:00:00Z","waits":true,"dataDays":14},` +
		`{"organizationId":"00000000002","name":"","standing":"canceled","until":"2027-02-10T00:00:00Z"},{"organizationId":"00000000003","name":"","standing":"late"},{"organizationId":"00000000004","name":"","standing":"byHand"},{"organizationId":"00000000005","name":"","standing":"elsewhere"}]}`
	if body, err := json.Marshal(got); err != nil || string(body) != want {
		t.Errorf("%s, %v", body, err)
	}
	if body, err := json.Marshal(FoundedToView(nil)); err != nil || string(body) != `{"subscriptions":[]}` {
		t.Errorf("none: %s, %v", body, err)
	}
	if until, ok := CancelFoundedRequestToEntity([]byte(`{"until":"2027-02-10T00:00:00Z"}`)); !ok || !until.Equal(at) {
		t.Errorf("%v, %v", until, ok)
	}
	if _, ok := CancelFoundedRequestToEntity([]byte("{")); ok {
		t.Error("no JSON is taken")
	}
	if got := CanceledFoundedToView(at); got.Until == nil || !got.Until.Equal(at) {
		t.Errorf("%+v", got)
	}
}
