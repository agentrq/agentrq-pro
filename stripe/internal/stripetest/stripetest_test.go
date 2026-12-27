// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package stripetest

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestStripe(t *testing.T) {
	s := New(t)
	get := func(path, key string) (int, string) {
		t.Helper()
		rq, _ := http.NewRequest(http.MethodGet, s.URL+path, nil)
		rq.Header.Set("Authorization", "Bearer "+key)
		res, err := http.DefaultClient.Do(rq)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		body, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(body)
	}
	const path = "/v1/subscriptions?status=all&customer=cus_1"
	if status, body := get(path, Key); status != http.StatusBadRequest || !strings.Contains(body, "resource_missing") {
		t.Errorf("nobody: %d %s", status, body)
	}
	s.Hold("cus_1", Subscription{ID: "sub_1", Status: "canceled", Trial: true, Ended: 5, Seats: 2})
	late := false
	s.BeforeAnswer(func() { late = true; s.Hold("cus_1") })
	if status, body := get(path, Key); status != http.StatusOK || !late || !strings.Contains(body, `"ended_at":5`) || !strings.Contains(body, `"trial_start":1`) {
		t.Errorf("late: %d %s", status, body)
	}
	if status, body := get(path, Key); status != http.StatusOK || !strings.Contains(body, `"data":[]`) {
		t.Errorf("nothing held: %d %s", status, body)
	}
	s.Hold("cus_1", Subscription{ID: "sub_1", Foreign: true})
	if _, body := get(path, Key); !strings.Contains(body, "price_foreign") || strings.Contains(body, SeatPrice) {
		t.Errorf("another's: %s", body)
	}
	s.Hold("cus_1", Subscription{ID: "sub_3"}, Subscription{ID: "sub_2"}, Subscription{ID: "sub_1"})
	if _, body := get(path+"&limit=1&starting_after=sub_3", Key); !strings.Contains(body, "sub_2") || strings.Contains(body, "sub_1") || strings.Contains(body, "sub_3") || !strings.Contains(body, `"has_more":true`) {
		t.Errorf("a page: %s", body)
	}
	for _, wrong := range []struct{ path, key string }{{path, "sk_test_other"}, {"/v1/customers?status=all&customer=cus_1", Key}, {"/v1/subscriptions?customer=cus_1", Key}} {
		if status, _ := get(wrong.path, wrong.key); status != http.StatusBadRequest {
			t.Errorf("%v: %d", wrong, status)
		}
	}
	s.Fail(http.StatusBadGateway)
	if status, _ := get(path, Key); status != http.StatusBadGateway || s.Asked() != 9 {
		t.Errorf("failing: %d, asked %d times", status, s.Asked())
	}
	if body, signature := Changed("cus_1"); !strings.Contains(string(body), "cus_1") || signature == "" {
		t.Errorf("%s signed %q", body, signature)
	}
}

func TestProductsAndPrices(t *testing.T) {
	s := New(t)
	send := func(method, path, form string) (int, string) {
		t.Helper()
		rq, _ := http.NewRequest(method, s.URL+path, strings.NewReader(form))
		rq.Header.Set("Authorization", "Bearer "+Key)
		rq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		res, err := http.DefaultClient.Do(rq)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		body, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(body)
	}
	s.Break("/v1/products", 500, true)
	s.Break("/v1/prices", 503, false)
	for _, tc := range []struct {
		path, form string
		status     int
		says       string
	}{
		{"/v1/products/p1", "name=Pro", 404, "resource_missing"},
		{"/v1/products", "id=p1&name=Pro&description=", 400, "parameter_invalid_empty"},
		{"/v1/products", "id=p1&name=Pro", 200, "p1"},
		{"/v1/products", "id=p1&name=Pro", 400, "resource_already_exists"},
		{"/v1/products/p1", "name=Team&active=false", 200, "p1"},
		{"/v1/prices", "product=p1&lookup_key=k&unit_amount=5", 503, "pretend_failure"},
		{"/v1/prices", "product=p1&lookup_key=k&unit_amount=5", 200, "price_1"},
		{"/v1/prices", "product=p1&lookup_key=k&unit_amount=5", 400, "pretend_refusal"},
		{"/v1/prices", "product=p2&lookup_key=l&unit_amount=5", 400, "pretend_refusal"},
		{"/v1/prices", "product=p1&lookup_key=k&unit_amount=5&transfer_lookup_key=true", 200, "price_2"},
		{"/v1/prices/price_1", "active=false", 200, "price_1"},
		{"/v1/prices/price_9", "active=false", 404, "resource_missing"},
		{"/v1/customers", "", 400, "not_pretended"},
	} {
		if tc.form == "name=Pro" {
			// The first is done, with its answer lost: here nothing was there to change.
			if status, _ := send("POST", tc.path, tc.form); status != 500 {
				t.Errorf("a lost answer: %d", status)
			}
		}
		if status, body := send("POST", tc.path, tc.form); status != tc.status || !strings.Contains(body, tc.says) {
			t.Errorf("%s %s: %d %s", tc.path, tc.form, status, body)
		}
	}
	for range 2 {
		rq, _ := http.NewRequest("POST", s.URL+"/v1/products", strings.NewReader("id=p9&name=Once"))
		rq.Header.Set("Authorization", "Bearer "+Key)
		rq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rq.Header.Set("Idempotency-Key", "k9")
		res, err := http.DefaultClient.Do(rq)
		if err != nil {
			t.Fatal(err)
		}
		if _ = res.Body.Close(); res.StatusCode != 200 {
			t.Errorf("a repeated request: %d", res.StatusCode)
		}
	}
	if p := s.Products()["p1"]; p.Name != "Team" || !p.Archived || len(s.Prices()) != 2 || !s.Prices()[0].Archived || s.Prices()[1].Amount != 5 {
		t.Errorf("made %v and %v", s.Products(), s.Prices())
	}
	s.Edit("price_2", func(p *Price) { p.Amount = 6 })
	for key, want := range map[string]string{"k": `"unit_amount":6`, "l": `"data":[]`} {
		if _, body := send("GET", "/v1/prices?lookup_keys[0]="+key, ""); !strings.Contains(body, want) {
			t.Errorf("by the key %s: %s", key, body)
		}
	}
}
