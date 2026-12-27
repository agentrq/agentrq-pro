// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq-pro/stripe/internal/stripetest"
)

var (
	ada     = entity.Buyer{OrganizationID: 1, UserID: 7, Email: "ada@example.com"}
	monthly = entity.Order{PlanID: entity.PlanPro, Period: entity.PeriodMonth}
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

func (w *world) member(t *testing.T, organization, user, role int64) {
	t.Helper()
	must(t, w.db.Exec("INSERT INTO addon_authn_members (id, created_at, organization_id, user_id, role) VALUES (?, ?, ?, ?, ?)", organization*100+user, now, organization, user, role).Error)
}

func (w *world) buy(t *testing.T, o entity.Order) stripetest.Checkout {
	t.Helper()
	url, err := w.Checkout(ctx, ada, o)
	must(t, err)
	made := w.stripe.Checkouts()
	last := made[len(made)-1]
	if url != "https://checkout.example/"+last.ID {
		t.Errorf("sent to %q", url)
	}
	return last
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
	if c.Seats != 1 || c.TrialDays != 7 || !c.Managed || c.Expires != now.Add(time.Hour).Unix() ||
		c.Done != "https://app.example/settings?tab=addon-stripe-billing&checkout=done" || c.Back != "https://app.example/settings?tab=addon-stripe-billing&checkout=back" {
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
	for asked, want := range map[int64]int64{0: 2, -5: 2, 1: 2, 5: 5} {
		o := monthly
		o.Seats = asked
		if c := w.buy(t, o); c.Seats != want {
			t.Errorf("%d asked for: %+v", asked, c)
		}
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
	w.member(t, 2, 7, 1)
	w.member(t, 1, 8, 2)
	calls := map[string]func(who entity.Buyer) error{
		"read":     func(who entity.Buyer) error { _, err := w.Billing(ctx, who); return err },
		"refresh":  func(who entity.Buyer) error { _, err := w.RefreshBilling(ctx, who); return err },
		"checkout": func(who entity.Buyer) error { _, err := w.Checkout(ctx, who, monthly); return err },
		"portal":   func(who entity.Buyer) error { _, err := w.Portal(ctx, who); return err },
	}
	for name, call := range calls {
		for _, who := range []entity.Buyer{{OrganizationID: 1, UserID: 8}, {OrganizationID: 1, UserID: 9}, {OrganizationID: 2, UserID: 8}, {}} {
			if err := call(who); !errors.Is(err, entity.ErrNotAdmin) {
				t.Errorf("%s by %+v: %v", name, who, err)
			}
		}
	}
	// One that no admin has decided on stays open and needs no plan.
	undecided := entity.Buyer{OrganizationID: 2, UserID: 7}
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
	if b := w.pay(t, w.buy(t, monthly)); b.Status != entity.StatusTrial || b.CustomerID == "cus_old" {
		t.Errorf("%+v", b)
	}
}

func TestCheckoutBreaksOff(t *testing.T) {
	for _, fails := range []string{"IsAdmin", "GetByOrganization", "GetPlan", "ListPricesOfPlan", "CountPeople", "SaveCustomer", "SaveReading"} {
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
	for _, fails := range []string{"GetByOrganization", "ListPlans", "ListPrices"} {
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
	must(t, w.db.Exec("DELETE FROM addon_authn_organizations WHERE id = 1").Error, w.db.Exec("DELETE FROM addon_authn_members").Error, AccountDeleted(ctx, w.repo))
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

// Root's session names no organization: it is the one they have.
func TestRoot(t *testing.T) {
	w := selling(t)
	root := entity.Buyer{UserID: ada.UserID, Email: ada.Email}
	must(t, w.db.Exec("UPDATE addon_authn_members SET id = ? WHERE user_id = ?", ada.UserID, ada.UserID).Error)
	if b, err := w.Billing(ctx, root); err != nil || len(b.Offers) != 1 {
		t.Errorf("%+v, %v", b, err)
	}
	if url, err := w.Checkout(ctx, root, monthly); err != nil || url == "" || w.stripe.Customers()[0].Organization != "1" {
		t.Errorf("%q, %v, %+v", url, err, w.stripe.Customers())
	}
	w.repo.fails = "PersonalOrganization"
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
	if _, err := w.Checkout(ctx, ada, monthly); !errors.Is(err, down) {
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
	var newer func()
	newer = func() {
		if len(w.stripe.Checkouts()) < 2 {
			w.stripe.BeforeAnswer(newer)
			return
		}
		if _, err := w.Checkout(ctx, ada, monthly); err != nil {
			t.Error(err)
		}
	}
	w.stripe.BeforeAnswer(newer)
	if url, err := w.Checkout(ctx, ada, monthly); !errors.Is(err, entity.ErrBusy) || url != "" {
		t.Errorf("%q, %v", url, err)
	}
	if all := w.stripe.Checkouts(); len(all) != 3 || all[2].Status != "open" {
		t.Errorf("%+v", all)
	}
}
