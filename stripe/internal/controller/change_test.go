// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/mapper"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq-pro/stripe/internal/stripetest"
	"github.com/agentrq/agentrq/backend/addon"
)

// plain is an amount that no tax is added to, and taxed one with a tax of 7.
func plain(cents int64) entity.Amount { return entity.Amount{Cents: cents, Total: cents} }
func taxed(cents int64) entity.Amount {
	return entity.Amount{Cents: cents, Taxed: true, Total: cents + 7}
}

// studio is a bigger plan than Pro.
const studio int16 = 3

// subscribed has Ada's organization on Pro by period, paid and with no trial
// left, and Studio on sale too.
func subscribed(t *testing.T, period entity.Period) *world {
	t.Helper()
	w := selling(t)
	must(t, w.CreatePlan(ctx, entity.Plan{Name: "Studio", AgentsIncluded: 50, AgentsMost: 500, SeatMonth: 6000, SeatYear: 60000, AgentMonth: 100, AgentYear: 1000}), w.change(t, studio, onSale))
	w.pay(t, w.buy(t, entity.Order{PlanID: entity.PlanPro, Period: period}))
	w.hold(t, func(s *stripetest.Subscription) { s.Status, s.Country = "active", "US" })
	return w
}

// hold changes what Stripe holds of Ada's.
func (w *world) hold(t *testing.T, do func(s *stripetest.Subscription)) {
	t.Helper()
	customer := w.stripe.Customers()[0].ID
	held := w.stripe.Held(customer)
	do(&held[0])
	w.stripe.Hold(customer, held...)
}

// runOut is that the hold after an unclear answer has come to its end; before
// it no other change is begun, as Stripe may still be at work.
func (w *world) runOut(t *testing.T) {
	t.Helper()
	if err := w.takesBack(ada); !errors.Is(err, entity.ErrChanging) {
		t.Errorf("after an unclear answer: %v", err)
	}
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET changing_until = 0").Error)
}

func (w *world) held() stripetest.Subscription { return w.stripe.Held(w.stripe.Customers()[0].ID)[0] }

// shownWaiting is the change that waits, as the page shows it.
func (w *world) shownWaiting() entity.Waiting {
	var row model.Subscription
	w.db.Take(&row, 1)
	s := mapper.SubscriptionToEntity(row)
	if !s.PendingUntil.IsZero() {
		return entity.Waiting{PendingUntil: s.PendingUntil.Local()}
	}
	s.Next.PlanID, s.Next.From = entity.PlanNone, s.Next.From.Local()
	return entity.Waiting{Next: s.Next}
}

// takesBack has who take back what the page shows.
func (w *world) takesBack(who entity.Buyer) error { return w.TakeBack(ctx, who, w.shownWaiting()) }

// make asks what ch costs, and has it made.
func (w *world) make(t *testing.T, ch entity.Change) (entity.Quote, entity.Billing) {
	t.Helper()
	q, err := w.Quote(ctx, ada, ch)
	must(t, err)
	url, err := w.Change(ctx, ada, ch, q)
	must(t, err)
	if url != "" {
		t.Errorf("sent to %q to pay", url)
	}
	b, err := w.Billing(ctx, ada)
	must(t, err)
	return q, b
}

func pro(agents int64) entity.Change {
	return entity.Change{PlanID: entity.PlanPro, Period: entity.PeriodMonth, ExtraAgents: agents}
}

// More counts at once, and costs what Stripe says, with the tax.
func TestMoreAtOnce(t *testing.T) {
	log := logged(t)
	w := subscribed(t, entity.PeriodMonth)
	w.stripe.Tax(7)
	q, b := w.make(t, pro(5))
	if !q.AtOnce || q.Due != taxed(5*100) || q.Recurring != taxed(2000+5*100) || !q.From.Equal(b.PaidUntil) || !q.At.Equal(now) {
		t.Errorf("agents cost %+v", q)
	}
	if b.ExtraAgents != 5 || b.Seats != 1 || b.SeatAmount != 2000 {
		t.Errorf("then %+v", b)
	}
	// The agents stay as many: Stripe takes a price without a number for 1.
	q, b = w.make(t, entity.Change{PlanID: studio, Period: entity.PeriodMonth, ExtraAgents: 5})
	if !q.AtOnce || q.Due != taxed(4000) || b.Plan.ID != studio || b.ExtraAgents != 5 {
		t.Errorf("Studio: %+v, %+v", q, b)
	}
	// Fewer bought, and still more than before: nothing is taken away.
	w = subscribed(t, entity.PeriodMonth)
	w.make(t, pro(5))
	if q, b := w.make(t, entity.Change{PlanID: studio, Period: entity.PeriodMonth}); !q.AtOnce || b.Plan.ID != studio || b.ExtraAgents != 0 || w.held().Agents != 0 {
		t.Errorf("Studio alone: %+v, %+v", q, b)
	}
	// From the month to the year the new period begins now.
	q, b = w.make(t, entity.Change{PlanID: studio, Period: entity.PeriodYear, Seats: 2})
	if !q.AtOnce || !q.From.Equal(now.AddDate(1, 0, 0)) || q.Recurring != plain(120000) || b.Period != entity.PeriodYear || b.Seats != 2 {
		t.Errorf("by the year: %+v, %+v", q, b)
	}
	if n := strings.Count(log.String(), `"action":"`+string(AuditChange)+`"`); n != 5 {
		t.Errorf("%d audit lines", n)
	}
}

// Less counts once the paid period is over, and can be taken back until then.
func TestLessLater(t *testing.T) {
	for name, tc := range map[string]struct {
		from   entity.Period
		before func(w *world)
		ch     entity.Change
		costs  int64
	}{
		"fewer agents": {entity.PeriodMonth, func(w *world) { w.make(t, pro(5)) }, pro(2), 2200},
		"no agents":    {entity.PeriodMonth, func(w *world) { w.make(t, pro(5)) }, pro(0), 2000},
		"fewer people": {entity.PeriodMonth, func(w *world) { w.hold(t, func(s *stripetest.Subscription) { s.Seats = 3 }) },
			entity.Change{PlanID: entity.PlanPro, Period: entity.PeriodMonth, Seats: 1, ExtraAgents: 30}, 5000},
		"a smaller plan": {entity.PeriodMonth, func(w *world) { w.make(t, entity.Change{PlanID: studio, Period: entity.PeriodMonth}) }, pro(45), 6500},
		"by the month":   {entity.PeriodYear, func(*world) {}, pro(0), 2000},
		"a bigger plan by the month": {entity.PeriodYear, func(*world) {},
			entity.Change{PlanID: studio, Period: entity.PeriodMonth}, 6000},
	} {
		w := subscribed(t, tc.from)
		tc.before(w)
		was := w.held()
		q, b := w.make(t, tc.ch)
		if q.AtOnce || q.Due != plain(0) || q.Recurring != plain(tc.costs) || !q.From.Equal(b.PaidUntil) {
			t.Errorf("%s: costs %+v", name, q)
		}
		if b.Next.From.Unix() != was.PaidUntil || b.Next.PlanID != tc.ch.PlanID || b.Next.Seats != 1 || b.Next.ExtraAgents != tc.ch.ExtraAgents || b.NextPlan.ID != tc.ch.PlanID || b.NextPeriod != tc.ch.Period {
			t.Errorf("%s: then %+v", name, b)
		}
		if is := w.held(); is.Seats != was.Seats || is.Agents != was.Agents || is.Price != was.Price || is.Next.ID != map[entity.Period]string{entity.PeriodMonth: "month", entity.PeriodYear: "year"}[tc.ch.Period] {
			t.Errorf("%s: something changed at once: %+v", name, is)
		}
		// One at a time.
		if _, err := w.Quote(ctx, ada, pro(9)); !errors.Is(err, entity.ErrPlanned) {
			t.Errorf("%s: a second one: %v", name, err)
		}
		// It is read right after it comes.
		var row model.Subscription
		must(t, w.db.Take(&row, 1).Error)
		if at := min(was.PaidUntil+60, now.Add(nightly).Unix()); row.NextSyncAt != at {
			t.Errorf("%s: read again at %d, want %d", name, row.NextSyncAt, at)
		}
		must(t, w.takesBack(ada))
		if err := w.takesBack(ada); !errors.Is(err, entity.ErrNothingWaits) {
			t.Errorf("%s: taken back twice: %v", name, err)
		}
		if b, err := w.Billing(ctx, ada); err != nil || b.Next != (entity.Next{}) || w.held().Schedule != "" {
			t.Errorf("%s: taken back: %+v, %v", name, b, err)
		}
	}
}

// Seats are bought before anybody sits on them, and given back later. Each has
// its agents, and nobody is left without one.
func TestSeatsBoughtAndGivenBack(t *testing.T) {
	w := subscribed(t, entity.PeriodMonth)
	seats := func(n int64) entity.Change {
		return entity.Change{PlanID: entity.PlanPro, Period: entity.PeriodMonth, Seats: n}
	}
	q, b := w.make(t, seats(5))
	if !q.AtOnce || q.Seats != 5 || q.Due != plain(4*2000) || q.Recurring != plain(5*2000) || b.Seats != 5 || b.People != 1 {
		t.Errorf("5 seats: %+v, %+v", q, b)
	}
	// Another change leaves them as they are.
	if q, b := w.make(t, pro(2)); q.Seats != 5 || b.Seats != 5 || b.ExtraAgents != 2 {
		t.Errorf("with agents: %+v, %+v", q, b)
	}
	less := seats(3)
	less.ExtraAgents = 2
	if q, b := w.make(t, less); q.AtOnce || q.Due != plain(0) || b.Seats != 5 || b.Next.Seats != 3 || b.Next.ExtraAgents != 2 || b.SeatsToFill() != 3 {
		t.Errorf("3 seats: %+v, %+v", q, b)
	}
	must(t, w.takesBack(ada))

	for id := range int64(3) {
		w.member(t, 1, 50+id, 2)
	}
	for n, says := range map[int64]string{3: "has 4 people by now", -1: "has 4 people by now", entity.SeatsMost + 1: "At most 1000 seats"} {
		var wrong entity.WrongError
		if _, err := w.Quote(ctx, ada, seats(n)); !errors.As(err, &wrong) || wrong.Field != "seats" || !strings.Contains(wrong.Text, says) {
			t.Errorf("%d seats: %v", n, err)
		}
	}
	// One was asked for while there were fewer people.
	q, err := w.Quote(ctx, ada, seats(4))
	must(t, err)
	w.member(t, 1, 60, 2)
	var wrong entity.WrongError
	if _, err := w.Change(ctx, ada, seats(4), q); !errors.As(err, &wrong) || w.held().Seats != 5 || w.held().Schedule != "" {
		t.Errorf("somebody joined: %v, %+v", err, w.held())
	}

	// In a trial they count at once, both ways.
	w = subscribed(t, entity.PeriodMonth)
	w.hold(t, func(s *stripetest.Subscription) { s.Status = "trialing" })
	for _, n := range []int64{4, 2} {
		if q, b := w.make(t, seats(n)); !q.AtOnce || q.Due != plain(0) || q.Recurring != plain(n*2000) || b.Seats != n || b.Status != entity.StatusTrial {
			t.Errorf("%d in a trial: %+v, %+v", n, q, b)
		}
	}
}

// An open invitation holds a seat: whoever accepts it is in, so it is not given
// back under them. More can be bought all the same.
func TestInvitationsHoldSeats(t *testing.T) {
	w := subscribed(t, entity.PeriodMonth)
	seats := func(n int64) entity.Change {
		return entity.Change{PlanID: entity.PlanPro, Period: entity.PeriodMonth, Seats: n}
	}
	w.make(t, seats(4))
	w.invited(t, 1, 2)
	if b, err := w.Billing(ctx, ada); err != nil || b.People != 1 || b.Invited != 2 {
		t.Errorf("%d people and %d invited, %v", b.People, b.Invited, err)
	}
	var wrong entity.WrongError
	if _, err := w.Quote(ctx, ada, seats(2)); !errors.As(err, &wrong) || wrong.Field != "seats" || !strings.Contains(wrong.Text, "2 open invitations hold a seat each") {
		t.Errorf("2 seats: %v", err)
	}
	if q, b := w.make(t, seats(3)); q.Seats != 3 || b.Next.Seats != 3 {
		t.Errorf("3 seats: %+v, %+v", q, b)
	}

	must(t, w.takesBack(ada))
	// While nobody can be invited, nobody joins or takes one back: none holds.
	w.Inviting = false
	if _, err := w.Quote(ctx, ada, seats(1)); err != nil {
		t.Errorf("inviting is off: %v", err)
	}
	w.Inviting = true
	w.repo.fails = "CountPlaces"
	if _, err := w.Quote(ctx, ada, seats(3)); !errors.Is(err, down) {
		t.Errorf("without a count: %v", err)
	}

	// Stripe's own pages know nothing of them: what is set there counts, nobody
	// goes for it, and the page says that there are more than seats.
	w.hold(t, func(s *stripetest.Subscription) { s.Seats = 1 })
	w.repo.fails = ""
	if b, err := w.RefreshBilling(ctx, ada); err != nil || b.Seats != 1 || b.People != 1 || b.Invited != 2 {
		t.Errorf("lowered in Stripe: %d seats, %d people and %d invited, %v", b.Seats, b.People, b.Invited, err)
	}

	// Invited before there was a plan, they are more than the seats.
	w = subscribed(t, entity.PeriodMonth)
	w.invited(t, 1, 4)
	if q, b := w.make(t, seats(2)); q.Seats != 2 || b.Seats != 2 {
		t.Errorf("one more seat: %+v, %+v", q, b)
	}
	// What names no seats buys none for them.
	if q, b := w.make(t, pro(1)); q.Seats != 2 || b.Seats != 2 {
		t.Errorf("another change: %+v, %+v", q, b)
	}
}

// Nothing is paid in a trial: every change counts at once, and the trial stays.
func TestChangeInATrial(t *testing.T) {
	w := subscribed(t, entity.PeriodYear)
	w.hold(t, func(s *stripetest.Subscription) { s.Status = "trialing"; s.Agents = 4; s.AgentsAt = "price_agent" })
	q, b := w.make(t, pro(0))
	if !q.AtOnce || q.Due != plain(0) || !q.From.Equal(b.PaidUntil) || b.Period != entity.PeriodMonth || b.Status != entity.StatusTrial || b.ExtraAgents != 0 {
		t.Errorf("%+v, %+v", q, b)
	}
}

// Who stays on a plan pays the price they have, whatever it costs others now.
func TestAnOldPriceStays(t *testing.T) {
	w := subscribed(t, entity.PeriodMonth)
	w.make(t, pro(1))
	was := w.held()
	must(t, w.change(t, entity.PlanPro, func(p *entity.Plan) { p.SeatMonth, p.AgentMonth, p.State = 9900, 900, entity.PlanOffSale }))
	if q, b := w.make(t, pro(3)); q.Due != plain(200) || b.SeatAmount != 2000 || w.held().Price != was.Price || w.held().AgentsAt != was.AgentsAt {
		t.Errorf("%+v, %+v", q, b)
	}
	// So do the first agents, also where the plan sells none any more.
	for _, amount := range []int64{900, 0} {
		w.hold(t, func(s *stripetest.Subscription) { s.Agents, s.AgentsAt = 0, "" })
		must(t, w.change(t, entity.PlanPro, func(p *entity.Plan) { p.AgentMonth = amount }))
		b, err := w.RefreshBilling(ctx, ada)
		must(t, err)
		if b.AgentAmount != 100 || b.ExtraAgents != 0 {
			t.Errorf("the page says %d for one more, with %d", b.AgentAmount, b.ExtraAgents)
		}
		if q, b := w.make(t, pro(3)); q.Due != plain(300) || b.AgentAmount != 100 || w.held().AgentsAt != was.AgentsAt {
			t.Errorf("the first agents: %+v, %+v", q, b)
		}
	}
	// Another period is bought as everybody buys it.
	must(t, w.change(t, entity.PlanPro, func(p *entity.Plan) { p.AgentYear, p.State = 7700, entity.PlanOnSale }))
	if _, b := w.make(t, entity.Change{PlanID: entity.PlanPro, Period: entity.PeriodYear, ExtraAgents: 3}); b.AgentAmount != 7700 || b.SeatAmount != 20000 {
		t.Errorf("by the year: %+v", b)
	}
}

// A change that waits comes with the agents' price of the day it was made, and
// not of the day it counts from.
func TestAnOldPriceComesLater(t *testing.T) {
	w := subscribed(t, entity.PeriodYear)
	w.make(t, pro(0))
	must(t, w.change(t, entity.PlanPro, func(p *entity.Plan) { p.SeatMonth, p.AgentMonth = 2500, 200 }))
	next := w.shownWaiting().Next
	w.hold(t, func(s *stripetest.Subscription) { s.Price, s.Schedule = next.PriceID, "" })
	if _, b := w.make(t, pro(2)); b.SeatAmount != 2000 || b.AgentAmount != 100 || b.Period != entity.PeriodMonth {
		t.Errorf("%+v, after %+v", b, next)
	}
}

// A price that was made before one said what an extra agent cost with it: who
// pays it goes on, nobody is sold it any more, and the plan can be bought.
func TestAPriceWithoutItsAgents(t *testing.T) {
	w := subscribed(t, entity.PeriodMonth)
	must(t, w.db.Exec("UPDATE addon_stripe_prices SET agent_amount = 0").Error)
	was := w.held().Price
	w.stripe.Edit(was, func(p *stripetest.Price) { p.Key = strings.TrimSuffix(p.Key, "_100") })
	b, err := w.RefreshBilling(ctx, ada)
	must(t, err)
	if b.UnknownPrice || b.Status != entity.StatusActive || b.PlanID != entity.PlanPro || b.SeatAmount != 2000 || b.AgentAmount != 100 {
		t.Errorf("who pays it: %+v", b)
	}
	if _, b := w.make(t, pro(2)); b.AgentAmount != 100 || w.held().Price != was {
		t.Errorf("with agents: %+v", b)
	}
	if !w.get(t, entity.PlanPro).Missing {
		t.Error("the list does not ask for a save")
	}
	p, id, err := w.offer(ctx, monthly)
	must(t, err)
	if id == "" || id == was || p.ID != entity.PlanPro || w.held().Price != was {
		t.Errorf("sold at %q, after %q", id, was)
	}
	// Nothing is sold at no price, where what is stored of one is not so.
	must(t, w.db.Exec("UPDATE addon_stripe_prices SET agent_amount = 1").Error)
	if _, id, err := w.offer(ctx, monthly); !errors.Is(err, entity.ErrNotOffered) {
		t.Errorf("sold at %q: %v", id, err)
	}
}

// Who bought while there were no extra agents to buy has no old price for them.
func TestAgentsThatWereNotSoldThen(t *testing.T) {
	w := selling(t)
	must(t, w.change(t, entity.PlanPro, func(p *entity.Plan) { p.AgentMonth = 0 }))
	w.pay(t, w.buy(t, monthly))
	w.hold(t, func(s *stripetest.Subscription) { s.Status = "active" })
	var wrong entity.WrongError
	if _, err := w.Quote(ctx, ada, pro(1)); !errors.As(err, &wrong) || wrong.Field != "extraAgents" {
		t.Errorf("none for sale: %v", err)
	}
	must(t, w.change(t, entity.PlanPro, func(p *entity.Plan) { p.AgentMonth = 300 }))
	if _, b := w.make(t, pro(1)); b.AgentAmount != 300 {
		t.Errorf("%+v", b)
	}
	// Not on sale, and with no price in Stripe that they could be bought at.
	w.hold(t, func(s *stripetest.Subscription) { s.Agents, s.AgentsAt = 0, "" })
	must(t, w.change(t, entity.PlanPro, func(p *entity.Plan) { p.AgentMonth, p.State = 400, entity.PlanOffSale }))
	if _, err := w.Quote(ctx, ada, pro(1)); !errors.Is(err, entity.ErrNotOffered) {
		t.Errorf("not on sale: %v", err)
	}
}

func TestChangesThatCannotBeMade(t *testing.T) {
	w := subscribed(t, entity.PeriodMonth)
	must(t, w.CreatePlan(ctx, entity.Plan{Name: "Solo", AgentsIncluded: 1, AgentsMost: 1, SeatMonth: 500}), w.change(t, 4, onSale))
	var wrong entity.WrongError
	for name, ch := range map[string]entity.Change{
		"fewer than none": pro(-1), "too many": pro(491), "a plan without": {PlanID: 4, Period: entity.PeriodMonth, ExtraAgents: 1},
	} {
		if _, err := w.Quote(ctx, ada, ch); !errors.As(err, &wrong) || wrong.Field != "extraAgents" {
			t.Errorf("%s: %v", name, err)
		}
	}
	must(t, w.change(t, 4, func(p *entity.Plan) { p.AgentsMost = 5 }))
	if _, err := w.Quote(ctx, ada, entity.Change{PlanID: 4, Period: entity.PeriodMonth, ExtraAgents: 1}); !errors.As(err, &wrong) || !strings.Contains(wrong.Text, "Solo") {
		t.Errorf("agents that have no price: %v", err)
	}
	for name, tc := range map[string]struct {
		ch   entity.Change
		want error
	}{
		"the same":       {pro(0), entity.ErrSame},
		"no such plan":   {entity.Change{PlanID: 9, Period: entity.PeriodMonth}, entity.ErrNotOffered},
		"no such period": {entity.Change{PlanID: 4, Period: entity.PeriodYear}, entity.ErrNotOffered},
	} {
		if _, err := w.Quote(ctx, ada, tc.ch); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	member := entity.Buyer{UserID: 8, AccountID: 7}
	_, quoted := w.Quote(ctx, member, pro(1))
	_, changed := w.Change(ctx, member, pro(1), entity.Quote{At: now})
	_, next := w.NextPayment(ctx, member)
	for _, err := range []error{quoted, changed, next, w.takesBack(member)} {
		if !errors.Is(err, entity.ErrNotAdmin) {
			t.Errorf("by a member: %v", err)
		}
	}
	for want, do := range map[error]func(s *stripetest.Subscription){
		entity.ErrPayFirst: func(s *stripetest.Subscription) { s.Status = "past_due" }, entity.ErrEnding: func(s *stripetest.Subscription) { s.AtPeriodEnd = true },
		entity.ErrNotOurs: func(s *stripetest.Subscription) { s.Foreign = true }, entity.ErrNoSubscription: func(s *stripetest.Subscription) { s.Status, s.Ended = "canceled", now.Unix() },
	} {
		w := subscribed(t, entity.PeriodMonth)
		w.hold(t, do)
		if _, err := w.Quote(ctx, ada, pro(1)); !errors.Is(err, want) {
			t.Errorf("want %q: %v", want, err)
		}
	}
	w.organizations(t, 2)
	w.member(t, 2, 9, 1)
	undecided := entity.Buyer{UserID: 9, AccountID: 9}
	if _, err := w.Quote(ctx, undecided, pro(1)); !errors.Is(err, entity.ErrNoSubscription) {
		t.Errorf("undecided: %v", err)
	}
	if err := w.takesBack(undecided); !errors.Is(err, entity.ErrNoSubscription) {
		t.Errorf("undecided: %v", err)
	}
}

// What is charged is what was shown, or nothing.
func TestTheAmountShown(t *testing.T) {
	w := subscribed(t, entity.PeriodMonth)
	q, err := w.Quote(ctx, ada, pro(5))
	must(t, err)
	for name, do := range map[string]func(q *entity.Quote){
		"another amount": func(q *entity.Quote) { q.Due.Cents-- }, "another next one": func(q *entity.Quote) { q.Recurring.Cents++ }, "tax that came": func(q *entity.Quote) { q.Due.Taxed = !q.Due.Taxed }, "another tax": func(q *entity.Quote) { q.Due.Total++ }, "another tax later": func(q *entity.Quote) { q.Recurring.Total++ }, "fewer people": func(q *entity.Quote) { q.Seats-- },
		"later": func(q *entity.Quote) { q.AtOnce = false }, "too old": func(q *entity.Quote) { q.At = now.Add(-31 * time.Minute) },
		"of tomorrow": func(q *entity.Quote) { q.At = now.Add(time.Minute) }, "never shown": func(q *entity.Quote) { *q = entity.Quote{} },
	} {
		shown := q
		do(&shown)
		if _, err := w.Change(ctx, ada, pro(5), shown); !errors.Is(err, entity.ErrAmount) {
			t.Errorf("%s: %v", name, err)
		}
	}
	w.stripe.Tax(3)
	if _, err := w.Change(ctx, ada, pro(5), q); !errors.Is(err, entity.ErrAmount) {
		t.Errorf("the tax came: %v", err)
	}
	// What the page shows is the same twice, "$0.00 + tax", and what is charged
	// is not: 4 cents, then 104.
	w.stripe.Tax(300)
	w.stripe.Credit(796)
	covered, err := w.Quote(ctx, ada, pro(5))
	must(t, err)
	w.stripe.Credit(696)
	if again, err := w.Quote(ctx, ada, pro(5)); err != nil || again.Due.Cents != 0 || !again.Due.Taxed || covered.Due.Cents != 0 || !covered.Due.Taxed {
		t.Fatalf("shown %+v, then %+v: %v", covered.Due, again.Due, err)
	}
	if _, err := w.Change(ctx, ada, pro(5), covered); !errors.Is(err, entity.ErrAmount) {
		t.Errorf("less credit: %v", err)
	}
	// The same for the tax alone.
	w.stripe.Credit(0)
	taxedOnce, err := w.Quote(ctx, ada, pro(5))
	must(t, err)
	w.stripe.Tax(400)
	if _, err := w.Change(ctx, ada, pro(5), taxedOnce); !errors.Is(err, entity.ErrAmount) {
		t.Errorf("more tax: %v", err)
	}
	if w.held().Agents != 0 {
		t.Fatal("something was changed")
	}
	w.stripe.Tax(0)
	// Some minutes later it costs the same, as it is reckoned from the same moment.
	w.Now = func() time.Time { return now.Add(10 * time.Minute) }
	if _, err := w.Change(ctx, ada, pro(5), q); err != nil || w.held().Agents != 5 {
		t.Errorf("%v, %+v", err, w.held())
	}
	previews := w.stripe.Previews()
	if last := previews[len(previews)-2]; last.Get("subscription_details[proration_date]") != fmt.Sprint(now.Unix()) {
		t.Errorf("reckoned from %v", last)
	}
	// Twice at once: the second finds it done.
	if _, err := w.Change(ctx, ada, pro(5), q); !errors.Is(err, entity.ErrSame) {
		t.Errorf("again: %v", err)
	}
}

// Where the payment does not go through, nothing changes, and they are sent to
// Stripe's page to pay it.
func TestADeclinedCard(t *testing.T) {
	w := subscribed(t, entity.PeriodMonth)
	q, err := w.Quote(ctx, ada, pro(5))
	must(t, err)
	w.stripe.Decline(true)
	if url, err := w.Change(ctx, ada, pro(5), q); err != nil || url != "https://invoice.example/1" {
		t.Errorf("%q, %v", url, err)
	}
	b, err := w.Billing(ctx, ada)
	if err != nil || b.ExtraAgents != 0 || b.PendingUntil.IsZero() {
		t.Errorf("%+v, %v", b, err)
	}
	// They may pay it and not come back.
	var row model.Subscription
	must(t, w.db.Take(&row, 1).Error)
	if got := time.Unix(row.NextSyncAt, 0).Sub(now); got != held+time.Minute {
		t.Errorf("read again after %v", got)
	}
	// Until it is paid or dropped nothing else is changed.
	if _, err := w.Quote(ctx, ada, pro(1)); !errors.Is(err, entity.ErrPayFirst) {
		t.Errorf("another change: %v", err)
	}
	w.stripe.Break("/v1/invoices/", http.StatusInternalServerError, false)
	if err := w.takesBack(ada); !errors.Is(err, entity.ErrNoAnswer) {
		t.Errorf("not dropped: %v", err)
	}
	w.runOut(t)
	must(t, w.takesBack(ada))
	w.stripe.Decline(false)
	if _, b := w.make(t, pro(1)); b.ExtraAgents != 1 || !b.PendingUntil.IsZero() {
		t.Errorf("%+v", b)
	}
}

// What Stripe says cannot always be read. The card and the invoices can still
// be seen to.
func TestThePortalWithoutAReading(t *testing.T) {
	w := subscribed(t, entity.PeriodMonth)
	w.hold(t, func(s *stripetest.Subscription) { s.Status = "a status of tomorrow" })
	if url, err := w.Portal(ctx, ada); err != nil || url == "" {
		t.Errorf("%q, %v", url, err)
	}
	w.repo.overtaken = tries
	if url, err := w.Portal(ctx, ada); err != nil || url == "" {
		t.Errorf("overtaken: %q, %v", url, err)
	}
}

func TestChangeBreaksOff(t *testing.T) {
	for _, fails := range []string{"ListAdmins", "GetByOrganization", "ListPrices", "GetPlan", "CountPlaces", "ListPricesOfPlan"} {
		w := subscribed(t, entity.PeriodMonth)
		w.repo.fails = fails
		if _, err := w.Quote(ctx, ada, entity.Change{PlanID: studio, Period: entity.PeriodMonth}); !errors.Is(err, down) {
			t.Errorf("without %s: %v", fails, err)
		}
		if _, err := w.Change(ctx, ada, pro(1), entity.Quote{At: now}); !errors.Is(err, down) {
			t.Errorf("without %s: %v", fails, err)
		}
	}
	once := subscribed(t, entity.PeriodMonth)
	once.repo.fails, once.repo.spares = "ListPrices", new(int)
	*once.repo.spares = 1 // the reading
	if _, err := once.Quote(ctx, ada, pro(1)); !errors.Is(err, down) {
		t.Errorf("without its prices: %v", err)
	}
	w := subscribed(t, entity.PeriodMonth)
	later := entity.Change{PlanID: entity.PlanPro, Period: entity.PeriodMonth}
	w.make(t, pro(5))
	more, err := w.Quote(ctx, ada, pro(6))
	must(t, err)
	fewer, err := w.Quote(ctx, ada, later)
	must(t, err)
	for path, do := range map[string]func() error{
		"/v1/invoices":           func() error { _, err := w.Quote(ctx, ada, pro(6)); return err },
		"/v1/invoices/create":    func() error { _, err := w.Quote(ctx, ada, later); return err },
		"/v1/invoices/create_":   func() error { _, err := w.Change(ctx, ada, pro(6), more); return err },
		"/v1/subscriptions/":     func() error { _, err := w.Change(ctx, ada, pro(6), more); return err },
		"/v1/subscription_sched": func() error { _, err := w.Change(ctx, ada, later, fewer); return err },
		"/v1/invoices/create_p":  func() error { _, err := w.NextPayment(ctx, ada); return err },
	} {
		w.stripe.Break(path, http.StatusInternalServerError, false)
		if err := do(); !errors.Is(err, entity.ErrNoAnswer) {
			t.Errorf("without %s: %v", path, err)
		}
		if is := w.held(); is.Agents != 5 || is.Next != nil {
			t.Fatalf("without %s: %+v", path, is)
		}
		if strings.HasPrefix(path, "/v1/subscription") {
			w.runOut(t)
		}
	}
	// A schedule that was not filled in stayed: nobody can cancel with one, so
	// the portal takes it back, and a new try makes another.
	for name, then := range map[string]func(){
		"the portal": func() {
			w.stripe.Break("/v1/subscription_schedules/", http.StatusInternalServerError, false)
			if _, err := w.Portal(ctx, ada); !errors.Is(err, entity.ErrNoAnswer) || w.held().Schedule == "" {
				t.Errorf("%v, %+v", err, w.held())
			}
			if _, err := w.Portal(ctx, ada); err != nil || w.held().Schedule != "" {
				t.Errorf("%v, %+v", err, w.held())
			}
		},
		"a new try": func() {
			if _, b := w.make(t, later); b.Next.From.IsZero() || w.held().Next == nil {
				t.Errorf("%+v", b)
			}
			w.stripe.Break("/v1/subscription_schedules/", http.StatusInternalServerError, false)
			if err := w.takesBack(ada); !errors.Is(err, entity.ErrNoAnswer) || w.held().Next == nil {
				t.Errorf("%v", err)
			}
			w.runOut(t)
			must(t, w.takesBack(ada))
		},
	} {
		t.Log(name)
		// It is an old one, and not one that is being made just now.
		w.hold(t, func(s *stripetest.Subscription) { s.Schedule, s.Made = "sub_sched_9", 0 })
		then()
	}
	// What was changed is changed, also when it cannot be read again.
	log := logged(t)
	w.stripe.BeforeAnswer(nil)
	more, err = w.Quote(ctx, ada, pro(6))
	must(t, err)
	asked := 0
	var count func()
	count = func() {
		if asked++; w.held().Agents == 6 {
			w.repo.fails = "SaveReading"
			return
		}
		w.stripe.BeforeAnswer(count)
	}
	w.stripe.BeforeAnswer(count)
	if _, err := w.Change(ctx, ada, pro(6), more); err != nil || !strings.Contains(log.String(), "could not be read yet") {
		t.Errorf("%v after %d answers", err, asked)
	}
	// Until it is, nothing else is changed.
	w.runOut(t)
	w.repo.fails = "SaveReading"
	if err := w.takesBack(ada); !errors.Is(err, down) {
		t.Errorf("%v", err)
	}
}

// What is made of a subscription that has more than one item of a kind.
func TestItems(t *testing.T) {
	prices := map[string]entity.Price{"seat": {Item: entity.ItemSeat}, "agent": {Item: entity.ItemAgent}}
	got := items([]entity.Paid{{ItemID: "a", PriceID: "agent", Quantity: 1}, {ItemID: "b", PriceID: "seat", Quantity: 1}, {ItemID: "c", PriceID: "seat", Quantity: 2}, {ItemID: "d", PriceID: "agent", Quantity: 3}},
		prices, entity.Paid{PriceID: "new", Quantity: 3}, entity.Paid{})
	want := []entity.Paid{{ItemID: "c", PriceID: "seat"}, {ItemID: "d", PriceID: "agent"}, {ItemID: "b", PriceID: "new", Quantity: 3, WasPriceID: "seat"}, {ItemID: "a", WasPriceID: "agent"}}
	if len(got) != len(want) {
		t.Fatalf("%+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: %+v", i, got[i])
		}
	}
}

// What they pay is compared, by the same period.
func TestLess(t *testing.T) {
	month := func(amount int64) entity.Price { return entity.Price{Period: entity.PeriodMonth, Amount: amount} }
	pro := entity.Plan{ID: 2, SeatMonth: 2000, SeatYear: 20000}
	for name, tc := range map[string]struct {
		was, is entity.Plan
		paid    entity.Price
		period  entity.Period
		want    bool
	}{
		"a smaller plan":                       {pro, entity.Plan{ID: 3, SeatMonth: 1000}, month(2000), entity.PeriodMonth, true},
		"a bigger plan":                        {pro, entity.Plan{ID: 3, SeatMonth: 3000}, month(2000), entity.PeriodMonth, false},
		"bigger than their old price":          {entity.Plan{ID: 2, SeatMonth: 9900}, entity.Plan{ID: 3, SeatMonth: 6000}, month(2000), entity.PeriodMonth, false},
		"smaller, by the year from now on":     {pro, entity.Plan{ID: 3, SeatMonth: 1000, SeatYear: 10000}, month(2000), entity.PeriodYear, true},
		"smaller, and only sold by the year":   {pro, entity.Plan{ID: 3, SeatYear: 10000}, month(2000), entity.PeriodYear, true},
		"bigger, and only sold by the year":    {pro, entity.Plan{ID: 3, SeatYear: 60000}, month(2000), entity.PeriodYear, false},
		"smaller, with no period they share":   {entity.Plan{ID: 2, SeatMonth: 2000}, entity.Plan{ID: 3, SeatYear: 10000}, month(2000), entity.PeriodYear, true},
		"the same plan, by the year from now":  {pro, pro, month(2000), entity.PeriodYear, false},
		"the same plan, by the month from now": {pro, pro, entity.Price{Period: entity.PeriodYear, Amount: 20000}, entity.PeriodMonth, true},
	} {
		if got := less(tc.was, tc.is, tc.paid, entity.Change{Period: tc.period, Seats: 1}, entity.Subscription{Seats: 1}, 10, 10); got != tc.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// The subscription went on for another period since the price was shown: what
// was to come in a day would come in a month.
func TestRenewedMeanwhile(t *testing.T) {
	w := subscribed(t, entity.PeriodMonth)
	w.make(t, pro(5))
	q, err := w.Quote(ctx, ada, pro(1))
	must(t, err)
	w.hold(t, func(s *stripetest.Subscription) { s.PaidUntil += 31 * 24 * 3600 })
	if _, err := w.Change(ctx, ada, pro(1), q); !errors.Is(err, entity.ErrAmount) || w.held().Next != nil {
		t.Errorf("%v, %+v", err, w.held())
	}
}

// Stripe reckons nothing at a time before the period that is paid for now: the
// price is shown anew, and not "Stripe did not answer" again and again.
func TestRenewedSinceTheQuoteForMore(t *testing.T) {
	w := subscribed(t, entity.PeriodMonth)
	q, err := w.Quote(ctx, ada, pro(5))
	must(t, err)
	w.hold(t, func(s *stripetest.Subscription) { s.PaidFrom = now.Unix() + 60 })
	if _, err := w.Change(ctx, ada, pro(5), q); !errors.Is(err, entity.ErrAmount) || w.held().Agents != 0 {
		t.Errorf("%v, %+v", err, w.held())
	}
}

// What is made just now by one request is not let go by another.
func TestAScheduleThatIsBeingMade(t *testing.T) {
	w := subscribed(t, entity.PeriodMonth)
	w.hold(t, func(s *stripetest.Subscription) { s.Schedule, s.Made = "sub_sched_9", now.Unix()-1 })
	if _, err := w.Quote(ctx, ada, pro(5)); !errors.Is(err, entity.ErrBusy) || w.held().Schedule == "" {
		t.Errorf("%v, %+v", err, w.held())
	}
	if url, err := w.Portal(ctx, ada); err != nil || url == "" || w.held().Schedule == "" {
		t.Errorf("%q, %v, %+v", url, err, w.held())
	}
}

// Who has more agents than the plan allows by now keeps them, or gives up some.
func TestMoreAgentsThanAllowed(t *testing.T) {
	w := subscribed(t, entity.PeriodMonth)
	w.make(t, pro(50))
	must(t, w.change(t, entity.PlanPro, func(p *entity.Plan) { p.AgentsMost = 20 }))
	if _, err := w.Quote(ctx, ada, pro(51)); err == nil || !strings.Contains(err.Error(), "At most 50") {
		t.Errorf("more: %v", err)
	}
	if q, _ := w.make(t, pro(40)); q.AtOnce {
		t.Errorf("fewer: %+v", q)
	}
}

// A change that came meanwhile is not told as taken back.
func TestTakenBackTooLate(t *testing.T) {
	w := subscribed(t, entity.PeriodMonth)
	w.make(t, pro(5))
	w.make(t, pro(1))
	w.hold(t, func(s *stripetest.Subscription) { s.Agents, s.Next = 1, nil })
	if err := w.takesBack(ada); !errors.Is(err, entity.ErrNothingWaits) {
		t.Errorf("%v", err)
	}
}

// The schedule of a change for less stays for a period after it was made. Its
// dates are not those of what is bought next.
func TestAfterAChangeForLess(t *testing.T) {
	w := subscribed(t, entity.PeriodMonth)
	left := func(s *stripetest.Subscription) { s.Schedule, s.Marked = "sub_sched_9", true }
	w.hold(t, left)
	if q, b := w.make(t, pro(5)); !q.AtOnce || b.ExtraAgents != 5 || w.held().Schedule != "" {
		t.Errorf("more: %+v, %+v", b, w.held())
	}
	w.hold(t, left)
	if _, b := w.make(t, pro(1)); b.Next.ExtraAgents != 1 || w.held().Schedule != "sub_sched_"+w.held().ID {
		t.Errorf("less: %+v, %+v", b, w.held())
	}
	w = subscribed(t, entity.PeriodMonth)
	w.hold(t, left)
	w.stripe.Break("/v1/subscription_schedules/", http.StatusInternalServerError, false)
	if _, err := w.Quote(ctx, ada, pro(5)); !errors.Is(err, entity.ErrNoAnswer) {
		t.Errorf("it cannot go: %v", err)
	}
}

// What somebody planned in Stripe by hand is theirs.
func TestAScheduleOfOthers(t *testing.T) {
	w := subscribed(t, entity.PeriodMonth)
	w.hold(t, func(s *stripetest.Subscription) { s.Schedule, s.Ends = "sub_sched_9", "cancel" })
	if _, err := w.Quote(ctx, ada, pro(5)); !errors.Is(err, entity.ErrEnding) {
		t.Errorf("one that ends it: %v", err)
	}
	if _, err := w.Portal(ctx, ada); err != nil || w.held().Schedule == "" {
		t.Errorf("%v, %+v", err, w.held())
	}
	w.hold(t, func(s *stripetest.Subscription) {
		s.Ends, s.Next = "", &stripetest.Subscription{Seats: 1, Price: "price_foreign"}
	})
	if err := w.takesBack(ada); !errors.Is(err, entity.ErrNotOurs) || w.held().Next == nil {
		t.Errorf("%v, %+v", err, w.held())
	}
	w.hold(t, func(s *stripetest.Subscription) { s.Ends, s.Next = "renew", nil })
	if _, err := w.Quote(ctx, ada, pro(5)); !errors.Is(err, entity.ErrNotOurs) || w.held().Schedule == "" {
		t.Errorf("one that does something else at its end: %v, %+v", err, w.held())
	}
}

// It is taken back, also where that cannot be read.
func TestTakenBackUnread(t *testing.T) {
	log := logged(t)
	w := subscribed(t, entity.PeriodMonth)
	w.make(t, pro(5))
	w.make(t, pro(1))
	w.repo.fails, w.repo.spares = "SaveReading", new(int)
	*w.repo.spares = 1
	if err := w.takesBack(ada); err != nil || w.held().Next != nil || !strings.Contains(log.String(), "taken back and could not be read yet") {
		t.Errorf("%v, %+v", err, w.held())
	}
}

// A discount that was given in Stripe stays.
func TestAChangeKeepsTheDiscount(t *testing.T) {
	w := subscribed(t, entity.PeriodMonth)
	w.make(t, pro(5))
	w.hold(t, func(s *stripetest.Subscription) { s.Discount = "di_1" })
	if _, b := w.make(t, pro(1)); b.Next.ExtraAgents != 1 {
		t.Errorf("%+v", b)
	}
}

// A plan that somebody has, or is about to have, is not deleted; one that was
// deleted a moment after it was bought can be left.
func TestDeletedPlans(t *testing.T) {
	w := subscribed(t, entity.PeriodMonth)
	w.make(t, entity.Change{PlanID: studio, Period: entity.PeriodMonth})
	w.make(t, entity.Change{PlanID: entity.PlanPro, Period: entity.PeriodMonth})
	must(t, w.change(t, entity.PlanPro, func(p *entity.Plan) { p.State = entity.PlanOffSale }))
	if err := w.remove(entity.PlanPro); !errors.Is(err, entity.ErrInUse) {
		t.Errorf("they are about to have it: %v", err)
	}
	must(t, w.takesBack(ada), w.change(t, entity.PlanPro, func(p *entity.Plan) { p.State = entity.PlanOnSale }),
		w.db.Exec("UPDATE addon_stripe_plans SET state = ? WHERE id = ?", model.PlanDeleted, studio).Error,
		w.db.Exec("DELETE FROM addon_stripe_prices WHERE plan_id = ? AND item = ?", studio, model.ItemAgent).Error)
	if _, err := w.Quote(ctx, ada, entity.Change{PlanID: studio, Period: entity.PeriodMonth, ExtraAgents: 2}); !errors.Is(err, entity.ErrNotOffered) {
		t.Errorf("agents that were never sold with it: %v", err)
	}
	if _, b := w.make(t, entity.Change{PlanID: entity.PlanPro, Period: entity.PeriodMonth}); b.NextPlan.ID != entity.PlanPro {
		t.Errorf("%+v", b)
	}
}

// Stripe did it, and its answer was lost: nobody is told that nothing changed.
// A change for later is undone then, and it is true.
func TestALostAnswer(t *testing.T) {
	const path = "/v1/subscription"
	w := subscribed(t, entity.PeriodMonth)
	for _, agents := range []int64{5, 1} { // at once, and later
		q, err := w.Quote(ctx, ada, pro(agents))
		must(t, err)
		if agents == 5 {
			w.stripe.Break(path+"s/", http.StatusInternalServerError, true)
		} else {
			w.stripe.Break(path+"_schedules/", http.StatusInternalServerError, true)
		}
		if url, err := w.Change(ctx, ada, pro(agents), q); url != "" || agents == 5 && err != nil || agents == 1 && !errors.Is(err, entity.ErrNoAnswer) {
			t.Errorf("%d agents: %q, %v", agents, url, err)
		}
	}
	if is := w.held(); is.Agents != 5 || is.Next != nil || is.Schedule != "" {
		t.Errorf("%+v", is)
	}
	// Stripe is away for good: it is not known.
	w = subscribed(t, entity.PeriodMonth)
	q, err := w.Quote(ctx, ada, pro(5))
	must(t, err)
	w.stripe.Break(path+"s/", http.StatusInternalServerError, true)
	var away func()
	away = func() {
		if w.held().Agents == 5 {
			w.stripe.Fail(http.StatusInternalServerError)
			return
		}
		w.stripe.BeforeAnswer(away)
	}
	w.stripe.BeforeAnswer(away)
	if _, err := w.Change(ctx, ada, pro(5), q); !errors.Is(err, entity.ErrUnclear) {
		t.Errorf("%v", err)
	}
	// Nobody joins until it is read, so that is as soon as the hold is over.
	if row, err := w.repo.GetByOrganization(ctx, 1); err != nil || row.ChangingUntil == 0 || row.NextSyncAt != row.ChangingUntil+60 {
		t.Errorf("held until %d and read at %d, %v", row.ChangingUntil, row.NextSyncAt, err)
	}
	// The payment did not go through, and nor did the answer.
	w = subscribed(t, entity.PeriodMonth)
	q, err = w.Quote(ctx, ada, pro(5))
	must(t, err)
	w.stripe.Decline(true)
	w.stripe.Break(path+"s/", http.StatusInternalServerError, true)
	if _, err := w.Change(ctx, ada, pro(5), q); !errors.Is(err, entity.ErrPayFirst) {
		t.Errorf("%v", err)
	}
}

// Taken back is what was shown, and not what somebody planned since.
func TestAnotherChangeWaits(t *testing.T) {
	w := subscribed(t, entity.PeriodMonth)
	w.make(t, pro(5))
	w.make(t, pro(1))
	is := w.shownWaiting()
	for name, other := range map[string]func(*entity.Waiting){
		"nothing":       func(s *entity.Waiting) { *s = entity.Waiting{} },
		"a payment":     func(s *entity.Waiting) { *s = entity.Waiting{PendingUntil: now} },
		"another day":   func(s *entity.Waiting) { s.Next.From = s.Next.From.Add(time.Hour) },
		"other agents":  func(s *entity.Waiting) { s.Next.ExtraAgents = 3 },
		"more people":   func(s *entity.Waiting) { s.Next.Seats++ },
		"another price": func(s *entity.Waiting) { s.Next.PriceID = "price_9" },
	} {
		shown := is
		other(&shown)
		if err := w.TakeBack(ctx, ada, shown); !errors.Is(err, entity.ErrNotShown) || w.held().Next == nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	must(t, w.TakeBack(ctx, ada, is))
}

// The same change again, once extra agents cost something else with it, is
// another one: an older page does not take it back.
func TestTheSameChangeAtAnotherPrice(t *testing.T) {
	w := subscribed(t, entity.PeriodYear)
	w.make(t, pro(0))
	is := w.shownWaiting()
	must(t, w.TakeBack(ctx, ada, is), w.change(t, entity.PlanPro, func(p *entity.Plan) { p.AgentMonth = 900 }))
	w.make(t, pro(0))
	if err := w.TakeBack(ctx, ada, is); !errors.Is(err, entity.ErrNotShown) || w.held().Next == nil {
		t.Errorf("%v, %+v", err, w.held().Next)
	}
	must(t, w.takesBack(ada))
}

// Who goes to another plan keeps the price that its extra agents have then, so
// it is told, also to who takes none along.
func TestTheAgentsPriceOfAnotherPlan(t *testing.T) {
	w := subscribed(t, entity.PeriodMonth)
	to := entity.Change{PlanID: studio, Period: entity.PeriodMonth}
	early, err := w.Quote(ctx, ada, to)
	must(t, err, w.change(t, studio, func(p *entity.Plan) { p.AgentMonth = 900 }))
	q, err := w.Quote(ctx, ada, to)
	if err != nil || early.AgentAmount != 100 || q.AgentAmount != 900 || q.Due != early.Due || q.Recurring != early.Recurring {
		t.Errorf("%+v, then %+v: %v", early, q, err)
	}
	early.Revision = q.Revision
	if _, err := w.Change(ctx, ada, to, early); !errors.Is(err, entity.ErrAmount) {
		t.Errorf("as it was before: %v", err)
	}
	if _, b := w.make(t, to); b.AgentAmount != 900 {
		t.Errorf("then it is %d", b.AgentAmount)
	}
}

func TestNextPayment(t *testing.T) {
	w := subscribed(t, entity.PeriodMonth)
	if _, err := w.RefreshBilling(ctx, ada); err != nil {
		t.Fatal(err)
	}
	pays := ""
	want := func(cents int64, what string) {
		t.Helper()
		if got, err := w.NextPayment(ctx, ada); err != nil || got != (entity.Payment{Amount: plain(cents), Currency: pays}) {
			t.Errorf("%s: %v, %v", what, got, err)
		}
	}
	want(2000, "as it is")
	pays = "GBP"
	w.hold(t, func(s *stripetest.Subscription) { s.Pays = "gbp" })
	want(2000, "in pounds")
	pays = ""
	w.hold(t, func(s *stripetest.Subscription) { s.Pays = "" })
	w.hold(t, func(s *stripetest.Subscription) { s.OnItsWay = true })
	if got, err := w.NextPayment(ctx, ada); err != nil || got != (entity.Payment{Amount: plain(2000), OnItsWay: true}) {
		t.Errorf("the one before not there yet: %v, %v", got, err)
	}
	w.hold(t, func(s *stripetest.Subscription) { s.OnItsWay = false })
	w.stripe.BreakRead("/v1/subscriptions", http.StatusInternalServerError)
	want(2000, "without its currency")
	w.make(t, pro(5))
	w.make(t, pro(1))
	want(2100, "with a change that waits")
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET ends_at = ?", now).Error)
	want(0, "cancelled")
	// Cancelled for a later day, as only Stripe's dashboard can: it is paid until then.
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET ends_at = ?", now.AddDate(0, 6, 0)).Error)
	want(2100, "cancelled for later")
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET ends_at = NULL, stripe_account = 'acct_old'").Error)
	want(0, "in another account")
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET status = ?", model.StatusFree).Error)
	want(0, "with none")
}

// A change that somebody made in Stripe is told, and is of no plan here.
func TestAChangeMadeInStripe(t *testing.T) {
	w := subscribed(t, entity.PeriodMonth)
	w.hold(t, func(s *stripetest.Subscription) {
		s.Schedule, s.Next = "sub_sched_9", &stripetest.Subscription{Seats: 1, Price: "price_foreign"}
	})
	b, err := w.RefreshBilling(ctx, ada)
	if err != nil || b.Next.From.IsZero() || b.Next.PlanID != entity.PlanNone || b.NextPlan.ID != 0 || b.UnknownPrice {
		t.Errorf("%+v, %v", b, err)
	}
}

// A plan that says no number of agents has the system default, and is compared
// by it: less than what they have counts from the next payment on, more at once.
func TestLessByWhatIsAllowed(t *testing.T) {
	for name, tc := range map[string]struct {
		agents map[int16]int64
		atOnce bool
	}{
		"no limit":                 {map[int16]int64{studio: -1}, true},
		"nothing is limited":       {nil, true},
		"more than they have":      {map[int16]int64{studio: 12}, true},
		"fewer than they have now": {map[int16]int64{studio: 11}, false},
	} {
		w := subscribed(t, entity.PeriodMonth)
		w.make(t, pro(2)) // 12 with them
		must(t, w.change(t, studio, func(p *entity.Plan) { p.AgentsIncluded = 0 }))
		w.agents = tc.agents
		if q, err := w.Quote(ctx, ada, entity.Change{PlanID: studio, Period: entity.PeriodMonth}); err != nil || q.AtOnce != tc.atOnce {
			t.Errorf("%s: %+v, %v", name, q, err)
		}
	}
	w := subscribed(t, entity.PeriodMonth)
	must(t, w.change(t, studio, func(p *entity.Plan) { p.AgentsIncluded = 0 }))
	w.limits = down
	if _, err := w.Quote(ctx, ada, entity.Change{PlanID: studio, Period: entity.PeriodMonth}); !errors.Is(err, down) {
		t.Errorf("what it allows is not known: %v", err)
	}
	w.limits, w.agents = nil, map[int16]int64{studio: 100}
	w.make(t, entity.Change{PlanID: studio, Period: entity.PeriodMonth})
	w.limits = down
	if _, err := w.Quote(ctx, ada, pro(0)); !errors.Is(err, down) {
		t.Errorf("what they have is not known: %v", err)
	}
}

// Additional agent connections allow nothing more where there is no limit: none are sold, and
// who has some can give them up.
func TestNoExtraAgentsWithoutALimit(t *testing.T) {
	var wrong entity.WrongError
	w := subscribed(t, entity.PeriodMonth)
	w.make(t, pro(5))
	must(t, w.change(t, studio, func(p *entity.Plan) { p.AgentsIncluded = 0 }))
	w.agents = map[int16]int64{studio: -1}
	if _, err := w.Quote(ctx, ada, entity.Change{PlanID: studio, Period: entity.PeriodMonth, ExtraAgents: 5}); !errors.As(err, &wrong) || wrong.Text != "Studio has no limit of agent connections, so there are no additional ones to buy." {
		t.Errorf("taken along: %v", err)
	}
	must(t, w.change(t, entity.PlanPro, func(p *entity.Plan) { p.AgentsIncluded = 0 }))
	w.agents[entity.PlanPro] = -1
	if _, err := w.Quote(ctx, ada, pro(6)); !errors.As(err, &wrong) || wrong.Field != "extraAgents" {
		t.Errorf("one more: %v", err)
	}
	// They are paid until then.
	if q, b := w.make(t, pro(3)); q.AtOnce || b.Next.ExtraAgents != 3 {
		t.Errorf("fewer: %+v, %+v", q, b)
	}
}

func TestCheckoutCodeSurvivesChanges(t *testing.T) {
	w := selling(t)
	w.PromotionCodes = true
	log := logged(t)
	var counts []addon.Count
	w.Count = func(_ context.Context, count addon.Count) { counts = append(counts, count) }
	must(t, w.CreatePlan(ctx, entity.Plan{Name: "Studio", AgentsIncluded: 50, AgentsMost: 500, SeatMonth: 6000, SeatYear: 60000, AgentMonth: 100, AgentYear: 1000}), w.change(t, studio, onSale))
	if b, err := w.Billing(ctx, ada); err != nil || !b.PromotionCodes {
		t.Fatalf("the page does not know of codes: %v", err)
	}
	page := w.buy(t, entity.Order{PlanID: entity.PlanPro, Period: entity.PeriodMonth})
	if len(counts) != 1 || counts[0] != (addon.Count{Action: ActionPromotionCheckout, UserID: ada.UserID, Actor: "human"}) || !strings.Contains(log.String(), `"promotion_codes":true`) {
		t.Fatalf("promotion checkout counts: %+v", counts)
	}
	for _, code := range []string{"wrong", "expired", "exhausted", "new-only"} {
		if w.stripe.ApplyCode(page.ID, code) || w.stripe.Checkouts()[0] != page || len(w.stripe.Held(page.Customer)) != 0 {
			t.Fatal("rejection changed the order")
		}
	}
	if !w.stripe.ApplyCode(page.ID, "SAVE") {
		t.Fatal("code refused")
	}
	w.pay(t, page)
	w.begins(t, 14)
	w.reminded(t, now)
	if len(w.bodies) != 1 || !strings.Contains(w.bodies[0], "a discount was given") || !strings.Contains(w.bodies[0], ": $0.00.") || !strings.Contains(w.bodies[0], "then $20.00 + tax where it applies every month before any discount, until you cancel") {
		t.Fatalf("%q", w.bodies)
	}
	change := func(plan int16, period entity.Period, n int64, immediate bool) {
		t.Helper()
		q, _ := w.make(t, entity.Change{PlanID: plan, Period: period, Seats: n})
		if q.AtOnce != immediate || !q.Discounted || w.held().Discount != "di_checkout" {
			t.Fatalf("%+v", q)
		}
	}
	change(studio, entity.PeriodYear, 2, true)
	if next, err := w.NextPayment(ctx, ada); err != nil || !next.Discounted {
		t.Fatalf("%+v, %v", next, err)
	}
	w.hold(t, func(s *stripetest.Subscription) { s.Status = "active" })
	change(studio, entity.PeriodYear, 3, true)
	change(entity.PlanPro, entity.PeriodYear, 1, false)
}

// A once-only code can still be on the checkout after the subscription
// has lost it. Neither the code nor a zero trial invoice tells us what is due.
func TestCodeAlreadyUsedAtTrialStart(t *testing.T) {
	w := selling(t)
	w.PromotionCodes = true
	w.Count = func(context.Context, addon.Count) {}
	page := w.buy(t, entity.Order{PlanID: entity.PlanPro, Period: entity.PeriodMonth})
	if !w.stripe.ApplyCode(page.ID, "SAVE") {
		t.Fatal("code refused")
	}
	w.pay(t, page)
	w.hold(t, func(s *stripetest.Subscription) { s.Discount = "" })
	w.begins(t, 14)
	w.stripe.Credit(125)
	w.reminded(t, now)
	if len(w.bodies) != 1 || !strings.Contains(w.bodies[0], "a discount was given") || !strings.Contains(w.bodies[0], ": $18.75.") || !strings.Contains(w.bodies[0], "before any discount, until you cancel") {
		t.Fatalf("%q", w.bodies)
	}
}

// While no code can be entered nobody is told of one: not the page, not the log,
// and nothing is counted.
func TestWithoutCodes(t *testing.T) {
	w := selling(t)
	log := logged(t)
	w.Count = func(_ context.Context, count addon.Count) { t.Errorf("counted %+v", count) }
	page := w.buy(t, entity.Order{PlanID: entity.PlanPro, Period: entity.PeriodMonth})
	if page.PromotionCodes != "" || w.stripe.ApplyCode(page.ID, "SAVE") || !strings.Contains(log.String(), "a checkout was opened") || strings.Contains(log.String(), "promotion") {
		t.Errorf("%+v: %s", page, log)
	}
	b := w.pay(t, page)
	next, err := w.NextPayment(ctx, ada)
	must(t, err)
	q, err := w.Quote(ctx, ada, pro(1))
	must(t, err)
	if b.PromotionCodes || next.Discounted || q.Discounted {
		t.Errorf("a discount: %+v, %+v, %+v", b.PromotionCodes, next, q)
	}
}
