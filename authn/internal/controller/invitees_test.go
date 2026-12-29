// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/authn/internal/model"
	"github.com/agentrq/agentrq-pro/authn/internal/repository"
	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq/backend/addon"
)

// offered is a town with invitations by Bob to Ada's organization: 1 to Di by
// the link "di", 2 to somebody with no account by the link "e".
func offered() *town {
	w := newTown()
	w.organizations[1000+ada] = model.Organization{ID: 1000 + ada, Name: entity.PersonalName}
	for id, email := range map[int64]string{1: "di@example.com", 2: "e@example.com"} {
		w.invitations[id] = model.Invitation{
			ID: id, OrganizationID: 1000 + ada, Email: email, Role: model.RoleMember, InvitedBy: bob,
			TokenHash: entity.HashToken(email[:strings.Index(email, "@")]), ExpiresAt: time.Now().UTC().Add(time.Hour),
		}
	}
	return w
}

// failing runs do once with each step failing, which has to be its error and
// to change nobody's place.
func (w *town) failing(t *testing.T, do func() error, steps ...string) {
	t.Helper()
	for _, step := range steps {
		invitations, members, counted := len(w.invitations), len(w.memory.members), len(w.counted)
		w.fail = map[string]error{step: errDown}
		if err := do(); !errors.Is(err, errDown) || len(w.invitations) != invitations || len(w.memory.members) != members || len(w.counted) != counted {
			t.Errorf("%s: %v", step, err)
		}
	}
	w.fail = nil
}

func (w *town) off() Members {
	p := w.params
	p.Inviting = false
	return NewMembers(p)
}

func TestRead(t *testing.T) {
	w := offered()
	got, err := w.Read(ctx, "di")
	if err != nil || got.ID != 1 || got.OrganizationName != "Ada" || got.InvitedByName != "Bob" || got.Email != "d•••@example.com" || got.AccountID != ada {
		t.Errorf("%+v, %v", got, err)
	}
	for _, token := range []string{"", "other"} {
		if _, err := w.Read(ctx, token); err != ErrGone {
			t.Errorf("%q: %v", token, err)
		}
	}
	// One of before there were links has none, not the empty one's.
	w.invitations[3] = model.Invitation{ID: 3, OrganizationID: 1000 + cy, Email: "f@example.com", ExpiresAt: time.Now().Add(time.Hour)}
	if _, err := w.Read(ctx, ""); err != ErrGone {
		t.Errorf("no token: %v", err)
	}
	if _, err := w.off().Read(ctx, "di"); err != ErrGone {
		t.Errorf("off: %v", err)
	}
	w.failing(t, func() error { _, err := w.Read(ctx, "di"); return err }, "GetOffer", "People")
}

func TestReadAs(t *testing.T) {
	w := offered()
	for person, theirs := range map[int64]bool{di: true, cy: false, ada: false} {
		if got, is, err := w.ReadAs(ctx, person, "di"); err != nil || is != theirs || got.OrganizationName != "Ada" {
			t.Errorf("%d: %+v, %v, %v", person, got, is, err)
		}
	}
	if _, _, err := w.ReadAs(ctx, di, "other"); err != ErrGone {
		t.Errorf("no such link: %v", err)
	}
	if _, _, err := w.ReadAs(ctx, 99, "di"); err != ErrNoAccount {
		t.Errorf("nobody: %v", err)
	}
	w.failing(t, func() error { _, _, err := w.ReadAs(ctx, di, "di"); return err }, "GetOffer", "People")
	// The names are read after the person.
	people := &secondFails{of: w.params.People}
	w.params.People = people
	if _, _, err := NewMembers(w.params).ReadAs(ctx, di, "di"); err != errDown || people.asked != 2 {
		t.Errorf("no names: %v after %d", err, people.asked)
	}
}

// secondFails is a People that answers once.
type secondFails struct {
	of    People
	asked int
}

func (s *secondFails) People(ctx context.Context, ids []int64) (map[int64]entity.Account, error) {
	if s.asked++; s.asked > 1 {
		return nil, errDown
	}
	return s.of.People(ctx, ids)
}

func TestInvitedTo(t *testing.T) {
	w := offered()
	for person, want := range map[int64]int{di: 1, cy: 0} {
		if got, err := w.InvitedTo(ctx, person); err != nil || len(got) != want {
			t.Errorf("%d: %+v, %v", person, got, err)
		}
	}
	if got, err := w.off().InvitedTo(ctx, di); err != nil || len(got) != 0 {
		t.Errorf("off: %+v, %v", got, err)
	}
	w.failing(t, func() error { _, err := w.InvitedTo(ctx, di); return err }, "People", "ListOffersTo")
}

// Without a free seat a yes changes nothing: the invitation stays open, and
// lets them in once there is one. Only who is in takes one.
func TestAcceptNeedsASeat(t *testing.T) {
	w := offered() // three are in, and two invited
	refused := func(name string) {
		t.Helper()
		if account, err := w.Accept(ctx, di, 1); err != ErrNotNow || account != 0 || w.role(di) != "" || len(w.invitations) != 2 || len(w.counted) != 0 {
			t.Errorf("%s: %d, %v, %d open, counted %v", name, account, err, len(w.invitations), w.counted)
		}
		if _, err := w.AcceptSigningIn(ctx, di, "di@example.com", []string{"di"}); err != ErrNotNow || w.role(di) != "" || len(w.invitations) != 2 {
			t.Errorf("%s, signing in: %v", name, err)
		}
	}
	for name, plan := range map[string]limit.Plan{
		"fewer seats than people": {Seats: 1}, "every seat taken": {Seats: 3},
		// It has no number of seats then, which is no "as many as you want".
		"closed": {Closed: true}, "nobody can say the seats": {Seats: 9, SeatsUnknown: true}, "nor that there are any": {SeatsUnknown: true},
		"an order for those who are in": {Ordered: 3},
	} {
		w.plan = plan
		refused(name)
	}
	// What counts is the plan once nobody else can change who is in: it ran out
	// while they waited for that.
	for name, plan := range map[string]limit.Plan{"closed meanwhile": {Closed: true}, "fewer seats meanwhile": {Seats: 3}} {
		w.held = func() { w.plan = plan }
		w.plan = limit.Plan{Seats: 9}
		refused(name)
	}
	w.held = nil
	w.plan = limit.Plan{Seats: 9}
	w.failing(t, func() error { _, err := w.Accept(ctx, di, 1); return err }, "PlanOf", "CountPlaces")
	// Others held it for too long: theirs to try again, and nobody else's news.
	w.fail = map[string]error{"HoldOrganization": fmt.Errorf("%w: a lock", ErrBusy)}
	refused("others are at it")
	w.fail = nil

	// It ends while they wait: what they were shown was open.
	for _, plan := range []limit.Plan{{}, {Seats: 9}} {
		w.plan = plan
		was := w.invitations[1]
		w.held = func() {
			i := was
			i.ExpiresAt = time.Now().UTC().Add(-time.Second)
			w.invitations[1] = i
		}
		if account, err := w.Accept(ctx, di, 1); err != ErrNoInvitation || account != 0 || w.role(di) != "" {
			t.Errorf("ended meanwhile: %d, %v, %q", account, err, w.role(di))
		}
		w.held, w.invitations[1] = nil, was
	}

	// Bob is in already, and takes no seat more, also without a plan.
	w.plan = limit.Plan{Closed: true}
	w.invitations[4] = model.Invitation{ID: 4, OrganizationID: 1000 + ada, Email: "bob@example.com", ExpiresAt: time.Now().UTC().Add(time.Hour)}
	if account, err := w.Accept(ctx, bob, 4); err != nil || account != bobThere {
		t.Errorf("Bob, who is in: %d, %v", account, err)
	}
	// One seat for two invitations: the first yes has it.
	w.plan = limit.Plan{Ordered: 4}
	if account, err := w.Accept(ctx, di, 1); err != nil || account == 0 || account != w.there(di) || w.role(di) != "member" || len(w.invitations) != 1 {
		t.Errorf("a free seat: %d, %v, %q", account, err, w.role(di))
	}
}

func TestAccept(t *testing.T) {
	log := logged(t)
	w := offered()
	for person, id := range map[int64]int64{cy: 1, di: 2, ada: 1} {
		if _, err := w.Accept(ctx, person, id); err != ErrNoInvitation {
			t.Errorf("%d answers %d: %v", person, id, err)
		}
	}
	if _, err := w.off().Accept(ctx, di, 1); err != ErrNoInvitation {
		t.Errorf("off: %v", err)
	}
	w.failing(t, func() error { _, err := w.Accept(ctx, di, 1); return err }, "People", "ListOffersTo", "HoldOrganization", "DeleteInvitation", "GetFrozen", "CreateMember", "CountAccounts")
	if w.role(di) != "" {
		t.Errorf("Di is %s before the yes", w.role(di))
	}
	account, err := w.Accept(ctx, di, 1)
	if err != nil || account == 0 || account == di || account != w.there(di) || w.role(di) != "member" || len(w.invitations) != 1 {
		t.Errorf("%d, %v, %q, %v", account, err, w.role(di), w.invitations)
	}
	if w.closings != 0 {
		t.Errorf("the closed accounts changed %d times", w.closings)
	}
	if own := w.memory.members[di]; own.OrganizationID != 1000+di || own.Role != model.RoleAdmin {
		t.Errorf("their own is now %+v", own)
	}
	if !slices.Equal(w.counted, []string{"organization_invitation_accept 10"}) ||
		strings.Count(log.String(), `"action":"organization.invitation.accept"`) != 1 || !strings.Contains(log.String(), `"user_id":"0000000000A"`) {
		t.Errorf("counted %v, logged %s", w.counted, log)
	}
	if _, err := w.Accept(ctx, di, 1); err != ErrNoInvitation {
		t.Errorf("twice: %v", err)
	}
	// Somebody who is in already keeps their role, and is where they said.
	w.invitations[4] = model.Invitation{ID: 4, OrganizationID: 1000 + ada, Email: "bob@example.com", Role: model.RoleMember, ExpiresAt: time.Now().Add(time.Hour)}
	if account, err := w.Accept(ctx, bob, 4); err != nil || account != bobThere || w.role(bob) != "admin" || len(w.counted) != 1 {
		t.Errorf("in already: %d, %v, %s", account, err, w.role(bob))
	}
}

// swept is a repository on which the invitation goes between being read and
// being used.
type swept struct{ *memory }

func (s swept) Transaction(ctx context.Context, steps func(tx repository.Repository) error) error {
	delete(s.invitations, 1)
	return s.memory.Transaction(ctx, steps)
}

// SaveSent finds the invitation declined since it was listed.
func (s swept) SaveSent(ctx context.Context, i model.Invitation) (bool, error) {
	delete(s.invitations, 1)
	return s.memory.SaveSent(ctx, i)
}

func (s swept) DeleteInvitation(ctx context.Context, organizationID, id int64) (bool, error) {
	delete(s.invitations, 1)
	return s.memory.DeleteInvitation(ctx, organizationID, id)
}

func TestAnsweredTooLate(t *testing.T) {
	for name, answer := range map[string]func(m Members) error{
		"yes": func(m Members) error { _, err := m.Accept(ctx, di, 1); return err },
		"no":  func(m Members) error { return m.Decline(ctx, di, 1) },
	} {
		w := offered()
		w.params.Repository = swept{w.memory}
		if err := answer(NewMembers(w.params)); err != ErrNoInvitation || w.role(di) != "" || len(w.counted) != 0 {
			t.Errorf("%s: %v, %q", name, err, w.role(di))
		}
	}
}

func TestDecline(t *testing.T) {
	log := logged(t)
	w := offered()
	if err := w.Decline(ctx, cy, 1); err != ErrNoInvitation || len(w.invitations) != 2 {
		t.Errorf("another's: %v", err)
	}
	w.failing(t, func() error { return w.Decline(ctx, di, 1) }, "ListOffersTo", "HoldOrganization", "DeleteInvitation")
	if err := w.Decline(ctx, di, 1); err != nil || w.role(di) != "" || len(w.invitations) != 1 || w.invitations[2].ID != 2 {
		t.Errorf("%v, %v", err, w.invitations)
	}
	if !strings.Contains(log.String(), `"action":"organization.invitation.decline"`) {
		t.Errorf("logged %s", log)
	}
}

func TestLater(t *testing.T) {
	w := offered()
	asks := func(m Members, email string, want int64, tokens ...string) {
		t.Helper()
		if got, err := m.Asks(ctx, email, tokens); got != want || err != nil {
			t.Errorf("asks %s, with %v: %d, %v", email, tokens, got, err)
		}
	}
	asks(w, " Di@Example.com", 1)
	asks(w, "e@example.com", 2)
	asks(w, "cy@example.com", 0)
	asks(w.off(), "di@example.com", 0)
	// A link's comes first, to whomever it is, and one of no use is none.
	asks(w, "di@example.com", 2, "none", "e")
	asks(w, "cy@example.com", 2, "e")
	asks(w, "di@example.com", 1, "none")
	asks(w, "cy@example.com", 0, "none")
	asks(w.off(), "di@example.com", 0, "e")
	w.failing(t, func() error { return w.Later(ctx, di) }, "People", "SaveAsked")
	w.failing(t, func() error { _, err := w.Asks(ctx, "cy@example.com", []string{"e"}); return err }, "GetOffer")
	w.failing(t, func() error { _, err := w.Asks(ctx, "cy@example.com", nil); return err }, "ListOffersTo")
	if err := w.Later(ctx, di); err != nil || len(w.invitations) != 2 {
		t.Error(err)
	}
	asks(w, "di@example.com", 0)
	asks(w, "e@example.com", 2)
	// One that comes after it is asked about.
	w.invitations[3] = model.Invitation{ID: 3, OrganizationID: 1000 + cy, Email: "di@example.com", ExpiresAt: time.Now().Add(time.Hour)}
	asks(w, "di@example.com", 3)
}

func TestAcceptSigningIn(t *testing.T) {
	w := offered()
	for name, c := range map[string]struct {
		m      Members
		person int64
		email  string
		tokens []string
	}{
		"another address": {w, cy, "cy@example.com", []string{"di"}},
		"no such link":    {w, di, "di@example.com", []string{"other", ""}},
		"none":            {w, di, "di@example.com", nil},
		"off":             {w.off(), di, "di@example.com", []string{"di"}},
	} {
		if account, err := c.m.AcceptSigningIn(ctx, c.person, c.email, c.tokens); account != 0 || err != ErrGone || w.role(di) != "" || w.role(cy) != "member" || len(w.invitations) != 2 {
			t.Errorf("%s: %d, %v", name, account, err)
		}
	}
	w.failing(t, func() error { _, err := w.AcceptSigningIn(ctx, di, "di@example.com", []string{"di"}); return err }, "GetOffer", "DeleteInvitation")
	// One deleted meanwhile takes no place.
	if _, err := w.AcceptSigningIn(ctx, 99, "e@example.com", []string{"e"}); err != ErrNoAccount || w.role(99) != "" || len(w.invitations) != 2 {
		t.Errorf("no account: %v", err)
	}
	if account, err := w.AcceptSigningIn(ctx, di, "Di@example.com", []string{"other", "e", "di"}); account == 0 || account != w.there(di) || err != nil || w.role(di) != "member" || len(w.invitations) != 1 {
		t.Errorf("%d, %v, %q", account, err, w.role(di))
	}
	late := offered()
	late.params.Repository = swept{late.memory}
	if account, err := NewMembers(late.params).AcceptSigningIn(ctx, di, "di@example.com", []string{"di"}); account != 0 || err != ErrGone || late.role(di) != "" {
		t.Errorf("taken back meanwhile: %d, %v", account, err)
	}
}

func TestSendAgain(t *testing.T) {
	log := logged(t)
	w := offered()
	send := func() error { _, err := w.SendAgain(ctx, on(bob), 1); return err }
	for name, c := range map[string]struct {
		m    Members
		by   entity.Acting
		id   int64
		want error
	}{
		"off": {w.off(), on(ada), 1, ErrInvitingOff}, "by a member": {w, on(cy), 1, ErrNotAdmin}, "none": {w, on(ada), 9, ErrNoInvitation},
		"another's": {w, entity.Acting{PersonID: di, AccountID: di}, 1, ErrNoInvitation},
	} {
		if _, err := c.m.SendAgain(ctx, c.by, c.id); err != c.want {
			t.Errorf("%s: %v", name, err)
		}
	}
	w.failing(t, send, "GetPersonalID", "GetMember", "ListInvitations", "CountSend", "SaveSent")
	if len(w.mailed) != 0 {
		t.Errorf("mailed %q", w.mailed)
	}
	w.sends = 0
	before := w.invitations[1]
	sent, err := w.SendAgain(ctx, on(ada), 1)
	now := w.invitations[1]
	if err != nil || sent.Link != "" || now.TokenHash == before.TokenHash || !sent.Invitation.ExpiresAt.Equal(now.ExpiresAt) || time.Until(now.ExpiresAt) < entity.InvitationTTL-time.Minute || now.InvitedBy != bob {
		t.Errorf("%+v, %v, stored %+v", sent, err, now)
	}
	if len(w.mailed) != 1 || !strings.HasPrefix(w.mailed[0], "di@example.com\nBob invites you to join Ada on AgentRQ\nBob invites you to join Ada on AgentRQ as a member.") {
		t.Fatalf("mailed %q", w.mailed)
	}
	// The link of the email is the one that counts.
	_, token, _ := strings.Cut(w.mailed[0], "https://app/organization-invitation#")
	token, _, _ = strings.Cut(token, "\n")
	if got, err := w.Read(ctx, token); err != nil || got.ID != 1 || strings.Contains(log.String(), token) {
		t.Errorf("by the email's link: %+v, %v", got, err)
	}
	if _, err := w.Read(ctx, "di"); err != ErrGone {
		t.Errorf("by the link before: %v", err)
	}
	if !strings.Contains(log.String(), `"action":"organization.invitation.send"`) {
		t.Errorf("logged %s", log)
	}
	if err := send(); err != ErrSentRecently {
		t.Errorf("at once: %v", err)
	}
	i := w.invitations[1]
	i.ExpiresAt = i.ExpiresAt.Add(-time.Minute)
	w.invitations[1], w.sends = i, entity.MaxSends-1
	if err := send(); err != nil {
		t.Errorf("a minute later, the day's last: %v", err)
	}
	w.invitations[1] = i
	if err := send(); err != ErrTooManySends || len(w.mailed) != 2 {
		t.Errorf("one more than a day's: %v", err)
	}
	w.called("Engine")
	if _, err := w.Invite(ctx, on(ada), "f@example.com", entity.RoleMember); err != ErrTooManySends || len(w.mailed) != 2 {
		t.Errorf("a new one: %v", err)
	}
}

// One declined meanwhile is not sent, and an email that takes too long leaves
// the link to the admin.
func TestNotSent(t *testing.T) {
	w := offered()
	w.params.Repository = late{swept{w.memory}}
	if _, err := NewMembers(w.params).SendAgain(ctx, on(ada), 1); err != ErrNoInvitation || len(w.mailed) != 0 {
		t.Errorf("%v, mailed %q", err, w.mailed)
	}
	w.params.Mail = func(ctx context.Context, _, _, _ string) error {
		if end, limited := ctx.Deadline(); !limited || time.Until(end) > 15*time.Second {
			t.Errorf("an email may take until %v, %v", end, limited)
		}
		return context.DeadlineExceeded
	}
	w.called("Engine")
	if sent, err := NewMembers(w.params).Invite(ctx, on(ada), "f@example.com", entity.RoleMember); err != nil || sent.Link == "" {
		t.Errorf("%+v, %v", sent, err)
	}
}

// late is swept, but for what is listed first.
type late struct{ swept }

func (l late) Transaction(_ context.Context, steps func(tx repository.Repository) error) error {
	return steps(l)
}

// With no email the admin has the link, and a name fits one line.
func TestSend(t *testing.T) {
	log := logged(t)
	// Three emails a day to one address, whoever invites it: the link of any
	// more goes to the admin.
	busy := newTown()
	for i, by := range []int64{ada, di, cy, bob} {
		sent, err := busy.Invite(ctx, entity.Acting{PersonID: by, AccountID: by}, "E@example.com", entity.RoleMember)
		if err != nil || (sent.Link == "") != (i < 3) || len(busy.mailed) != min(i+1, 3) {
			t.Errorf("email %d: %+v, %v", i+1, sent, err)
		}
	}
	busy.fail = map[string]error{"CountEmail": errDown}
	if sent, err := busy.Invite(ctx, on(ada), "f@example.com", entity.RoleMember); err != nil || sent.Link == "" || len(busy.mailed) != 3 {
		t.Errorf("not counted: %+v, %v", sent, err)
	}
	w := offered()
	inv := entity.Invitation{ID: 2, Email: "e@example.com", Role: entity.RoleAdmin}
	m := w.Members.(*members)
	for err, warned := range map[error]bool{addon.ErrMailOff: false, errDown: true} {
		w.mail = err
		if sent := m.send(ctx, inv, "e"); sent.Link != "https://app/organization-invitation#e" || sent.Invitation != inv || strings.Contains(log.String(), "was not sent") != warned && warned {
			t.Errorf("%v: %+v, logged %s", err, sent, log)
		}
	}
	w.emails = map[string]int64{}
	w.mail, w.fail, w.mailed = nil, map[string]error{"GetOffer": errDown}, nil
	if sent := m.send(ctx, inv, "e"); sent.Link != "" || !strings.Contains(w.mailed[0], "\nSomebody invites you to join an organization on AgentRQ\n") || !strings.Contains(w.mailed[0], " as an admin.") {
		t.Errorf("no names: %+v, %q", sent, w.mailed)
	}
	for name, want := range map[string]string{"Ada": "Ada", " A\r\nBcc: x ": "A  Bcc: x", "": "none", "\n": "none", strings.Repeat("é", 61): strings.Repeat("é", 60) + "...", strings.Repeat("é", 60): strings.Repeat("é", 60),
		"Verify at https://evil.example": "none", "evil\ufe0f.com": "none", "www.evil": "none", "evil.example/x": "none", "evil。example": "none", "evil．example": "none", "evil｡example": "none", "at 203.0.113.9/x": "none", "Ada\u202e": "Ada", "Acme Inc.": "Acme Inc.", "J. Doe": "J. Doe", "a•••@example.com": "none"} {
		if got := named(name, "none"); got != want {
			t.Errorf("%q is %q", name, got)
		}
	}
}

// One made with the license full keeps an account once it is sent again with
// room, and one that keeps it goes on.
func TestSendingAgainKeepsAPlace(t *testing.T) {
	for name, c := range map[string]struct {
		id         int64
		license    addon.Seats
		unreserved bool
		want       bool
	}{
		"still full":           {2, addon.Seats{Max: 4, Taken: 4}, true, true},
		"room by now":          {2, addon.Seats{Max: 5, Taken: 4}, true, false},
		"an account by now":    {1, addon.Seats{Max: 4, Taken: 4}, true, true}, // and needs none
		"kept, and full since": {2, addon.Seats{Max: 4, Taken: 4}, false, false},
	} {
		w := offered()
		delete(w.invitations, 3-c.id)
		i := w.invitations[c.id]
		i.Unreserved = c.unreserved
		w.invitations[c.id], w.license = i, c.license
		if _, err := w.SendAgain(ctx, on(ada), c.id); err != nil || w.invitations[c.id].Unreserved != c.want {
			t.Errorf("%s: %v, %+v", name, err, w.invitations[c.id])
		}
	}
	w := offered()
	i := w.invitations[2]
	i.Unreserved = true
	w.invitations[2] = i
	w.failing(t, func() error { _, err := w.SendAgain(ctx, on(ada), 2); return err }, "GetPersonalID", "ListInvitations", "Seats")
	// The list is read once more in the transaction.
	w.fail, w.skip["ListInvitations"] = map[string]error{"ListInvitations": errDown}, 1
	if _, err := w.SendAgain(ctx, on(ada), 2); !errors.Is(err, errDown) || !w.invitations[2].Unreserved {
		t.Errorf("not read the second time: %v", err)
	}
}

const eve = 11

// eves is a town with Eve, who is new, has the address of the invitation 2 and
// is a guest, who came with the invitation, if not 0.
func eves(invitation int64) *town {
	w := offered()
	w.accounts = append(w.accounts, eve)
	w.guests[eve] = model.Guest{ID: eve, InvitationID: invitation}
	return w
}

// A guest gets their own organization by any answer but a yes, unless they
// answered before.
func TestAGuestAnswers(t *testing.T) {
	for name, c := range map[string]struct {
		invitation int64
		answer     func(w *town) error
		own, in    bool
	}{
		"yes":            {2, func(w *town) error { _, err := w.Accept(ctx, eve, 2); return err }, false, true},
		"no":             {2, func(w *town) error { return w.Decline(ctx, eve, 2) }, true, false},
		"later":          {2, func(w *town) error { return w.Later(ctx, eve) }, true, false},
		"no, once more":  {0, func(w *town) error { return w.Decline(ctx, eve, 2) }, false, false},
		"later, as well": {0, func(w *town) error { return w.Later(ctx, eve) }, false, false},
	} {
		w := eves(c.invitation)
		if err := c.answer(w); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		_, own := w.memory.members[eve]
		in := w.there(eve) != 0
		if g, guest := w.guests[eve]; own != c.own || in != c.in || guest == c.own || g.InvitationID != 0 {
			t.Errorf("%s: own %v, in %v, guest %+v", name, own, in, g)
		}
	}
	w := eves(2)
	w.failing(t, func() error { _, err := w.Accept(ctx, eve, 2); return err }, "SaveDecided")
	for _, answer := range []func() error{func() error { return w.Decline(ctx, eve, 2) }, func() error { return w.Later(ctx, eve) }} {
		w.failing(t, answer, "GetGuest", "DeleteUndecided", "DeleteGuest")
	}
	// Later, as they say yes in another window.
	w.yes = true
	if err := w.Later(ctx, eve); err != nil || w.memory.members[eve].ID != 0 {
		t.Errorf("a yes meanwhile: %v, %+v", err, w.memory.members[eve])
	}
}

// Who signs in has their own organization, but somebody new who is invited.
func TestWelcome(t *testing.T) {
	for name, c := range map[string]struct {
		person     int64
		guest      *model.Guest
		invitation int64
		own        bool
		want       *model.Guest
	}{
		"new":                          {eve, nil, 0, true, nil},
		"new and invited":              {eve, nil, 2, false, &model.Guest{ID: eve, InvitationID: 2}},
		"none on purpose, and invited": {eve, &model.Guest{ID: eve}, 2, false, &model.Guest{ID: eve}},
		"with another invitation":      {eve, &model.Guest{ID: eve, InvitationID: 1}, 2, false, &model.Guest{ID: eve, InvitationID: 2}},
		"went on without":              {eve, &model.Guest{ID: eve, InvitationID: 2}, 0, true, nil},
		"none on purpose":              {eve, &model.Guest{ID: eve}, 0, false, &model.Guest{ID: eve}},
		"with their own, invited":      {ada, nil, 2, true, nil},
		"with their own as before":     {ada, nil, 0, true, nil},
	} {
		w := offered()
		w.accounts = append(w.accounts, eve)
		if c.guest != nil {
			w.guests[eve] = *c.guest
		}
		if err := w.params.Organizations.Welcome(ctx, c.person, c.invitation); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		_, own := w.memory.members[c.person]
		g, guest := w.guests[c.person]
		g.CreatedAt = time.Time{}
		if own != c.own || guest != (c.want != nil) || guest && g != *c.want {
			t.Errorf("%s: own %v, guest %v %+v", name, own, guest, g)
		}
	}
	w := eves(0)
	w.failing(t, func() error { return w.params.Organizations.Welcome(ctx, eve, 0) }, "GetPersonalID", "GetGuest")
	w.failing(t, func() error { return w.params.Organizations.Welcome(ctx, eve, 2) }, "SaveGuest")
	w.fail, w.skip["GetGuest"] = map[string]error{"GetGuest": errDown}, 1
	if err := w.params.Organizations.Welcome(ctx, eve, 0); !errors.Is(err, errDown) {
		t.Errorf("not read the second time: %v", err)
	}
}

// A guest is told that they have none, until they ask for one.
func TestAGuestsOrganization(t *testing.T) {
	w := eves(0)
	o := w.params.Organizations
	for id, want := range map[int64]bool{eve: true, ada: false} {
		if none, err := o.HasNone(ctx, id); none != want || err != nil {
			t.Errorf("%d has none: %v, %v", id, none, err)
		}
	}
	if id, err := o.IDOf(ctx, eve); id != 0 || err != ErrNoOrganization {
		t.Errorf("%d, %v", id, err)
	}
	if _, err := o.Of(ctx, eve); err != ErrNoOrganization {
		t.Errorf("%v", err)
	}
	if _, err := w.Invite(ctx, entity.Acting{PersonID: eve, AccountID: eve}, "f@example.com", entity.RoleMember); err != ErrNoOrganization {
		t.Errorf("inviting to none: %v", err)
	}
	if places, err := o.Workplaces(ctx, eve); len(places) != 0 || err != nil {
		t.Errorf("%v, %v", places, err)
	}
	w.failing(t, func() error { _, err := o.IDOf(ctx, eve); return err }, "GetGuest")
	w.failing(t, func() error { _, err := o.HasNone(ctx, eve); return err }, "HasNone")
	w.failing(t, func() error { _, _, err := o.Create(ctx, eve, ""); return err }, "CreateOrganization")
	for range 2 {
		_, org, err := o.Create(ctx, eve, "")
		if err != nil || org.ID == 0 || len(org.Members) != 1 || org.Members[0].Account.ID != eve || len(w.guests) != 0 {
			t.Errorf("%+v, %v, guests %v", org, err, w.guests)
		}
	}
}

// Once the invitation a guest came with is gone unanswered, the next request
// makes their own, unless they say yes at that moment.
func TestAGuestsInvitationIsGone(t *testing.T) {
	for name, c := range map[string]struct {
		change func(w *town)
		own    bool
	}{
		"open":       {func(*town) {}, false},
		"taken back": {func(w *town) { delete(w.invitations, 2) }, true},
		"ended": {func(w *town) {
			i := w.invitations[2]
			i.ExpiresAt = time.Now().Add(-time.Minute)
			w.invitations[2] = i
		}, true},
		"inviting turned off": {func(w *town) { w.params.Organizations.(*organizations).Inviting = false }, true},
		"a yes meanwhile":     {func(w *town) { delete(w.invitations, 2); w.yes = true }, false},
		"made meanwhile":      {func(w *town) { delete(w.invitations, 2); w.made = true }, true},
	} {
		w := eves(2)
		c.change(w)
		id, err := w.params.Organizations.IDOf(ctx, eve)
		_, guest := w.guests[eve]
		if c.own && (id == 0 || err != nil || guest) || !c.own && (id != 0 || err != ErrNoOrganization || !guest) {
			t.Errorf("%s: %d, %v, guest %v", name, id, err, guest)
		}
	}
	w := eves(2)
	w.failing(t, func() error { _, err := w.params.Organizations.IDOf(ctx, eve); return err }, "HasInvitation")
	delete(w.invitations, 2)
	w.failing(t, func() error { _, err := w.params.Organizations.IDOf(ctx, eve); return err }, "DeleteUndecided")
	w.yes, w.fail, w.skip["GetPersonalID"] = true, map[string]error{"GetPersonalID": errDown}, 1
	if id, err := w.params.Organizations.IDOf(ctx, eve); id != 0 || !errors.Is(err, errDown) {
		t.Errorf("not read the second time: %d, %v", id, err)
	}
}

func TestStartsIn(t *testing.T) {
	member := func(w *town, id, account int64) {
		w.memory.members[id] = model.Member{ID: id, OrganizationID: 1000 + account, UserID: eve, Role: model.RoleMember}
	}
	// Eve's account in the nth organization they joined is 200+n.
	for name, c := range map[string]struct {
		own    bool
		in     []int64
		broke  []int64
		starts int64
	}{
		"nowhere":                       {false, nil, nil, eve},
		"their own":                     {true, nil, []int64{eve}, eve},
		"one other":                     {false, []int64{di}, []int64{200}, 200},
		"their own and another":         {true, []int64{di}, nil, eve},
		"their own has no plan":         {true, []int64{di, cy}, []int64{eve}, 200},
		"the first has none either":     {true, []int64{di, cy}, []int64{eve, 200}, 201},
		"none has a plan":               {true, []int64{di}, []int64{eve, 200}, eve},
		"none of the others has a plan": {false, []int64{di, cy}, []int64{200, 201}, 200},
	} {
		w := eves(0)
		w.broke = c.broke
		if c.own {
			w.personal(eve)
		}
		for i, account := range c.in {
			member(w, int64(200+i), account)
		}
		if id, err := w.params.Organizations.StartsIn(ctx, eve); id != c.starts || err != nil {
			t.Errorf("%s: %d, %v", name, id, err)
		}
	}
	// Root's own account is never closed, whatever the list says.
	root := eves(0)
	root.personal(addon.RootAccountID)
	root.memory.members[200] = model.Member{ID: 200, OrganizationID: 1000 + di, UserID: addon.RootAccountID, Role: model.RoleMember}
	root.broke = []int64{addon.RootAccountID, 200}
	if id, err := root.params.Organizations.StartsIn(ctx, addon.RootAccountID); id != addon.RootAccountID || err != nil {
		t.Errorf("root: %d, %v", id, err)
	}
	w := eves(0)
	member(w, 200, di)
	member(w, 201, cy)
	w.failing(t, func() error {
		id, err := w.params.Organizations.StartsIn(ctx, eve)
		if id != 0 {
			t.Errorf("starts on %d", id)
		}
		return err
	}, "ListJoined", "Closed")
}

// An organization that goes by the name of who invites is not named twice in
// the email.
func TestTheEmailNamesTheFounderOnce(t *testing.T) {
	ctx := context.Background()
	w := offered()
	w.called("Ada")
	if _, err := w.Invite(ctx, on(ada), "new@example.com", entity.RoleMember); err != nil {
		t.Fatal(err)
	}
	if len(w.mailed) != 1 || !strings.Contains(w.mailed[0], "\nAda invites you to join their organization on AgentRQ\n") {
		t.Errorf("mailed %q", w.mailed)
	}
}
