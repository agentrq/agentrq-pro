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
	for _, wrong := range []struct{ path, key string }{{path, "sk_test_other"}, {"/v1/prices?status=all&customer=cus_1", Key}, {"/v1/subscriptions?customer=cus_1", Key}} {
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
