// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package worksontest

import (
	"net/http"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/addon/addontest"
	"github.com/agentrq/agentrq/backend/addon/servertest"
)

// A request made with Call is the person's on the account, and the server asks
// the add-on whether they may work there.
func TestCallIsThePersonOnTheAccount(t *testing.T) {
	const alice, bob, carol = int64(482467435371298817), int64(482467435371298818), int64(482467435371298819)
	parts, err := AddOn(map[int64]int64{bob: alice}).Build(addon.Host{})
	if err != nil {
		t.Fatal(err)
	}
	for account, want := range map[int64]bool{alice: true, bob: false} {
		if shared, err := parts.Authn.Shared(t.Context(), account); shared != want || err != nil {
			t.Errorf("others on %d: %v, %v", account, shared, err)
		}
	}
	who := addon.AddOn{
		Name: "who", Block: "who", Defaults: []byte("enabled: false\n"),
		Build: func(h addon.Host) (addon.Parts, error) {
			return addon.Parts{Routes: func(r fiber.Router) {
				r.Post("/who", func(c fiber.Ctx) error {
					return c.SendString(h.PersonID(c) + " " + h.AccountID(c) + " " + string(c.Body()))
				}).Name("who:read")
			}}, nil
		},
	}
	s := servertest.Start(t, servertest.Options{AddOns: []addon.AddOn{addontest.AccountsAddOn(), who, AddOn(map[int64]int64{bob: alice})}})
	for id, name := range map[int64]string{alice: "Alice", bob: "Bob", carol: "Carol"} {
		s.AddUser(id, name)
	}
	// The login page reads what the add-on offers, which is nothing.
	if code, got := s.Call(0, "GET", "/auth/config", ""); code != http.StatusOK {
		t.Errorf("the login page was answered %d %q", code, got)
	}
	want := monoflake.ID(bob).String() + " " + monoflake.ID(alice).String() + " {}"
	if code, got := Call(t, s, bob, alice, "POST", "/who", "{}"); code != http.StatusOK || got != want {
		t.Errorf("bob on alice's account answered %d %q, want %q", code, got, want)
	}
	if code, got := Call(t, s, carol, alice, "POST", "/who", ""); code == http.StatusOK {
		t.Errorf("carol, who is no member, was answered %q", got)
	}
}
