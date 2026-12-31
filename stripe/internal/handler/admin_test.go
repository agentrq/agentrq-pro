// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package handler

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v3"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
)

func (f *fake) Plans(context.Context) (entity.Plans, error) {
	if f.body == "list" {
		return entity.Plans{}, f.err
	}
	return entity.Plans{Undecided: 4, UnknownPrice: 1, Deletes: true, Plans: []entity.PlanInUse{{Plan: entity.Plan{ID: 1, Name: "Free", Kind: entity.PlanGiven}, Organizations: 2}}}, nil
}

func (f *fake) CreatePlan(_ context.Context, p entity.Plan) error {
	f.body = "create " + p.Name
	return f.err
}

func (f *fake) SavePlan(_ context.Context, p entity.Plan) error {
	f.body = fmt.Sprintf("save %d %s %v at %d", p.ID, p.Name, p.State, p.Revision)
	return f.err
}

func (f *fake) DeletePlan(_ context.Context, id int16, revision int64) error {
	f.body = fmt.Sprintf("delete %d at %d", id, revision)
	return f.err
}

func (f *fake) Decide(_ context.Context, d entity.Decision) (int, error) {
	f.body = fmt.Sprintf("free %v selling %v", d.Free, d.Selling)
	return 4, f.err
}

func TestAdmin(t *testing.T) {
	const (
		listed = `{"plans":[{"id":1,"name":"Free","description":"","state":"given","position":0,"trialDays":0,"agentsIncluded":0,"agentsMost":0,"seatMonth":0,"seatYear":0,"agentMonth":0,"agentYear":0,"revision":0,"organizations":2,"missing":false}],"undecided":4,"reopened":0,"waiting":0,"unknownPrice":1,"canceled":0,"deletes":true}`
		pro    = `{"name":"Pro","state":"onSale","revision":3}`
	)
	for _, tc := range []struct {
		method, path, body string
		err                error
		status             int
		did, answer        string
	}{
		{"GET", "/plans", "", nil, 200, "", listed},
		{"POST", "/plans", pro, nil, 200, "create Pro", listed},
		{"POST", "/plans", "{", nil, 400, "", `{"error":{"message":"The request is not valid JSON.","code":400}}`},
		{"PUT", "/plans/2", pro, nil, 200, "save 2 Pro on sale at 3", listed},
		{"PUT", "/plans/two", `{"state":"sold"}`, nil, 200, "save 0  unknown at 0", listed},
		{"PUT", "/plans/2", "{", nil, 400, "", `{"error":{"message":"The request is not valid JSON.","code":400}}`},
		{"DELETE", "/plans/2?revision=3", "", nil, 200, "delete 2 at 3", listed},
		// Without it one saved since would be deleted unseen.
		{"DELETE", "/plans/2", "", nil, 400, "", `"code":400`},
		{"DELETE", "/plans/2?revision=x", "", nil, 400, "", `"code":400`},
		{"DELETE", "/plans/2?revision=3", "", entity.ErrChanged, 409, "delete 2 at 3", `"code":409`},
		{"POST", "/undecided", `{"free":false,"selling":true}`, nil, 200, "free false selling true", strings.TrimSuffix(listed, "}") + `,"decided":4}`},
		{"POST", "/undecided", `{"free":true}`, entity.ErrNoPlan, 404, "free true selling false", `"code":404`},
		{"POST", "/undecided", "{}", nil, 400, "", `"field":"free"`},
		// What it does to them depends on it.
		{"POST", "/undecided", `{"free":false}`, nil, 400, "", `"field":"selling"`},
		{"POST", "/undecided", `{"free":false,"selling":false}`, entity.ErrOtherwise, 409, "free false selling false", `Nothing was changed`},
		{"PUT", "/plans/2", pro, entity.ErrStops, 409, "save 2 Pro on sale at 3", `Nothing was saved`},
		{"PUT", "/plans/2", pro, entity.WrongError{Field: "name", Text: "No."}, 400, "save 2 Pro on sale at 3", `{"error":{"message":"No.","code":400},"field":"name"}`},
		{"DELETE", "/plans/70000?revision=1", "", entity.ErrNoPlan, 404, "delete 0 at 1", `{"error":{"message":"There is no such plan.","code":404}}`},
		{"PUT", "/plans/2", pro, entity.ErrChanged, 409, "save 2 Pro on sale at 3", `"code":409`},
		{"DELETE", "/plans/2?revision=1", "", entity.ErrInUse, 409, "delete 2 at 1", `"code":409`},
		{"DELETE", "/plans/1?revision=1", "", entity.StaysError{Plan: "Beta"}, 409, "delete 1 at 1", `{"error":{"message":"Beta cannot be deleted.","code":409}}`},
		{"PUT", "/plans/2", pro, entity.ErrRefused, 424, "save 2 Pro on sale at 3", `needs write access`},
		{"PUT", "/plans/2", pro, entity.ErrNotSaved, 424, "save 2 Pro on sale at 3", `Nothing was saved`},
		{"POST", "/plans", pro, errors.New("the database's address"), 500, "create Pro", `{"error":{"message":"internal server error","code":500}}`},
	} {
		f := &fake{err: tc.err}
		app := fiber.New()
		Admin(Params{Controller: f, Request: func(c fiber.Ctx) (context.Context, context.CancelFunc) { return context.WithCancel(c.Context()) }})(app)
		res, err := app.Test(httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body)))
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		if res.StatusCode != tc.status || f.body != tc.did || !strings.Contains(string(body), tc.answer) {
			t.Errorf("%s %s %s: %d %s, did %q", tc.method, tc.path, tc.body, res.StatusCode, body, f.body)
		}
	}
	f := &fake{body: "list", err: errors.New("down")}
	app := fiber.New()
	Admin(Params{Controller: f, Request: func(c fiber.Ctx) (context.Context, context.CancelFunc) { return context.WithCancel(c.Context()) }})(app)
	if res, err := app.Test(httptest.NewRequest("GET", "/plans", nil)); err != nil || res.StatusCode != 500 {
		t.Errorf("a list that cannot be read: %v, %v", res, err)
	}
}
