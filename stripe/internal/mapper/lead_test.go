// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mapper

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq-pro/stripe/internal/view"
)

var leadNow = time.Unix(1700000000, 0).UTC()

func TestLeadRowToEntity(t *testing.T) {
	began, ends, contacted := leadNow.Add(-time.Hour), leadNow.Add(time.Hour), leadNow.Add(-time.Minute)
	got := LeadRowToEntity(model.LeadRow{OrganizationID: 1, UserID: 2, Status: model.StatusTrial, BeganAt: &began, PaidUntil: &ends, Note: "n", ContactedAt: &contacted, ContactedAdminID: 3, DoneAt: &began, DoneAdminID: 4, Revision: 5}, true, leadNow)
	want := entity.Lead{OrganizationID: 1, UserID: 2, Status: entity.StatusTrial, Note: "n", ContactedAt: contacted, ContactedAdminID: 3, DoneAt: began, DoneAdminID: 4, Revision: 5, TrialEndsAt: ends, Reasons: got.Reasons}
	if !reflect.DeepEqual(got, want) || !got.Has(entity.LeadTrialEnds) || !got.Has(entity.LeadTrialIdle) {
		t.Errorf("got %+v", got)
	}
	// Until when somebody paid is no end of a trial.
	if got := LeadRowToEntity(model.LeadRow{Status: model.StatusEnded, PaidUntil: &ends}, false, leadNow); !got.TrialEndsAt.IsZero() || !got.Has(entity.LeadNoPlan) {
		t.Errorf("ended: %+v", got)
	}
	if LeadTimeToModel(time.Time{}) != nil || !LeadTimeToModel(leadNow).Equal(leadNow) || !LeadTimeToEntity(nil).IsZero() {
		t.Error("a time is another")
	}
}

func TestLeadReasons(t *testing.T) {
	stored := map[model.LeadReason]bool{}
	for _, r := range entity.LeadReasons {
		if LeadReasonToEntity(leadReasonsToView[r]) != r || LeadReasonToStored(r) == 0 {
			t.Errorf("%d has no name or no number", r)
		}
		stored[LeadReasonToStored(r)] = true
	}
	if len(stored) != int(model.LeadReasonLast) {
		t.Errorf("stored as %v", stored)
	}
	for asked, want := range map[[2]string]entity.LeadQuery{{"payment", "3"}: {Reason: entity.LeadPayment, Page: 3}, {"other", "x"}: {Page: 1}, {"", "-2"}: {Page: 1}} {
		if got := LeadQueryToEntity(asked[0], asked[1]); got != want {
			t.Errorf("%v is %+v", asked, got)
		}
	}
	told := LeadToldToModel([]entity.Lead{{OrganizationID: 1, Reasons: []entity.LeadSince{{Reason: entity.LeadPayment}, {Reason: entity.LeadNoPlan}}}, {OrganizationID: 2}}, leadNow)
	if !reflect.DeepEqual(told, []model.LeadTold{{OrganizationID: 1, Reason: model.LeadPayment, CreatedAt: leadNow}, {OrganizationID: 1, Reason: model.LeadNoPlan, CreatedAt: leadNow}}) {
		t.Errorf("told %+v", told)
	}
}

func TestLeadsToView(t *testing.T) {
	lead := entity.Lead{OrganizationID: 1, Organization: "Acme", Name: "Ada", Email: "ada@example.com", Reasons: []entity.LeadSince{{Reason: entity.LeadPayment, Since: leadNow}}, Note: "n", ContactedAt: leadNow, ContactedAdminID: 2, DoneAt: leadNow, DoneAdminID: 3, Unsubscribed: true, Revision: 4}
	got, _ := json.Marshal(LeadsToView(entity.Leads{Leads: []entity.Lead{lead}, Count: 1, Page: 1, Counts: map[entity.LeadReason]int{entity.LeadPayment: 1}, Free: 7, FreeName: "Early", Lacks: "l"}))
	const at = "2023-11-14T22:13:20Z"
	want := `{"organizations":[{"standing":"","id":"00000000001","organization":"Acme","name":"Ada","email":"ada@example.com","since":"` + at + `","reasons":[{"reason":"payment","since":"` + at + `"}],"trialEndsAt":null,"note":"n","contactedAt":"` + at + `","contactedBy":"00000000002","done":true,"doneAt":"` + at + `","doneBy":"00000000003","unsubscribed":true,"revision":4}],` +
		`"count":1,"page":1,"pageSize":50,"reasons":[{"reason":"payment","count":1},{"reason":"noPlan","count":0},{"reason":"trialEnds","count":0},{"reason":"trialIdle","count":0}],"free":7,"freeName":"Early","lacks":"l"}`
	if string(got) != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	// Somebody was done with what was there before.
	lead.DoneAt = leadNow.Add(-time.Hour)
	lead.ContactedAt, lead.ContactedAdminID = time.Time{}, 0
	if got := LeadToView(lead); got.Done || got.DoneAt != nil || got.DoneBy != "" || got.ContactedAt != nil || got.ContactedBy != "" {
		t.Errorf("got %+v", got)
	}
}

func TestLeadRequests(t *testing.T) {
	note, done := "n", true
	if got, ok := LeadChangeToEntity("00000000001", "00000000002", []byte(`{"note":"n","done":true,"contacted":true,"revision":3}`)); !ok || !reflect.DeepEqual(got, entity.LeadChange{OrganizationID: 1, AdminID: 2, Note: &note, Done: &done, Contacted: true, Revision: 3}) {
		t.Errorf("a change: %+v, %v", got, ok)
	}
	if got, ok := LetterToEntity("00000000001", "00000000002", []byte(`{"subject":"s","body":"b","contactedAt":"2023-11-14T22:13:20Z"}`)); !ok || got != (entity.Letter{ID: 1, AdminID: 2, Subject: "s", Body: "b", ContactedAt: leadNow}) {
		t.Errorf("an email: %+v, %v", got, ok)
	}
	_, change := LeadChangeToEntity("1", "2", []byte("{"))
	if _, letter := LetterToEntity("1", "2", []byte("{")); change || letter {
		t.Error("what is no JSON is taken")
	}
	got := LetterToView(entity.Letter{Organization: "Acme", Name: "Ada", Email: "ada@example.com", Subject: "s", Body: "b", ContactedAt: leadNow, ContactedAdminID: 2, Unsubscribed: true})
	if !reflect.DeepEqual(got, view.Letter{Organization: "Acme", Name: "Ada", Email: "ada@example.com", Subject: "s", Body: "b", ContactedAt: &leadNow, ContactedBy: "00000000002", Unsubscribed: true}) {
		t.Errorf("shown as %+v", got)
	}
}

func TestLeadExportToSection(t *testing.T) {
	if got := LeadExportToSection(entity.LeadExport{Leads: []entity.Lead{{OrganizationID: 1}}}); got != nil {
		t.Errorf("of nothing: %s", got)
	}
	got := LeadExportToSection(entity.LeadExport{UnsubscribedAt: leadNow, Leads: []entity.Lead{{OrganizationID: 1, Note: "n", ContactedAt: leadNow, ContactedAdminID: 5}, {OrganizationID: 2}}})
	if want := `{"followUps":[{"organizationId":"00000000001","note":"n","contactedAt":"2023-11-14T22:13:20Z"}],"unsubscribedAt":"2023-11-14T22:13:20Z","unsubscribedBy":"link"}`; string(got) != want {
		t.Errorf("got %s", got)
	}
	p := MailPersonToEntity(model.MailPerson{CreatedAt: leadNow, OnAt: &leadNow, OffAt: &leadNow, OffHow: model.ByAdmin, ContactedAt: &leadNow})
	got = LeadExportToSection(entity.LeadExport{Person: p})
	if want := `{"followUps":[{"contactedAt":"2023-11-14T22:13:20Z"}],"emails":{"since":"2023-11-14T22:13:20Z","turnedOffAt":"2023-11-14T22:13:20Z","turnedOffBy":"admin","turnedOnAt":"2023-11-14T22:13:20Z"}}`; string(got) != want {
		t.Errorf("got %s", got)
	}
}

func TestUnsubscribeStateToPage(t *testing.T) {
	for state, want := range map[entity.UnsubscribeState]struct {
		says   string
		button bool
	}{
		entity.UnsubscribeAsk: {"Unsubscribe from these emails?", true}, entity.UnsubscribeDone: {"You are unsubscribed", false},
		entity.UnsubscribeFailed: {"That did not work", true}, entity.UnsubscribeBadLink: {"This link does not work", false},
	} {
		got := string(UnsubscribeStateToPage(state))
		if !strings.HasPrefix(got, "<!DOCTYPE html>") || !strings.Contains(got, "<h1>"+want.says+"</h1>") || strings.Contains(got, `<form method="post">`) != want.button {
			t.Errorf("%d: %s", state, got)
		}
	}
}

func TestStanding(t *testing.T) {
	for status := range statuses {
		if standingsToView[status] == "" {
			t.Errorf("%d has no name", status)
		}
	}
	for want, l := range map[string]entity.Lead{"subscribed": {OrganizationID: 1, Status: entity.StatusActive}, "person": {UserID: 2}, "": {OrganizationID: 1, Reasons: []entity.LeadSince{{}}}} {
		if got := LeadToView(l); got.Standing != want || got.ID == "" {
			t.Errorf("%+v is %+v", l, got)
		}
	}
}

// Ids are told from names, however they are pasted.
func TestLeadSearchToEntity(t *testing.T) {
	const id, letters = "0000000001A", "AdaLovelace"
	terms := func(text string) []entity.LeadTerm {
		t.Helper()
		body, _ := json.Marshal(view.LeadSearch{Text: text})
		got, ok := LeadSearchToEntity(body)
		if !ok {
			t.Fatalf("%q is refused", text)
		}
		return got.Terms
	}
	n := IDToEntity(id)
	isID, either := entity.LeadTerm{Said: id, ID: n}, entity.LeadTerm{Said: letters, ID: IDToEntity(letters), Text: letters}
	email := entity.LeadTerm{Said: "ada@example.com", Email: "ada@example.com"}
	text := func(s string) entity.LeadTerm { return entity.LeadTerm{Said: s, Text: s} }
	for said, want := range map[string][]entity.LeadTerm{
		"": nil, " , ;\n": nil,
		id:                             {isID},
		id + " " + id + "\r\n" + id:    {isID},
		id + " " + letters:             {isID, either},
		letters:                        {either},
		letters + " King":              {text(letters + " King")},
		"Ada King, ada@example.com":    {text("Ada King"), email},
		"Ada ada@example.com\t" + id:   {email, text("Ada"), isID},
		"@example.com":                 {text("@example.com")},
		"zzzzzzzzzz9":                  {text("zzzzzzzzzz9")},
		"<ada@example.com>; Exa_mple%": {text("<ada@example.com>"), text("Exa_mple%")},
	} {
		if got := terms(said); !reflect.DeepEqual(got, want) {
			t.Errorf("%q is %+v, want %+v", said, got, want)
		}
	}
	if _, ok := LeadSearchToEntity([]byte("{")); ok {
		t.Error("what is no JSON is taken")
	}
	if _, ok := LeadSearchToEntity([]byte(`{"text":"` + strings.Repeat("a", entity.LeadSearchMost+1) + `"}`)); ok {
		t.Error("a whole book is taken")
	}
}

func TestFollowUpViews(t *testing.T) {
	if got, _ := json.Marshal(LeadsFoundToView(entity.LeadsFound{Leads: []entity.Lead{{UserID: 2}}, More: true, Missing: []string{"x"}, Addresses: []entity.LeadAddress{{Email: "a@example.com", Unsubscribed: true}}})); !strings.Contains(string(got), `"more":true,"missing":["x"],"addresses":[{"email":"a@example.com","unsubscribed":true}]`) {
		t.Errorf("found %s", got)
	}
	if got, _ := json.Marshal(SentToView(entity.Sent{})); !strings.Contains(string(got), `"noCopy":[]`) {
		t.Errorf("sent %s", got)
	}
	if got := PreferenceToView(entity.Preference{Offered: true, On: true}); !got.Offered || !got.On {
		t.Errorf("shown as %+v", got)
	}
	for body, want := range map[string][2]bool{`{"on":true}`: {true, true}, `{"on":false}`: {false, true}, `{}`: {}, `{`: {}} {
		if on, ok := PreferenceToEntity([]byte(body)); on != want[0] || ok != want[1] {
			t.Errorf("%s is %v, %v", body, on, ok)
		}
	}
	if got, ok := LeadOffToEntity([]byte(`{"id":"00000000001","email":"a@example.com"}`)); !ok || got != (entity.LeadOff{ID: 1, Email: "a@example.com"}) {
		t.Errorf("off: %+v", got)
	}
}
