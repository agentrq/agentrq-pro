// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
)

func (w *world) organizations(t *testing.T, ids ...int64) {
	t.Helper()
	for _, id := range ids {
		must(t, w.db.Exec("INSERT INTO addon_authn_organizations (id, created_at, updated_at, name, plan) VALUES (?, ?, ?, 'Personal', 1)", id, now, now).Error)
	}
}

// rows are the organizations with a row, by their status and plan.
func (w *world) rows(t *testing.T) map[int64][2]int16 {
	t.Helper()
	var rows []model.Subscription
	must(t, w.db.Find(&rows).Error)
	out := map[int64][2]int16{}
	for _, r := range rows {
		out[r.OrganizationID] = [2]int16{int16(r.Status), r.PlanID}
	}
	return out
}

var isFree, hasNone = [2]int16{int16(model.StatusFree), 1}, [2]int16{int16(model.StatusNone), 0}

// An admin decides on those that were there, more than one page of them, once:
// of several answers at the same time the first stands. Whoever came since has
// no plan already.
func TestDecide(t *testing.T) {
	w := start(t)
	for id := int64(1); id <= page+3; id++ {
		w.organizations(t, id)
	}
	w.organizations(t, 9001)
	for range 2 {
		must(t, OrganizationMade(ctx, w.repo, 9001, now))
	}
	if n, _, err := w.Undecided(ctx); err != nil || n != page+3 {
		t.Errorf("undecided: %d, %v", n, err)
	}

	// An answer that stops in the middle leaves everybody undecided.
	for _, fails := range []string{"SaveDecided", "Create", "ListOrganizationsWithoutRow"} {
		w.repo.fails, w.repo.creates = fails, 0
		if n, err := w.Decide(ctx, entity.Decision{Free: true}); !errors.Is(err, down) || n != 0 || len(w.rows(t)) != 1 {
			t.Errorf("%s: %d, %v, with %d rows", fails, n, err, len(w.rows(t)))
		}
	}
	w.repo.fails = "ListPlans"
	if n, err := w.Decide(ctx, entity.Decision{}); !errors.Is(err, down) || n != 0 {
		t.Errorf("without the plans: %d, %v", n, err)
	}
	w.repo.fails = ""

	var (
		wg   sync.WaitGroup
		made atomic.Int64
	)
	for range 4 {
		wg.Go(func() {
			n, err := w.Decide(ctx, entity.Decision{Free: true})
			if made.Add(int64(n)); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if rows := w.rows(t); made.Load() != page+3 || rows[1] != isFree || rows[page+3] != isFree || rows[9001] != hasNone {
		t.Errorf("decided on %d: %v", made.Load(), rows)
	}
	w.organizations(t, 9002)
	lines := logged(t)
	if n, err := w.Decide(ctx, entity.Decision{}); err != nil || n != 1 || w.rows(t)[9002] != hasNone || w.rows(t)[1] != isFree {
		t.Errorf("no plan for %d, %v", n, err)
	}
	if n, _, err := w.Undecided(ctx); err != nil || n != 0 {
		t.Errorf("then undecided: %d, %v", n, err)
	}
	// With nobody left to decide on nothing was done, and nothing is said.
	if n, err := w.Decide(ctx, entity.Decision{Free: true}); err != nil || n != 0 {
		t.Errorf("nobody: %d, %v", n, err)
	}
	if said := lines.String(); strings.Count(said, string(AuditDecide)) != 1 || !strings.Contains(said, `"free":false,"organizations":1`) {
		t.Errorf("logged %s", said)
	}
}

// With an organization its row goes, unless Stripe knows it: what it bought, or
// is about to buy, is cancelled first.
func TestAccountDeleted(t *testing.T) {
	w := start(t)
	w.organizations(t, 1)
	must(t, w.db.Create(&[]model.Subscription{{OrganizationID: 1, Status: model.StatusFree}, {OrganizationID: 2, Status: model.StatusFree}}).Error)
	w.customer(t, 3, "cus_3", model.StatusActive)
	w.customer(t, 4, "cus_4", model.StatusEnded)
	for _, fails := range []string{"ForgetPerson", "ListWithoutOrganization"} {
		w.repo.fails = fails
		if err := AccountDeleted(ctx, w.repo, 7); !errors.Is(err, down) {
			t.Errorf("without %s: %v", fails, err)
		}
	}
	w.repo.fails = ""
	for range 2 {
		must(t, AccountDeleted(ctx, w.repo, 7))
	}
	rows := w.rows(t)
	if len(rows) != 3 || rows[2] != [2]int16{} || rows[3] == [2]int16{} || rows[4] == [2]int16{} {
		t.Errorf("left: %v", rows)
	}
}
