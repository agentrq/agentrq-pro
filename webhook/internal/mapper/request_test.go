// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mapper

import (
	"fmt"
	"io"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/mustafaturan/monoflake"

	entity "github.com/agentrq/agentrq-pro/webhook/internal/entity"
)

func TestARequestsIDsAndPageAreRead(t *testing.T) {
	app := fiber.New()
	app.Get("/:id/:webhookId", func(c fiber.Ctx) error {
		ws, id := FromHTTPRequestToWebhookIDs(c)
		before, asked, ok := FromHTTPRequestToDeliveryPage(c)
		var limit int
		switch {
		case asked != nil:
			limit = *asked
		case ok:
			limit = entity.DefaultDeliveryPage
		}
		return c.SendString(fmt.Sprint(ws, id, before, limit, ok))
	})
	ids := "/" + monoflake.ID(5).String() + "/" + monoflake.ID(9).String()
	for url, want := range map[string]string{
		ids:                "5 9 0 25 true",
		"/!/!":             "0 0 0 25 true",
		ids + "?limit=100": "5 9 0 100 true",
		ids + "?limit=0":   "5 9 0 0 true", // no page has it: the controller's to say
		ids + "?limit=101": "5 9 0 101 true",
		ids + "?before=!":  "5 9 0 0 false",
		ids + "?limit=1&before=" + monoflake.ID(30).String(): "5 9 30 1 true",
	} {
		resp, err := app.Test(httptest.NewRequest("GET", url, nil))
		if err != nil {
			t.Fatal(err)
		}
		if b, _ := io.ReadAll(resp.Body); string(b) != want {
			t.Errorf("%s = %q, want %q", url, b, want)
		}
	}
}
