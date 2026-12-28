// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package handler

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq-pro/authn/internal/controller"
	"github.com/agentrq/agentrq-pro/authn/internal/entity"
)

// fakeOrganizations gives everyone an organization of their own.
type fakeOrganizations struct {
	controller.Organizations
	err error
}

func (f fakeOrganizations) Of(_ context.Context, userID int64) (entity.Organization, error) {
	return entity.Organization{ID: userID * 10, Name: "Personal", Plan: entity.PlanLicensed, Members: []entity.Member{{Account: entity.Account{ID: userID, Name: "Ada"}, Role: entity.RoleAdmin}}}, f.err
}

func TestOrganization(t *testing.T) {
	for _, c := range []struct {
		err    error
		status int
		body   string
	}{
		{nil, http.StatusOK, `{"organization":{"id":"00000000018","name":"Personal","plan":"licensed","members":[{"userId":"00000000007","name":"Ada","email":"","picture":"","role":"admin"}]}}`},
		{controller.ErrNoAccount, http.StatusNotFound, `{"error":{"message":"not found","code":404}}`},
		{io.ErrUnexpectedEOF, http.StatusInternalServerError, `{"error":{"message":"internal server error","code":500}}`},
	} {
		app := fiber.New()
		OrganizationRoutes(OrganizationParams{
			Organizations: fakeOrganizations{err: c.err},
			UserID:        func(fiber.Ctx) string { return monoflake.ID(7).String() },
			Request:       func(fiber.Ctx) (context.Context, context.CancelFunc) { return context.WithCancel(context.Background()) },
		})(app)
		res, err := app.Test(httptest.NewRequest(http.MethodGet, "/organization", nil))
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		if res.StatusCode != c.status || string(body) != c.body {
			t.Errorf("%v: answered %d %s", c.err, res.StatusCode, body)
		}
	}
}
