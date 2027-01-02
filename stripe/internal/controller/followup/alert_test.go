// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package followup

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/mapper"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq/backend/addon/addontest"
)

// told is what the admin was told at, by a look at that time.
func (w *world) look(t testing.TB, at time.Time) []string {
	t.Helper()
	w.at, w.alerts = at, nil
	w.round(ctx)
	var out []string
	for _, m := range w.alerts {
		out = append(out, m.Subject+"\n"+m.Body)
	}
	return out
}

func TestAlert(t *testing.T) {
	w := start(t)
	w.organization(t, 10, 110, model.Subscription{Status: model.StatusNone})
	// Who was there before is on the list, and in no email.
	if got := w.look(t, now); got != nil {
		t.Errorf("the first look told of %v", got)
	}
	w.organization(t, 11, 111, model.Subscription{Status: model.StatusNone})
	w.organization(t, 12, 112, trial(2*day))
	must(t, w.db.Exec("INSERT INTO telemetries (user_id, workspace_id, occurred_at, action, actor, client_id, sub_action_id) VALUES (112, 1, 1, 1, 1, 0, 0)").Error,
		w.db.Exec("UPDATE addon_authn_organizations SET name = ? WHERE id = 11", "two\nlines "+strings.Repeat("x", 100)).Error)
	got := w.look(t, now.Add(time.Minute))
	if len(got) != 1 || w.alerts[0].To != "admin@example.com" {
		t.Fatalf("told %v", got)
	}
	for _, want := range []string{"2 organizations to follow up on\n", "- two lines xxx", "…: signed up, no plan\n", "- org 12: in the trial, but no agent has ever connected; trial ends within 3 days\n", "https://app.example/admin/stripe?followUp=1"} {
		if !strings.Contains(got[0], want) {
			t.Errorf("no %q in %s", want, got[0])
		}
	}
	// No address leaves the server, and nobody who was told of before.
	if strings.Contains(got[0], "p11") || strings.Contains(got[0], "org 10") {
		t.Errorf("it says too much: %s", got[0])
	}
	// At most one an hour, with all who came meanwhile.
	w.organization(t, 13, 113, model.Subscription{Status: model.StatusNone})
	if got := w.look(t, now.Add(2*time.Minute)); got != nil {
		t.Errorf("within the hour: %v", got)
	}
	if got := w.look(t, now.Add(61*time.Minute)); len(got) != 1 || !strings.HasPrefix(got[0], "1 organization to follow up on\n") || !strings.Contains(got[0], "- org 13: signed up, no plan\n") {
		t.Errorf("after an hour: %v", got)
	}
	if got := w.look(t, now.Add(3*time.Hour)); got != nil {
		t.Errorf("twice: %v", got)
	}
	// Who subscribed and left is new again.
	w.subscribes(t, 13)
	if got := w.look(t, now.Add(4*time.Hour)); got != nil {
		t.Errorf("who subscribed: %v", got)
	}
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET status = ? WHERE organization_id = 13", model.StatusEnded).Error)
	if got := w.look(t, now.Add(5*time.Hour)); len(got) != 1 {
		t.Errorf("who is back: %v", got)
	}
	// What a later release wrote stays.
	must(t, w.db.Create(&model.LeadTold{OrganizationID: 10, Reason: model.LeadReasonLast + 1, CreatedAt: now}).Error)
	w.look(t, now.Add(6*time.Hour))
	var n int64
	if must(t, w.db.Model(&model.LeadTold{}).Where("reason > ?", model.LeadReasonLast).Count(&n).Error); n != 1 {
		t.Error("a later release's row is gone")
	}
	// Turned on again after days, it tells of nobody from in between.
	w.organization(t, 14, 114, model.Subscription{Status: model.StatusNone})
	if got := w.look(t, now.Add(50*time.Hour)); got != nil {
		t.Errorf("after days off: %v", got)
	}
}

// Who opens a payment page again is no news, neither while it is open nor after.
func TestAlertOfASecondPaymentPage(t *testing.T) {
	w := start(t)
	w.look(t, now)
	page := func(opened time.Time, plan int16) {
		t.Helper()
		must(t, w.db.Create(&model.Consent{CheckoutID: fmt.Sprint("c", opened.Unix()), OrganizationID: 10, UserID: 110, CreatedAt: opened}).Error,
			w.db.Model(&model.Subscription{}).Where("organization_id = 10").Updates(map[string]any{"checkout_plan_id": plan, "payable_until": opened.Add(time.Hour)}).Error)
	}
	over := func() {
		t.Helper()
		must(t, w.db.Model(&model.Subscription{}).Where("organization_id = 10").Update("checkout_plan_id", entity.PlanNone).Error)
	}
	w.organization(t, 10, 110, model.Subscription{Status: model.StatusNone})
	page(now.Add(time.Minute), entity.PlanNone)
	if got := w.look(t, now.Add(2*time.Hour)); len(got) != 1 || !strings.Contains(got[0], "- org 10: opened the payment page, not finished\n") {
		t.Fatalf("the first page: %v", got)
	}
	page(now.Add(5*time.Hour), 2)
	if got := w.look(t, now.Add(5*time.Hour+time.Minute)); got != nil {
		t.Errorf("while they may be paying: %v", got)
	}
	over()
	if got := w.look(t, now.Add(8*time.Hour)); got != nil {
		t.Errorf("the second page: %v", got)
	}
}

// Somebody with no other name than their address is in the email by an id.
func TestAlertHasNoAddress(t *testing.T) {
	w := start(t)
	w.look(t, now)
	w.organization(t, 10, 110, model.Subscription{Status: model.StatusNone})
	must(t, w.db.Exec("UPDATE addon_authn_organizations SET name = 'Personal' WHERE id = 10").Error)
	for _, p := range []entity.Contact{{Email: "p110@example.com"}, {Name: "p110@example.com", Email: "p110@example.com"}} {
		w.people[110] = p
		must(t, w.db.Exec("DELETE FROM addon_stripe_lead_tolds").Error, w.db.Exec("UPDATE addon_stripe_lead_alerts SET next_at = 0").Error)
		if got := w.look(t, now.Add(time.Minute)); len(got) != 1 || strings.Contains(got[0], "p110") || !strings.Contains(got[0], "- organization "+mapper.IDToView(10)+": signed up, no plan\n") {
			t.Errorf("%+v: %v", p, got)
		}
	}
}

// One that may have gone is not sent again.
func TestAlertMaySend(t *testing.T) {
	w := start(t)
	w.look(t, now)
	w.organization(t, 10, 110, model.Subscription{Status: model.StatusNone})
	w.refuses, w.at = errors.Join(entity.ErrMaybeSent, down), now.Add(time.Minute)
	must(t, w.alert(ctx))
	w.refuses = nil
	if got := w.look(t, now.Add(3*time.Hour)); got != nil {
		t.Errorf("sent again: %v", got)
	}
}

func TestAlertOfMany(t *testing.T) {
	w := start(t)
	w.look(t, now)
	for id := range int64(mostNamed + 3) {
		w.organization(t, 100+id, 1000+id, model.Subscription{Status: model.StatusNone})
	}
	got := w.look(t, now.Add(time.Minute))
	if len(got) != 1 || !strings.HasPrefix(got[0], fmt.Sprintf("%d organizations", mostNamed+3)) || !strings.Contains(got[0], "- and 3 more\n") || strings.Count(got[0], "signed up") != mostNamed {
		t.Errorf("told %v", got)
	}
}

func TestAlertFails(t *testing.T) {
	w := start(t)
	for _, call := range []string{"ListRows", "StartAlerts", "CreateTold"} {
		w.organization(t, int64(20+len(call)), int64(200+len(call)), model.Subscription{Status: model.StatusNone})
		w.fails = call
		if err := w.alert(ctx); !errors.Is(err, down) {
			t.Errorf("%s: %v", call, err)
		}
	}
	w.fails = ""
	w.look(t, now)
	w.organization(t, 11, 111, model.Subscription{Status: model.StatusNone})
	for _, call := range []string{"ListTold", "ClaimAlert"} {
		w.fails = call
		if err := w.alert(ctx); !errors.Is(err, down) {
			t.Errorf("%s: %v", call, err)
		}
	}
	// Another server was first.
	w.fails = ""
	w.before["ClaimAlert"] = func() { must(t, w.db.Exec("UPDATE addon_stripe_lead_alerts SET next_at = next_at - 1").Error) }
	if got := w.look(t, now.Add(time.Second)); got != nil {
		t.Errorf("two servers told: %v", got)
	}
	// One that failed is tried again within minutes, with everybody in it.
	w.refuses = down
	w.look(t, now.Add(time.Minute))
	w.refuses = nil
	if got := w.look(t, now.Add(2*time.Minute)); got != nil {
		t.Errorf("at once: %v", got)
	}
	w.unknown = down
	if got := w.look(t, now.Add(7*time.Minute)); got != nil {
		t.Errorf("without names: %v", got)
	}
	w.unknown = nil
	if got := w.look(t, now.Add(13*time.Minute)); len(got) != 1 {
		t.Errorf("after minutes: %v", got)
	}
	// Or an hour, when that cannot be written down.
	w.organization(t, 12, 112, model.Subscription{Status: model.StatusNone})
	w.refuses, w.fails, w.spares = down, "ClaimAlert", 1
	w.at = now.Add(2 * time.Hour)
	if err := w.alert(ctx); !errors.Is(err, down) {
		t.Errorf("both: %v", err)
	}
	w.refuses, w.fails = nil, "DeleteTold"
	w.subscribes(t, 11)
	if err := w.alert(ctx); !errors.Is(err, down) {
		t.Errorf("DeleteTold: %v", err)
	}
}

func TestStart(t *testing.T) {
	for name, off := range map[string]func(*world){
		"no follow-up": func(w *world) { w.On = false }, "nobody to tell": func(w *world) { w.controller.Setting.AlertTo, w.controller.Setting.Company = "", "" }, "no mail": func(w *world) { w.noMail = true },
	} {
		w := start(t)
		off(w)
		w.organization(t, 10, 110, model.Subscription{Status: model.StatusNone})
		must(t, w.Repository.CreateLead(ctx, 10, now), w.db.Exec("DELETE FROM addon_authn_members").Error, w.db.Exec("UPDATE addon_authn_organizations SET deleted_at = ?", now).Error)
		// It cleans up, and ends by itself.
		must(t, w.Start(ctx), w.Stop(ctx))
		if l, err := w.Repository.GetLead(ctx, 10); err != nil || l.OrganizationID != 0 {
			t.Errorf("%s: kept %+v, %v", name, l, err)
		}
		var n int64
		if must(t, w.db.Model(&model.LeadAlert{}).Count(&n).Error); n != 0 {
			t.Errorf("%s: it looks for who is new", name)
		}
	}

	w := start(t)
	w.look(t, now)
	w.organization(t, 10, 110, model.Subscription{Status: model.StatusNone})
	running, cancel := context.WithCancel(ctx)
	must(t, w.Start(running))
	until := func(alerts int) {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
			w.mu.Lock()
			n := len(w.alerts)
			w.mu.Unlock()
			if n == alerts {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("%d emails, want %d", n, alerts)
			}
		}
	}
	until(1)
	// That the admin was told is written down after the email went. Once it is,
	// the next one is due, and a later look finds somebody new.
	for deadline, told := time.Now().Add(10*time.Second), int64(0); told == 0; time.Sleep(time.Millisecond) {
		res := w.db.Exec("DELETE FROM addon_stripe_lead_tolds")
		must(t, res.Error)
		if told = res.RowsAffected; time.Now().After(deadline) {
			t.Fatal("nothing says that the admin was told")
		}
	}
	must(t, w.db.Exec("UPDATE addon_stripe_lead_alerts SET next_at = 0").Error)
	until(2)
	w.Grace = time.Millisecond
	if err := w.Stop(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("it stopped by itself: %v", err)
	}
	cancel()
	w.Grace = 5 * time.Second
	must(t, w.Stop(ctx))
}

// Maintenance holds a round before it reads, and a server that ends meanwhile
// begins none.
func TestMaintenanceHoldsTheRound(t *testing.T) {
	w := start(t)
	w.before["DeleteGone"] = func() { t.Error("it began a round") }
	w.round(addontest.Stopping(ctx))
}
