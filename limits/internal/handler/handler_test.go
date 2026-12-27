// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package handler

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v3"

	"github.com/agentrq/agentrq-pro/limits/internal/controller"
	"github.com/agentrq/agentrq-pro/limits/internal/entity"
)

type fake struct {
	did  string
	errs map[string]error
}

func (f *fake) Limits(context.Context) (entity.Limits, error) {
	return entity.Limits{Kinds: []entity.Kind{{Key: "agents", Label: "Active agents", Help: "All."}}}, f.errs["list"]
}

func (f *fake) Save(_ context.Context, changes ...entity.Change) error {
	for _, c := range changes {
		was := "any"
		if c.Was != nil {
			was = strconv.Itoa(int(*c.Was))
		}
		f.did += fmt.Sprintf("%s=%d over %s;", c.Kind, c.Value, was)
	}
	switch {
	case changes[0].Value == entity.Unlimited:
		return f.errs["delete"]
	case changes[0].Value != 3:
		return controller.ErrValue
	}
	return f.errs["save"]
}

func (f *fake) Preview(_ context.Context, kind string, v entity.Value) (entity.Preview, error) {
	f.did += "preview " + kind
	return entity.Preview{Shorter: true, Tasks: int64(v), All: true}, f.errs["preview"]
}

func TestRoutes(t *testing.T) {
	const (
		listed = `{"defaults":[],"kinds":[{"key":"agents","label":"Active agents","help":"All.","category":{"title":"","help":""},"least":0,"deletes":false}]}`
		failed = `{"error":{"message":"internal server error","code":500}}`
	)
	down := errors.New("the database's address")
	for _, c := range []struct {
		method, path, body string
		errs               map[string]error
		status             int
		answer, did        string
	}{
		{"GET", "/defaults", "", nil, 200, listed, ""},
		{"GET", "/defaults", "", map[string]error{"list": down}, 500, failed, ""},
		{"PUT", "/defaults/agents", `{"value":"3"}`, nil, 200, listed, "agents=3 over any;"},
		{"PUT", "/defaults/agents", `{"value":"many"}`, nil, 400, `{"error":{"message":"` + controller.ErrValue.Error() + `","code":400}}`, "agents=-3 over any;"},
		{"PUT", "/defaults/agents", `{"value":"3"}`, map[string]error{"save": controller.ErrDefault}, 400, `{"error":{"message":"` + controller.ErrDefault.Error() + `","code":400}}`, "agents=3 over any;"},
		{"PUT", "/defaults/agents", `3`, nil, 400, `{"error":{"message":"The request is not valid JSON.","code":400}}`, ""},
		{"PUT", "/defaults/agents", `{"value":"3"}`, map[string]error{"save": down}, 500, failed, "agents=3 over any;"},
		{"DELETE", "/defaults/agents", "", nil, 200, listed, "agents=-1 over any;"},
		{"DELETE", "/defaults/others", "", map[string]error{"delete": controller.ErrNoKind}, 404, `{"error":{"message":"There is no such limit.","code":404}}`, "others=-1 over any;"},
		{"PUT", "/defaults", `{"changes":[{"kind":"agents","value":"3","was":"unlimited"},{"kind":"machines","value":"unlimited","was":"5"}]}`, nil, 200, listed, "agents=3 over -1;machines=-1 over 5;"},
		{"PUT", "/defaults", `{"changes":[{"kind":"agents","value":"3","was":"4"}]}`, map[string]error{"save": controller.ChangedError{Kinds: []string{"agents"}}}, 409, `{"error":{"message":"Changed by someone else: reload to see it. Nothing was saved.","code":409},"conflict":true,"kinds":["agents"]}`, "agents=3 over 4;"},
		{"PUT", "/defaults", `{"changes":[{"kind":"agents","value":"3"}]}`, map[string]error{"save": controller.ErrTwice}, 400, `{"error":{"message":"` + controller.ErrTwice.Error() + `","code":400}}`, "agents=3 over -3;"},
		{"PUT", "/defaults", `[]`, nil, 400, `{"error":{"message":"The request is not valid JSON.","code":400}}`, ""},
		{"PUT", "/defaults/agents", `{"value":"3"}`, map[string]error{"save": controller.ErrLeast}, 400, `{"error":{"message":"` + controller.ErrLeast.Error() + `","code":400}}`, "agents=3 over any;"},
		{"GET", "/defaults/data/preview?value=3", "", nil, 200, `{"shorter":true,"tasks":3,"all":true}`, "preview data"},
		{"GET", "/defaults/data/preview", "", map[string]error{"preview": controller.ErrValue}, 400, `{"error":{"message":"` + controller.ErrValue.Error() + `","code":400}}`, "preview data"},
	} {
		f := &fake{errs: c.errs}
		app := fiber.New()
		Routes(Params{Controller: f, Preview: f.Preview, Request: func(fiber.Ctx) (context.Context, context.CancelFunc) { return context.WithCancel(context.Background()) }})(app)
		res, err := app.Test(httptest.NewRequest(c.method, c.path, strings.NewReader(c.body)))
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		if res.StatusCode != c.status || string(body) != c.answer || f.did != c.did {
			t.Errorf("%s %s %s: %d %s, did %q", c.method, c.path, c.body, res.StatusCode, body, f.did)
		}
		if res.StatusCode == http.StatusInternalServerError && strings.Contains(string(body), "address") {
			t.Error("the answer says what failed inside")
		}
	}
}
