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

func (f fakeOrganizations) Workplaces(_ context.Context, personID int64) ([]entity.Workplace, error) {
	return []entity.Workplace{{AccountID: personID, Name: "Personal", Role: entity.RoleAdmin}}, f.err
}

// The organization is that of the account worked on, and the list the
// person's.
func TestOrganizations(t *testing.T) {
	for _, c := range []struct {
		path   string
		err    error
		status int
		body   string
	}{
		{"/organizations", nil, http.StatusOK, `{"accounts":[{"accountId":"00000000008","name":"Personal","role":"admin"}]}`},
		{"/organizations", controller.ErrNoAccount, http.StatusNotFound, `{"error":{"message":"not found","code":404}}`},
		{"/organizations", io.ErrUnexpectedEOF, http.StatusInternalServerError, `{"error":{"message":"internal server error","code":500}}`},
		{"/organization", nil, http.StatusOK, `{"organization":{"id":"00000000018","name":"Personal","plan":"licensed","members":[{"userId":"00000000007","name":"Ada","email":"","picture":"","role":"admin"}]}}`},
		{"/organization", controller.ErrNoAccount, http.StatusNotFound, `{"error":{"message":"not found","code":404}}`},
		{"/organization", io.ErrUnexpectedEOF, http.StatusInternalServerError, `{"error":{"message":"internal server error","code":500}}`},
	} {
		app := fiber.New()
		OrganizationRoutes(OrganizationParams{
			Organizations: fakeOrganizations{err: c.err},
			PersonID:      func(fiber.Ctx) string { return monoflake.ID(8).String() },
			AccountID:     func(fiber.Ctx) string { return monoflake.ID(7).String() },
			Request:       func(fiber.Ctx) (context.Context, context.CancelFunc) { return context.WithCancel(context.Background()) },
		})(app)
		res, err := app.Test(httptest.NewRequest(http.MethodGet, c.path, nil))
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		if res.StatusCode != c.status || string(body) != c.body {
			t.Errorf("%s: %v: answered %d %s", c.path, c.err, res.StatusCode, body)
		}
	}
}
