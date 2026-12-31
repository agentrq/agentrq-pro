// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package stripetest

import (
	"io"
	"net/http"
	"net/url"
	"slices"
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
	s.Hold("cus_1", Subscription{ID: "sub_1", Status: "canceled", Trial: true, Began: 4, Ended: 5, Seats: 2})
	late := false
	s.BeforeAnswer(func() { late = true; s.Hold("cus_1") })
	if status, body := get(path, Key); status != http.StatusOK || !late || !strings.Contains(body, `"ended_at":5`) || !strings.Contains(body, `"start_date":4`) || !strings.Contains(body, `"trial_start":1`) {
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
	s.Hold("cus_1", Subscription{ID: "sub_1", Status: "active", Country: "GB", Card: "FR", Trial: true, TrialEnd: 6, Lives: "ES", Managed: true, Pays: "gbp", Paid: []Invoice{{Total: 5}, {Total: 7, Credit: 3, At: 11, PaidAt: 12, Country: "IT"}, {Total: 9, Void: true, Change: true}}})
	s.Hold("cus_2", Subscription{ID: "sub_2", Status: "active", Card: "PT", ByCustomer: true})
	s.BreakRead("/v1/invoices", http.StatusServiceUnavailable)
	for _, tc := range []struct {
		path   string
		status int
		says   []string
	}{
		{"/v1/invoices?subscription=sub_1", 503, []string{"pretend_failure"}},
		{"/v1/invoices?subscription=sub_1", 200, []string{`"total":5`, `"total":7`, `"amount_due":4`, `"created":11`, `"country":"GB"`, `"country":"IT"`, `"paid_at":12`, `"status":"open"`, `"status":"paid"`, `"status":"void"`, `"billing_reason":"subscription_cycle"`, `"billing_reason":"subscription_update"`}},
		{"/v1/invoices?subscription=sub_9", 404, []string{"resource_missing"}},
		{"/v1/invoices?customer=cus_1&status=open", 200, []string{`"id":"in_of_sub_1"`, `"status":"open"`}},
		{"/v1/invoices?customer=cus_2&status=open", 200, []string{`"data":[]`}},
		{"/v1/subscriptions/sub_1", 200, []string{`"country":"GB"`, `"country":"FR"`, `"country":"ES"`, `"trial_end":6`, `"managed_payments":{"enabled":true}`, `"presentment_details":{"presentment_currency":"gbp"}`}},
		{"/v1/subscriptions/sub_2", 200, []string{`"invoice_settings":{"default_payment_method":{`, `"country":"PT"`, `"default_payment_method":null`, `"managed_payments":{"enabled":false}`}},
		{"/v1/subscriptions/sub_9", 404, []string{"resource_missing"}},
	} {
		status, body := get(tc.path, Key)
		if status != tc.status {
			t.Errorf("%s: %d %s", tc.path, status, body)
		}
		for _, part := range tc.says {
			if !strings.Contains(body, part) {
				t.Errorf("%s does not say %q: %s", tc.path, part, body)
			}
		}
	}
	s.Fail(http.StatusBadGateway)
	if status, _ := get(path, Key); status != http.StatusBadGateway || s.Asked() != 17 {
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
		{"/v1/refunds", "", 400, "not_pretended"},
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

func TestCheckouts(t *testing.T) {
	s := New(t)
	s.Hold("cus_2") // with nothing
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
	const session = "customer=cus_new_1&mode=subscription&payment_method_collection=always&line_items[0][price]=price_1&line_items[0][quantity]=2"
	for i, tc := range []struct {
		method, path, form string
		status             int
		says               string
	}{
		{"POST", "/v1/checkout/sessions", session, 400, "resource_missing"},
		{"POST", "/v1/customers", "email=ada", 200, "cus_new_1"},
		{"POST", "/v1/customers/cus_new_1", "email=bob", 200, "cus_new_1"},
		{"POST", "/v1/customers/cus_new_2", "email=bob", 400, "resource_missing"},
		{"POST", "/v1/checkout/sessions", session, 200, "cs_1"},
		{"POST", "/v1/checkout/sessions", session + "&subscription_data[trial_period_days]=7", 200, "cs_2"},
		{"POST", "/v1/checkout/sessions", session + "&subscription_data[trial_period_days]=0", 400, "parameter_invalid_integer"},
		{"POST", "/v1/checkout/sessions", session, 200, "cs_3"},
		{"GET", "/v1/checkout/sessions?status=open&customer=cus_new_1", "", 200, `"has_more":true`},
		{"GET", "/v1/checkout/sessions?status=open&customer=cus_new_1&starting_after=cs_2", "", 200, `"data":[{"created":1,"id":"cs_1"`},
		{"GET", "/v1/checkout/sessions?subscription=sub_of_cs_1&limit=1", "", 200, `"data":[{"created":1,"discounts":null,"id":"cs_1"`},
		{"GET", "/v1/checkout/sessions?subscription=sub_of_cs_1", "", 200, `"payment_status":"paid","status":"open"`},
		{"GET", "/v1/checkout/sessions?subscription=sub_9", "", 200, `"data":[]`},
		{"GET", "/v1/checkout/sessions?status=open&customer=cus_2", "", 200, `"data":[]`},
		{"GET", "/v1/checkout/sessions?status=open&customer=cus_9", "", 400, "resource_missing"},
		{"POST", "/v1/checkout/sessions/cs_3/expire", "", 200, "cs_3"},
		{"POST", "/v1/checkout/sessions/cs_3/expire", "", 400, "not_open"},
		{"POST", "/v1/billing_portal/configurations", "metadata[agentrq_portal]=1", 200, "bpc_1"},
		{"POST", "/v1/billing_portal/sessions", "customer=cus_1", 200, "https://billing.example/2"},
		{"GET", "/v1/billing_portal/configurations?active=true", "", 200, `"agentrq_portal":"1"`},
		{"DELETE", "/v1/subscriptions/sub_1", "", 404, "resource_missing"},
		{"POST", "/v1/invoices/in_of_sub_1/void", "", 400, "invoice_not_open"},
	} {
		if status, body := send(tc.method, tc.path, tc.form); status != tc.status || !strings.Contains(body, tc.says) {
			t.Errorf("%d %s: %d %s", i, tc.path, status, body)
		}
	}
	if !s.Pay("cs_1") || !s.Pay("cs_2") || s.Pay("cs_3") || s.Pay("cs_9") {
		t.Errorf("paid: %+v", s.Checkouts())
	}
	for _, says := range []string{"unpaid", "paid"} {
		s.PaymentIs(says)
		if _, body := send("GET", "/v1/checkout/sessions?subscription=sub_of_cs_2", ""); !strings.Contains(body, `"payment_status":"`+says+`","status":"complete"`) {
			t.Errorf("not %s: %s", says, body)
		}
	}
	held := s.Held("cus_new_1")
	if len(held) != 2 || held[0].Status != "trialing" || !held[0].Trial || held[1].Status != "active" || held[1].Seats != 2 || held[1].Price != "price_1" {
		t.Fatalf("%+v", held)
	}
	s.Stubborn(true)
	if status, _ := send("DELETE", "/v1/subscriptions/sub_of_cs_1", ""); status != 200 || s.Held("cus_new_1")[1].Status != "active" {
		t.Errorf("a stubborn one: %d", status)
	}
	s.Stubborn(false)
	if status, _ := send("DELETE", "/v1/subscriptions/sub_of_cs_1", ""); status != 200 || s.Held("cus_new_1")[1].Status != "canceled" {
		t.Errorf("cancelled: %d", status)
	}
	if made := s.Checkouts(); len(made) != 3 || made[2].Status != "expired" {
		t.Errorf("%+v", made)
	}
	s.Hold("cus_1", Subscription{ID: "sub_1", Price: "price_1", Agents: 4})
	if _, body := send("GET", "/v1/subscriptions?status=all&customer=cus_1", ""); !strings.Contains(body, `"price_1"`) || !strings.Contains(body, `"quantity":4`) {
		t.Errorf("with agents: %s", body)
	}
	if len(s.Customers()) != 1 || len(s.Portals()) != 2 {
		t.Errorf("%v, %v", s.Customers(), s.Portals())
	}
}

func TestCode(t *testing.T) {
	s := New(t)
	s.checkouts = []Checkout{{ID: "cs", Customer: "cus", Status: "open", PromotionCodes: "true", Price: SeatPrice, Seats: 1}}
	if s.ApplyCode("cs", "wrong") || !s.ApplyCode("cs", "SAVE") || !s.Pay("cs") || s.ApplyCode("cs", "SAVE") {
		t.Fatal("code acceptance")
	}
	if len(discounts(s.Held("cus")[0].Discount)) != 1 {
		t.Fatal("discount missing")
	}
	_, body := s.preview(url.Values{"subscription": {"sub_of_cs"}})
	if !strings.Contains(string(body), `"amount_due":0`) {
		t.Fatal(string(body))
	}
}

func TestChanges(t *testing.T) {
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
	const (
		atOnce  = "&proration_behavior=always_invoice&payment_behavior=pending_if_incomplete&proration_date=1"
		preview = "subscription=sub_1&subscription_details[proration_behavior]=always_invoice&"
		phases  = "end_behavior=release&phases[0][end_date]=9&phases[1][start_date]=9&phases[0][items][0][quantity]=3&phases[1][items][0][price]=price_1&phases[1][items][0][quantity]=1&phases[0][items][0][price]="
	)
	send("POST", "/v1/products", "id=p1&name=Pro")
	send("POST", "/v1/prices", "product=p1&lookup_key=k&unit_amount=500")
	s.Hold("cus_1", Subscription{ID: "sub_1", Status: "active", Seats: 1, Price: SeatPrice, PaidUntil: 9, ByHand: 12})
	s.Tax(1)
	for i, tc := range []struct {
		method, path, form string
		status             int
		says               string
	}{
		{"POST", "/v1/invoices/create_preview", "subscription=sub_2", 404, "resource_missing"},
		{"POST", "/v1/invoices/create_preview", preview + "subscription_details[items][0][id]=si_9", 400, "pretend_refusal"},
		{"POST", "/v1/invoices/create_preview", preview + "subscription_details[items][0][price]=price_agent&subscription_details[items][0][quantity]=3", 200, `"amount_due":301`},
		{"POST", "/v1/invoices/create_preview", "subscription=sub_1", 200, `"amount_due":2001`},
		{"POST", "/v1/invoices/create_preview", "subscription=sub_1", 200, `"parent":{"type":"invoice_item_details"},"period":{"start":9,"end":12}}`},
		{"POST", "/v1/subscriptions/sub_2", "", 404, "resource_missing"},
		{"POST", "/v1/subscriptions/sub_1", "items[0][id]=sub_1_seat&items[0][quantity]=2", 400, "pretend_refusal"},
		{"POST", "/v1/subscriptions/sub_1", "items[0][id]=sub_1_seat&items[0][price]=price_seat&items[0][quantity]=3&items[1][price]=price_agent" + atOnce, 200, "sub_1"},
		{"POST", "/v1/subscriptions/sub_1", "items[0][price]=price_agent" + atOnce, 400, "pretend_refusal"},
		{"POST", "/v1/subscription_schedules", "from_subscription=sub_2", 400, "pretend_refusal"},
		{"POST", "/v1/subscription_schedules/sub_sched_sub_1", "", 404, "resource_missing"},
		{"POST", "/v1/subscription_schedules", "from_subscription=sub_1", 200, `"status":"active"`},
		{"POST", "/v1/subscription_schedules", "from_subscription=sub_1", 400, "pretend_refusal"},
		{"POST", "/v1/subscription_schedules/sub_sched_sub_1", phases + "price_9", 400, "pretend_refusal"},
		{"POST", "/v1/subscription_schedules/sub_sched_sub_1", phases + SeatPrice, 200, "price_1"},
		{"GET", "/v1/subscriptions?status=all&customer=cus_1", "", 200, `"schedule":{`},
		{"POST", "/v1/invoices/create_preview", "subscription=sub_1", 200, `"amount_due":501`},
		{"POST", "/v1/subscription_schedules/sub_sched_sub_1/release", "", 200, "sub_sched_sub_1"},
		{"POST", "/v1/subscriptions/sub_1", "items[0][id]=sub_1_agent&items[0][deleted]=true" + atOnce, 200, "sub_1"},
	} {
		if status, body := send(tc.method, tc.path, tc.form); status != tc.status || !strings.Contains(body, tc.says) {
			t.Errorf("%d %s %s: %d %s", i, tc.path, tc.form, status, body)
		}
	}
	if held := s.Held("cus_1")[0]; held.Seats != 3 || held.Agents != 0 || held.Schedule != "" || held.Next != nil {
		t.Errorf("%+v", held)
	}
	s.Decline(true)
	if _, body := send("POST", "/v1/subscriptions/sub_1", "items[0][price]=price_agent"+atOnce); !strings.Contains(body, "pending_update") || !strings.Contains(body, "invoice.example") {
		t.Errorf("declined: %s", body)
	}
	s.Stubborn(true)
	if _, body := send("POST", "/v1/subscriptions/sub_1", "items[0][price]=price_agent"+atOnce); !strings.Contains(body, `"latest_invoice":null`) {
		t.Errorf("declined with no page: %s", body)
	}
	s.Hold("cus_1", Subscription{ID: "sub_1", Status: "active", PaidFrom: 9})
	if status, _ := send("POST", "/v1/invoices/create_preview", "subscription=sub_1&subscription_details[proration_date]=8"); status != 400 {
		t.Errorf("reckoned before the period: %d", status)
	}
	s.Hold("cus_1", Subscription{ID: "sub_1", Status: "trialing"})
	if _, body := send("POST", "/v1/invoices/create_preview", preview+"subscription_details[items][0][id]=sub_1_seat&subscription_details[items][0][price]=price_1"); !strings.Contains(body, `"amount_due":501`) {
		t.Errorf("in a trial: %s", body)
	}
	if n := len(s.Previews()); n != 8 {
		t.Errorf("%d previews", n)
	}
	s.Credit(500)
	if _, body := send("POST", "/v1/invoices/create_preview", "subscription=sub_1"); !strings.Contains(body, `"total":1,"amount_due":0`) {
		t.Errorf("with credit: %s", body)
	}
	s.Currency("eur")
	if _, body := send("POST", "/v1/invoices/create_preview", "subscription=sub_1"); !strings.Contains(body, `"currency":"eur"`) {
		t.Errorf("in another currency: %s", body)
	}
	s.Hold("cus_1", Subscription{ID: "sub_1", Schedule: "sub_sched_1", Marked: true, Released: true, Ends: "cancel", Discount: "di_1", Pending: 7, Next: &Subscription{Agents: 2}, NextAt: 77})
	_, body := send("GET", "/v1/subscriptions?status=all&customer=cus_1", "")
	for _, says := range []string{AgentPrice, `"agentrq_change":"1"`, `"status":"released"`, `"current_phase":{"end_date":77,"start_date":1}`, `"end_behavior":"cancel"`, `"discount":"di_1"`, `"pending_update":{"expires_at":7}`, `"latest_invoice":"in_of_sub_1"`} {
		if !strings.Contains(body, says) {
			t.Errorf("no %s in %s", says, body)
		}
	}
	if status, _ := send("POST", "/v1/subscriptions/sub_1", "items[0][price]=price_agent&items[0][quantity]=1"+atOnce); status != 400 {
		t.Errorf("changed beside its schedule: %d", status)
	}
	s.Stubborn(false)
	for _, want := range []int{200, 400} { // the second time nothing waits
		if status, _ := send("POST", "/v1/invoices/in_of_sub_1/void", ""); status != want {
			t.Errorf("dropped: %d, want %d", status, want)
		}
	}
}

// What a deleted customer had is over, and it takes no requests.
// Of those made in one second the list has the older one first.
func TestSameSecond(t *testing.T) {
	s := New(t)
	s.Hold("cus_1", Subscription{ID: "sub_1", Status: "incomplete"})
	s.SameSecond(true)
	post := func(path, form string) (int, string) {
		t.Helper()
		rq, _ := http.NewRequest("POST", s.URL+path, strings.NewReader(form))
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
	for range 2 {
		if status, body := post("/v1/checkout/sessions", "customer=cus_1&mode=subscription&payment_method_collection=always"); status != 200 {
			t.Fatal(body)
		}
	}
	if made := s.Checkouts(); made[0].Made != made[1].Made {
		t.Errorf("%+v", made)
	}
	if _, body := s.openCheckouts("cus_1", ""); strings.Index(string(body), "cs_1") > strings.Index(string(body), "cs_2") {
		t.Errorf("%s", body)
	}
	// An invoice that nobody paid can be voided, unless it goes on.
	for _, stubborn := range []bool{true, false} {
		s.Stubborn(stubborn)
		status, body := post("/v1/invoices/in_of_sub_1/void", "")
		if is := s.Held("cus_1")[0].Status; status != 200 || (is == "incomplete") != stubborn {
			t.Errorf("%d %s: %s", status, body, is)
		}
	}
	if s.Hold("cus_1", Subscription{ID: "sub_1", Status: "incomplete"}); s.Held("cus_1")[0].json()["latest_invoice"] != "in_of_sub_1" {
		t.Errorf("%+v", s.Held("cus_1")[0].json())
	}
}

func TestDelete(t *testing.T) {
	s := New(t)
	s.Hold("cus_1", Subscription{ID: "sub_1", Status: "active"})
	s.Delete("cus_1")
	if is := s.Held("cus_1"); len(is) != 1 || is[0].Status != "canceled" || is[0].Ended == 0 {
		t.Errorf("%+v", is)
	}
	r, _ := http.NewRequest(http.MethodGet, s.URL+"/v1/checkout/sessions?status=open&customer=cus_1", nil)
	r.Header.Set("Authorization", "Bearer "+Key)
	if res, err := http.DefaultClient.Do(r); err != nil || res.StatusCode != http.StatusBadRequest {
		t.Errorf("its checkouts: %v, %v", res, err)
	}
	for _, other := range []bool{true, false} {
		s.OtherAccount(other)
		r, _ := http.NewRequest(http.MethodGet, s.URL+"/v1/account", nil)
		r.Header.Set("Authorization", "Bearer "+Key)
		s.BeforeAnswer(func() { t.Error("the account's answer is late") })
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if strings.Contains(string(body), Account) == other {
			t.Errorf("another account's %v: %s", other, body)
		}
	}
	s.BeforeAnswer(nil)
	for _, path := range []string{"/v1/checkout/sessions", "/v1/billing_portal/sessions"} {
		r, _ := http.NewRequest(http.MethodPost, s.URL+path, strings.NewReader("customer=cus_1"))
		r.Header.Set("Authorization", "Bearer "+Key)
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if res.StatusCode != http.StatusBadRequest || !strings.Contains(string(body), `"param":"customer"`) {
			t.Errorf("%s: %d %s", path, res.StatusCode, body)
		}
	}
}

// Canceled has a subscription once for each time it was cancelled, and Breaks
// is so until the request that goes wrong has come.
func TestWhatWasCanceled(t *testing.T) {
	s := New(t)
	s.Hold("cus_1", Subscription{ID: "sub_1", Status: "active"})
	const path = "/v1/subscriptions/sub_1"
	s.Break(path, http.StatusServiceUnavailable, false)
	for i, want := range []struct {
		status   int
		canceled []string
	}{{http.StatusServiceUnavailable, nil}, {http.StatusOK, []string{"sub_1"}}, {http.StatusNotFound, []string{"sub_1"}}} {
		if breaks := s.Breaks(path); breaks != (i == 0) || s.Breaks("/v1/subscriptions") {
			t.Errorf("before request %d it breaks: %v", i, breaks)
		}
		r, _ := http.NewRequest(http.MethodDelete, s.URL+path, nil)
		r.Header.Set("Authorization", "Bearer "+Key)
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if got := s.Canceled(); res.StatusCode != want.status || !slices.Equal(got, want.canceled) {
			t.Errorf("request %d: %d, cancelled %v, want %+v", i, res.StatusCode, got, want)
		}
	}
}

// A subscription ends with its period when asked alone, with nothing that waits.
func TestEndings(t *testing.T) {
	s := New(t)
	send := func(id, form string) int {
		t.Helper()
		r, _ := http.NewRequest(http.MethodPost, s.URL+"/v1/subscriptions/"+id, strings.NewReader(form))
		r.Header.Set("Authorization", "Bearer "+Key)
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res.StatusCode
	}
	s.Hold("cus_1", Subscription{ID: "runs", Status: "active", PaidUntil: 7}, Subscription{ID: "over", Status: "canceled"},
		Subscription{ID: "planned", Status: "active", Schedule: "s_1"}, Subscription{ID: "unpaid", Status: "active", Pending: 9}, Subscription{ID: "stubborn", Status: "active", PaidUntil: 7})
	const ends = "cancel_at_period_end=true"
	for _, id := range []string{"over", "planned", "unpaid"} {
		if got := send(id, ends); got != http.StatusBadRequest {
			t.Errorf("%s: %d", id, got)
		}
	}
	if got := send("runs", ends+"&proration_behavior=none"); got != http.StatusBadRequest {
		t.Errorf("with something else: %d", got)
	}
	if got := send("runs", ends); got != http.StatusOK {
		t.Errorf("%d", got)
	}
	s.Stubborn(true)
	if got := send("stubborn", ends); got != http.StatusOK {
		t.Errorf("stubborn: %d", got)
	}
	held := s.Held("cus_1")
	if !held[0].AtPeriodEnd || held[0].CancelAt != 7 || held[0].Status != "active" || held[4].AtPeriodEnd {
		t.Errorf("%+v", held)
	}
	if got := s.Endings(); !slices.Equal(got, []string{"runs", "stubborn"}) {
		t.Errorf("asked for %v", got)
	}
}

func TestWhyItWasCanceled(t *testing.T) {
	s := New(t)
	s.Hold("cus_1", Subscription{ID: "sub_1", Status: "trialing"})
	// stripe-go sends what a DELETE says in its query.
	send := func(method, query string) string {
		t.Helper()
		rq, _ := http.NewRequest(method, s.URL+"/v1/subscriptions/sub_1"+query, nil)
		rq.Header.Set("Authorization", "Bearer "+Key)
		res, err := http.DefaultClient.Do(rq)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		body, _ := io.ReadAll(res.Body)
		return string(body)
	}
	if body := send(http.MethodGet, ""); strings.Contains(body, "cancellation_details") {
		t.Errorf("not cancelled: %s", body)
	}
	send(http.MethodDelete, "?cancellation_details[comment]=twice")
	if body := send(http.MethodGet, ""); !strings.Contains(body, `"cancellation_details":{"comment":"twice"}`) {
		t.Errorf("why: %s", body)
	}
}

func TestEndpoints(t *testing.T) {
	s := New(t)
	s.AddEndpoint(Endpoint{ID: "we_a", URL: "https://a.example"})
	send := func(method, path, form string) (int, string) {
		t.Helper()
		rq, _ := http.NewRequest(method, s.URL+"/v1/webhook_endpoints"+path, strings.NewReader(form))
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
	if status, body := send(http.MethodPost, "", "url=https://b.example&enabled_events[0]=x&enabled_events[1]=y"); status != http.StatusOK || !strings.Contains(body, `"secret":"whsec_1"`) {
		t.Errorf("made: %d %s", status, body)
	}
	if _, body := send(http.MethodGet, "", ""); !strings.Contains(body, "https://a.example") || !strings.Contains(body, "https://b.example") || strings.Contains(body, "whsec_") {
		t.Errorf("listed: %s", body)
	}
	if status, _ := send(http.MethodPost, "/we_1", "enabled_events[0]=z&disabled=true"); status != http.StatusOK || !s.Endpoints()[1].Disabled || len(s.Endpoints()[1].Events) != 1 {
		t.Errorf("changed: %d %+v", status, s.Endpoints())
	}
	for _, want := range []int{http.StatusOK, http.StatusNotFound} {
		if status, _ := send(http.MethodDelete, "/we_a", ""); status != want || len(s.Endpoints()) != 1 {
			t.Errorf("deleted: %d, want %d", status, want)
		}
	}
}
