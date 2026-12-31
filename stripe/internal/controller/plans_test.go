// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq-pro/stripe/internal/service"
	"github.com/agentrq/agentrq-pro/stripe/internal/stripetest"
)

// lines are what was logged, by any goroutine: the add-on's own write while a
// test reads.
type lines struct {
	mu  sync.Mutex
	out bytes.Buffer
}

func (l *lines) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.out.Write(p)
}

func (l *lines) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.out.String()
}

func (l *lines) Reset() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.out.Reset()
}

// logged is what the log says from here to the end of t.
func logged(t *testing.T) *lines {
	t.Helper()
	out, was := &lines{}, zlog.Logger
	zlog.Logger = zlog.Output(out)
	t.Cleanup(func() { zlog.Logger = was })
	return out
}

// planned is a world with the first plans.
func planned(t *testing.T) *world {
	t.Helper()
	w := start(t)
	must(t, w.firstPlans(ctx))
	return w
}

func (w *world) get(t *testing.T, id int16) entity.PlanInUse {
	t.Helper()
	plans, err := w.Plans(ctx)
	must(t, err)
	for _, p := range plans.Plans {
		if p.ID == id {
			return p
		}
	}
	t.Fatalf("there is no plan %d in %+v", id, plans)
	return entity.PlanInUse{}
}

// remove deletes the plan id as it is stored now, read past the repository that
// a test breaks.
func (w *world) remove(id int16) error {
	var row model.Plan
	_ = w.db.Where("id = ?", id).Limit(1).Find(&row).Error
	return w.DeletePlan(ctx, id, row.Revision)
}

// change saves the plan id with do done to it.
func (w *world) change(t *testing.T, id int16, do func(p *entity.Plan)) error {
	t.Helper()
	p := w.get(t, id).Plan
	p.Warned = 1 << 40
	do(&p)
	return w.SavePlan(ctx, p)
}

func onSale(p *entity.Plan) { p.State = entity.PlanOnSale }

func amounts(s *stripetest.Stripe) (out []int64) {
	for _, p := range s.Prices() {
		out = append(out, p.Amount)
	}
	return out
}

// A plan is in Stripe from when it is on sale. A new price is one more there,
// as who bought keeps theirs.
func TestSavePlan(t *testing.T) {
	log := logged(t)
	w := planned(t)
	must(t, w.change(t, entity.PlanPro, func(p *entity.Plan) { p.Name, p.Description = " Pro ", " For work. " }))
	if n := w.stripe.Asked(); n != 0 {
		t.Errorf("Stripe was asked %d times for a draft", n)
	}
	must(t, w.change(t, entity.PlanPro, onSale))
	if got := amounts(w.stripe); !slices.Equal(got, []int64{100, 1000, 2000, 20000}) {
		t.Errorf("prices %v", got)
	}
	products := w.stripe.Products()
	var names []string
	for _, p := range products {
		names = append(names, p.Name+"/"+p.Unit)
	}
	if slices.Sort(names); !slices.Equal(names, []string{"Pro, additional agent connection/connection", "Pro/user"}) {
		t.Errorf("products %v", products)
	}
	for _, p := range w.stripe.Prices() {
		if _, there := products[p.Product]; !there || p.Currency != "usd" || p.Tax != "exclusive" || (p.Interval == "year") != (p.Amount == 20000 || p.Amount == 1000) {
			t.Errorf("a price %+v", p)
		}
	}

	log.Reset()
	must(t, w.change(t, entity.PlanPro, func(p *entity.Plan) { p.Name, p.SeatMonth = "Team", 2500 }))
	if got := amounts(w.stripe); !slices.Equal(got, []int64{100, 1000, 2000, 20000, 2500}) {
		t.Errorf("after a new price %v", got)
	}
	if got := w.stripe.Products(); len(got) != 2 || !strings.Contains(log.String(), `"changes":["name: Pro -> Team","seatMonth: 2000 -> 2500"]`) {
		t.Errorf("products %v, and the log %s", got, log)
	}
	// Back to the old price is no new one, and off sale asks for none.
	must(t, w.change(t, entity.PlanPro, func(p *entity.Plan) { p.SeatMonth = 2000 }))
	must(t, w.change(t, entity.PlanPro, func(p *entity.Plan) { p.State, p.SeatMonth, p.Name = entity.PlanOffSale, 900, "Old" }))
	if n := len(w.stripe.Prices()); n != 5 {
		t.Errorf("%d prices", n)
	}
	for _, p := range w.stripe.Products() {
		if !strings.HasPrefix(p.Name, "Old") {
			t.Errorf("the name in Stripe is %q", p.Name)
		}
	}
	// The stored ones find the plan of who bought.
	var stored int64
	if must(t, w.db.Model(&model.Price{}).Where("stripe_account = ? AND plan_id = 2", w.Service.Account()).Count(&stored).Error); stored != 5 {
		t.Errorf("%d prices are stored", stored)
	}
}

// Whatever breaks off, and wherever: nothing is saved here, and the next save
// makes nothing twice.
func TestSavePlanAgain(t *testing.T) {
	for _, path := range []string{"/v1/products", "/v1/prices"} {
		for _, done := range []bool{false, true} {
			for skipped := range 3 {
				w := planned(t)
				for range skipped {
					// A first save that breaks off after a while.
					w.stripe.Break("/v1/prices", http.StatusInternalServerError, true)
				}
				w.stripe.Break(path, http.StatusInternalServerError, done)
				failed := 0
				for err := errors.New("not yet"); err != nil; failed++ {
					if failed > 6 {
						t.Fatalf("%s, done %v: it never goes through: %v", path, done, err)
					}
					if err = w.change(t, entity.PlanPro, onSale); err != nil && (!errors.Is(err, entity.ErrNotSaved) || w.get(t, entity.PlanPro).State != entity.PlanDraft) {
						t.Fatalf("%s, done %v: %v", path, done, err)
					}
				}
				if got := amounts(w.stripe); len(w.stripe.Products()) != 2 || !slices.Equal(got, []int64{100, 1000, 2000, 20000}) {
					t.Errorf("%s, done %v: %v at %v", path, done, w.stripe.Products(), got)
				}
			}
		}
	}
}

// The server is killed after each request in turn, once Stripe did what it was
// asked and before the answer came. The next server finds what was made, and
// makes neither a product nor a price a second time.
func TestSavePlanByAKilledServer(t *testing.T) {
	for killed := 1; ; killed++ {
		w := planned(t)
		running, kill := context.WithCancel(ctx)
		answers := 0
		var count func()
		count = func() {
			if answers++; answers == killed {
				kill()
				return
			}
			w.stripe.BeforeAnswer(count)
		}
		w.stripe.BeforeAnswer(count)
		p := w.get(t, entity.PlanPro).Plan
		onSale(&p)
		err := w.SavePlan(running, p)
		kill()
		if err == nil {
			// Killed after the last: every one was tried.
			if answers < 2+2*4 {
				t.Errorf("only %d requests were tried", answers)
			}
			return
		}
		products, prices := w.stripe.Products(), w.stripe.Prices()
		w.stripe.BeforeAnswer(nil)
		// Another server, that knows only what is in the database.
		next := New(w.Params).(*controller)
		must(t, next.SavePlan(ctx, p))
		for id := range products {
			if _, there := w.stripe.Products()[id]; !there || len(w.stripe.Products()) != 2 {
				t.Errorf("killed after request %d, with %v: then %v", killed, products, w.stripe.Products())
			}
		}
		made := w.stripe.Prices()
		if len(w.stripe.Products()) != 2 || len(made) != 4 || !slices.Equal(made[:len(prices)], prices) {
			t.Errorf("killed after request %d, with %v: then %v", killed, prices, made)
		}
		var stored int64
		if must(t, w.db.Model(&model.Price{}).Where("id LIKE 'price_%' AND amount > 0").Count(&stored).Error); stored != 4 {
			t.Errorf("killed after request %d: %d prices are known here", killed, stored)
		}
	}
}

// Two servers that save at once make one product and one price of each.
func TestSavePlanAtOnce(t *testing.T) {
	w := planned(t)
	p := w.get(t, entity.PlanPro).Plan
	onSale(&p)
	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Go(func() { errs[i] = w.SavePlan(ctx, p) })
	}
	wg.Wait()
	saved := 0
	for _, err := range errs {
		if err == nil {
			saved++
		} else if !errors.Is(err, entity.ErrChanged) {
			t.Error(err)
		}
	}
	if saved != 1 || len(w.stripe.Products()) != 2 || len(w.stripe.Prices()) != 4 {
		t.Errorf("%d saved, with %v and %v", saved, w.stripe.Products(), w.stripe.Prices())
	}
}

// A key without the right is told in words, and nothing of it in the log.
func TestSavePlanRefused(t *testing.T) {
	log := logged(t)
	w := planned(t)
	for status, want := range map[int]error{http.StatusUnauthorized: entity.ErrRefused, http.StatusForbidden: entity.ErrRefused, http.StatusBadGateway: entity.ErrNotSaved} {
		w.stripe.Fail(status)
		if err := w.change(t, entity.PlanPro, onSale); err != want {
			t.Errorf("%d: %v", status, err)
		}
	}
	w.stripe.Fail(0)
	w.stripe.Break("/v1/prices", http.StatusForbidden, false)
	if err := w.change(t, entity.PlanPro, onSale); err != entity.ErrRefused || w.get(t, entity.PlanPro).State != entity.PlanDraft {
		t.Errorf("no right to make prices: %v", err)
	}
	if strings.Contains(log.String(), stripetest.Key) || !strings.Contains(log.String(), "status 403") {
		t.Errorf("the log: %s", log)
	}
}

func TestPlanThatCannotBeSaved(t *testing.T) {
	w := planned(t)
	w.organizations(t, 1) // or there is no Free plan any more
	must(t, w.CreatePlan(ctx, entity.Plan{Name: "Team"}))
	for name, tc := range map[string]struct {
		id    int16
		field string
		do    func(p *entity.Plan)
	}{
		"no name":                 {2, "name", func(p *entity.Plan) { p.Name = "  " }},
		"a long name":             {2, "name", func(p *entity.Plan) { p.Name = strings.Repeat("ä", 65) }},
		"another's name":          {2, "name", func(p *entity.Plan) { p.Name = "team" }},
		"a long description":      {2, "description", func(p *entity.Plan) { p.Description = strings.Repeat("ä", 256) }},
		"a place before all":      {2, "position", func(p *entity.Plan) { p.Position = -1 }},
		"less than no agents":     {2, "agentsIncluded", func(p *entity.Plan) { p.AgentsIncluded = -1 }},
		"too many agents":         {2, "agentsIncluded", func(p *entity.Plan) { p.AgentsIncluded = mostAgents + 1 }},
		"most below the included": {2, "agentsMost", func(p *entity.Plan) { p.AgentsMost = p.AgentsIncluded - 1 }},
		"most too many":           {2, "agentsMost", func(p *entity.Plan) { p.AgentsMost = mostAgents + 1 }},
		"no such state":           {2, "state", func(p *entity.Plan) { p.State = 0 }},
		"a trial before today":    {2, "trialDays", func(p *entity.Plan) { p.TrialDays = -1 }},
		"a trial of years":        {2, "trialDays", func(p *entity.Plan) { p.TrialDays = 731 }},
		"a price below nothing":   {2, "seatYear", func(p *entity.Plan) { p.SeatYear = -1 }},
		"a price above all":       {2, "agentMonth", func(p *entity.Plan) { p.AgentMonth = 100_000_000 }},
		"agents without people":   {2, "agentYear", func(p *entity.Plan) { p.SeatYear = 0 }},
		"on sale for nothing":     {2, "seatMonth", func(p *entity.Plan) { onSale(p); p.SeatMonth, p.SeatYear, p.AgentMonth, p.AgentYear = 0, 0, 0, 0 }},
		"Free on sale":            {1, "state", onSale},
		"Free for money":          {1, "state", func(p *entity.Plan) { p.AgentYear = 1 }},
	} {
		var wrong entity.WrongError
		if err := w.change(t, tc.id, tc.do); !errors.As(err, &wrong) || wrong.Field != tc.field || wrong.Error() == "" {
			t.Errorf("%s: %v (%+v)", name, err, wrong)
		}
	}
	if n := w.stripe.Asked(); n != 0 {
		t.Errorf("Stripe was asked %d times", n)
	}
	// By the month alone, with no extra agents, is one product at one price.
	must(t, w.change(t, 2, func(p *entity.Plan) { onSale(p); p.SeatYear, p.AgentMonth, p.AgentYear = 0, 0, 0 }))
	if len(w.stripe.Products()) != 1 || len(w.stripe.Prices()) != 1 {
		t.Errorf("made %v and %v", w.stripe.Products(), w.stripe.Prices())
	}
	var wrong entity.WrongError
	if err := w.change(t, 2, func(p *entity.Plan) { p.State = entity.PlanDraft }); !errors.As(err, &wrong) || wrong.Field != "state" {
		t.Errorf("a draft again: %v", err)
	}
	must(t, w.change(t, entity.PlanFree, func(p *entity.Plan) { p.State, p.Name, p.AgentsIncluded, p.AgentsMost = 0, "Starter", 3, 3 }))
	if p := w.get(t, entity.PlanFree); p.State != entity.PlanOffSale || p.Name != "Starter" {
		t.Errorf("Free is %+v", p)
	}
	if err := w.SavePlan(ctx, entity.Plan{ID: 9}); err != entity.ErrNoPlan {
		t.Errorf("a plan that is not there: %v", err)
	}
	if err := w.change(t, 2, func(p *entity.Plan) { p.Revision-- }); err != entity.ErrChanged {
		t.Errorf("an older one: %v", err)
	}
}

func TestCreateAndDeletePlan(t *testing.T) {
	log := logged(t)
	w := planned(t)
	// What a request says of its state counts for nothing.
	must(t, w.CreatePlan(ctx, entity.Plan{Name: "Team", State: entity.PlanOnSale, SeatMonth: 3000, Position: 1}))
	if p := w.get(t, 3); p.State != entity.PlanDraft || p.Kind != entity.PlanSold || p.Position != 3 || w.stripe.Asked() != 0 {
		t.Errorf("a new plan: %+v", p)
	}
	var wrong entity.WrongError
	if err := w.CreatePlan(ctx, entity.Plan{Name: "TEAM"}); !errors.As(err, &wrong) {
		t.Errorf("the same name: %v", err)
	}
	if err := w.CreatePlan(ctx, entity.Plan{}); !errors.As(err, &wrong) {
		t.Errorf("no name: %v", err)
	}

	must(t, w.change(t, 3, onSale))
	w.customer(t, 1, "cus_1", model.StatusActive)
	w.customer(t, 2, "cus_2", model.StatusEnded)
	must(t, w.db.Model(&model.Subscription{}).Where("1 = 1").Update("plan_id", 3).Error)
	if n := w.get(t, 3).Organizations; n != 1 {
		t.Errorf("%d are on it, not the one that ended", n)
	}
	for id, want := range map[int16]error{3: entity.ErrInUse, entity.PlanFree: entity.StaysError{Plan: "Free"}, 9: entity.ErrNoPlan} {
		if err := w.remove(id); err != want {
			t.Errorf("deleting %d: %v", id, err)
		}
	}
	must(t, w.db.Where("1 = 1").Delete(&model.Subscription{}).Error)
	must(t, w.remove(3))
	for id, p := range w.stripe.Products() {
		if !p.Archived {
			t.Errorf("%s can still be bought: %+v", id, p)
		}
	}
	if err := w.remove(3); err != entity.ErrNoPlan {
		t.Errorf("deleted twice: %v", err)
	}
	// Its name is free again, and its id is never.
	must(t, w.CreatePlan(ctx, entity.Plan{Name: "Team"}))
	if p := w.get(t, 4); p.Name != "Team" {
		t.Errorf("the next is %+v", p)
	}
	// Stripe holds up no deletion: only this server sells the plan.
	must(t, w.change(t, 4, func(p *entity.Plan) { onSale(p); p.SeatMonth = 100 }))
	w.stripe.Fail(http.StatusBadGateway)
	must(t, w.remove(4))
	if !strings.Contains(log.String(), "still active in Stripe") {
		t.Error("nothing in the log of a deleted plan that is active in Stripe")
	}
	w.repo.fails = "ListProducts"
	must(t, w.remove(2))
	if strings.Count(log.String(), "still active in Stripe") != 2 {
		t.Error("nothing in the log of products that could not be read")
	}
	for _, action := range []string{"admin.plan.create", "admin.plan.save", "admin.plan.delete"} {
		if !strings.Contains(log.String(), action) {
			t.Errorf("no audit line of %s", action)
		}
	}
}

// Of two admins, one who saves and one who deletes what they read before, the
// second is told and nothing is lost.
func TestDeletingWhatWasSavedSince(t *testing.T) {
	w := planned(t)
	must(t, w.CreatePlan(ctx, entity.Plan{Name: "Team"}))
	read := w.get(t, 3).Revision
	must(t, w.change(t, 3, func(p *entity.Plan) { p.Name = "Crew" }))
	if err := w.DeletePlan(ctx, 3, read); err != entity.ErrChanged {
		t.Errorf("deleted over another's change: %v", err)
	}
	if p := w.get(t, 3); p.Name != "Crew" {
		t.Errorf("%+v", p)
	}
	must(t, w.DeletePlan(ctx, 3, w.get(t, 3).Revision))
}

// Somebody else saves, buys or adds in the moment before.
func TestPlanOvertaken(t *testing.T) {
	w := planned(t)
	w.stripe.BeforeAnswer(func() {
		must(t, w.db.Model(&model.Plan{}).Where("id = 2").Update("revision", 7).Error)
	})
	if err := w.change(t, 2, onSale); err != entity.ErrChanged {
		t.Errorf("saved since: %v", err)
	}
	w.stripe.BeforeAnswer(func() {
		must(t, w.db.Create(&model.Plan{ID: 5, Name: "Next", State: model.PlanDraft}).Error)
	})
	var wrong entity.WrongError
	if err := w.change(t, 2, func(p *entity.Plan) { onSale(p); p.Name = "Next" }); !errors.As(err, &wrong) {
		t.Errorf("the name taken since: %v", err)
	}
	w.repo.stale = true
	if err := w.remove(2); err != entity.ErrChanged {
		t.Errorf("saved since it was to be deleted: %v", err)
	}
	w.repo.stale = false
	w.repo.taken = true
	if err := w.CreatePlan(ctx, entity.Plan{Name: "Two at once"}); err != entity.ErrChanged {
		t.Errorf("added at once: %v", err)
	}
}

// A start writes the products' names anew, as an earlier release may have
// worded them another way. No price is made for that.
func TestRename(t *testing.T) {
	log := logged(t)
	w := planned(t)
	must(t, w.change(t, entity.PlanPro, onSale))
	old := func() {
		for id := range w.stripe.Products() {
			must(t, w.Service.SaveProduct(ctx, service.Product{ID: id, Name: "Old", Unit: "person"}))
		}
	}
	names := func() (out []string) {
		for _, p := range w.stripe.Products() {
			out = append(out, p.Name+"/"+p.Unit)
		}
		slices.Sort(out)
		return out
	}
	want, prices := []string{"Pro, additional agent connection/connection", "Pro/user"}, w.stripe.Prices()
	for _, state := range []entity.PlanState{entity.PlanOnSale, entity.PlanOffSale} {
		must(t, w.change(t, entity.PlanPro, func(p *entity.Plan) { p.State = state }))
		old()
		w.rename(ctx)
		if got := names(); !slices.Equal(got, want) {
			t.Errorf("%s: in Stripe it is %v", state, got)
		}
	}
	if got := w.stripe.Prices(); !slices.Equal(got, prices) {
		t.Errorf("prices %+v, were %+v", got, prices)
	}

	for fails, says := range map[string]string{"ListPlans": "other names in Stripe", "GetPlan": "another name in Stripe", "ListProducts": "another name in Stripe"} {
		log.Reset()
		old()
		w.repo.fails = fails
		w.rename(ctx)
		if got := names(); !slices.Equal(got, []string{"Old/person", "Old/person"}) || !strings.Contains(log.String(), says) {
			t.Errorf("without %s: %v, and the log %s", fails, got, log)
		}
	}
	w.repo.fails = ""
	// Nothing is read for a server that is going.
	gone, stop := context.WithCancel(ctx)
	stop()
	log.Reset()
	old()
	w.rename(gone)
	if got := names(); !slices.Equal(got, []string{"Old/person", "Old/person"}) || log.String() != "" {
		t.Errorf("going: %v, and the log %s", got, log)
	}

	// One that cannot be named keeps no other from it.
	must(t, w.change(t, entity.PlanPro, onSale))
	of := slices.Collect(maps.Keys(w.stripe.Products()))
	must(t, w.CreatePlan(ctx, entity.Plan{Name: "Team", SeatMonth: 3000, SeatYear: 30000, Position: 9}))
	must(t, w.change(t, 3, onSale))
	old()
	for _, id := range of {
		w.stripe.Break("/v1/products/"+id, http.StatusInternalServerError, false)
	}
	log.Reset()
	w.rename(ctx)
	if got := names(); !slices.Equal(got, []string{"Old/person", "Old/person", "Team/user"}) || !strings.Contains(log.String(), `"plan":2`) {
		t.Errorf("with one that fails: %v, and the log %s", got, log)
	}

	// A draft is not there, and a deleted one is left archived.
	w = planned(t)
	w.rename(ctx)
	if n := w.stripe.Asked(); n != 0 {
		t.Errorf("Stripe was asked %d times for a draft", n)
	}
}

// The start itself does it.
func TestStartRenames(t *testing.T) {
	w := planned(t)
	must(t, w.change(t, entity.PlanPro, onSale))
	for id := range w.stripe.Products() {
		must(t, w.Service.SaveProduct(ctx, service.Product{ID: id, Name: "Old", Unit: "person"}))
	}
	running, stop := context.WithCancel(ctx)
	defer func() { stop(); must(t, w.Stop(ctx)) }()
	must(t, w.Start(running))
	for i := 0; slices.ContainsFunc(slices.Collect(maps.Values(w.stripe.Products())), func(p stripetest.Product) bool { return p.Name == "Old" }); i++ {
		if i > 500 {
			t.Fatal("the names never followed")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// A server that starts while a plan is being saved writes the name that is still
// stored; the new one is there after the save all the same.
func TestSaveWhileAServerStarts(t *testing.T) {
	w := planned(t)
	must(t, w.change(t, 2, onSale))
	w.stripe.BeforeAnswer(func() { w.rename(ctx) })
	must(t, w.change(t, 2, func(p *entity.Plan) { p.Name = "Business" }))
	for id, p := range w.stripe.Products() {
		if !strings.HasPrefix(p.Name, "Business") {
			t.Errorf("%s is %q in Stripe", id, p.Name)
		}
	}
}

// Of two admins who save at once one is told that nothing was saved, and Stripe
// has what the other saved, also a deletion.
func TestSavePlanPutsBack(t *testing.T) {
	log := logged(t)
	w := planned(t)
	must(t, w.change(t, 2, onSale))
	names := func() (out []string) {
		for _, p := range w.stripe.Products() {
			out = append(out, strings.TrimSuffix(p.Name, ", additional agent connection"))
		}
		return slices.Compact(out)
	}
	rename := func(p *entity.Plan) { p.Name = "Business" }
	w.stripe.BeforeAnswer(func() { must(t, w.change(t, 2, func(p *entity.Plan) { p.Name = "Team" })) })
	if err := w.change(t, 2, rename); err != entity.ErrChanged {
		t.Errorf("the second: %v", err)
	}
	if got := names(); !slices.Equal(got, []string{"Team"}) || w.get(t, 2).Name != "Team" {
		t.Errorf("in Stripe it is %v", got)
	}

	w.repo.fails, w.repo.spares = "GetPlan", new(int)
	*w.repo.spares = 1
	w.stripe.BeforeAnswer(func() { w.db.Exec("UPDATE addon_stripe_plans SET revision = 20") })
	if err := w.change(t, 2, rename); err != entity.ErrChanged || !strings.Contains(log.String(), "another name in Stripe") {
		t.Errorf("not put back: %v, with the log %s", err, log)
	}
	w.repo.fails = ""

	w.stripe.BeforeAnswer(func() { must(t, w.remove(2)) })
	if err := w.change(t, 2, rename); err != entity.ErrChanged {
		t.Errorf("deleted since: %v", err)
	}
	for id, p := range w.stripe.Products() {
		if !p.Archived {
			t.Errorf("%s of a deleted plan can be bought: %+v", id, p)
		}
	}
}

// A save that Stripe did a part of is taken back there.
func TestSavePlanHalfDone(t *testing.T) {
	log := logged(t)
	w := planned(t)
	must(t, w.change(t, 2, onSale))
	w.stripe.Break("/v1/prices", http.StatusInternalServerError, false)
	if err := w.change(t, 2, func(p *entity.Plan) { p.Name, p.SeatMonth = "Business", 2500 }); !errors.Is(err, entity.ErrNotSaved) {
		t.Fatal(err)
	}
	for id, p := range w.stripe.Products() {
		if !strings.HasPrefix(p.Name, "Pro") {
			t.Errorf("%s is %q in Stripe", id, p.Name)
		}
	}
	// Stripe is away for the taking back too: saving again puts it right.
	w.stripe.BeforeAnswer(func() { w.stripe.Fail(http.StatusInternalServerError) })
	if err := w.change(t, 2, func(p *entity.Plan) { p.Name = "Business" }); !errors.Is(err, entity.ErrNotSaved) || !strings.Contains(log.String(), "another name in Stripe") {
		t.Errorf("%v, with the log %s", err, log)
	}
	w.stripe.Fail(0)
	log.Reset()
	// One that others save again and again is given up, and the log says so.
	w.repo.moves = true
	w.stripe.Break("/v1/prices", http.StatusInternalServerError, false)
	if err := w.change(t, 2, func(p *entity.Plan) { p.SeatMonth = 2500 }); !errors.Is(err, entity.ErrNotSaved) || !strings.Contains(log.String(), "another name in Stripe") {
		t.Errorf("%v, with the log %s", err, log)
	}
}

// What somebody changed in Stripe is put right by a save, and of two prices for
// the same the one offered last comes first.
func TestSavePlanRepairsAPrice(t *testing.T) {
	w := planned(t)
	must(t, w.change(t, 2, onSale))
	first := w.stripe.Prices()[2] // a person by the month
	w.stripe.Edit(first.ID, func(p *stripetest.Price) { p.Amount = 1 })
	w.Now = func() time.Time { return now.Add(time.Minute) }
	must(t, w.change(t, 2, func(*entity.Plan) {}))
	made := w.stripe.Prices()
	last := made[len(made)-1]
	rows, err := w.repo.ListPricesOfPlan(ctx, w.Service.Account(), 2)
	if err != nil || len(made) != 5 || last.Amount != 2000 || len(rows) != 5 || rows[len(rows)-1].ID != first.ID {
		t.Errorf("%+v, stored %+v, %v", made, rows, err)
	}
}

// A draft stays out of Stripe, also after it could not be put on sale.
func TestDraftAfterARefusal(t *testing.T) {
	w := planned(t)
	w.stripe.Fail(http.StatusForbidden)
	if err := w.change(t, 2, onSale); err != entity.ErrRefused {
		t.Fatal(err)
	}
	asked := w.stripe.Asked()
	must(t, w.change(t, 2, func(p *entity.Plan) { p.Description = "Later." }))
	if w.stripe.Asked() != asked {
		t.Error("Stripe was asked for a draft")
	}
}

// Another account in Stripe, as after a change from a sandbox to a live key,
// has no plan yet: the page and the log say so, and a save makes it there.
func TestPlanOfAnotherAccount(t *testing.T) {
	log := logged(t)
	w := planned(t)
	w.organizations(t, 1) // or there is no Free plan any more
	must(t, w.change(t, 2, onSale))
	must(t, w.warnOfMissing(ctx))
	if w.get(t, 2).Missing || strings.Contains(log.String(), "not in this Stripe account") {
		t.Errorf("missing where it was made: %s", log)
	}
	must(t, w.db.Exec("UPDATE addon_stripe_prices SET stripe_account = 'acct_old sandbox'").Error, w.db.Exec("UPDATE addon_stripe_products SET stripe_account = 'acct_old sandbox'").Error)
	must(t, w.warnOfMissing(ctx))
	if !w.get(t, 2).Missing || w.get(t, 1).Missing || !strings.Contains(log.String(), "not in this Stripe account") {
		t.Errorf("not missing in another account: %s", log)
	}
	must(t, w.change(t, 2, func(*entity.Plan) {}))
	if w.get(t, 2).Missing || len(w.stripe.Products()) != 4 {
		t.Errorf("still missing after a save, with %v", w.stripe.Products())
	}
}

// The list says the first date on which Free ends.
func TestPlansSayWhenFreeEnds(t *testing.T) {
	w := planned(t)
	forAll, have := false, int64(1)
	ends := func() entity.FreeEnding {
		plans, err := w.Plans(ctx)
		must(t, err)
		forAll = plans.FreeEndsForAll
		if n := plans.Plans[0].Organizations; plans.Plans[0].ID != entity.PlanFree || n != have {
			t.Errorf("the list says that %d have Free, not %d", n, have)
		}
		return plans.FreeEnds
	}
	free := func(id int64, at *time.Time) model.Subscription {
		return model.Subscription{OrganizationID: id, Status: model.StatusFree, PlanID: entity.PlanFree, FreeEndsAt: at, FreeTold: model.ToldFirst}
	}
	must(t, w.db.Create(&[]model.Subscription{free(1, nil)}).Error)
	if got := ends(); got != (entity.FreeEnding{}) {
		t.Errorf("no date is set, and it says %+v", got)
	}
	first, later := now.AddDate(0, 0, 10), now.AddDate(0, 0, 20)
	have = 4
	must(t, w.db.Create(&[]model.Subscription{free(2, &later), free(3, &first), free(4, &first)}).Error)
	if got := ends(); !got.EndsAt.Equal(first) || got.Organizations != 2 || forAll {
		t.Errorf("it says %+v, for all: %v", got, forAll)
	}
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET free_ends_at = ?", first).Error)
	if got := ends(); got.Organizations != 4 || !forAll {
		t.Errorf("it says %+v, for all: %v", got, forAll)
	}
	// One more gets Free while the page is read: the date is not of all.
	w.Repository = &broken{Repository: w.Repository, between: func() { must(t, w.db.Create(&[]model.Subscription{free(5, nil)}).Error) }}
	have = 5
	if got := ends(); got.Organizations != 4 || forAll {
		t.Errorf("with one more meanwhile it says %+v, for all: %v", got, forAll)
	}
}

func TestPlansWithoutTheDatabase(t *testing.T) {
	list := func(w *world) error { _, err := w.Plans(ctx); return err }
	create := func(w *world) error { return w.CreatePlan(ctx, entity.Plan{Name: "Team"}) }
	remove := func(w *world) error { return w.remove(2) }
	save := func(w *world) error {
		return w.SavePlan(ctx, entity.Plan{ID: 2, Name: "Pro", State: entity.PlanOnSale, SeatMonth: 1})
	}
	for _, tc := range []struct {
		fails  string
		spares int
		do     func(w *world) error
	}{
		{"ListPricesOfPlan", 0, func(w *world) error {
			must(t, w.db.Exec("UPDATE addon_stripe_plans SET state = 2 WHERE id = 2").Error)
			return w.warnOfMissing(ctx)
		}},
		{"HoldPlan", 0, create}, {"HoldPlan", 0, save}, {"HoldPlan", 0, remove},
		{"ListPlans", 0, list}, {"ListPlanCounts", 0, list}, {"CountOrganizationsWithoutRow", 0, list}, {"CountOfUnknownPrice", 0, list}, {"ListFreeEndings", 0, list}, {"ListFreeDeletions", 0, list},
		{"ListPlans", 0, create}, {"LastPlanID", 0, create}, {"CreatePlan Team", 0, create},
		{"GetPlan", 0, save}, {"ListPlans", 0, save}, {"ListPlans", 1, save}, {"CreateProducts", 0, save}, {"ListProducts", 0, save},
		{"SavePrice", 0, save},
		{"GetPlan", 0, remove}, {"CountOfPlan", 0, remove},
	} {
		w := planned(t)
		w.repo.fails, w.repo.spares = tc.fails, &tc.spares
		if err := tc.do(w); !errors.Is(err, down) {
			t.Errorf("%s after %d: %v", tc.fails, tc.spares, err)
		}
	}
}
