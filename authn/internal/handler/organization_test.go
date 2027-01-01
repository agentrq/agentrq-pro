// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package handler

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq-pro/authn/internal/controller"
	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq/backend/addon"
)

// fakeOrganizations lists everyone's own.
type fakeOrganizations struct {
	controller.Organizations
	err error
	// unknown is why nobody can be told whether they can make one.
	unknown error
	// without is theirs that keeps them from making one.
	without entity.Workplace
}

// fakeDeletions answers err to a deletion, and yes to whether there may be
// one, or unread.
type fakeDeletions struct {
	controller.Deletions
	err, unread error
	// stuck fails to let go of a deleted organization.
	stuck error
	asked *[]string
}

func (f fakeDeletions) Forget(_ context.Context, personID int64) error {
	if f.asked != nil {
		*f.asked = append(*f.asked, fmt.Sprint("forget ", personID))
	}
	return f.stuck
}

func (f fakeDeletions) Delete(_ context.Context, by entity.Acting, name string) error {
	*f.asked = append(*f.asked, strings.TrimSpace(fmt.Sprintln("delete", by, name)))
	return f.err
}

func (f fakeDeletions) Deletable(context.Context, entity.Acting) (bool, error) {
	return f.unread == nil, f.unread
}

// fakeMembers answers err to whatever is asked, and keeps what that was.
type fakeMembers struct {
	controller.Members
	err   error
	asked *[]string
}

func (f fakeMembers) ask(what ...any) {
	*f.asked = append(*f.asked, strings.TrimSpace(fmt.Sprintln(what...)))
}

func (f fakeMembers) Organization(_ context.Context, by entity.Acting) (entity.Organization, error) {
	f.ask("organization", by)
	return entity.Organization{
		ID: by.AccountID * 10, Name: "Ada", Plan: entity.PlanLicensed, Inviting: true, Places: entity.Places{In: 1, Invited: 1, Seats: 3},
		Members: []entity.Member{{Account: entity.Account{ID: by.AccountID, Name: "Ada"}, Role: entity.RoleAdmin, Founder: true, JoinedAt: time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)}},
	}, f.err
}

func (f fakeMembers) Invitations(_ context.Context, by entity.Acting) (entity.Invitations, error) {
	f.ask("list", by)
	return entity.Invitations{On: true, Places: entity.Places{In: 1}}, f.err
}

func (f fakeMembers) Invite(_ context.Context, by entity.Acting, email string, role entity.Role) (entity.Sent, error) {
	f.ask("invite", by, email, role)
	return entity.Sent{Invitation: entity.Invitation{ID: 3, Email: email, Role: role}, Link: "https://app/l#t"}, f.err
}

func (f fakeMembers) SendAgain(_ context.Context, by entity.Acting, id int64) (entity.Sent, error) {
	f.ask("send", by, id)
	return entity.Sent{Invitation: entity.Invitation{ID: id}}, f.err
}

func (f fakeMembers) ReadAs(_ context.Context, personID int64, token string) (entity.Invited, bool, error) {
	f.ask("open", personID, token)
	return entity.Invited{ID: 5, OrganizationName: "Ada"}, token == "mine", f.err
}

func (f fakeMembers) InvitedTo(_ context.Context, personID int64) ([]entity.Invited, error) {
	f.ask("invited", personID)
	return nil, f.err
}

func (f fakeMembers) Accept(_ context.Context, personID, id int64) (int64, error) {
	f.ask("accept", personID, id)
	return 7, f.err
}

func (f fakeMembers) Decline(_ context.Context, personID, id int64) error {
	f.ask("decline", personID, id)
	return f.err
}

func (f fakeMembers) Later(_ context.Context, personID int64) error {
	f.ask("later", personID)
	return f.err
}

func (f fakeMembers) TakeBack(_ context.Context, by entity.Acting, id int64) error {
	f.ask("take back", by, id)
	return f.err
}

func (f fakeMembers) Rename(_ context.Context, by entity.Acting, name string) error {
	f.ask("rename", by, name)
	return f.err
}

func (f fakeMembers) SetRole(_ context.Context, by entity.Acting, userID int64, role entity.Role) error {
	f.ask("role", by, userID, role)
	return f.err
}

func (f fakeMembers) Remove(_ context.Context, by entity.Acting, userID int64) error {
	f.ask("remove", by, userID)
	return f.err
}

// fakeWorkspaces answers err to a move, and keeps what was asked.
type fakeWorkspaces struct {
	err   error
	asked *[]string
}

func (f fakeWorkspaces) Move(_ context.Context, by entity.Acting, workspaceID, to int64) error {
	*f.asked = append(*f.asked, fmt.Sprint("move ", by, " ", workspaceID, " to ", to))
	return f.err
}

// fakeAccountMoves answers err to the move of an account, and keeps what was
// asked.
type fakeAccountMoves fakeWorkspaces

func (f fakeAccountMoves) Preview(_ context.Context, by entity.Acting, to int64) (entity.MovePreview, error) {
	*f.asked = append(*f.asked, fmt.Sprint("preview ", by, " to ", to))
	return entity.MovePreview{Name: "Acme"}, f.err
}

func (f fakeAccountMoves) Start(_ context.Context, by entity.Acting, to int64, name string, merges []entity.Merge) error {
	*f.asked = append(*f.asked, fmt.Sprint("start ", by, " to ", to, " ", name, " ", merges))
	return f.err
}

func (f fakeAccountMoves) Status(_ context.Context, by entity.Acting) (entity.MoveStatus, error) {
	*f.asked = append(*f.asked, fmt.Sprint("status ", by))
	return entity.MoveStatus{State: addon.AccountMoveMoved, To: 9}, f.err
}

func (f fakeOrganizations) Create(_ context.Context, personID int64, name string) (int64, entity.Organization, error) {
	return 90 + personID, entity.Organization{ID: 60 + personID, Name: cmp.Or(name, "Personal")}, f.err
}

func (f fakeOrganizations) CanCreate(context.Context, int64) (bool, entity.Workplace, error) {
	return f.without.AccountID == 0, f.without, cmp.Or(f.err, f.unknown)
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
		{"/organizations", nil, http.StatusOK, `{"accounts":[{"accountId":"00000000008","name":"Personal","role":"admin"}],"canCreate":true}`},
		{"/organizations", controller.ErrNoAccount, http.StatusNotFound, `{"error":{"message":"not found","code":404}}`},
		{"/organizations", io.ErrUnexpectedEOF, http.StatusInternalServerError, `{"error":{"message":"internal server error","code":500}}`},
		{"/organization", nil, http.StatusOK, `{"organization":{"id":"00000000018","name":"Ada","plan":"licensed","invitePeople":true,"people":2,"invited":1,"seats":3,"plansUrl":"/settings?tab=addon-stripe-billing","members":[{"userId":"00000000007","name":"Ada","email":"","picture":"","role":"admin","founder":true,"joinedAt":"2027-01-02T03:04:05Z"}],"deletable":true}}`},
		{"/organization", controller.ErrNoAccount, http.StatusNotFound, `{"error":{"message":"not found","code":404}}`},
		{"/organization", io.ErrUnexpectedEOF, http.StatusInternalServerError, `{"error":{"message":"internal server error","code":500}}`},
	} {
		if status, body, _ := answered(t, c.err, http.MethodGet, c.path, ""); status != c.status || body != c.body {
			t.Errorf("%s: %v: answered %d %s", c.path, c.err, status, body)
		}
	}
}

func TestOrganizationsWithoutWhetherOneCanBeMade(t *testing.T) {
	app := fiber.New()
	OrganizationRoutes(OrganizationParams{
		Organizations: fakeOrganizations{unknown: io.ErrUnexpectedEOF},
		PersonID:      func(fiber.Ctx) string { return monoflake.ID(8).String() },
		AccountID:     func(fiber.Ctx) string { return monoflake.ID(8).String() },
		Request:       func(fiber.Ctx) (context.Context, context.CancelFunc) { return context.WithCancel(context.Background()) },
	})(app)
	res, err := app.Test(httptest.NewRequest(http.MethodGet, "/organizations", nil))
	if err != nil || res.StatusCode != http.StatusInternalServerError {
		t.Errorf("answered %v, %v", res, err)
	}
}

func TestOrganizationsWithOneWithoutASubscription(t *testing.T) {
	app := fiber.New()
	OrganizationRoutes(OrganizationParams{
		Organizations: fakeOrganizations{without: entity.Workplace{AccountID: 8, Name: "Acme"}},
		PersonID:      func(fiber.Ctx) string { return monoflake.ID(8).String() },
		AccountID:     func(fiber.Ctx) string { return monoflake.ID(8).String() },
		Request:       func(fiber.Ctx) (context.Context, context.CancelFunc) { return context.WithCancel(context.Background()) },
	})(app)
	res, err := app.Test(httptest.NewRequest(http.MethodGet, "/organizations", nil))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	want := `{"accounts":[{"accountId":"00000000008","name":"Personal","role":"admin"}],"canCreate":false,"unsubscribed":{"accountId":"00000000008","name":"Acme","url":"/settings?tab=addon-stripe-billing"}}`
	if string(body) != want {
		t.Errorf("answered %s", body)
	}
}

// The one that keeps them from it is named where another is refused.
func TestCreateRefusedForOneWithoutASubscription(t *testing.T) {
	status, body, _ := answered(t, controller.Unsubscribed{AccountID: 8, Name: "Acme"}, http.MethodPost, "/organization", `{"name":"Another"}`)
	want := `{"error":{"message":"your organization \"Acme\" has no subscription: subscribe for it, or delete it, before you create another","code":409,"reason":"unsubscribed","url":"/settings?tab=addon-stripe-billing"}}`
	if status != http.StatusConflict || body != want {
		t.Errorf("answered %d %s", status, body)
	}
}

// What is left of a deleted one is let go of before another is made, and none
// is made while it is not.
func TestCreateAfterADeletion(t *testing.T) {
	var asked []string
	app := fiber.New()
	OrganizationRoutes(OrganizationParams{
		Organizations: fakeOrganizations{},
		Deletions:     fakeDeletions{stuck: io.ErrUnexpectedEOF, asked: &asked},
		PersonID:      func(fiber.Ctx) string { return monoflake.ID(8).String() },
		AccountID:     func(fiber.Ctx) string { return monoflake.ID(8).String() },
		Request:       func(fiber.Ctx) (context.Context, context.CancelFunc) { return context.WithCancel(context.Background()) },
	})(app)
	res, err := app.Test(httptest.NewRequest(http.MethodPost, "/organization", nil))
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusInternalServerError || !slices.Equal(asked, []string{"forget 8"}) {
		t.Errorf("%d, asked %v", res.StatusCode, asked)
	}
}

// The name asked for reaches the controller, and the answer says which account
// the new one is.
func TestCreateANamedOrganization(t *testing.T) {
	for body, want := range map[string]struct {
		status int
		answer string
	}{
		`{"name":"Acme"}`: {http.StatusOK, `{"organization":{"id":"00000000016","name":"Acme"`},
		`{`:               {http.StatusUnprocessableEntity, "invalid payload"},
	} {
		app := fiber.New()
		var asked []string
		OrganizationRoutes(OrganizationParams{
			Organizations: fakeOrganizations{},
			Deletions:     fakeDeletions{asked: &asked},
			PersonID:      func(fiber.Ctx) string { return monoflake.ID(8).String() },
			AccountID:     func(fiber.Ctx) string { return monoflake.ID(8).String() },
			Origins:       []string{"https://app.example.com"},
			Request:       func(fiber.Ctx) (context.Context, context.CancelFunc) { return context.WithCancel(context.Background()) },
		})(app)
		req := httptest.NewRequest(http.MethodPost, "/organization", strings.NewReader(body))
		req.Header.Set("X-Requested-With", "fetch")
		res, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		got, _ := io.ReadAll(res.Body)
		if res.StatusCode != want.status || !strings.Contains(string(got), want.answer) {
			t.Errorf("%s: %d %s", body, res.StatusCode, got)
		}
		if want.status == http.StatusOK && !strings.Contains(string(got), `"accountId":"`+monoflake.ID(98).String()+`"`) {
			t.Errorf("no account: %s", got)
		}
	}
}

// Somebody's own is made by themselves, and from this server's page alone.
func TestCreateOrganization(t *testing.T) {
	for _, c := range []struct {
		err    error
		status int
		body   string
	}{
		{nil, http.StatusOK, `{"organization":{"id":"00000000016","name":"Personal"`},
		{controller.ErrNoAccount, http.StatusNotFound, "not found"},
		{io.ErrUnexpectedEOF, http.StatusInternalServerError, "internal server error"},
	} {
		if status, body, _ := answered(t, c.err, http.MethodPost, "/organization", ""); status != c.status || !strings.Contains(body, c.body) {
			t.Errorf("%v: %d %s", c.err, status, body)
		}
	}
}

// answered is what the routes answer person 8 on the account 7, and what they
// asked of the members, when the controllers answer err.
func answered(t *testing.T, err error, method, path, payload string) (status int, body string, asked []string) {
	t.Helper()
	app := fiber.New()
	OrganizationRoutes(OrganizationParams{
		Organizations: fakeOrganizations{err: err},
		Members:       fakeMembers{err: err, asked: &asked},
		Deletions:     fakeDeletions{err: err, asked: &asked},
		Workspaces:    fakeWorkspaces{err: err, asked: &asked},
		AccountMoves:  fakeAccountMoves{err: err, asked: &asked},
		PersonID:      func(fiber.Ctx) string { return monoflake.ID(8).String() },
		AccountID:     func(fiber.Ctx) string { return monoflake.ID(7).String() },
		Request:       func(fiber.Ctx) (context.Context, context.CancelFunc) { return context.WithCancel(context.Background()) },
	})(app)
	r := httptest.NewRequest(method, path, strings.NewReader(payload))
	r.Header.Set("Content-Type", "application/json; charset=utf-8")
	res, failed := app.Test(r)
	if failed != nil {
		t.Fatal(failed)
	}
	out, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(out), asked
}

func TestMembersRoutes(t *testing.T) {
	const invitations, invitation, member = "/organization/invitations", "/organization/invitations/00000000005", "/organization/members/00000000009"
	routes := []struct {
		method, path, payload string
		status                int
		body, asked           string
	}{
		{http.MethodGet, invitations, "", http.StatusOK, `{"invitePeople":true,"people":1,"seats":0,"invitations":[]}`, "list {8 7}"},
		{http.MethodPost, invitations, `{"email":"e@example.com","role":"admin"}`, http.StatusCreated, `{"invitation":{"id":"00000000003","email":"e@example.com","role":"admin","invitedBy":"00000000000","createdAt":"0001-01-01T00:00:00Z","expiresAt":"0001-01-01T00:00:00Z"},"link":"https://app/l#t"}`, "invite {8 7} e@example.com admin"},
		{http.MethodPost, invitation + "/send", "", http.StatusOK, `{"invitation":{"id":"00000000005","email":"","role":"unknown","invitedBy":"00000000000","createdAt":"0001-01-01T00:00:00Z","expiresAt":"0001-01-01T00:00:00Z"}}`, "send {8 7} 5"},
		{http.MethodDelete, invitation, "", http.StatusNoContent, "", "take back {8 7} 5"},
		{http.MethodPut, member, `{"role":"member"}`, http.StatusNoContent, "", "role {8 7} 9 member"},
		{http.MethodPut, "/organization", `{"name":"Acme"}`, http.StatusNoContent, "", "rename {8 7} Acme"},
		{http.MethodDelete, member, "", http.StatusNoContent, "", "remove {8 7} 9"},
		{http.MethodDelete, "/organization/membership", "", http.StatusNoContent, "", "remove {8 7} 8"},
	}
	for _, r := range routes {
		if status, body, asked := answered(t, nil, r.method, r.path, r.payload); status != r.status || body != r.body || !slices.Equal(asked, []string{r.asked}) {
			t.Errorf("%s %s: %d %s, asked %q", r.method, r.path, status, body, asked)
		}
		if status, body, _ := answered(t, io.ErrUnexpectedEOF, r.method, r.path, r.payload); status != http.StatusInternalServerError || strings.Contains(body, "EOF") {
			t.Errorf("%s %s, broken: %d %s", r.method, r.path, status, body)
		}
		if r.payload != "" {
			if status, _, asked := answered(t, nil, r.method, r.path, "{"); status != http.StatusUnprocessableEntity || asked != nil {
				t.Errorf("%s %s, no JSON: %d, asked %q", r.method, r.path, status, asked)
			}
		}
	}
	// Each refusal says why, and one for want of seats where there are more.
	for err, want := range map[error]string{
		controller.ErrNotAdmin:       `403 {"error":{"message":"only an admin of the organization can do this","code":403,"reason":"notAdmin"}}`,
		controller.ErrInvitingOff:    `403 {"error":{"message":"inviting people is off on this server","code":403,"reason":"invitingOff"}}`,
		controller.ErrNotNow:         `409 {"error":{"message":"you can’t join right now: ask the person who invited you whether there is a free seat. Your invitation stays open","code":409,"reason":"notNow"}}`,
		controller.ErrBusy:           `409 {"error":{"message":"somebody else is changing this organization: try again in a moment","code":409,"reason":"busy"}}`,
		controller.ErrNoSeat:         `403 {"error":{"message":"every seat of the organization is taken or invited","code":403,"reason":"noSeat","url":"/settings?tab=addon-stripe-billing"}}`,
		controller.ErrTooManyOpen:    `429 {"error":{"message":"too many invitations are open: take some back, or wait until somebody joins","code":429,"reason":"tooManyInvitations"}}`,
		controller.ErrTooManySends:   `429 {"error":{"message":"the organization has sent as many invitations as it may in a day","code":429,"reason":"tooManyInvitations"}}`,
		controller.ErrSentRecently:   `429 {"error":{"message":"this invitation was sent a moment ago: wait a minute","code":429,"reason":"sentRecently"}}`,
		controller.ErrGone:           `410 {"error":{"message":"this invitation is no longer valid: ask for a new one","code":410,"reason":"invitationGone"}}`,
		controller.ErrEmail:          `422 {"error":{"message":"that is not an email address","code":422,"reason":"email"}}`,
		controller.ErrRole:           `422 {"error":{"message":"a role is admin or member","code":422,"reason":"role"}}`,
		controller.ErrName:           `422 {"error":{"message":"a name is 1 to 60 characters, not Personal or AgentRQ, without a web address or hidden characters","code":422,"reason":"name"}}`,
		controller.ErrUnnamed:        `409 {"error":{"message":"name your organization before you invite anybody","code":409,"reason":"unnamed"}}`,
		controller.ErrAlreadyIn:      `409 {"error":{"message":"this person is in the organization already","code":409,"reason":"alreadyIn"}}`,
		controller.ErrAlreadyInvited: `409 {"error":{"message":"this address is invited already","code":409,"reason":"alreadyInvited"}}`,
		controller.ErrFounder:        `409 {"error":{"message":"the account belongs to this person, who stays its admin","code":409,"reason":"founder"}}`,
		controller.ErrNoMember:       `404 {"error":{"message":"nobody with this id is in the organization","code":404}}`,
		controller.ErrNoInvitation:   `404 {"error":{"message":"no such invitation","code":404}}`,
		controller.ErrNoAccount:      `404 {"error":{"message":"not found","code":404}}`,
	} {
		if status, body, _ := answered(t, err, http.MethodDelete, member, ""); fmt.Sprint(status, " ", body) != want {
			t.Errorf("%v: %d %s", err, status, body)
		}
	}
}

// Each name is one of a route by which somebody goes, or is seen to.
func TestRemovalRoutes(t *testing.T) {
	app := fiber.New()
	OrganizationRoutes(OrganizationParams{})(app)
	var found []string
	for _, r := range app.GetRoutes() {
		if slices.Contains(RemovalRoutes(), r.Name) && r.Method != http.MethodHead {
			found = append(found, r.Method+" "+r.Path)
		}
	}
	slices.Sort(found)
	want := []string{"DELETE /organization/invitations/:id", "DELETE /organization/members/:userId", "DELETE /organization/membership", "GET /organization/invitations",
		"GET /organization/move", "GET /organization/move/:accountId", "POST /organization/move"}
	if !slices.Equal(found, want) {
		t.Errorf("%q, want %q", found, want)
	}
}

// A deletion names what it deletes. Each refusal says why, and one that is no
// answer to the person says nothing of its cause.
func TestDeleteRoute(t *testing.T) {
	status, body, asked := answered(t, nil, http.MethodDelete, "/organization", `{"name":"Personal"}`)
	if status != http.StatusNoContent || body != "" || !slices.Equal(asked, []string{"delete {8 7} Personal"}) {
		t.Errorf("%d %s, asked %q", status, body, asked)
	}
	if status, _, asked := answered(t, nil, http.MethodDelete, "/organization", "{"); status != http.StatusUnprocessableEntity || asked != nil {
		t.Errorf("no JSON: %d, asked %q", status, asked)
	}
	for err, want := range map[error]string{
		controller.ErrNotFounder:   `403 "reason":"notFounder"`,
		controller.ErrOnlyOne:      `409 "reason":"onlyOrganization"`,
		controller.ErrNotAlone:     `409 "reason":"notAlone"`,
		controller.ErrNameNotTyped: `422 "reason":"nameNotTyped"`,
		controller.ErrDeleting:     `409 "reason":"stillDeleting"`,
		io.ErrUnexpectedEOF:        `500 "message":"internal server error"`,
	} {
		code, part, _ := strings.Cut(want, " ")
		if status, body, _ := answered(t, err, http.MethodDelete, "/organization", `{"name":"x"}`); fmt.Sprint(status) != code || !strings.Contains(body, part) || strings.Contains(body, "EOF") {
			t.Errorf("%v: %d %s", err, status, body)
		}
	}
}

// A move takes the person's account in another organization. What the server
// refuses is told as it says it.
func TestMoveWorkspaceRoute(t *testing.T) {
	const path, to = "/organization/workspaces/00000000005/move", `{"accountId":"00000000009"}`
	status, body, asked := answered(t, nil, http.MethodPost, path, to)
	if status != http.StatusNoContent || body != "" || !slices.Equal(asked, []string{"move {8 7} 5 to 9"}) {
		t.Errorf("%d %s, asked %q", status, body, asked)
	}
	if status, _, asked := answered(t, nil, http.MethodPost, path, "{"); status != http.StatusUnprocessableEntity || asked != nil {
		t.Errorf("no JSON: %d, asked %q", status, asked)
	}
	for err, want := range map[error]string{
		controller.ErrSameOrganization:                            `409 "reason":"sameOrganization"`,
		controller.ErrClosedOrganization:                          `409 "reason":"closedOrganization"`,
		controller.ErrNoAccount:                                   `404 "message":"not found"`,
		addon.ErrNotFound:                                         `404 "message":"not found"`,
		&addon.Refusal{Status: 409, Message: "an agent is there"}: `409 "message":"an agent is there","code":409`,
		io.ErrUnexpectedEOF:                                       `500 "message":"internal server error"`,
	} {
		code, part, _ := strings.Cut(want, " ")
		if status, body, _ := answered(t, err, http.MethodPost, path, to); fmt.Sprint(status) != code || !strings.Contains(body, part) || strings.Contains(body, "EOF") {
			t.Errorf("%v: %d %s", err, status, body)
		}
	}
}

// Everything moves from the account worked on, and the rest is asked there.
func TestMoveAccountRoutes(t *testing.T) {
	const path, payload = "/organization/move", `{"accountId":"00000000009","name":"Acme","merges":[{"workspaceId":"00000000005","otherId":"00000000006","name":"api"}]}`
	for _, r := range []struct {
		method, path, payload string
		status                int
		body, asked           string
	}{
		{http.MethodGet, path, "", http.StatusOK, `{"state":"moved","accountId":"00000000009"}`, "status {8 7}"},
		{http.MethodGet, path + "/00000000009", "", http.StatusOK, `{"name":"Acme","refusals":[],"staying":[],"losesGitLab":false,"merges":[],"apart":[]}`, "preview {8 7} to 9"},
		{http.MethodPost, path, payload, http.StatusAccepted, `{"state":"stopping","accountId":"00000000009"}`, "start {8 7} to 9 Acme [{5 6 api 0 false []}]"},
	} {
		if status, body, asked := answered(t, nil, r.method, r.path, r.payload); status != r.status || body != r.body || !slices.Equal(asked, []string{r.asked}) {
			t.Errorf("%s %s: %d %s, asked %q", r.method, r.path, status, body, asked)
		}
		if status, body, _ := answered(t, io.ErrUnexpectedEOF, r.method, r.path, r.payload); status != http.StatusInternalServerError || strings.Contains(body, "EOF") {
			t.Errorf("%s %s, broken: %d %s", r.method, r.path, status, body)
		}
	}
	if status, _, asked := answered(t, nil, http.MethodPost, path, "{"); status != http.StatusUnprocessableEntity || asked != nil {
		t.Errorf("no JSON: %d, asked %q", status, asked)
	}
	for err, want := range map[error]string{
		controller.ErrSameAccount:  `409 "reason":"sameOrganization"`,
		controller.ErrNameNotTyped: `422 "reason":"nameNotTyped"`,
		controller.ErrNoAccount:    `404 "message":"not found"`,
	} {
		code, part, _ := strings.Cut(want, " ")
		if status, body, _ := answered(t, err, http.MethodPost, path, payload); fmt.Sprint(status) != code || !strings.Contains(body, part) {
			t.Errorf("%v: %d %s", err, status, body)
		}
	}
}

// Without knowing whether it can be deleted the tab is not told.
func TestAnOrganizationNotKnownToBeDeletable(t *testing.T) {
	want := `500 {"error":{"message":"internal server error","code":500}}`
	var asked []string
	app := fiber.New()
	OrganizationRoutes(OrganizationParams{
		Organizations: fakeOrganizations{},
		Members:       fakeMembers{asked: &asked},
		Deletions:     fakeDeletions{unread: io.ErrUnexpectedEOF, asked: &asked},
		PersonID:      func(fiber.Ctx) string { return monoflake.ID(8).String() },
		AccountID:     func(fiber.Ctx) string { return monoflake.ID(8).String() },
		Request:       func(fiber.Ctx) (context.Context, context.CancelFunc) { return context.WithCancel(context.Background()) },
	})(app)
	res, err := app.Test(httptest.NewRequest(http.MethodGet, "/organization", nil))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	if got := fmt.Sprint(res.StatusCode, " ", string(body)); got != want {
		t.Errorf("%s, want %s", got, want)
	}
}
