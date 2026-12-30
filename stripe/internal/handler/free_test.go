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
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
)

var ends = time.Unix(1700000000, 0).UTC()

func (f *fake) FreePlan(context.Context) (entity.FreePlan, error) {
	if f.body == "unread" || strings.HasPrefix(f.body, "end 5") {
		return entity.FreePlan{}, errors.New("down")
	}
	return entity.FreePlan{Organizations: 3, Kept: 1, Mail: true, Endings: []entity.FreeEnding{{EndsAt: ends, Organizations: 2, Untold: 1}}}, nil
}

func (f *fake) FindFree(_ context.Context, email string) ([]entity.FreeOrganization, error) {
	f.body = "find " + email
	return []entity.FreeOrganization{{ID: 1, Name: "Acme", Status: entity.StatusFree, EndsAt: ends}}, f.err
}

func (f *fake) EndFree(_ context.Context, e entity.EndFree) (int64, error) {
	f.body = fmt.Sprintf("end %d at %d was %d", e.OrganizationID, max(e.EndsAt.Unix(), 0), max(e.Was.Unix(), 0))
	return 2, f.err
}

func (f *fake) DeleteFree(_ context.Context, d entity.DeleteFree) (int64, error) {
	f.body = fmt.Sprintf("delete at %d was %d", max(d.DeletesAt.Unix(), 0), max(d.Was.Unix(), 0))
	return 2, f.err
}

func (f *fake) KeepFree(_ context.Context, k entity.KeepFree) (bool, error) {
	f.body = fmt.Sprintf("keep %d: %v", k.OrganizationID, k.Keep)
	return k.Keep, f.err
}

func (f *fake) FreeOrganizations(_ context.Context, offset int) (entity.FreeOrganizations, error) {
	f.body = fmt.Sprintf("list from %d", offset)
	return entity.FreeOrganizations{Organizations: []entity.FreeOrganization{{ID: 1, Name: "Acme", Status: entity.StatusFree, EndsAt: ends}}, Count: 101}, f.err
}

func (f *fake) Canceled(context.Context) (entity.CanceledPlan, error) {
	return entity.CanceledPlan{Count: 7, Deletes: true, Organizations: []entity.CanceledOrganization{{ID: 1, Name: "Acme", Admins: []string{"ada@example.com"}, EndedAt: ends, DeletesAt: ends.Add(time.Hour)}, {ID: 2, Name: "Personal", EndedAt: ends, DeletedAt: ends}}}, f.err
}

func (f *fake) CanceledContents(_ context.Context, id int64) (entity.Contents, error) {
	f.body = fmt.Sprintf("count %d", id)
	return entity.Contents{Workspaces: 1, Tasks: 2, Files: 3, Others: 4}, f.err
}

func TestFree(t *testing.T) {
	const (
		plan  = `{"organizations":3,"kept":1,"endings":[{"endsAt":"2023-11-14T22:13:20Z","organizations":2,"untold":1}],"ended":[],"deleted":0,"mail":true,"selling":false`
		found = `{"organizations":[{"id":"00000000001","name":"Acme","admins":[],"status":"free","kept":false,"endsAt":"2023-11-14T22:13:20Z"}]`
	)
	for _, tc := range []struct {
		method, path, body string
		before             string
		err                error
		status             int
		did, answer        string
	}{
		{"GET", "/free", "", "", nil, 200, "", plan + "}"},
		{"GET", "/free", "", "unread", nil, 500, "unread", `"code":500`},
		{"GET", "/canceled", "", "", nil, 200, "", `{"organizations":[{"id":"00000000001","name":"Acme","admins":["ada@example.com"],"endedAt":"2023-11-14T22:13:20Z","deletesAt":"2023-11-14T23:13:20Z","wouldDeleteAt":null,"confirmed":false,"deletedAt":null},{"id":"00000000002","name":"Personal","admins":[],"endedAt":"2023-11-14T22:13:20Z","deletesAt":null,"wouldDeleteAt":null,"confirmed":false,"deletedAt":"2023-11-14T22:13:20Z"}],"count":7,"deletes":true}`},
		{"GET", "/canceled", "", "", errors.New("down"), 500, "", `"code":500`},
		{"GET", "/canceled/00000000001/contents", "", "", nil, 200, "count 1", `{"workspaces":1,"tasks":2,"files":3,"others":4}`},
		{"GET", "/canceled/00000000001/contents", "", "", entity.ErrNotFound, 404, "count 1", "not over any more"},
		{"GET", "/canceled/00000000001/contents", "", "", errors.New("down"), 500, "count 1", `"code":500`},
		{"PUT", "/free", `{"endsAt":"2023-11-14T22:13:20Z"}`, "", nil, 200, "end 0 at 1700000000 was 0", plan + `,"changed":2}`},
		{"PUT", "/free", `{"organizationId":"00000000002","was":"2023-11-14T22:13:20Z"}`, "", nil, 200, "end 2 at 0 was 1700000000", `"changed":2`},
		{"PUT", "/free", `{"organizationId":"00000000005"}`, "", nil, 500, "end 5 at 0 was 0", `"code":500`},
		{"PUT", "/free", `{"organizationId":"nobody!"}`, "", nil, 400, "", `not valid JSON`},
		// No organization has the id 0, which is not "all of them".
		{"PUT", "/free", `{"organizationId":"00000000000"}`, "", nil, 400, "", `not valid JSON`},
		{"PUT", "/free", `{`, "", nil, 400, "", `not valid JSON`},
		{"PUT", "/free", `{}`, "", entity.WrongError{Field: "endsAt", Text: "Later."}, 400, "end 0 at 0 was 0", `"field":"endsAt"`},
		{"POST", "/free/find", `{"email":"ada@example.com"}`, "", nil, 200, "find ada@example.com", found + "}"},
		{"GET", "/free/organizations", "", "", nil, 200, "list from 0", found + `,"count":101}`},
		{"GET", "/free/organizations?offset=100", "", "", nil, 200, "list from 100", found},
		{"GET", "/free/organizations?offset=-1", "", "", nil, 400, "", `"field":"offset"`},
		{"GET", "/free/organizations", "", "", errors.New("down"), 500, "list from 0", `"code":500`},
		{"PUT", "/free/deletion", `{"deletesAt":"2023-11-14T22:13:20Z"}`, "", nil, 200, "delete at 1700000000 was 0", plan + `,"changed":2}`},
		{"PUT", "/free/deletion", `{"was":"2023-11-14T22:13:20Z"}`, "", entity.WrongError{Field: "deletesAt", Text: "Later."}, 400, "delete at 0 was 1700000000", `"field":"deletesAt"`},
		{"PUT", "/free/deletion", `{`, "", nil, 400, "", `not valid JSON`},
		{"PUT", "/free/keep", `{"organizationId":"00000000002","keep":true}`, "", nil, 200, "keep 2: true", plan + `,"changed":1}`},
		{"PUT", "/free/keep", `{"organizationId":"00000000002","keep":false}`, "", nil, 200, "keep 2: false", `"changed":0`},
		{"PUT", "/free/keep", `{"organizationId":"00000000002","keep":true}`, "", entity.ErrEmptying, 409, "keep 2: true", "being deleted right now"},
		{"PUT", "/free/keep", `{"organizationId":"00000000002"}`, "", nil, 400, "", "Name an organization"},
		{"POST", "/free/find", `{}`, "", nil, 400, "", `"field":"email"`},
		{"POST", "/free/find", `{"email":"eve"}`, "", entity.ErrNobody, 404, "find eve", "Nobody here has this email address."},
		{"POST", "/free/find", `{"email":"eve"}`, "", errors.New("down"), 500, "find eve", `"code":500`},
	} {
		f := &fake{err: tc.err, body: tc.before}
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
}
