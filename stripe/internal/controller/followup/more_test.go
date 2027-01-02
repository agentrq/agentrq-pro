// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package followup

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq/backend/addon"
)

func bcc(s string) *string { return &s }

// The person has their email whatever becomes of a copy, and sees nothing of it.
func TestCopies(t *testing.T) {
	w := start(t)
	w.organization(t, 10, 110, model.Subscription{Status: model.StatusNone})
	w.controller.Setting.Bcc = "one@example.com, P110@example.com, two@example.com"
	w.noCopy = map[string]error{"one@example.com": down}
	l := hello
	l.Body = "Hi {{name}},\n\nhow are you?"
	got, err := w.Send(ctx, l)
	if err != nil || !slices.Equal(got.NoCopy, []string{"one@example.com"}) || !got.Lead.ContactedAt.Equal(now) || len(w.mails) != 2 {
		t.Fatalf("sent %+v, %v, %d emails", got, err, len(w.mails))
	}
	theirs, copied := w.mails[0], w.mails[1]
	if theirs.DeliverTo != "" || theirs.Unsubscribe == "" || strings.Contains(fmt.Sprint(theirs), "two@") {
		t.Errorf("theirs is %+v", theirs)
	}
	if copied.DeliverTo != "two@example.com" || copied.To != "p110@example.com" || copied.Unsubscribe != "" || copied.Body != "Hi Person,\n\nhow are you?\n" || copied.Body != theirs.Body {
		t.Errorf("the copy is %+v", copied)
	}
	// It is never sent again for that.
	if _, err := w.Send(ctx, l); !errors.Is(err, entity.ErrContacted) || len(w.mails) != 2 {
		t.Errorf("a second time: %v", err)
	}

	// For this one alone it is another, or none.
	for said, want := range map[string]int{"": 1, "three@example.com": 2} {
		w.mails = nil
		l.ContactedAt, l.Bcc = w.at, bcc(said)
		w.at = w.at.Add(time.Minute)
		if got, err := w.Send(ctx, l); err != nil || len(got.NoCopy) != 0 || len(w.mails) != want {
			t.Errorf("%q: %+v, %v, %d emails", said, got, err, len(w.mails))
		}
	}
	// An address that is none is said before anything goes.
	w.mails = nil
	l.ContactedAt, l.Bcc = w.at, bcc("nobody")
	var wrong entity.WrongError
	if _, err := w.Send(ctx, l); !errors.As(err, &wrong) || wrong.Field != "bcc" || len(w.mails) != 0 {
		t.Errorf("sent %v", err)
	}
	if _, err := w.Preview(ctx, l); !errors.As(err, &wrong) || wrong.Field != "bcc" {
		t.Errorf("previewed %v", err)
	}
	// Nothing went to them, and nothing goes to anybody else.
	w.refuses, l.Bcc = down, bcc("three@example.com")
	if _, err := w.Send(ctx, l); !errors.Is(err, entity.ErrNotSent) || len(w.mails) != 0 {
		t.Errorf("not taken: %v", err)
	}
}

func TestNames(t *testing.T) {
	w := start(t)
	w.organization(t, 10, 110, model.Subscription{Status: model.StatusNone})
	w.people[110] = entity.Contact{Name: "Ada Example", Email: "p110@example.com"}
	l := entity.Letter{ID: 10, Subject: "For {{name}}", Body: "Hi {{name}},\n\nhow are you?"}
	if got, err := w.Preview(ctx, l); err != nil || !strings.HasPrefix(got, "For Ada|Hi Ada,\n\nhow are you?\n|") {
		t.Errorf("previewed %q, %v", got, err)
	}
	w.people[110] = entity.Contact{Email: "p110@example.com"}
	if got, err := w.Preview(ctx, entity.Letter{ID: 10, Subject: "s", Body: l.Body}); err != nil || !strings.Contains(got, "|Hi,\n\n") {
		t.Errorf("without a name %q, %v", got, err)
	}
	for field, wrong := range map[string]entity.Letter{
		"subject": {ID: 10, Subject: "{{nam}}", Body: "b"}, "body": {ID: 10, Subject: "s", Body: "{{nam}}"},
	} {
		var why entity.WrongError
		if _, err := w.Preview(ctx, wrong); !errors.As(err, &why) || why.Field != field {
			t.Errorf("previewed %v", err)
		}
		if _, err := w.Send(ctx, wrong); !errors.As(err, &why) || why.Field != field || len(w.mails) != 0 {
			t.Errorf("sent %v", err)
		}
	}
	// Somebody called their organization so.
	must(t, w.db.Exec("UPDATE addon_authn_organizations SET name = '{{other}}' WHERE id = 10").Error)
	got, err := w.Letter(ctx, 10, false)
	must(t, err)
	got.ID = 10
	if _, err := w.Preview(ctx, got); err != nil || !strings.Contains(got.Body, `"((other))"`) {
		t.Errorf("the name of the organization: %q, %v", got.Body, err)
	}
	if _, err := w.Preview(ctx, entity.Letter{ID: 99, Subject: "s", Body: "b"}); !errors.Is(err, entity.ErrNoLead) {
		t.Errorf("to nobody: %v", err)
	}
}

// Somebody on no list is written to only when that is what the admin saw.
func TestWriteToWhoIsFound(t *testing.T) {
	w := start(t)
	w.organization(t, 10, 110, model.Subscription{Status: model.StatusActive})
	w.account(t, 120)
	note := "called"
	for _, id := range []int64{10, 120} {
		l := entity.Letter{ID: id, AdminID: 5, Subject: "Hello", Body: "b", Bcc: bcc("")}
		if _, err := w.Letter(ctx, id, false); !errors.Is(err, entity.ErrNoLead) {
			t.Errorf("%d as if it were listed: %v", id, err)
		}
		if _, err := w.Send(ctx, l); !errors.Is(err, entity.ErrNoLead) {
			t.Errorf("%d who just subscribed: %v", id, err)
		}
		begun, err := w.Letter(ctx, id, true)
		if err != nil || begun.Subject != "" || begun.Body != hi || begun.ID != id || begun.Email == "" {
			t.Errorf("%d begins with %+v, %v", id, begun, err)
		}
		l.Found, w.mails = true, nil
		w.refuses = down
		if _, err := w.Send(ctx, l); !errors.Is(err, entity.ErrNotSent) {
			t.Errorf("%d not taken: %v", id, err)
		}
		if again, err := w.Letter(ctx, id, true); err != nil || !again.ContactedAt.IsZero() {
			t.Errorf("%d is written down as sent: %+v, %v", id, again, err)
		}
		w.refuses = nil
		if got, err := w.Send(ctx, l); err != nil || got.Lead.ID() != id || !got.Lead.ContactedAt.Equal(now) || got.Lead.ContactedAdminID != 5 || len(w.mails) != 1 {
			t.Errorf("%d: %+v, %v", id, got, err)
		}
		if _, err := w.Send(ctx, l); !errors.Is(err, entity.ErrContacted) || len(w.mails) != 1 {
			t.Errorf("%d a second time: %v", id, err)
		}
		if again, err := w.Letter(ctx, id, true); err != nil || !again.ContactedAt.Equal(now) || again.ContactedAdminID != 5 {
			t.Errorf("%d then begins with %+v, %v", id, again, err)
		}
	}
	if got, err := w.Save(ctx, entity.LeadChange{OrganizationID: 10, Note: &note, Revision: 3, Found: true}); err != nil || got.Note != "called" {
		t.Errorf("a note: %+v, %v", got, err)
	}
	if _, err := w.Save(ctx, entity.LeadChange{OrganizationID: 120, Note: &note, Found: true}); !errors.Is(err, entity.ErrNoLead) {
		t.Errorf("a note about a person alone: %v", err)
	}
	// Their export says that they were written to.
	must(t, w.db.Exec("INSERT INTO addon_authn_organizations (id, created_at, updated_at, name, plan) VALUES (11, ?, ?, 'x', 1)", now, now).Error,
		w.db.Exec("INSERT INTO addon_authn_members (id, created_at, organization_id, user_id, role, founded) VALUES (121, ?, 11, 120, 2, false)", now).Error)
	if got, err := w.Export(ctx, 121); err != nil || !got.Person.ContactedAt.Equal(now) {
		t.Errorf("exported %+v, %v", got, err)
	}
	// Root and nobody are not found.
	w.people[addon.RootAccountID] = entity.Contact{Email: "root@example.com"}
	for _, id := range []int64{addon.RootAccountID, 99} {
		if _, err := w.Letter(ctx, id, true); !errors.Is(err, entity.ErrNoLead) {
			t.Errorf("%d: %v", id, err)
		}
	}
}

func TestWriteToAPersonFails(t *testing.T) {
	w := start(t)
	w.account(t, 120)
	l := entity.Letter{ID: 120, Subject: "Hello", Body: "b", Found: true}
	for _, tc := range []struct {
		call   string
		spares int
	}{{"ListFound", 0}, {"ListPersons", 0}, {"ListPeople", 0}, {"HoldPerson", 0}, {"LastContact", 0}, {"ListPeople", 2}, {"SaveContact", 0}} {
		w.fails, w.spares = tc.call, tc.spares
		if _, err := w.Send(ctx, l); !errors.Is(err, down) || len(w.mails) != 0 {
			t.Errorf("%+v: %v", tc, err)
		}
	}
	// Somebody else wrote to them while this one was not taken.
	w.fails, w.refuses = "", down
	w.sending = func() {
		other := now.Add(time.Second)
		must(t, w.Repository.SaveContact(ctx, model.MailPerson{UserID: 120, CreatedAt: now, ContactedAt: &other}))
	}
	if _, err := w.Send(ctx, l); !errors.Is(err, entity.ErrNotSent) {
		t.Errorf("sent: %v", err)
	}
	if got, err := w.Letter(ctx, 120, true); err != nil || !got.ContactedAt.Equal(now.Add(time.Second)) {
		t.Errorf("the other is forgotten: %+v, %v", got, err)
	}
}

func terms(all ...any) entity.LeadSearch {
	var s entity.LeadSearch
	for _, a := range all {
		switch a := a.(type) {
		case int:
			s.Terms = append(s.Terms, entity.LeadTerm{Said: fmt.Sprint(a), ID: int64(a)})
		case string:
			t := entity.LeadTerm{Said: a, Text: a}
			if strings.Contains(a, "@") {
				t = entity.LeadTerm{Said: a, Email: a}
			}
			s.Terms = append(s.Terms, t)
		}
	}
	return s
}

func found(f entity.LeadsFound) []int64 {
	out := []int64{}
	for _, l := range f.Leads {
		out = append(out, l.ID())
	}
	slices.Sort(out)
	return out
}

func TestSearch(t *testing.T) {
	w := start(t)
	w.organization(t, 10, 110, model.Subscription{Status: model.StatusNone})
	w.organization(t, 11, 110, model.Subscription{Status: model.StatusActive})
	w.organization(t, 12, 112, model.Subscription{Status: model.StatusFree})
	w.account(t, 120)
	// 121 is the account of 120 in an organization of 110's.
	must(t, w.db.Exec("INSERT INTO addon_authn_members (id, created_at, organization_id, user_id, role, founded) VALUES (121, ?, 10, 120, 2, false)", now).Error)
	w.people[121] = w.people[120]
	w.people[addon.RootAccountID] = entity.Contact{Name: "root", Email: "root@example.com"}

	for name, tc := range map[string]struct {
		s       entity.LeadSearch
		want    []int64
		missing []string
	}{
		"an organization":           {terms(10), []int64{10}, nil},
		"an account":                {terms(110), []int64{10, 11}, nil},
		"an account elsewhere":      {terms(121), []int64{120}, nil},
		"several ids":               {terms(12, 110, 11, 99, 10), []int64{10, 11, 12}, []string{"99"}},
		"an address in another way": {terms("P110@Example.com"), []int64{10, 11}, nil},
		"a name":                    {terms("PERSON 12"), []int64{120}, nil},
		"an organization's name":    {terms("Org 12"), []int64{12}, nil},
		"everybody's name":          {terms("person"), []int64{10, 11, 12, 120}, nil},
		"root":                      {terms(int(addon.RootAccountID)), []int64{}, []string{"1"}},
		"no such name":              {terms("nobody"), []int64{}, nil},
	} {
		got, err := w.Search(ctx, tc.s)
		if err != nil || !slices.Equal(found(got), tc.want) || !slices.Equal(got.Missing, tc.missing) || got.More || len(got.Addresses) != 0 {
			t.Errorf("%s: %v of %+v, %v", name, found(got), got, err)
		}
	}
	got, err := w.Search(ctx, terms(10, 11, 120))
	must(t, err)
	for _, l := range got.Leads {
		if listed := l.OrganizationID == 10; l.Has(entity.LeadUnknown) != listed || l.Email == "" || (l.Organization == "") != (l.OrganizationID == 0) {
			t.Errorf("shown as %+v", l)
		}
	}

	// An address that nobody has can be taken off too.
	got, err = w.Search(ctx, terms("new@example.com", "p110@example.com"))
	if err != nil || !slices.Equal(got.Addresses, []entity.LeadAddress{{Email: "new@example.com"}}) {
		t.Errorf("found %+v, %v", got, err)
	}
	must(t, w.TakeOff(ctx, entity.LeadOff{Email: " New@example.com "}))
	if got, err := w.Search(ctx, terms("new@example.com")); err != nil || !got.Addresses[0].Unsubscribed {
		t.Errorf("then %+v, %v", got, err)
	}

	var wrong entity.WrongError
	if _, err := w.Search(ctx, entity.LeadSearch{}); !errors.As(err, &wrong) {
		t.Errorf("for nothing: %v", err)
	}
	for _, tc := range []struct {
		call   string
		spares int
	}{{"ListPeopleOf", 0}, {"FindOrganizations", 0}, {"FindPeople", 0}, {"ListPersons", 0}, {"ListFound", 0}, {"ListFound", 1}, {"ListFound", 2}, {"ListFounded", 0}, {"ListPeople", 0}, {"ListRows", 0}, {"ListNames", 0}} {
		w.fails, w.spares = tc.call, tc.spares
		if _, err := w.Search(ctx, terms(10, 110, "new@example.com")); !errors.Is(err, down) {
			t.Errorf("%+v: %v", tc, err)
		}
	}
	w.fails, w.spares = "ListUnsubscribed", 0
	if _, err := w.Search(ctx, terms("new@example.com")); !errors.Is(err, down) {
		t.Errorf("who is unsubscribed: %v", err)
	}
	w.fails, w.unknown = "", down
	if _, err := w.Search(ctx, terms("new@example.com")); !errors.Is(err, down) {
		t.Errorf("the people: %v", err)
	}
	if _, err := w.nobodys(ctx, nil, nil); !errors.Is(err, down) {
		t.Errorf("their addresses: %v", err)
	}
}

func TestSearchFindsTooMany(t *testing.T) {
	w := start(t)
	for id := range int64(entity.LeadFoundMost + 1) {
		w.organization(t, 1000+id, 5000+id, model.Subscription{Status: model.StatusActive})
	}
	if got, err := w.Search(ctx, terms("org")); err != nil || !got.More || len(got.Leads) != entity.LeadFoundMost || got.Leads[0].Name == "" {
		t.Errorf("found %d, more %v, %v", len(got.Leads), got.More, err)
	}
}

// Whoever is named exactly is never cut for the many of a common word.
func TestSearchHasTheExactFirst(t *testing.T) {
	w := start(t)
	w.organization(t, 10, 110, model.Subscription{Status: model.StatusActive})
	w.organization(t, 11, 111, model.Subscription{Status: model.StatusActive})
	must(t, w.db.Exec("UPDATE addon_authn_organizations SET name = 'Else'").Error)
	for id := range int64(entity.LeadFoundMost) {
		w.organization(t, 1000+id, 5000+id, model.Subscription{Status: model.StatusActive})
	}
	got, err := w.Search(ctx, terms("org", "p110@example.com", 11))
	if all := found(got); err != nil || !got.More || len(all) != entity.LeadFoundMost || !slices.Contains(all, 10) || !slices.Contains(all, 11) {
		t.Errorf("found %v, more %v, %v", all, got.More, err)
	}
}

// Two addresses are one only as the unsubscribe has them, and what is said of one
// is what was typed.
func TestSearchForLettersBeyondASCII(t *testing.T) {
	w := start(t)
	must(t, w.TakeOff(ctx, entity.LeadOff{Email: "\u00d6mer@example.com"}))
	got, err := w.Search(ctx, terms("\u00d6mer@Example.com", "\u00f6mer@example.com", "\u00d6MER@example.com"))
	if want := []entity.LeadAddress{{Email: "\u00d6mer@Example.com", Unsubscribed: true}, {Email: "\u00f6mer@example.com"}}; err != nil || !slices.Equal(got.Addresses, want) {
		t.Errorf("found %+v, %v", got.Addresses, err)
	}
}

func TestTakeOff(t *testing.T) {
	w := start(t)
	w.organization(t, 10, 110, model.Subscription{Status: model.StatusActive})
	w.account(t, 120)
	for _, id := range []int64{10, 120} {
		must(t, w.TakeOff(ctx, entity.LeadOff{ID: id}), w.TakeOff(ctx, entity.LeadOff{ID: id}))
		if l, err := w.Letter(ctx, id, true); err != nil || !l.Unsubscribed {
			t.Errorf("%d: %+v, %v", id, l, err)
		}
		if _, err := w.Send(ctx, entity.Letter{ID: id, Subject: "s", Body: "b", Found: true}); !errors.Is(err, entity.ErrUnsubscribed) {
			t.Errorf("%d is written to: %v", id, err)
		}
	}
	if got, err := w.Export(ctx, 110); err != nil || got.UnsubscribedHow != entity.ByAdmin || len(w.counted) != 2 {
		t.Errorf("exported %+v, %v, counted %v", got, err, w.counted)
	}
	w.account(t, 130)
	w.people[130] = entity.Contact{}
	var wrong entity.WrongError
	if err := w.TakeOff(ctx, entity.LeadOff{Email: "nobody"}); !errors.As(err, &wrong) {
		t.Errorf("no address: %v", err)
	}
	for _, id := range []int64{99, 130} {
		if err := w.TakeOff(ctx, entity.LeadOff{ID: id}); !errors.Is(err, entity.ErrNoLead) {
			t.Errorf("%d: %v", id, err)
		}
	}
	w.organization(t, 13, 113, model.Subscription{Status: model.StatusNone})
	w.people[113] = entity.Contact{}
	if err := w.TakeOff(ctx, entity.LeadOff{ID: 13}); !errors.Is(err, entity.ErrNoLead) {
		t.Errorf("an organization of somebody without an address: %v", err)
	}
	w.fails = "CreateUnsubscribe"
	if err := w.TakeOff(ctx, entity.LeadOff{ID: 10}); !errors.Is(err, down) {
		t.Errorf("down: %v", err)
	}
	w.restart()
	w.fails = "GetKey"
	if err := w.TakeOff(ctx, entity.LeadOff{Email: "a@example.com"}); !errors.Is(err, down) {
		t.Errorf("without the key: %v", err)
	}
}

// gets is whether the person gets the news, as AgentRQ asks it.
func (w *world) gets(t *testing.T, id int64) bool {
	t.Helper()
	no, err := w.Refused(ctx, w.Repository, map[int64]string{id: w.people[id].Email, 999: "else@example.com"})
	if must(t, err); len(no) > 1 || len(no) == 1 && no[0] != id {
		t.Fatalf("refused are %v", no)
	}
	return len(no) == 0
}

// The news and our emails are one choice, whichever way it is made.
func TestOneChoice(t *testing.T) {
	w := start(t)
	w.organization(t, 10, 110, model.Subscription{Status: model.StatusNone})
	email := w.people[110].Email
	is := func(when string, on bool) {
		t.Helper()
		if got := w.gets(t, 110); got != on {
			t.Errorf("%s: gets the news: %v", when, got)
		}
	}
	chose := func(on, byLink bool) {
		t.Helper()
		must(t, w.Chose(ctx, 110, email, on, byLink))
	}
	is("at first", true)
	chose(true, false)
	_, err := w.Send(ctx, hello)
	must(t, err, w.Unsubscribe(ctx, w.token(t)))
	is("after our link", false)
	if !slices.Equal(w.noNews, []int64{110}) {
		t.Errorf("the news is off for %v", w.noNews)
	}
	// On again, which AgentRQ writes down itself after this.
	w.at, w.noNews = now.Add(time.Hour), nil
	chose(true, false)
	is("on again", true)
	got, err := w.Export(ctx, 110)
	if p := got.Person; err != nil || !got.UnsubscribedAt.IsZero() || !p.OffAt.Equal(now) || p.OffHow != entity.ByLink || !p.OnAt.Equal(w.at) {
		t.Errorf("kept %+v, %v", got, err)
	}
	again := hello
	again.ContactedAt = now
	if _, err := w.Send(ctx, again); err != nil {
		t.Errorf("written to again: %v", err)
	}
	for byLink, how := range map[bool]entity.Unsubscribing{false: entity.BySettings, true: entity.ByLink} {
		chose(false, byLink)
		chose(false, byLink)
		is("off", false)
		again.ContactedAt = w.at
		if _, err := w.Send(ctx, again); !errors.Is(err, entity.ErrUnsubscribed) {
			t.Errorf("written to all the same: %v", err)
		}
		if got, err := w.Export(ctx, 110); err != nil || got.UnsubscribedHow != how || !got.UnsubscribedAt.Equal(w.at) {
			t.Errorf("kept %+v, %v", got, err)
		}
		chose(true, false)
	}
	chose(false, false)

	for _, call := range []string{"HoldPerson", "ListUnsubscribed", "DeleteUnsubscribe", "ListPeople", "SaveOn"} {
		w.fails = call
		if err := w.Chose(ctx, 110, email, true, false); !errors.Is(err, down) {
			t.Errorf("%s: %v", call, err)
		}
		w.fails = ""
		is("after "+call, false)
	}
	w.fails = "ListUnsubscribed"
	if _, err := w.Refused(ctx, w.Repository, w.addresses()); !errors.Is(err, down) {
		t.Errorf("not known to be unsubscribed: %v", err)
	}
	w.fails = "ListPeople"
	if _, err := w.Export(ctx, 110); !errors.Is(err, down) {
		t.Errorf("an export: %v", err)
	}
	w.restart()
	w.fails = "GetKey"
	if err := w.Chose(ctx, 110, email, true, false); !errors.Is(err, down) {
		t.Errorf("without the key: %v", err)
	}
	if _, err := w.Refused(ctx, w.Repository, w.addresses()); !errors.Is(err, down) {
		t.Errorf("asked without the key: %v", err)
	}

	// Nobody is written to: a no keeps nothing here, and a yes still counts.
	w.fails, w.On = "", false
	chose(true, false)
	is("turned on while off", true)
	chose(false, false)
	is("nothing is kept", true)
	must(t, w.Chose(ctx, 110, "", true, false))
	if w.Offered() {
		t.Error("who signs up is told of it")
	}
}

func (w *world) addresses() map[int64]string {
	out := map[int64]string{}
	for id, p := range w.people {
		out[id] = p.Email
	}
	return out
}

// Whoever had turned the news off before anybody followed up is never written to.
func TestWhoHadSaidNo(t *testing.T) {
	w := start(t)
	w.organization(t, 10, 110, model.Subscription{Status: model.StatusNone})
	w.account(t, 111)
	w.account(t, 112)
	// 112 is another account of 111's address, and never chose: the no counts.
	must(t, w.db.Exec("UPDATE addon_authn_users SET email = ? WHERE id = 112", strings.ToUpper(w.people[111].Email)).Error)
	w.noNews = []int64{110, 111, 999}
	if _, err := w.Send(ctx, hello); !errors.Is(err, entity.ErrUnsubscribed) || len(w.mails) != 0 {
		t.Errorf("written to: %v", err)
	}
	if w.gets(t, 110) || w.gets(t, 111) {
		t.Error("a no was not taken over")
	}
	// Turned on there it is on, and stays so.
	must(t, w.Chose(ctx, 112, w.people[111].Email, true, false), w.carry(ctx))
	if !w.gets(t, 111) {
		t.Error("the no of another account undid a yes")
	}
	w.at = now.Add(time.Hour)
	w.round(ctx)
	if got, err := w.Export(ctx, 110); err != nil || got.UnsubscribedHow != entity.ByNews || !got.UnsubscribedAt.Equal(now) {
		t.Errorf("kept %+v, %v", got, err)
	}
	// Every fault leaves them out.
	must(t, w.db.Exec("DELETE FROM addon_stripe_unsubscribes").Error)
	for _, call := range []string{"ListAddresses", "ListUnsubscribed", "GetKey", "HoldPerson", "ListPeople"} {
		w.restart()
		w.fails = call
		if err := w.carry(ctx); !errors.Is(err, down) {
			t.Errorf("%s: %v", call, err)
		}
	}
	w.fails = ""
	must(t, w.db.Exec("DELETE FROM addon_stripe_unsubscribes").Error)
	w.fails = "CreateUnsubscribe"
	if err := w.carry(ctx); !errors.Is(err, down) {
		t.Errorf("not written down: %v", err)
	}
	w.fails, w.newsDown = "", down
	if _, err := w.Send(ctx, hello); !errors.Is(err, down) || len(w.mails) != 0 {
		t.Errorf("written to without knowing: %v", err)
	}
}

// Whoever turns the emails on is not taken off by the setting as it was before,
// which AgentRQ saves only after it has asked here.
func TestTurnedOnJustNow(t *testing.T) {
	w := start(t)
	w.organization(t, 10, 110, model.Subscription{Status: model.StatusNone})
	email := w.people[110].Email
	for _, wasKnown := range []bool{false, true} {
		w.noNews = []int64{110}
		must(t, w.db.Exec("DELETE FROM addon_stripe_unsubscribes").Error, w.db.Exec("DELETE FROM addon_stripe_mail_people").Error)
		if wasKnown {
			must(t, w.carry(ctx))
		}
		must(t, w.Chose(ctx, 110, email, true, false), w.carry(ctx))
		if !w.gets(t, 110) {
			t.Errorf("known before %v: off again", wasKnown)
		}
		// It was never saved: then the setting is what counts.
		w.at = now.Add(justNow)
		if must(t, w.carry(ctx)); w.gets(t, 110) {
			t.Errorf("known before %v: on, and the setting says off", wasKnown)
		}
		w.at = now
	}
	// What was written down before stays where nothing was off.
	w.noNews = nil
	must(t, w.Chose(ctx, 110, email, true, false), w.Chose(ctx, 110, email, true, false))
	if got, err := w.Export(ctx, 110); err != nil || got.Person.OffHow != entity.ByNews || got.Person.OffAt.IsZero() || got.Person.OnAt.IsZero() {
		t.Errorf("kept %+v, %v", got.Person, err)
	}
}

// An admin's and the link's hold for the news too, or are said to have failed.
func TestNoNewsAfterTakeOff(t *testing.T) {
	w := start(t)
	w.account(t, 110)
	off := entity.LeadOff{Email: strings.ToUpper(w.people[110].Email)}
	w.newsDown = down
	if err := w.TakeOff(ctx, off); !errors.Is(err, down) {
		t.Errorf("the news stayed on: %v", err)
	}
	w.newsDown, w.fails = nil, "ListAddresses"
	if err := w.TakeOff(ctx, off); !errors.Is(err, down) {
		t.Errorf("nobody knows whose it is: %v", err)
	}
	w.fails = ""
	if must(t, w.TakeOff(ctx, off)); !slices.Equal(w.noNews, []int64{110}) {
		t.Errorf("off for %v", w.noNews)
	}
}

// Who can be written to is written down, as they come.
func TestBegin(t *testing.T) {
	w := start(t)
	w.account(t, 110)
	w.round(ctx)
	w.at = now.Add(time.Hour)
	w.account(t, 111)
	w.round(ctx)
	got, err := w.Repository.ListPeople(ctx, 110, 111)
	if err != nil || !got[110].CreatedAt.Equal(now) || !got[111].CreatedAt.Equal(w.at) {
		t.Errorf("began %+v, %v", got, err)
	}
	w.controller.Setting.Company = ""
	w.account(t, 112)
	w.round(ctx)
	if got, err := w.Repository.ListPeople(ctx, 112); err != nil || len(got) != 0 {
		t.Errorf("before it is set up: %+v, %v", got, err)
	}
}
