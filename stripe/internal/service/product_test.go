// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package service

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/agentrq/agentrq-pro/stripe/internal/stripetest"
)

func selling(t *testing.T) (*stripetest.Stripe, Service) {
	t.Helper()
	pretend := stripetest.New(t)
	s, err := New(Params{Account: stripetest.Account, Key: stripetest.Key, URL: pretend.URL})
	if err != nil {
		t.Fatal(err)
	}
	return pretend, s
}

func TestProduct(t *testing.T) {
	ctx := context.Background()
	pretend, s := selling(t)
	p := Product{ID: "agentrq_1", Name: "Pro", Unit: "person"}
	if err := s.SaveProduct(ctx, p); err != nil {
		t.Fatal(err)
	}
	if got := pretend.Products()["agentrq_1"]; got != (stripetest.Product{Name: "Pro", Unit: "person", TaxCode: taxCode}) {
		t.Errorf("made %+v", got)
	}
	if err := s.ArchiveProduct(ctx, p.ID); err != nil || !pretend.Products()[p.ID].Archived {
		t.Errorf("archived: %v", err)
	}
	p.Name, p.Description = "Team", "For work."
	if err := s.SaveProduct(ctx, p); err != nil {
		t.Fatal(err)
	}
	if got := pretend.Products()["agentrq_1"]; got != (stripetest.Product{Name: "Team", Description: "For work.", Unit: "person", TaxCode: taxCode}) {
		t.Errorf("saved again %+v", got)
	}
	if err := s.ArchiveProduct(ctx, "agentrq_none"); err != nil {
		t.Errorf("one that is not there: %v", err)
	}
	// A new name leaves the rest as it is, also that nobody can buy it.
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(s.ArchiveProduct(ctx, p.ID))
	must(s.RenameProduct(ctx, p.ID, "Team, more", "connection"))
	if got := pretend.Products()[p.ID]; got != (stripetest.Product{Name: "Team, more", Description: "For work.", Unit: "connection", TaxCode: taxCode, Archived: true}) {
		t.Errorf("renamed %+v", got)
	}
	if err := s.RenameProduct(ctx, "agentrq_none", "Pro", "user"); err != nil || len(pretend.Products()) != 1 {
		t.Errorf("one that is not there: %v, %v", err, pretend.Products())
	}
	// Another server makes it between the two questions.
	pretend.BeforeAnswer(func() {
		o, err := New(Params{Account: stripetest.Account, Key: stripetest.Key, URL: pretend.URL})
		if err == nil {
			err = o.SaveProduct(ctx, Product{ID: "agentrq_2", Name: "Pro"})
		}
		if err != nil {
			t.Error(err)
		}
	})
	if err := s.SaveProduct(ctx, Product{ID: "agentrq_2", Name: "Pro", Description: "New."}); err != nil || pretend.Products()["agentrq_2"].Description != "New." {
		t.Errorf("made at once: %v, %+v", err, pretend.Products()["agentrq_2"])
	}
	pretend.Fail(http.StatusForbidden)
	for _, err := range []error{s.SaveProduct(ctx, p), s.RenameProduct(ctx, p.ID, "Pro", "user"), s.ArchiveProduct(ctx, p.ID)} {
		if !errors.Is(err, ErrRefused) {
			t.Errorf("without the right: %v", err)
		}
	}
}

func TestPrice(t *testing.T) {
	ctx := context.Background()
	pretend, s := selling(t)
	if err := s.SaveProduct(ctx, Product{ID: "agentrq_1", Name: "Pro"}); err != nil {
		t.Fatal(err)
	}
	month, err := s.Price(ctx, Price{ProductID: "agentrq_1", Amount: 2000})
	year, errYear := s.Price(ctx, Price{ProductID: "agentrq_1", Yearly: true, Amount: 20000})
	again, errAgain := s.Price(ctx, Price{ProductID: "agentrq_1", Amount: 2000})
	if err = errors.Join(err, errYear, errAgain); err != nil || month == "" || month == year || again != month || len(pretend.Prices()) != 2 {
		t.Errorf("%q, %q and again %q: %v", month, year, again, err)
	}
	want := stripetest.Price{ID: year, Key: "agentrq_1_year_20000", Product: "agentrq_1", Interval: "year", Currency: "usd", Tax: "exclusive", Amount: 20000}
	if got := pretend.Prices()[1]; got != want {
		t.Errorf("made %+v", got)
	}
	// With extra agents at a price it is another one, and one for each.
	dear := Price{ProductID: "agentrq_1", Amount: 2000, AgentAmount: 200}
	first, err := s.Price(ctx, Price{ProductID: "agentrq_1", Amount: 2000, AgentAmount: 100})
	second, errSecond := s.Price(ctx, dear)
	again, errAgain = s.Price(ctx, Price{ProductID: "agentrq_1", Amount: 2000, AgentAmount: 100})
	if err := errors.Join(err, errSecond, errAgain); err != nil || first == month || first == second || again != first || pretend.Prices()[2].Key != "agentrq_1_month_2000_100" {
		t.Errorf("%q, %q and again %q: %v", first, second, again, err)
	}
	// Somebody gave the key of one to the other in Stripe, which costs the same.
	pretend.Edit(second, func(p *stripetest.Price) { p.Key = "" })
	pretend.Edit(first, func(p *stripetest.Price) { p.Key = "agentrq_1_month_2000_200" })
	if id, err := s.Price(ctx, dear); err != nil || id != "price_5" || pretend.Prices()[4].AgentAmount != "200" {
		t.Errorf("the key is another's: %q, %v", id, err)
	}
	// It was made, but the answer was lost: it is found.
	pretend.Break("/v1/prices", http.StatusInternalServerError, true)
	if id, err := s.Price(ctx, Price{ProductID: "agentrq_1", Amount: 2500}); err != nil || id != "price_6" {
		t.Errorf("a lost answer: %q, %v", id, err)
	}
	pretend.Break("/v1/prices", http.StatusInternalServerError, false)
	if id, err := s.Price(ctx, Price{ProductID: "agentrq_1", Amount: 3000}); !errors.Is(err, ErrNoAnswer) || id != "" {
		t.Errorf("no answer: %q, %v", id, err)
	}
	// Stripe says nothing of that failure when it is asked again.
	if id, err := s.Price(ctx, Price{ProductID: "agentrq_1", Amount: 3000}); err != nil || id != "price_7" {
		t.Errorf("after no answer: %q, %v", id, err)
	}
	pretend.Fail(http.StatusUnauthorized)
	if id, err := s.Price(ctx, Price{ProductID: "agentrq_1", Amount: 2000}); !errors.Is(err, ErrRefused) || id != "" {
		t.Errorf("refused: %q, %v", id, err)
	}
}

// Whatever somebody did to a price in Stripe, what is sold is what the plan
// says.
func TestPriceChangedInStripe(t *testing.T) {
	ctx := context.Background()
	pro := Price{ProductID: "agentrq_1", Amount: 2000}
	for name, tc := range map[string]struct {
		change func(*stripetest.Price)
		// same is whether the price goes on, and else another is made.
		same bool
	}{
		"nothing":                      {func(*stripetest.Price) {}, true},
		"archived":                     {func(p *stripetest.Price) { p.Archived = true }, true},
		"another amount":               {func(p *stripetest.Price) { p.Amount = 3000 }, false},
		"another currency":             {func(p *stripetest.Price) { p.Currency = "eur" }, false},
		"another period":               {func(p *stripetest.Price) { p.Interval = "year" }, false},
		"another product":              {func(p *stripetest.Price) { p.Product = "agentrq_2" }, false},
		"with the tax":                 {func(p *stripetest.Price) { p.Tax = "inclusive" }, false},
		"archived, and another amount": {func(p *stripetest.Price) { p.Archived, p.Amount = true, 1 }, false},
	} {
		pretend, s := selling(t)
		if err := s.SaveProduct(ctx, Product{ID: "agentrq_1", Name: "Pro"}); err != nil {
			t.Fatal(err)
		}
		first, err := s.Price(ctx, pro)
		if err != nil {
			t.Fatal(err)
		}
		pretend.Edit(first, tc.change)
		id, err := s.Price(ctx, pro)
		if err != nil || (id == first) != tc.same {
			t.Errorf("%s: %q after %q, %v", name, id, first, err)
		}
		for _, p := range pretend.Prices() {
			if want := (stripetest.Price{ID: id, Key: "agentrq_1_month_2000", Product: "agentrq_1", Interval: "month", Currency: "usd", Tax: "exclusive", Amount: 2000}); p.ID == id && p != want {
				t.Errorf("%s: sold at %+v", name, p)
			}
		}
		if again, err := s.Price(ctx, pro); err != nil || again != id {
			t.Errorf("%s: asked again it is %q, %v", name, again, err)
		}
	}
}
