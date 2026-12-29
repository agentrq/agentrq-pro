// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/mapper"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq-pro/stripe/internal/stripetest"
	"github.com/agentrq/agentrq/backend/addon"
)

var (
	ada      = entity.Buyer{UserID: 7, AccountID: 7, Email: "ada@example.com"}
	monthly  = entity.Order{PlanID: entity.PlanPro, Period: entity.PeriodMonth, Seats: 1, SeatAmount: 2000, AgentAmount: 100, TrialDays: 14, PlanName: "Pro", AddsTax: true, Terms: accepted, Refunds: entity.Refunds, AgreesToRenew: true, Renewal: entity.Renewal(entity.PeriodMonth), Promises: entity.PromisesOf(entity.PeriodMonth, 14, true)}
	accepted = entity.Terms{URL: "https://agentrq.example/terms", Version: "January 2027"}
)

// selling has Ada's organization, with no plan yet, and Pro on sale.
func selling(t *testing.T) *world {
	t.Helper()
	w := planned(t)
	w.organizations(t, 1)
	w.member(t, 1, 7, 1)
	must(t, OrganizationMade(ctx, w.repo, 1, now), w.change(t, entity.PlanPro, onSale))
	return w
}

// personal has each person be an admin of the organization of their id, which is
// their own.
func (w *world) personal(t *testing.T, ids ...int64) {
	t.Helper()
	for _, id := range ids {
		must(t, w.db.Exec("INSERT INTO addon_authn_members (id, created_at, organization_id, user_id, role) VALUES (?, ?, ?, ?, 1)", id, now, id, id).Error)
	}
}

// member has user be in organization, as its founder when they are the first
// there and founded no other.
func (w *world) member(t *testing.T, organization, user, role int64) {
	t.Helper()
	id := organization*100 + user
	var there int64
	must(t, w.db.Table("addon_authn_members").Where("organization_id = ? OR id = ?", organization, user).Count(&there).Error)
	if there == 0 {
		id = user
	}
	must(t, w.db.Exec("INSERT INTO addon_authn_members (id, created_at, organization_id, user_id, role) VALUES (?, ?, ?, ?, ?)", id, now, organization, user, role).Error)
}

// invited has open invitations to organization, and one that ended.
func (w *world) invited(t *testing.T, organization int64, open int) {
	t.Helper()
	for i := range open + 1 {
		ends := time.Now().UTC().Add(time.Hour)
		if i == open {
			ends = ends.Add(-2 * time.Hour)
		}
		must(t, w.db.Exec("INSERT INTO addon_authn_invitations (id, created_at, expires_at, invited_by, organization_id, email, role) VALUES (?, ?, ?, 7, ?, ?, 2)", organization*1000+int64(i), now, ends, organization, fmt.Sprintf("p%d@example.com", i)).Error)
	}
}

// shown is o as the page sends it, with what it shows.
func (w *world) shown(t *testing.T, o entity.Order) entity.Order {
	t.Helper()
	b, err := w.Billing(ctx, ada)
	must(t, err)
	for _, p := range b.Offers {
		if p.ID == o.PlanID {
			o.PlanName, o.SeatAmount, o.AgentAmount, o.TrialDays = p.Name, p.Price(entity.ItemSeat, o.Period), p.Price(entity.ItemAgent, o.Period), b.Trial(p)
		}
	}
	o.Promises = entity.PromisesOf(o.Period, o.TrialDays, b.Reminds)
	o.Seats, o.AddsTax, o.Terms, o.Refunds, o.AgreesToRenew, o.Renewal = max(o.Seats, b.People), b.AddsTax, b.Terms, entity.ToldWith(b.Terms), true, entity.Renewal(o.Period)
	return o
}

// The price of a person holds what extra agents will cost them later, so an
// order from an old page is refused also where only that is another.
func TestAnOrderNamesTheAgentsPrice(t *testing.T) {
	w := selling(t)
	o := w.shown(t, monthly)
	must(t, w.change(t, entity.PlanPro, func(p *entity.Plan) { p.AgentMonth = 900 }))
	if _, err := w.Checkout(ctx, ada, o); !errors.Is(err, entity.ErrAmount) {
		t.Errorf("from the old page: %v", err)
	}
	_, err := w.Checkout(ctx, ada, w.shown(t, monthly))
	must(t, err)
}

// Whoever has a price for a person can buy extra agents at the one that came
// with it, also when making them broke off and the plan is off sale by then.
func TestAPersonIsNotSoldBeforeTheAgents(t *testing.T) {
	for made := range 4 {
		w := selling(t)
		// As after a change of the account in Stripe.
		must(t, w.db.Exec("DELETE FROM addon_stripe_prices").Error)
		w.repo.fails, w.repo.spares = "SavePrice", &made
		if _, err := w.Checkout(ctx, ada, w.shown(t, monthly)); !errors.Is(err, down) {
			t.Fatalf("it did not break off: %v", err)
		}
		w.repo.fails, w.repo.spares = "", nil
		w.pay(t, w.buy(t, monthly))
		must(t, w.change(t, entity.PlanPro, func(p *entity.Plan) { p.State = entity.PlanOffSale }))
		if _, b := w.make(t, pro(1)); b.ExtraAgents != 1 || b.AgentAmount != 100 {
			t.Errorf("after %d prices: %+v", made, b)
		}
	}
}

func (w *world) buy(t *testing.T, o entity.Order) stripetest.Checkout {
	t.Helper()
	url, err := w.Checkout(ctx, ada, w.shown(t, o))
	must(t, err)
	made := w.stripe.Checkouts()
	last := made[len(made)-1]
	if url != "https://checkout.example/"+last.ID {
		t.Errorf("sent to %q", url)
	}
	return last
}

// afterPage runs f once Stripe made the page n, before it says so.
func (w *world) afterPage(n int, f func()) {
	w.stripe.BeforeAnswer(func() {
		if len(w.stripe.Checkouts()) < n {
			w.afterPage(n, f)
			return
		}
		f()
	})
}

func (w *world) pay(t *testing.T, c stripetest.Checkout) entity.Billing {
	t.Helper()
	if !w.stripe.Pay(c.ID) {
		t.Fatalf("%+v cannot be paid", c)
	}
	b, err := w.RefreshBilling(ctx, ada)
	must(t, err)
	return b
}

func TestSubscribing(t *testing.T) {
	log := logged(t)
	w := selling(t)
	b, err := w.Billing(ctx, ada)
	if err != nil || b.Status != entity.StatusNone || len(b.Offers) != 1 || b.Offers[0].ID != entity.PlanPro || b.Plan.ID != 0 || !b.CanSubscribe() {
		t.Fatalf("before: %+v, %v", b, err)
	}
	c := w.buy(t, monthly)
	if c.Seats != 1 || c.TrialDays != 14 || !c.Managed || c.Expires != now.Add(time.Hour).Unix() ||
		c.Done != "https://app.example/settings?tab=addon-stripe-billing&organization=00000000001&checkout=done" || c.Back != "https://app.example/settings?tab=addon-stripe-billing&organization=00000000001&checkout=back" {
		t.Errorf("%+v", c)
	}
	// Whoever closes the page and comes back is where they were.
	if b, err := w.RefreshBilling(ctx, ada); err != nil || b.Status != entity.StatusNone {
		t.Errorf("without paying: %+v, %v", b, err)
	}
	b = w.pay(t, c)
	if b.Status != entity.StatusTrial || b.Plan.ID != entity.PlanPro || b.Period != entity.PeriodMonth || b.Seats != 1 || !b.TrialUsed || b.PaidUntil.Unix() != c.Expires || b.CanSubscribe() {
		t.Errorf("after: %+v", b)
	}
	if _, err := w.Checkout(ctx, ada, monthly); !errors.Is(err, entity.ErrHasPlan) {
		t.Errorf("a second one: %v", err)
	}
	if n := len(w.stripe.Checkouts()); n != 1 {
		t.Errorf("%d pages were made", n)
	}
	if url, err := w.Portal(ctx, ada); err != nil || url == "" {
		t.Errorf("the portal: %q, %v", url, err)
	}
	// Once it ended they can come back, with no second trial.
	sub := w.stripe.Held(c.Customer)[0]
	sub.Status, sub.Ended = "canceled", now.Unix()
	w.stripe.Hold(c.Customer, sub)
	w.member(t, 1, 8, 2)
	again := w.buy(t, entity.Order{PlanID: entity.PlanPro, Period: entity.PeriodYear})
	if again.TrialDays != 0 || again.Seats != 2 || again.Customer != c.Customer || len(w.stripe.Customers()) != 1 || again.Price == c.Price {
		t.Errorf("again: %+v", again)
	}
	if b := w.pay(t, again); b.Status != entity.StatusActive || b.Period != entity.PeriodYear {
		t.Errorf("then %+v", b)
	}
	for _, action := range []string{string(AuditCheckout), string(AuditPortal)} {
		if !strings.Contains(log.String(), `"action":"`+action+`"`) {
			t.Errorf("no audit line of %s", action)
		}
	}
	if strings.Contains(log.String(), "checkout.example") || strings.Contains(log.String(), "billing.example") {
		t.Error("an address that lets anybody pay or cancel is in the log")
	}
}

// More people can be paid for than there are, and never fewer.
func TestSeats(t *testing.T) {
	w := selling(t)
	w.member(t, 1, 8, 2)
	for _, asked := range []int64{2, 5} {
		o := monthly
		o.Seats = asked
		if c := w.buy(t, o); c.Seats != asked {
			t.Errorf("%d asked for: %+v", asked, c)
		}
	}
	o := monthly
	o.Seats = entity.SeatsMost + 1
	var wrong entity.WrongError
	if url, err := w.Checkout(ctx, ada, o); !errors.As(err, &wrong) || wrong.Field != "seats" || url != "" {
		t.Errorf("too many: %q, %v", url, err)
	}
}

// Nobody is sent to a page that charges something else than they were shown.
func TestAnotherAmount(t *testing.T) {
	w := selling(t)
	w.member(t, 1, 8, 2)
	two := w.shown(t, monthly)
	for name, change := range map[string]func(*entity.Order){
		"for one of two": func(o *entity.Order) { o.Seats = 1 }, "for nobody": func(o *entity.Order) { o.Seats = 0 }, "for less than nobody": func(o *entity.Order) { o.Seats = -5 },
		"another price": func(o *entity.Order) { o.SeatAmount-- }, "a longer trial": func(o *entity.Order) { o.TrialDays++ }, "no amount": func(o *entity.Order) { o.SeatAmount = 0 }, "other agents": func(o *entity.Order) { o.AgentAmount++ },
	} {
		o := two
		if change(&o); o == two {
			t.Fatal(name)
		}
		if url, err := w.Checkout(ctx, ada, o); !errors.Is(err, entity.ErrAmount) || url != "" {
			t.Errorf("%s: %q, %v", name, url, err)
		}
	}
	must(t, w.change(t, entity.PlanPro, func(p *entity.Plan) { p.SeatMonth = 2500 }))
	if _, err := w.Checkout(ctx, ada, two); !errors.Is(err, entity.ErrAmount) {
		t.Errorf("a price that was raised: %v", err)
	}
	if n := len(w.stripe.Customers()) + len(w.stripe.Checkouts()); n != 0 {
		t.Errorf("%d were made in Stripe", n)
	}
	// Of two prices of a plan the one it has now is sold, also when it had it
	// before.
	for _, amount := range []int64{2000, 2500, 2000} {
		must(t, w.change(t, entity.PlanPro, func(p *entity.Plan) { p.SeatMonth = amount }))
		price := w.buy(t, monthly).Price
		for _, p := range w.stripe.Prices() {
			if p.ID == price && p.Amount != amount {
				t.Errorf("%d is sold for %d", amount, p.Amount)
			}
		}
	}
	// So it is with two that cost the same.
	must(t, w.db.Exec("UPDATE addon_stripe_prices SET offered_at = ? WHERE amount = 2000 AND item = ? AND period = ?", now.Add(-time.Hour), model.ItemSeat, model.PeriodMonth).Error,
		w.db.Create(&model.Price{ID: "price_moved", StripeAccount: w.Service.Account(), PlanID: entity.PlanPro, Item: model.ItemSeat, Period: model.PeriodMonth, Amount: 2000, AgentAmount: 100, OfferedAt: now}).Error)
	for range 5 {
		if c := w.buy(t, monthly); c.Price != "price_moved" {
			t.Errorf("sold at %s", c.Price)
		}
	}
}

// The page says the reminders by where it takes the buyer to live: what stood
// there is kept beside all of them, and no other words are taken.
func TestRemindersShown(t *testing.T) {
	for _, days := range []int{0, 14} {
		w := selling(t)
		must(t, w.change(t, entity.PlanPro, func(p *entity.Plan) { p.TrialDays = days }))
		o := w.shown(t, monthly)
		other := "Never."
		o.RemindersShown = &other
		if _, err := w.Checkout(ctx, ada, o); !errors.Is(err, entity.ErrAmount) {
			t.Errorf("%d days, other words: %v", days, err)
		}
		ways := entity.RemindersOf(o.Period, o.TrialDays, true)
		for _, said := range []string{ways.All, ways.British, ways.Elsewhere} {
			o.RemindersShown = &said
			_, err := w.Checkout(ctx, ada, o)
			must(t, err)
			pages := w.stripe.Checkouts()
			var kept struct{ Reminders, RemindersShown string }
			must(t, w.db.Raw("SELECT reminders, reminders_shown FROM addon_stripe_consents WHERE checkout_id = ?", pages[len(pages)-1].ID).Scan(&kept).Error)
			if kept.Reminders != ways.All || kept.RemindersShown != said {
				t.Errorf("%d days: kept %+v, shown %q", days, kept, said)
			}
		}
	}
}

// One whose first payment did not go through can still be paid, for a day: it
// is ended before a second one can be bought.
func TestAnUnfinishedOne(t *testing.T) {
	w := selling(t)
	first := w.buy(t, monthly)
	unfinished := stripetest.Subscription{ID: "sub_1", Status: "incomplete", Seats: 1, Price: first.Price}
	w.stripe.Hold(first.Customer, unfinished)
	second := w.buy(t, monthly)
	if got := w.stripe.Held(first.Customer)[0].Status; got != "incomplete_expired" {
		t.Errorf("the first is %s", got)
	}
	if b := w.pay(t, second); b.Status != entity.StatusTrial {
		t.Errorf("%+v", b)
	}
	// It stays: no second page.
	w = selling(t)
	page := w.buy(t, monthly)
	w.stripe.Pay(page.ID)
	w.stripe.Hold(page.Customer, unfinished)
	w.stripe.Stubborn(true)
	if url, err := w.Checkout(ctx, ada, monthly); !errors.Is(err, entity.ErrNoAnswer) || url != "" {
		t.Errorf("one that stays: %q, %v", url, err)
	}
	// Another product's is none of ours.
	w = selling(t)
	foreign := unfinished
	foreign.Foreign = true
	w.stripe.Hold(w.buy(t, monthly).Customer, foreign)
	if w.buy(t, monthly); w.stripe.Held(first.Customer)[0].Status != "incomplete" {
		t.Error("another product's was ended")
	}
}

// Paid just as it is about to be dropped: they have it, and need no second.
func TestAnUnfinishedOneIsPaid(t *testing.T) {
	w := selling(t)
	first := w.buy(t, monthly)
	unfinished := stripetest.Subscription{ID: "sub_1", Status: "incomplete", Seats: 1, Price: first.Price}
	w.stripe.Hold(first.Customer, unfinished)
	w.afterPage(2, func() {
		// The page, the list of those open, the older one's end, the list again.
		w.stripe.BeforeAnswer(func() {
			w.stripe.BeforeAnswer(func() {
				w.stripe.BeforeAnswer(func() {
					w.stripe.BeforeAnswer(func() {
						now := unfinished
						now.Status = "active"
						w.stripe.Hold(first.Customer, now)
					})
				})
			})
		})
	})
	if url, err := w.Checkout(ctx, ada, monthly); !errors.Is(err, entity.ErrHasPlan) || url != "" {
		t.Errorf("%q, %v", url, err)
	}
	if got := w.stripe.Held(first.Customer)[0].Status; got != "active" {
		t.Errorf("what was paid is %s", got)
	}
}

// Only the newest page can be paid.
func TestTwoCheckouts(t *testing.T) {
	w := selling(t)
	first := w.buy(t, monthly)
	second := w.buy(t, monthly)
	if w.stripe.Pay(first.ID) {
		t.Error("both can be paid")
	}
	// The first page is paid while a third is made: its address is not given out.
	w.stripe.BeforeAnswer(func() { w.stripe.Pay(second.ID) })
	if url, err := w.Checkout(ctx, ada, monthly); !errors.Is(err, entity.ErrHasPlan) || url != "" {
		t.Errorf("a second subscription can be bought at %q: %v", url, err)
	}
}

// A trial that was used up between the two readings is no second one.
func TestATrialMeanwhile(t *testing.T) {
	w := selling(t)
	w.buy(t, monthly)
	used := sub("canceled")
	used.Trial, used.Ended = true, now.Unix()
	w.stripe.BeforeAnswer(func() { w.stripe.Hold(w.stripe.Customers()[0].ID, used) })
	if url, err := w.Checkout(ctx, ada, monthly); !errors.Is(err, entity.ErrBusy) || url != "" {
		t.Errorf("%q, %v", url, err)
	}
	if c := w.buy(t, monthly); c.TrialDays != 0 {
		t.Errorf("then %+v", c)
	}
}

func TestWhoCannotSubscribe(t *testing.T) {
	w := selling(t)
	w.organizations(t, 2)
	w.member(t, 2, 9, 1)
	w.member(t, 1, 8, 2)
	calls := map[string]func(who entity.Buyer) error{
		"read":     func(who entity.Buyer) error { _, err := w.Billing(ctx, who); return err },
		"refresh":  func(who entity.Buyer) error { _, err := w.RefreshBilling(ctx, who); return err },
		"checkout": func(who entity.Buyer) error { _, err := w.Checkout(ctx, who, monthly); return err },
		"portal":   func(who entity.Buyer) error { _, err := w.Portal(ctx, who); return err },
	}
	for name, call := range calls {
		for _, who := range []entity.Buyer{{UserID: 8, AccountID: 7}, {UserID: 9, AccountID: 7}, {UserID: 8, AccountID: 9}, {UserID: 7, AccountID: 8}, {}} {
			if err := call(who); !errors.Is(err, entity.ErrNotAdmin) {
				t.Errorf("%s by %+v: %v", name, who, err)
			}
		}
	}
	// One that no admin has decided on stays open and needs no plan.
	undecided := entity.Buyer{UserID: 9, AccountID: 9}
	for _, read := range []func(context.Context, entity.Buyer) (entity.Billing, error){w.Billing, w.RefreshBilling} {
		if b, err := read(ctx, undecided); err != nil || b.Status != entity.StatusUnknown || len(b.Offers) != 0 || b.CanSubscribe() {
			t.Errorf("undecided: %+v, %v", b, err)
		}
	}
	if err := calls["checkout"](undecided); !errors.Is(err, entity.ErrUndecided) {
		t.Errorf("undecided: %v", err)
	}
	for _, who := range []entity.Buyer{undecided, ada} {
		if err := calls["portal"](who); !errors.Is(err, entity.ErrNoCustomer) {
			t.Errorf("a portal for nobody: %v", err)
		}
	}
	for name, o := range map[string]entity.Order{
		"none": {Period: entity.PeriodMonth}, "one that is not there": {PlanID: 9, Period: entity.PeriodMonth},
		"Free": {PlanID: entity.PlanFree, Period: entity.PeriodMonth}, "no period": {PlanID: entity.PlanPro},
	} {
		o.Terms, o.Refunds, o.AgreesToRenew, o.Renewal = accepted, entity.Refunds, true, entity.Renewal(o.Period)
		if _, err := w.Checkout(ctx, ada, o); !errors.Is(err, entity.ErrNotOffered) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(w.stripe.Customers()) != 0 {
		t.Error("a customer was made for nothing")
	}
}

// After a change of the account in Stripe its prices and the customer are made
// anew. Who has something in the old one does not pay twice.
func TestCheckoutInAnotherAccount(t *testing.T) {
	w := selling(t)
	must(t, w.db.Exec("UPDATE addon_stripe_products SET stripe_account = 'acct_old', id = id || '_old'").Error, w.db.Exec("UPDATE addon_stripe_prices SET stripe_account = 'acct_old'").Error,
		w.db.Exec("UPDATE addon_stripe_subscriptions SET stripe_account = 'acct_old', customer_id = 'cus_old', status = ?", model.StatusActive).Error)
	if _, err := w.Checkout(ctx, ada, monthly); !errors.Is(err, entity.ErrHasPlan) {
		t.Errorf("it runs in the old one: %v", err)
	}
	if _, err := w.Portal(ctx, ada); !errors.Is(err, entity.ErrNoCustomer) {
		t.Errorf("a portal there: %v", err)
	}
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET status = ?", model.StatusEnded).Error)
	log := logged(t)
	if b := w.pay(t, w.buy(t, monthly)); b.Status != entity.StatusTrial || b.CustomerID == "cus_old" {
		t.Errorf("%+v", b)
	}
	if !strings.Contains(log.String(), `"customer":"cus_old","stripe_account":"acct_old"`) {
		t.Errorf("who the old customer was is lost: %s", log)
	}
}

// Somebody may have paid on a page of the account that was set before: no
// second one is sold until its key was there for a reading after the page.
func TestAPageOfAnotherAccount(t *testing.T) {
	w := selling(t)
	page := w.buy(t, monthly)
	account := w.Service.Account()
	moved := func(to string) {
		t.Helper()
		must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET stripe_account = ?", to).Error)
	}
	log := logged(t)
	moved("acct_old live")
	w.Now = func() time.Time { return now.Add(24 * time.Hour) }
	if url, err := w.Checkout(ctx, ada, monthly); !errors.Is(err, entity.ErrElsewhere) || url != "" {
		t.Errorf("%q, %v", url, err)
	}
	if !strings.Contains(log.String(), page.Customer) || len(w.stripe.Customers()) != 1 {
		t.Errorf("%s", log)
	}
	// Read with the old key, which says that nothing was paid.
	moved(account)
	must(t, w.readDue(ctx))
	moved("acct_old live")
	w.buy(t, monthly)
	// In a sandbox nobody pays.
	moved("acct_old sandbox")
	w.buy(t, monthly)
}

// While the servers are restarted with another account's key, one of each
// can sell a page: the first one's address is not given out.
func TestTwoAccountsAtOnce(t *testing.T) {
	w := selling(t)
	w.buy(t, monthly)
	w.afterPage(2, func() {
		must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET stripe_account = 'acct_new live', customer_id = 'cus_new'").Error)
	})
	if url, err := w.Checkout(ctx, ada, monthly); !errors.Is(err, entity.ErrBusy) || url != "" {
		t.Errorf("%q, %v", url, err)
	}
}

// A sandbox that was emptied knows none of its customers.
func TestACustomerStripeNeverHeardOf(t *testing.T) {
	w := selling(t)
	w.buy(t, monthly)
	forgotten := func() {
		t.Helper()
		must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET customer_id = 'cus_wiped'").Error)
	}
	forgotten()
	if b := w.pay(t, w.buy(t, monthly)); b.Status != entity.StatusTrial || b.CustomerID == "cus_wiped" {
		t.Errorf("%+v", b)
	}
	// Whoever has a plan keeps it: that is no clear answer.
	forgotten()
	if _, err := w.Checkout(ctx, ada, monthly); !errors.Is(err, entity.ErrNoAnswer) || w.rows(t)[1][0] != int16(model.StatusTrial) {
		t.Errorf("%v, %+v", err, w.rows(t))
	}
}

// A plan somebody is about to pay for is not deleted, and one that was deleted
// while the page was made is not sold.
func TestAPlanDeletedDuringACheckout(t *testing.T) {
	w := selling(t)
	w.buy(t, monthly)
	if err := w.remove(entity.PlanPro); !errors.Is(err, entity.ErrInUse) {
		t.Errorf("while it can be paid: %v", err)
	}
	w.Now = func() time.Time { return now.Add(open) }
	if _, err := w.RefreshBilling(ctx, ada); err != nil {
		t.Error(err)
	}
	if err := w.remove(entity.PlanPro); !errors.Is(err, entity.ErrInUse) {
		t.Errorf("in its last second: %v", err)
	}
	w.Now = func() time.Time { return now.Add(open + time.Minute) }
	must(t, w.readDue(ctx))
	w.afterPage(2, func() { must(t, w.remove(entity.PlanPro)) })
	if url, err := w.Checkout(ctx, ada, monthly); !errors.Is(err, entity.ErrNotOffered) || url != "" {
		t.Errorf("%q, %v", url, err)
	}
	w = selling(t)
	w.buy(t, monthly)
	w.repo.fails = "Transaction"
	if url, err := w.Checkout(ctx, ada, monthly); !errors.Is(err, down) || url != "" {
		t.Errorf("not certain: %q, %v", url, err)
	}
}

// One that somebody moved to another price in Stripe ends like any other.
func TestOneThatEndedAtAnotherPrice(t *testing.T) {
	w := selling(t)
	was := w.pay(t, w.buy(t, monthly))
	w.stripe.Hold(was.CustomerID, stripetest.Subscription{ID: was.SubscriptionID, Status: "canceled", Ended: 5, Foreign: true, Seats: 1})
	b, err := w.RefreshBilling(ctx, ada)
	if err != nil || b.Status != entity.StatusEnded || b.Plan.ID != entity.PlanPro || !b.EndedAt.Equal(time.Unix(5, 0)) || !b.CanSubscribe() {
		t.Errorf("%+v, %v", b, err)
	}
}

func TestCheckoutBreaksOff(t *testing.T) {
	for _, fails := range []string{"ListAdmins", "GetByOrganization", "GetPlan", "ListPricesOfPlan", "CountPlaces", "SaveCustomer", "SaveReading", "HasTrial"} {
		w := selling(t)
		w.repo.fails = fails
		if url, err := w.Checkout(ctx, ada, monthly); !errors.Is(err, down) || url != "" {
			t.Errorf("without %s: %q, %v", fails, url, err)
		}
	}
	for _, path := range []string{"/v1/customers", "/v1/checkout/sessions"} {
		for _, done := range []bool{false, true} {
			w := selling(t)
			w.stripe.Break(path, http.StatusInternalServerError, done)
			if url, err := w.Checkout(ctx, ada, monthly); !errors.Is(err, entity.ErrNoAnswer) || url != "" {
				t.Errorf("without %s: %q, %v", path, url, err)
			}
			if b := w.pay(t, w.buy(t, monthly)); b.Status != entity.StatusTrial {
				t.Errorf("then %+v", b)
			}
		}
	}
	// The older page cannot be ended: the new one's address is not given out.
	w := selling(t)
	first := w.buy(t, monthly)
	w.stripe.Stubborn(true)
	if url, err := w.Checkout(ctx, ada, monthly); !errors.Is(err, entity.ErrNoAnswer) || url != "" {
		t.Errorf("two open pages: %q, %v", url, err)
	}
	w.stripe.Stubborn(false)
	w.stripe.Break("/v1/billing_portal", http.StatusInternalServerError, false)
	if url, err := w.Portal(ctx, ada); !errors.Is(err, entity.ErrNoAnswer) || url != "" {
		t.Errorf("the portal: %q, %v", url, err)
	}
	w.repo.fails = "GetByOrganization"
	if _, err := w.Portal(ctx, ada); !errors.Is(err, down) {
		t.Errorf("the portal: %v", err)
	}
	for _, fails := range []string{"GetByOrganization", "ListPlans", "ListPrices", "CountPlaces", "HasTrial"} {
		w.repo.fails = fails
		if _, err := w.Billing(ctx, ada); !errors.Is(err, down) {
			t.Errorf("read without %s: %v", fails, err)
		}
	}
	w.repo.fails = ""
	w.stripe.Fail(http.StatusInternalServerError)
	if _, err := w.RefreshBilling(ctx, ada); !errors.Is(err, entity.ErrNoAnswer) {
		t.Errorf("refreshed: %v", err)
	}
	if b, err := w.Billing(ctx, ada); err != nil || b.CustomerID != first.Customer {
		t.Errorf("read without Stripe: %+v, %v", b, err)
	}
	// A price that Stripe does not make.
	w = selling(t)
	must(t, w.db.Exec("DELETE FROM addon_stripe_prices").Error)
	w.stripe.Fail(http.StatusForbidden)
	if _, err := w.Checkout(ctx, ada, monthly); !errors.Is(err, entity.ErrRefused) {
		t.Errorf("without its prices: %v", err)
	}
}

// Of two that make a customer at once, one gives up, and has nobody pay.
func TestTwoCustomers(t *testing.T) {
	w := selling(t)
	w.stripe.BeforeAnswer(func() {
		if _, err := w.Checkout(ctx, ada, monthly); err != nil {
			t.Error(err)
		}
	})
	if url, err := w.Checkout(ctx, ada, monthly); !errors.Is(err, entity.ErrBusy) || url != "" {
		t.Errorf("%q, %v", url, err)
	}
	if n := len(w.stripe.Checkouts()); n != 1 {
		t.Errorf("%d pages were made", n)
	}
}

// delete deletes Ada's account, with her organization.
func (w *world) delete(t *testing.T) {
	t.Helper()
	must(t, w.db.Exec("DELETE FROM addon_authn_organizations WHERE id = 1").Error, w.db.Exec("DELETE FROM addon_authn_members").Error, AccountDeleted(ctx, w.repo, ada.UserID))
}

func TestAfterADeletedAccount(t *testing.T) {
	log := logged(t)
	w := selling(t)
	paid := w.pay(t, w.buy(t, monthly))
	w.delete(t)
	if len(w.rows(t)) != 1 {
		t.Fatal("nobody knows any more what to cancel")
	}
	// Until Stripe says that it is over, it is tried again.
	w.stripe.Fail(http.StatusInternalServerError)
	if err := w.endGone(ctx); err == nil || len(w.rows(t)) != 1 {
		t.Errorf("without Stripe: %v, %v", err, w.rows(t))
	}
	w.stripe.Fail(0)
	w.stripe.BeforeAnswer(func() { w.stripe.Fail(http.StatusInternalServerError) })
	if err := w.endGone(ctx); err == nil || len(w.rows(t)) != 1 {
		t.Errorf("Stripe goes away meanwhile: %v, %v", err, w.rows(t))
	}
	w.stripe.Fail(0)
	w.stripe.Break("/v1/subscriptions/", http.StatusInternalServerError, false)
	if err := w.endGone(ctx); err == nil || len(w.rows(t)) != 1 {
		t.Errorf("not cancelled: %v, %v", err, w.rows(t))
	}
	w.stripe.Stubborn(true)
	if err := w.endGone(ctx); !errors.Is(err, entity.ErrNoAnswer) || len(w.rows(t)) != 1 {
		t.Errorf("it goes on: %v, %v", err, w.rows(t))
	}
	w.stripe.Stubborn(false)
	must(t, w.endGone(ctx))
	if got := w.stripe.Held(paid.CustomerID); len(w.rows(t)) != 0 || got[0].Status != "canceled" {
		t.Errorf("left: %v, %+v", w.rows(t), got)
	}
	if !strings.Contains(log.String(), `"action":"`+string(AuditEnd)+`"`) {
		t.Error("no audit line of it")
	}
}

func (w *world) records(t *testing.T) (records []model.Record, trials []int64) {
	t.Helper()
	must(t, w.db.Find(&records).Error, w.db.Model(&model.Trial{}).Order("user_id").Pluck("user_id", &trials).Error)
	return records, trials
}

// What tax law asks for stays of each subscription of an organization that is
// gone, as Stripe has it, and nothing of its people.
func TestRecordsStay(t *testing.T) {
	w := selling(t)
	paid := w.pay(t, w.buy(t, monthly))
	if records, trials := w.records(t); len(records) != 0 || !slices.Equal(trials, []int64{ada.UserID}) {
		t.Errorf("while it runs: %+v, trials of %v", records, trials)
	}
	// It had one before, and one that nobody paid for.
	held := w.stripe.Held(paid.CustomerID)
	w.stripe.Hold(paid.CustomerID, append(held,
		stripetest.Subscription{ID: "sub_before", Status: "canceled", Foreign: true, Began: 5, Ended: 6}, stripetest.Subscription{ID: "sub_never", Status: "incomplete_expired", Seats: 1})...)
	// An admin's decision says nothing of what was bought.
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET status = ?, plan_id = 1, price_id = '', plan_since = ?", model.StatusFree, now).Error)
	w.delete(t)
	// Not all of it is written, or somebody was forgotten meanwhile: it is tried
	// again, with nothing lost.
	for _, fails := range []string{"ListPrices", "ListPlans", "GetByOrganization", "DeleteAsRead", "CreateRecord"} {
		w.repo.fails = fails
		if err := w.endGone(ctx); !errors.Is(err, down) || len(w.rows(t)) != 1 {
			t.Errorf("without %s: %v, %v", fails, err, w.rows(t))
		}
	}
	w.repo.fails, w.repo.overtaken = "", 1
	if err := w.endGone(ctx); !errors.Is(err, entity.ErrBusy) || len(w.rows(t)) != 1 {
		t.Errorf("overtaken: %v, %v", err, w.rows(t))
	}
	must(t, w.endGone(ctx))
	records, trials := w.records(t)
	if len(records) != 2 || len(trials) != 0 || len(w.rows(t)) != 0 {
		t.Fatalf("left: %+v, trials of %v, %v", records, trials, w.rows(t))
	}
	slices.SortFunc(records, func(a, b model.Record) int { return strings.Compare(a.SubscriptionID, b.SubscriptionID) })
	was := w.stripe.Held(paid.CustomerID)[0]
	r := records[1]
	if r.OrganizationID != 1 || r.CustomerID != paid.CustomerID || r.SubscriptionID != paid.SubscriptionID || r.StripeAccount != paid.StripeAccount || r.PlanID != entity.PlanPro ||
		r.PlanName != "Pro" || r.PriceID != paid.PriceID || r.Period != model.PeriodMonth || !r.Trial || !r.CreatedAt.Equal(now) || r.BeganAt.Unix() != was.Began || r.EndedAt.Unix() != was.Ended || was.Began == was.Ended {
		t.Errorf("the record: %+v of %+v", r, was)
	}
	if r := records[0]; r.SubscriptionID != "sub_before" || r.PlanID != entity.PlanNone || r.PlanName != "" || r.BeganAt.Unix() != 5 || r.EndedAt.Unix() != 6 || r.Trial {
		t.Errorf("the one before: %+v", r)
	}
	// Another server was first.
	must(t, w.forget(ctx, paid.Subscription, nil))
	if records, _ := w.records(t); len(records) != 2 {
		t.Errorf("written twice: %+v", records)
	}
	// Who never was a customer leaves nothing, nor does one that bought nothing.
	for _, looked := range []bool{false, true} {
		w = selling(t)
		if looked {
			w.buy(t, monthly)
		}
		w.delete(t)
		must(t, w.endGone(ctx))
		if records, _ := w.records(t); len(records) != 0 || len(w.rows(t)) != 0 {
			t.Errorf("of nothing bought: %+v", records)
		}
	}
}

// A new customer takes the place of the one that paid: that one is only in the
// record from then on.
func TestRecordOfAnOldCustomer(t *testing.T) {
	ended := now.Add(-time.Hour)
	for status, want := range map[model.Status]time.Time{model.StatusEnded: ended, model.StatusFreeEnded: now} {
		w := selling(t)
		paid := w.pay(t, w.buy(t, monthly))
		must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET status = ?, ended_at = ?, stripe_account = 'acct_old sandbox', checkout_plan_id = 0", status, ended).Error)
		order := monthly
		order.TrialDays, order.Promises = 0, entity.PromisesOf(order.Period, 0, true)
		for _, fails := range []string{"ListPlans", "CreateRecord"} {
			w.repo.fails = fails
			if _, err := w.Checkout(ctx, ada, order); !errors.Is(err, down) {
				t.Errorf("without %s: %v", fails, err)
			}
		}
		w.repo.fails = ""
		_, err := w.Checkout(ctx, ada, order)
		must(t, err)
		w.delete(t)
		must(t, w.endGone(ctx))
		records, _ := w.records(t)
		if len(records) != 1 || records[0].StripeAccount != "acct_old sandbox" || records[0].CustomerID != paid.CustomerID || records[0].SubscriptionID != paid.SubscriptionID ||
			records[0].PlanName != "Pro" || records[0].Period != model.PeriodMonth || records[0].BeganAt != nil || !records[0].EndedAt.Equal(want) || !records[0].Trial {
			t.Errorf("after %d: %+v", status, records)
		}
	}
	// One that Stripe never heard of, as in a sandbox that was emptied.
	w := selling(t)
	paid := w.pay(t, w.buy(t, monthly))
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET customer_id = 'cus_wiped'").Error)
	w.delete(t)
	must(t, w.endGone(ctx))
	if records, _ := w.records(t); len(records) != 1 || records[0].SubscriptionID != paid.SubscriptionID || records[0].PlanID != entity.PlanPro || records[0].BeganAt != nil {
		t.Errorf("unheard of: %+v", records)
	}
}

// Stripe still tells what a customer had that somebody deleted there: all of it
// is recorded, whether a new one takes its place or the account goes.
func TestRecordsOfADeletedCustomer(t *testing.T) {
	for _, again := range []bool{true, false} {
		w := selling(t)
		paid := w.pay(t, w.buy(t, monthly))
		// The last one had no trial, whatever the organization or who asks had.
		held := w.stripe.Held(paid.CustomerID)
		w.stripe.Hold(paid.CustomerID, append([]stripetest.Subscription{{ID: "sub_last", Status: "active", Seats: 1, Began: 5}}, held...)...)
		w.stripe.Delete(paid.CustomerID)
		if again {
			s, err := w.Refresh(ctx, 1)
			must(t, err)
			w.stripe.Fail(http.StatusInternalServerError)
			if _, err := w.newCustomer(ctx, ada, s); !errors.Is(err, entity.ErrNoAnswer) {
				t.Errorf("without an answer: %v", err)
			}
			w.stripe.Fail(0)
			order := monthly
			order.TrialDays, order.Promises = 0, entity.PromisesOf(order.Period, 0, true)
			if _, err := w.Checkout(ctx, ada, order); err != nil {
				t.Fatal(err)
			}
		} else {
			w.delete(t)
			must(t, w.endGone(ctx))
		}
		records, _ := w.records(t)
		slices.SortFunc(records, func(a, b model.Record) int { return strings.Compare(a.SubscriptionID, b.SubscriptionID) })
		if len(records) != 2 || records[0].SubscriptionID != "sub_last" || records[0].Trial || records[0].BeganAt.Unix() != 5 || records[1].SubscriptionID != paid.SubscriptionID || !records[1].Trial ||
			records[0].CustomerID != paid.CustomerID || records[1].CustomerID != paid.CustomerID || records[1].BeganAt == nil {
			t.Errorf("again %v: %+v", again, records)
		}
	}
}

// Somebody moved it to a price of their own in Stripe: the plan is the last one
// known here.
func TestRecordAtAnotherPrice(t *testing.T) {
	w := selling(t)
	paid := w.pay(t, w.buy(t, monthly))
	held := w.stripe.Held(paid.CustomerID)
	held[0].Foreign = true
	w.stripe.Hold(paid.CustomerID, held...)
	w.delete(t)
	must(t, w.endGone(ctx))
	if records, _ := w.records(t); len(records) != 1 || records[0].PlanName != "Pro" || records[0].PriceID != paid.PriceID || records[0].Period != model.PeriodMonth || records[0].BeganAt == nil {
		t.Errorf("%+v", records)
	}
}

// Nobody gets to a page to pay on without having agreed, and what they agreed to
// is there before they do.
func TestConsent(t *testing.T) {
	w := selling(t)
	consents := func() (all []model.Consent) {
		t.Helper()
		must(t, w.db.Find(&all).Error)
		return all
	}
	for name, o := range map[string]func(*entity.Order){
		"not to renew": func(o *entity.Order) { o.AgreesToRenew = false }, "no terms": func(o *entity.Order) { o.Terms = entity.Terms{} }, "older terms": func(o *entity.Order) { o.Terms.Version = "June 2026" },
		"other words on refunds": func(o *entity.Order) { o.Refunds = "Payments are not refunded." }, "no words on them": func(o *entity.Order) { o.Refunds = "" },
		"other words on renewing": func(o *entity.Order) { o.Renewal = entity.Renewal(entity.PeriodYear) }, "none": func(o *entity.Order) { o.Renewal = "" },
		"terms elsewhere": func(o *entity.Order) { o.Terms.URL = "https://old.example/terms" },
	} {
		order := monthly
		o(&order)
		if _, err := w.Checkout(ctx, ada, order); !errors.Is(err, entity.ErrNotAgreed) || len(w.stripe.Checkouts()) != 0 {
			t.Errorf("%s: %v", name, err)
		}
	}
	order := monthly
	order.Promises = entity.Promises{}
	if _, err := w.Checkout(ctx, ada, order); !errors.Is(err, entity.ErrOldPage) || len(w.stripe.Checkouts()) != 0 {
		t.Errorf("from an earlier page: %v", err)
	}
	for name, o := range map[string]func(*entity.Order){"no tax": func(o *entity.Order) { o.AddsTax = false }, "another name": func(o *entity.Order) { o.PlanName = "Plus" },
		"other reminders": func(o *entity.Order) { o.Promises = entity.PromisesOf(entity.PeriodMonth, 3, true) }, "other words on another price": func(o *entity.Order) { o.NewPrice = "You are told 7 days before it changes." }} {
		order := monthly
		o(&order)
		if _, err := w.Checkout(ctx, ada, order); !errors.Is(err, entity.ErrAmount) || len(w.stripe.Checkouts()) != 0 {
			t.Errorf("shown %s: %v", name, err)
		}
	}
	w.repo.fails = "CreateConsent"
	if url, err := w.Checkout(ctx, ada, monthly); !errors.Is(err, down) || url != "" || len(consents()) != 0 {
		t.Errorf("not kept: %q, %v", url, err)
	}
	w.repo.fails = ""
	page := w.buy(t, monthly)
	want := model.Consent{
		CheckoutID: page.ID, CreatedAt: now, OrganizationID: 1, UserID: ada.UserID, TermsURL: accepted.URL, TermsVersion: accepted.Version, Refunds: "Payments are not refunded, except where the law gives you that right.", AgreedToRenew: true,
		Renewal:  "I agree that the subscription starts at once and renews by itself every month, and that I pay for it each time, until I cancel.",
		NewPrice: "You are told 30 days before it changes.", Reminders: "By email 3 days before the first payment. In the United Kingdom also about every six months, 7 days before a payment.",
		PlanID: entity.PlanPro, PlanName: "Pro", Period: model.PeriodMonth, Seats: 1, SeatAmount: 2000, AgentAmount: 100, TrialDays: 14, AddsTax: true,
	}
	if got := consents(); len(got) != 1 || !got[0].CreatedAt.Equal(now) {
		t.Fatalf("kept %+v", got)
	} else if got[0].CreatedAt = now; got[0] != want {
		t.Errorf("kept %+v, want %+v", got[0], want)
	}
	if b, err := w.Billing(ctx, ada); err != nil || b.Terms != accepted {
		t.Errorf("shown %+v, %v", b.Terms, err)
	}
	// It stays with the record, and goes with the last of it.
	w.pay(t, page)
	w.delete(t)
	must(t, w.endGone(ctx))
	w.dropRecords(ctx)
	if len(consents()) != 1 {
		t.Error("it did not stay with the record")
	}
	records, _ := w.records(t)
	w.at = records[0].EndedAt.AddDate(recordYears, 0, 1)
	w.dropRecords(ctx)
	if records, _ = w.records(t); len(records) != 0 || len(consents()) != 0 {
		t.Errorf("after its time: %+v, %+v", records, consents())
	}
}

func TestRecordsEnd(t *testing.T) {
	log := logged(t)
	w := start(t)
	ended := time.Date(2020, 5, 9, 12, 0, 0, 0, time.UTC)
	must(t, w.db.Create(&[]model.Record{{SubscriptionID: "sub_1", OrganizationID: 1, CreatedAt: now, EndedAt: ended}, {SubscriptionID: "sub_2", OrganizationID: 2, CreatedAt: now, EndedAt: ended.Add(time.Hour)}}).Error)
	over := ended.AddDate(recordYears, 0, 0)
	for _, at := range []struct {
		now  time.Time
		left int
	}{{over, 2}, {over.Add(time.Second), 1}, {over.Add(time.Second), 1}} {
		w.Now = func() time.Time { return at.now }
		w.dropRecords(ctx)
		if records, _ := w.records(t); len(records) != at.left || records[len(records)-1].OrganizationID != 2 {
			t.Errorf("at %v: %+v", at.now, records)
		}
	}
	if n := strings.Count(log.String(), "are over"); n != 1 {
		t.Errorf("said %d times: %s", n, log)
	}
	w.repo.fails = "DeleteRecords"
	if w.dropRecords(ctx); !strings.Contains(log.String(), "could not be deleted") {
		t.Errorf("no database: %s", log)
	}
}

// One trial is for a person, also where they come with a new organization.
func TestOneTrialForAPerson(t *testing.T) {
	again := func(t *testing.T, w *world) entity.Buyer {
		t.Helper()
		w.organizations(t, 2)
		w.member(t, 2, 9, 1)
		w.member(t, 2, ada.UserID, 1)
		must(t, OrganizationMade(ctx, w.repo, 2, now))
		return entity.Buyer{UserID: ada.UserID, AccountID: 9, Email: ada.Email}
	}
	refused := func(t *testing.T, w *world, who entity.Buyer) {
		t.Helper()
		if b, err := w.Billing(ctx, who); err != nil || !b.TrialUsed {
			t.Errorf("a second trial is offered: %+v, %v", b, err)
		}
		order := monthly
		order.Seats = 2
		if _, err := w.Checkout(ctx, who, order); !errors.Is(err, entity.ErrAmount) {
			t.Errorf("a second trial: %v", err)
		}
		order.TrialDays, order.Promises = 0, entity.PromisesOf(order.Period, 0, true)
		if url, err := w.Checkout(ctx, who, order); err != nil || url == "" {
			t.Errorf("without one: %q, %v", url, err)
		}
		var row model.Subscription
		if must(t, w.db.Take(&row, 2).Error); row.CheckoutUserID != 0 {
			t.Errorf("a page with no trial is kept as %d's", row.CheckoutUserID)
		}
	}
	w := selling(t)
	w.pay(t, w.buy(t, monthly))
	var row model.Subscription
	if must(t, w.db.Take(&row, 1).Error); row.CheckoutUserID != 0 {
		t.Errorf("%d is still named once the trial began", row.CheckoutUserID)
	}
	refused(t, w, again(t, w))

	// The organization alone is deleted, before anybody read that it was paid.
	w = selling(t)
	if c := w.buy(t, monthly); !w.stripe.Pay(c.ID) {
		t.Fatal("not paid")
	}
	must(t, w.db.Exec("DELETE FROM addon_authn_organizations WHERE id = 1").Error, w.db.Exec("DELETE FROM addon_authn_members").Error)
	w.repo.fails = "CreateTrial"
	if err := w.endGone(ctx); !errors.Is(err, down) || len(w.rows(t)) != 1 {
		t.Errorf("not written: %v, %v", err, w.rows(t))
	}
	w.repo.fails = ""
	must(t, w.endGone(ctx))
	if records, trials := w.records(t); len(records) != 1 || !records[0].Trial || records[0].PlanID != entity.PlanPro || !slices.Equal(trials, []int64{ada.UserID}) {
		t.Errorf("left: %+v, trials of %v", records, trials)
	}
	refused(t, w, again(t, w))

	// It is not written without who had it, nor over a later reading.
	w = selling(t)
	if c := w.buy(t, monthly); !w.stripe.Pay(c.ID) {
		t.Fatal("not paid")
	}
	w.repo.fails = "CreateTrial"
	if _, err := w.RefreshBilling(ctx, ada); !errors.Is(err, down) {
		t.Errorf("not written: %v", err)
	}
	w.repo.fails, w.repo.overtaken = "", 1
	if b, err := w.RefreshBilling(ctx, ada); err != nil || !b.TrialUsed {
		t.Errorf("read again: %+v, %v", b, err)
	}
	if _, trials := w.records(t); !slices.Equal(trials, []int64{ada.UserID}) {
		t.Errorf("trials of %v", trials)
	}

	// It follows who has a new id.
	must(t, AccountIDReset(ctx, w.repo, ada.UserID, 70))
	if _, trials := w.records(t); !slices.Equal(trials, []int64{70}) {
		t.Errorf("with a new id, trials of %v", trials)
	}

	// Whoever only looked at the page had none.
	w = selling(t)
	w.buy(t, monthly)
	if _, trials := w.records(t); len(trials) != 0 {
		t.Errorf("trials of %v", trials)
	}
	who := again(t, w)
	w.at = now.Add(open + time.Second)
	if b, err := w.Billing(ctx, who); err != nil || b.TrialUsed || b.TrialElsewhere {
		t.Errorf("no trial is offered: %+v, %v", b, err)
	}
	// It is of who made the page that was paid, not of who made the next one.
	w = selling(t)
	w.member(t, 1, 8, 1)
	order := w.shown(t, monthly)
	url, err := w.Checkout(ctx, ada, order)
	must(t, err)
	if url == "" || !w.stripe.Pay(w.stripe.Checkouts()[0].ID) {
		t.Fatal("not paid")
	}
	if _, err := w.Checkout(ctx, entity.Buyer{UserID: 8, AccountID: ada.AccountID}, order); !errors.Is(err, entity.ErrHasPlan) {
		t.Errorf("a second page: %v", err)
	}
	if _, trials := w.records(t); !slices.Equal(trials, []int64{ada.UserID}) {
		t.Errorf("trials of %v", trials)
	}
}

// Nobody pays for an account that was deleted while they were on Stripe's page.
func TestDeletedDuringACheckout(t *testing.T) {
	w := selling(t)
	c := w.buy(t, monthly)
	w.delete(t)
	must(t, w.endGone(ctx))
	if w.stripe.Pay(c.ID) || len(w.rows(t)) != 0 {
		t.Errorf("it can still be paid: %v", w.rows(t))
	}
	// Deleted while the page is made: its address is not given out.
	w = selling(t)
	w.buy(t, monthly)
	w.stripe.BeforeAnswer(func() {
		w.delete(t)
		must(t, w.endGone(ctx))
	})
	if url, err := w.Checkout(ctx, ada, monthly); err == nil || url != "" {
		t.Errorf("%q, %v", url, err)
	}
	// So it is while nobody ended it yet.
	w = selling(t)
	w.buy(t, monthly)
	w.stripe.BeforeAnswer(func() { w.delete(t) })
	if url, err := w.Checkout(ctx, ada, monthly); !errors.Is(err, entity.ErrNotAdmin) || url != "" {
		t.Errorf("%q, %v", url, err)
	}
	must(t, w.endGone(ctx))
	for _, c := range w.stripe.Checkouts() {
		if w.stripe.Pay(c.ID) {
			t.Errorf("%s can still be paid", c.ID)
		}
	}
}

// Nobody joins beyond the seats of an order that can be paid, though the plan
// they have counts none: they would be in without a seat once it is paid.
func TestAnOpenOrderCounts(t *testing.T) {
	w := selling(t)
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET status = ?, plan_id = ?", model.StatusFree, entity.PlanFree).Error)
	counts := func(name string, at time.Time, ordered, seats int64, unknown bool) {
		t.Helper()
		w.Now = func() time.Time { return at }
		plan, err := PlanOf(ctx, w.repo, w.Terms, ada.AccountID, at)
		if err != nil || plan.Ordered != ordered || plan.Seats != seats || plan.SeatsUnknown != unknown {
			t.Errorf("%s: %+v, %v", name, plan, err)
		}
		if b, err := w.Billing(ctx, ada); err != nil || b.Ordered != ordered || b.SeatsUnknown != unknown {
			t.Errorf("%s, the page: %d, %v, %v", name, b.Ordered, b.SeatsUnknown, err)
		}
	}
	counts("nothing ordered", now, 0, 0, false)
	two, three := monthly, monthly
	two.Seats, three.Seats = 2, 3
	w.buy(t, two)
	counts("two ordered", now, 2, 0, false)
	last := w.buy(t, three)
	counts("another order", now, 3, 0, false)
	// It may have been paid in its last second: it counts until Stripe was read,
	// which a server that has no key of its account never can.
	counts("over, and not read", now.Add(2*open), 3, 0, false)
	counts("never read", now.Add(open+unheard), 0, 0, false)
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET checkout_seats = 0").Error)
	counts("made before the seats were written down", now, 0, 0, true)
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET checkout_seats = 3").Error)
	w.Inviting = false
	if b, err := w.Billing(ctx, ada); err != nil || b.Ordered != 0 {
		t.Errorf("inviting is off: %d, %v", b.Ordered, err)
	}
	w.Inviting = true
	w.pay(t, last)
	counts("paid", now, 0, 3, false)

	w = selling(t)
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET status = ?, plan_id = ?", model.StatusFree, entity.PlanFree).Error)
	w.buy(t, two)
	over := now.Add(open + time.Minute)
	w.Now = func() time.Time { return over }
	must(t, w.readDue(ctx))
	counts("given up, and read", over, 0, 0, false)
}

// A closed organization is not told how many can be in while an order is open:
// nobody can join it at all.
func TestAClosedOrganizationWaitsForNoOrder(t *testing.T) {
	w := selling(t)
	w.buy(t, monthly)
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET status = ?", model.StatusFreeEnded).Error)
	b, err := w.Billing(ctx, ada)
	if err != nil || !b.Closed || b.Ordered != 0 {
		t.Errorf("closed: %v, %d ordered, %v", b.Closed, b.Ordered, err)
	}
}

// written is the order that is written down.
func (w *world) written(t *testing.T) (o order) {
	t.Helper()
	row, err := w.repo.GetByOrganization(ctx, 1)
	must(t, err)
	return orderOf(mapper.SubscriptionToEntity(row))
}

// Whoever joined before the order was written down has no seat in it: its page
// is given to nobody, and it keeps nobody else from joining. Nor does the one
// before it, whose page is over.
func TestSomebodyJoinsBeforeAnOrder(t *testing.T) {
	w := selling(t)
	w.buy(t, monthly)
	o := w.shown(t, monthly)
	w.afterPage(2, func() {
		must(t, w.db.Exec("INSERT INTO addon_authn_members (id, created_at, organization_id, user_id, role) VALUES (801, ?, 1, 801, 2)", now).Error)
	})
	if url, err := w.Checkout(ctx, ada, o); !errors.Is(err, entity.ErrAmount) || url != "" || w.written(t) != (order{}) {
		t.Errorf("%q, %v, and %+v stays", url, err, w.written(t))
	}
	o.Seats = 2
	if _, err := w.Checkout(ctx, ada, o); err != nil || w.written(t).seats != 2 {
		t.Errorf("with a seat for each: %v, %+v", err, w.written(t))
	}
	for name, fails := range map[string]string{"they cannot be counted": "CountPlaces", "what they agreed to cannot be stored": "CreateConsent"} {
		spares := 0
		if fails == "CountPlaces" {
			spares = 1
		}
		w.repo.fails, w.repo.spares = fails, &spares
		if url, err := w.Checkout(ctx, ada, o); !errors.Is(err, down) || url != "" || w.written(t) != (order{}) {
			t.Errorf("%s: %q, %v, and %+v stays", name, url, err, w.written(t))
		}
	}
	w.repo.fails, w.repo.spares = "", nil
	// What cannot be forgotten is over with its page.
	w.afterPage(len(w.stripe.Checkouts())+1, func() { w.stripe.Fail(http.StatusInternalServerError) })
	if url, err := w.Checkout(ctx, ada, o); !errors.Is(err, entity.ErrNoAnswer) || url != "" {
		t.Errorf("Stripe is away: %q, %v", url, err)
	}
}

// Of two orders made at once, whatever the one is at when the other is made,
// what is written down is the one that can be paid.
func TestTwoOrdersAtOnce(t *testing.T) {
	both, none := 0, 0
	const steps = 16
	for step := range steps {
		w := selling(t)
		two, five := monthly, monthly
		two.Seats, five.Seats = 2, 5
		w.buy(t, monthly) // a customer is there
		two, five = w.shown(t, two), w.shown(t, five)
		var second string
		other := func() {
			url, err := w.Checkout(ctx, ada, two)
			if err != nil && !errors.Is(err, entity.ErrBusy) {
				t.Errorf("step %d: the other: %v", step, err)
			}
			second = url
		}
		var after func(n int) func()
		after = func(n int) func() {
			if n == 0 {
				return other
			}
			return func() { w.stripe.BeforeAnswer(after(n - 1)) }
		}
		w.afterPage(2, after(step))
		first, err := w.Checkout(ctx, ada, five)
		w.stripe.BeforeAnswer(nil)
		if err != nil && !errors.Is(err, entity.ErrBusy) {
			t.Errorf("step %d: %v", step, err)
		}
		if first != "" && second != "" {
			both++
		}
		payable := false
		for _, c := range w.stripe.Checkouts() {
			if url := "https://checkout.example/" + c.ID; c.Status != "open" || url != first && url != second {
				continue
			}
			if payable = true; w.written(t).seats != c.Seats {
				t.Errorf("step %d: %d seats can be paid, and %+v is written down", step, c.Seats, w.written(t))
			}
		}
		if !payable {
			if none++; w.written(t) != (order{}) {
				t.Errorf("step %d: nobody can pay, and %+v is written down", step, w.written(t))
			}
		}
	}
	if both == steps || none == 0 {
		t.Errorf("both got a page %d times, and nobody could pay %d times", both, none)
	}
}

// The other's page is ended with one's own: if that fails, or what is written
// down cannot be read, it counts on.
func TestTheOthersOrderStays(t *testing.T) {
	for name, fails := range map[string]func(w *world){
		"their page stays open": func(w *world) { w.stripe.Stubborn(true) },
		"it cannot be read":     func(w *world) { w.repo.fails = "GetByOrganization" },
	} {
		stays := 0
		for step := range 16 {
			w := selling(t)
			two, five := monthly, monthly
			two.Seats, five.Seats = 2, 5
			w.buy(t, monthly)
			two, five = w.shown(t, two), w.shown(t, five)
			var after func(n int) func()
			after = func(n int) func() {
				if n > 0 {
					return func() { w.stripe.BeforeAnswer(after(n - 1)) }
				}
				return func() {
					if _, err := w.Checkout(ctx, ada, two); err == nil {
						fails(w)
					}
				}
			}
			w.afterPage(2, after(step))
			url, err := w.Checkout(ctx, ada, five)
			w.stripe.BeforeAnswer(nil)
			if w.repo.fails = ""; err == nil {
				continue
			}
			if o := w.written(t); url != "" || o.seats == 5 {
				t.Errorf("%s, step %d: %q, %v, %+v", name, step, url, err, o)
			} else if o.seats == 2 {
				stays++
			}
		}
		if stays == 0 {
			t.Errorf("%s: it never came to it", name)
		}
	}
}

// Who orders at the same time may have had their page ended by this one before
// theirs was written down. This one's address is given to nobody either, so
// theirs is not to hold anybody back.
func TestAnOrderWrittenAfterItsPageWasEnded(t *testing.T) {
	came := 0
	for step := range 16 {
		w := selling(t)
		w.buy(t, monthly)
		o := w.shown(t, monthly)
		written := false
		var after func(n int) func()
		after = func(n int) func() {
			if n > 0 {
				return func() { w.stripe.BeforeAnswer(after(n - 1)) }
			}
			return func() {
				written = true
				must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET checkout_plan_id = ?, checkout_seats = 2, payable_until = ?, readings = readings + 1", entity.PlanPro, now.Add(open+time.Second)).Error)
			}
		}
		w.afterPage(2, after(step))
		url, err := w.Checkout(ctx, ada, o)
		w.stripe.BeforeAnswer(nil)
		if !written || !errors.Is(err, entity.ErrBusy) {
			continue
		}
		if came++; url != "" || w.written(t) != (order{}) {
			t.Errorf("step %d: %q, and %+v stays", step, url, w.written(t))
		}
	}
	if came == 0 {
		t.Error("it never came to it")
	}
}

// A first payment that did not go through can be made on a page of its own,
// once the checkout's is over: its seats count for as long.
func TestAnUnfinishedOrderCounts(t *testing.T) {
	w := selling(t)
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET status = ?, plan_id = ?", model.StatusFree, entity.PlanFree).Error)
	page := w.buy(t, monthly)
	unfinished := stripetest.Subscription{ID: "sub_1", Status: "incomplete", Seats: 2, Price: page.Price}
	w.stripe.Hold(page.Customer, unfinished)
	at := now.Add(open + time.Minute)
	w.Now = func() time.Time { return at }
	must(t, w.readDue(ctx))
	if plan, err := PlanOf(ctx, w.repo, w.Terms, ada.AccountID, at); err != nil || plan.Ordered != 2 {
		t.Errorf("it can be paid: %+v, %v", plan, err)
	}
	unfinished.Status = "incomplete_expired"
	w.stripe.Hold(page.Customer, unfinished)
	at = at.Add(nightly)
	must(t, w.readDue(ctx))
	if o := w.written(t); o != (order{}) {
		t.Errorf("over: %+v", o)
	}
}

// Who pays on a page and does not come back is read right after it is over,
// whoever looked meanwhile.
func TestReadAfterThePage(t *testing.T) {
	w := selling(t)
	w.buy(t, monthly)
	want := func(at time.Time, what string) {
		t.Helper()
		var row model.Subscription
		must(t, w.db.Take(&row, 1).Error)
		if got := time.Unix(row.NextSyncAt, 0); !got.Equal(at) {
			t.Errorf("%s: read again at %v", what, got.Sub(now))
		}
	}
	want(now.Add(open+time.Minute), "made")
	_, err := w.RefreshBilling(ctx, ada)
	must(t, err)
	want(now.Add(open+time.Minute), "looked at")
	over := now.Add(open + time.Minute)
	w.Now = func() time.Time { return over }
	must(t, w.readDue(ctx))
	want(over.Add(nightly), "over")
}

// A subscription somebody made in Stripe by hand keeps nobody from a plan once
// it is over.
func TestAForeignOneThatEnded(t *testing.T) {
	w := selling(t)
	w.buy(t, monthly)
	customer := w.stripe.Customers()[0].ID
	foreign := sub("active")
	foreign.Foreign = true
	w.stripe.Hold(customer, foreign)
	if _, err := w.Checkout(ctx, ada, monthly); !errors.Is(err, entity.ErrHasPlan) {
		t.Errorf("while it runs: %v", err)
	}
	foreign.Status, foreign.Ended = "canceled", 5
	w.stripe.Hold(customer, foreign)
	if b, err := w.RefreshBilling(ctx, ada); err != nil || b.UnknownPrice || !b.CanSubscribe() {
		t.Errorf("%+v, %v", b, err)
	}
	w.buy(t, monthly)
}

func TestEndGone(t *testing.T) {
	log := logged(t)
	w := start(t)
	w.repo.fails = "ListWithoutOrganization"
	if err := w.endGone(ctx); !errors.Is(err, down) {
		t.Errorf("no database: %v", err)
	}
	w.repo.fails = ""
	// Another account's stays, and holds up nobody. Stripe knows cus_3 no more,
	// so nothing of it runs.
	w.customer(t, 1, "cus_1", model.StatusActive)
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET stripe_account = 'acct_old'").Error)
	must(t, w.db.Create(&model.Subscription{OrganizationID: 2, Status: model.StatusFree}).Error)
	for id, customer := range map[int64]string{3: "cus_3", 4: "cus_4", 5: "cus_5", 6: "cus_6"} {
		w.customer(t, id, customer, model.StatusActive)
	}
	// Two that always fail are left for later, and hold up nobody else.
	for _, id := range []string{"sub_4", "sub_5", "sub_4", "sub_5"} {
		w.stripe.Break("/v1/subscriptions/"+id, http.StatusBadRequest, false)
	}
	for id, customer := range map[string]string{"sub_4": "cus_4", "sub_5": "cus_5", "sub_6": "cus_6"} {
		held := sub("active")
		held.ID = id
		w.stripe.Hold(customer, held)
	}
	if err := w.endGone(ctx); err == nil || strings.Count(err.Error(), "organization ") != 2 || len(w.rows(t)) != 4 {
		t.Errorf("two that fail: %v, left %v", err, w.rows(t))
	}
	if err := w.endGone(ctx); err == nil || len(w.rows(t)) != 3 || w.stripe.Held("cus_6")[0].Status != "canceled" {
		t.Errorf("the one after them: %v, left %v", err, w.rows(t))
	}
	if !strings.Contains(log.String(), "another Stripe account") {
		t.Errorf("%s", log)
	}
}

// Who is no admin of the account they work on is told what waits for them, and
// to ask one: who that is may be an address, which is not theirs to see.
func TestWhoCanPay(t *testing.T) {
	w := selling(t)
	w.member(t, 1, 8, 2)
	member := entity.Buyer{UserID: 8, AccountID: ada.AccountID}
	says := func(want string) {
		t.Helper()
		if _, err := w.Billing(ctx, member); !errors.Is(err, entity.ErrNotAdmin) || err.Error() != want {
			t.Errorf("told %v, want %s", err, want)
		}
	}
	// Somebody else who asks is not the server, which is not told by it.
	if ids, err := w.ListClosed(ctx); err != nil || !slices.Contains(ids, ada.AccountID) {
		t.Errorf("closed: %v, %v", ids, err)
	}
	says("Only an admin of the organization can see and change its plan. Ask an admin of your organization.")
	_, err := w.ClosedAccounts(ctx)
	must(t, err)
	says("Your organization has no active plan. An admin can change that.")
}

// The customer has the address of whoever the page is for that can be paid, and
// of nobody whose page was never made.
func TestTheAddressFollowsThePage(t *testing.T) {
	w := selling(t)
	w.member(t, 1, 8, 1)
	two := monthly
	two.Seats = 2
	bob := entity.Buyer{UserID: 8, AccountID: ada.AccountID, Email: "bob@example.com"}
	has := func(what, email string, states ...string) {
		t.Helper()
		var got []string
		for _, c := range w.stripe.Checkouts() {
			got = append(got, c.Status)
		}
		if is := w.stripe.Customers()[0].Email; is != email || !slices.Equal(got, states) {
			t.Errorf("%s: %s, pages %v", what, is, got)
		}
	}
	_, err := w.Checkout(ctx, ada, two)
	must(t, err)
	has("hers", ada.Email, "open")
	w.stripe.Break("/v1/checkout/sessions", http.StatusInternalServerError, false)
	if _, err := w.Checkout(ctx, bob, two); err == nil {
		t.Error("a page that was not made")
	}
	has("his was not made", ada.Email, "open")
	w.stripe.Break("/v1/checkout/sessions/", http.StatusInternalServerError, false)
	w.stripe.Break("/v1/checkout/sessions/", http.StatusInternalServerError, false)
	if _, err := w.Checkout(ctx, bob, two); err == nil {
		t.Error("a page beside hers")
	}
	has("hers could not be closed", ada.Email, "open", "open")
	w.stripe.Break("/v1/customers/", http.StatusInternalServerError, false)
	if url, err := w.Checkout(ctx, bob, two); err == nil || url != "" {
		t.Error("a page with her address")
	}
	has("his address was not taken", ada.Email, "expired", "expired", "open")
	_, err = w.Checkout(ctx, bob, two)
	must(t, err)
	has("his", bob.Email, "expired", "expired", "expired", "open")
}

// Of two admins who buy at once, nobody can pay on a page with the address of
// the other, whenever the second comes.
func TestTwoAdminsBuyAtOnce(t *testing.T) {
	two, bob := monthly, entity.Buyer{UserID: 8, AccountID: ada.AccountID, Email: "bob@example.com"}
	two.Seats = 2
	var pages map[string]string
	buy := func(w *world, who entity.Buyer) error {
		url, err := w.Checkout(ctx, who, two)
		if url != "" {
			pages[url] = who.Email
		}
		return err
	}
	open := 0
	during(t, func() (*world, func() error) {
		w := selling(t)
		w.member(t, 1, 8, 1)
		pages = map[string]string{}
		return w, func() error { return buy(w, ada) }
	}, func(w *world) { _ = buy(w, bob) }, func(w *world, at int, err error) {
		for _, c := range w.stripe.Checkouts() {
			if c.Status != "open" {
				continue
			}
			open++
			whose := pages["https://checkout.example/"+c.ID]
			for _, is := range w.stripe.Customers() {
				if is.ID == c.Customer && whose != "" && is.Email != whose {
					t.Errorf("at request %d: %s's page has %s on it", at, whose, is.Email)
				}
			}
		}
	})
	if open == 0 {
		t.Error("nobody can ever pay")
	}
}

// Nobody is sent to a page while Stripe does not say which pages are open.
func TestNoPageWithoutAnAnswerOnTheOthers(t *testing.T) {
	failed := 0
	during(t, func() (*world, func() error) {
		w := selling(t)
		return w, func() error {
			url, err := w.Checkout(ctx, ada, monthly)
			if (url == "") != (err != nil) {
				t.Errorf("%q, %v", url, err)
			}
			return err
		}
	}, func(w *world) { w.stripe.BreakRead("/v1/checkout/sessions", http.StatusInternalServerError) }, func(w *world, at int, err error) {
		if errors.Is(err, entity.ErrNoAnswer) {
			failed++
		} else if err != nil {
			t.Errorf("at request %d: %v", at, err)
		}
	})
	if failed < 2 {
		t.Errorf("%d failed", failed)
	}
}

// Nobody pays on a page of somebody who is no admin any more; another admin's
// stays, and so does one that was paid.
func TestAFormerAdminsPage(t *testing.T) {
	w := selling(t)
	w.member(t, 1, 8, 1)
	two := monthly
	two.Seats = 2
	w.organizations(t, 9)
	w.personal(t, 9)
	must(t, OrganizationMade(ctx, w.repo, 9, now))
	cy := entity.Buyer{UserID: 9, AccountID: 9, Email: "cy@example.com"}
	_, err := w.Checkout(ctx, ada, two)
	must(t, err)
	_, err = w.Checkout(ctx, cy, monthly)
	must(t, err)
	states := func(what string, want ...string) {
		t.Helper()
		var got []string
		for _, c := range w.stripe.Checkouts() {
			got = append(got, c.Status)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", what, got, want)
		}
	}
	must(t, w.endFormerAdmins(ctx))
	states("both are admins", "open", "open")
	must(t, w.db.Exec("UPDATE addon_authn_members SET role = 2 WHERE user_id = ?", ada.UserID).Error)
	w.stripe.Break("/v1/checkout/sessions/", http.StatusInternalServerError, false)
	if err := w.endFormerAdmins(ctx); err == nil {
		t.Error("nobody is told that it stays open")
	}
	states("Stripe does not answer", "open", "open")
	must(t, w.endFormerAdmins(ctx), w.endFormerAdmins(ctx))
	states("she is none any more", "expired", "open")
	w.at = now.Add(open)
	before := w.stripe.Asked()
	if err := w.endFormerAdmins(ctx); err != nil || w.stripe.Asked() != before {
		t.Errorf("after an hour Stripe is asked still: %v", err)
	}
	w.repo.fails = "ListConsentsOfNoAdmin"
	if err := w.endFormerAdmins(ctx); !errors.Is(err, down) {
		t.Errorf("unread: %v", err)
	}
}

// An admin of another's account pays for that one, and sees what runs there.
func TestAnotherAdminPays(t *testing.T) {
	w := selling(t)
	w.organizations(t, 2)
	w.member(t, 2, 8, 1)
	w.member(t, 1, 8, 1)
	bob := entity.Buyer{UserID: 8, AccountID: ada.AccountID, Email: "bob@example.com"}
	if b, err := w.Billing(ctx, bob); err != nil || b.People != 2 || b.ActiveAgents != ada.AccountID {
		t.Errorf("reads %+v, %v", b, err)
	}
	o := monthly
	o.Seats = 2
	if _, err := w.Checkout(ctx, bob, o); err != nil || w.stripe.Customers()[0].Organization != "1" || w.stripe.Customers()[0].Email != "bob@example.com" {
		t.Errorf("%v, %+v", err, w.stripe.Customers())
	}
	// Who pays gets the receipts, not who only opened a page.
	ada := entity.Buyer{UserID: ada.UserID, AccountID: ada.AccountID, Email: "ada@example.com"}
	if _, err := w.Checkout(ctx, ada, o); err != nil || len(w.stripe.Customers()) != 1 || w.stripe.Customers()[0].Email != "ada@example.com" {
		t.Errorf("%v, %+v", err, w.stripe.Customers())
	}
	w.stripe.Break("/v1/customers/", 500, false)
	if url, err := w.Checkout(ctx, ada, o); !errors.Is(err, entity.ErrNoAnswer) || url != "" {
		t.Errorf("the address is not saved: %q, %v", url, err)
	}
}

// Root's account is as everybody's, but never closed.
func TestRoot(t *testing.T) {
	w := planned(t)
	w.organizations(t, 1)
	w.member(t, 1, addon.RootAccountID, 1)
	root := entity.Buyer{UserID: addon.RootAccountID, AccountID: addon.RootAccountID}
	must(t, OrganizationMade(ctx, w.repo, 1, now), w.change(t, entity.PlanPro, onSale))
	if b, err := w.Billing(ctx, root); err != nil || len(b.Offers) != 1 || b.Closed {
		t.Errorf("%+v, %v", b, err)
	}
	if url, err := w.Checkout(ctx, root, monthly); err != nil || url == "" || w.stripe.Customers()[0].Organization != "1" {
		t.Errorf("%q, %v, %+v", url, err, w.stripe.Customers())
	}
	w.member(t, 1, 8, 2)
	if ids, err := w.ClosedAccounts(ctx); err != nil || len(ids) != 1 {
		t.Errorf("%v, %v", ids, err)
	}
	if _, err := w.Billing(ctx, entity.Buyer{UserID: 8, AccountID: addon.RootAccountID}); err == nil || !strings.HasPrefix(err.Error(), string(entity.ErrNotAdmin)) {
		t.Errorf("a member of root's: %v", err)
	}
	w.repo.fails = "OrganizationOf"
	if _, err := w.Billing(ctx, root); !errors.Is(err, down) {
		t.Error(err)
	}
}

// Somebody deleted the customer in Stripe: who comes back is made a new one.
func TestADeletedCustomer(t *testing.T) {
	w := selling(t)
	was := w.pay(t, w.buy(t, monthly)).CustomerID
	w.stripe.Delete(was)
	if b, err := w.RefreshBilling(ctx, ada); err != nil || !b.CanSubscribe() {
		t.Fatalf("%+v, %v", b, err)
	}
	if _, err := w.Portal(ctx, ada); !errors.Is(err, entity.ErrNoCustomer) {
		t.Errorf("the portal: %v", err)
	}
	w.repo.fails = "SaveCustomer"
	if _, err := w.Checkout(ctx, ada, w.shown(t, monthly)); !errors.Is(err, down) {
		t.Errorf("not saved: %v", err)
	}
	w.repo.fails = ""
	if b := w.pay(t, w.buy(t, monthly)); b.CustomerID == was || b.Status != entity.StatusActive {
		t.Errorf("%+v", b)
	}
}

// Of two checkouts at once the older one's address is not given out.
func TestAnOlderCheckout(t *testing.T) {
	w := selling(t)
	w.buy(t, monthly)
	w.afterPage(2, func() {
		if _, err := w.Checkout(ctx, ada, monthly); err != nil {
			t.Error(err)
		}
	})
	if url, err := w.Checkout(ctx, ada, monthly); !errors.Is(err, entity.ErrBusy) || url != "" {
		t.Errorf("%q, %v", url, err)
	}
	if all := w.stripe.Checkouts(); len(all) != 3 || all[2].Status != "open" {
		t.Errorf("%+v", all)
	}
}

// The web app says before a deletion how long the records are kept.
func TestTheWebAppSaysHowLongRecordsAreKept(t *testing.T) {
	said, err := os.ReadFile("../../frontend/index.js")
	if err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprintf("are kept for %d years,", recordYears); !strings.Contains(string(said), want) {
		t.Errorf("the add-on's keptAtDeletion does not say %q", want)
	}
}

// Terms that lack a version, or an address, sell nothing, as nobody could tell
// what was accepted; and nobody is stopped for having no plan then.
func TestTermsThatLackSomething(t *testing.T) {
	w := selling(t)
	closed := func(want ...int64) {
		t.Helper()
		if got, err := w.ListClosed(ctx); err != nil || !slices.Equal(got, want) {
			t.Errorf("closed %v, %v, want %v", got, err, want)
		}
	}
	closed(ada.AccountID)
	for _, terms := range []entity.Terms{{URL: accepted.URL}, {Version: accepted.Version}} {
		w.Terms = terms
		closed()
		b, err := w.Billing(ctx, ada)
		if err != nil || b.Closed || len(b.Offers) != 0 {
			t.Errorf("%+v: %+v, %v", terms, b, err)
		}
		order := monthly
		order.Terms = terms
		if _, err := w.Checkout(ctx, ada, order); !errors.Is(err, entity.ErrNotOffered) || len(w.stripe.Checkouts()) != 0 {
			t.Errorf("%+v: %v", terms, err)
		}
		p, err := w.Plans(ctx)
		if err != nil || p.Lacks != terms.Lacks() || p.Lacks == "" || p.Waiting != 1 {
			t.Errorf("%+v: %+v, %v", terms, p, err)
		}
		// The first plan on sale stops nobody meanwhile.
		must(t, w.change(t, entity.PlanPro, func(p *entity.Plan) { p.State = entity.PlanOffSale }), w.change(t, entity.PlanPro, func(p *entity.Plan) { p.State, p.Warned = entity.PlanOnSale, 0 }))
		if _, err := w.Decide(ctx, entity.Decision{Selling: true}); !errors.Is(err, entity.ErrOtherwise) {
			t.Errorf("%+v: decided as if it were sold: %v", terms, err)
		}
	}
	w.Terms = accepted
	closed(ada.AccountID)
	if p, err := w.Plans(ctx); err != nil || p.Lacks != "" || p.Waiting != 0 {
		t.Errorf("%+v, %v", p, err)
	}
	// Who has subscribed can still change to another plan.
	w = subscribed(t, entity.PeriodMonth)
	w.Terms = entity.Terms{URL: accepted.URL}
	b, err := w.Billing(ctx, ada)
	if err != nil || len(b.Offers) == 0 {
		t.Errorf("%+v, %v", b, err)
	}
	if _, err := w.Quote(ctx, ada, entity.Change{PlanID: entity.PlanPro, Period: entity.PeriodYear, Seats: 1}); err != nil {
		t.Errorf("a change to the year: %v", err)
	}
}

// Who changes a price in Stripe is told in the log to write to who pays it; a
// change of the plan or the period is their own.
func TestAnotherPriceInStripe(t *testing.T) {
	log := logged(t)
	w := subscribed(t, entity.PeriodMonth)
	const says = "the price of a subscription was changed in Stripe"
	refresh := func(price string, want bool, agents ...string) {
		t.Helper()
		was := len(log.String())
		w.hold(t, func(s *stripetest.Subscription) {
			if s.Price = price; len(agents) > 0 {
				s.Agents, s.AgentsAt = 3, agents[0]
			} else if s.AgentsAt == "" {
				s.Agents = 0
			}
		})
		if _, err := w.Refresh(ctx, 1); err != nil || strings.Contains(log.String()[was:], says) != want {
			t.Errorf("%s: %v, %s", price, err, log.String()[was:])
		}
	}
	at := func(plan int16, period model.Period) string {
		var p model.Price
		must(t, w.db.Where("plan_id = ? AND item = ? AND period = ?", plan, model.ItemSeat, period).Order("created_at DESC, id").Take(&p).Error)
		return p.ID
	}
	month := at(entity.PlanPro, model.PeriodMonth)
	refresh(month, false)
	must(t, w.change(t, entity.PlanPro, func(p *entity.Plan) { p.AgentMonth = 300 }))
	var agents []model.Price
	must(t, w.db.Where("plan_id = ? AND item = ? AND period = ?", entity.PlanPro, model.ItemAgent, model.PeriodMonth).Order("amount").Find(&agents).Error)
	refresh(month, false, agents[0].ID)
	refresh(month, true, agents[1].ID)
	if names := fmt.Sprintf(`"agents_from":%q,"agents_to":%q`, agents[0].ID, agents[1].ID); !strings.Contains(log.String(), names) {
		t.Errorf("which price is not said: %s", log)
	}
	must(t, w.change(t, entity.PlanPro, func(p *entity.Plan) { p.SeatMonth = 2500 }))
	var dearer model.Price
	must(t, w.db.Where("plan_id = ? AND item = ? AND period = ? AND amount = 2500", entity.PlanPro, model.ItemSeat, model.PeriodMonth).Take(&dearer).Error)
	refresh(dearer.ID, true)
	refresh(dearer.ID, false)
	// The next extra agent costs what its seat price says.
	must(t, w.change(t, entity.PlanPro, func(p *entity.Plan) { p.AgentMonth = 400 }))
	var agent model.Price
	must(t, w.db.Where("plan_id = ? AND item = ? AND period = ? AND amount = 2500 AND agent_amount = 400", entity.PlanPro, model.ItemSeat, model.PeriodMonth).Take(&agent).Error)
	refresh(agent.ID, true, "")
	w.hold(t, func(s *stripetest.Subscription) { s.Agents = 0 })
	refresh(at(entity.PlanPro, model.PeriodYear), false)
	refresh(at(studio, model.PeriodYear), false)
}
