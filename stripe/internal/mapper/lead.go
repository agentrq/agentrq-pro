// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mapper

import (
	"encoding/json"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq-pro/stripe/internal/view"
)

var leadReasonsToModel = map[entity.LeadReason]model.LeadReason{
	entity.LeadNoPlan: model.LeadNoPlan, entity.LeadPayment: model.LeadPayment, entity.LeadTrialEnds: model.LeadTrialEnds, entity.LeadTrialIdle: model.LeadTrialIdle,
}

var leadReasonsToView = map[entity.LeadReason]string{
	entity.LeadNoPlan: "noPlan", entity.LeadPayment: "payment", entity.LeadTrialEnds: "trialEnds", entity.LeadTrialIdle: "trialIdle",
}

// LeadReasonToEntity is a reason as the API has it, LeadUnknown for none.
func LeadReasonToEntity(s string) entity.LeadReason {
	for r, v := range leadReasonsToView {
		if v == s {
			return r
		}
	}
	return entity.LeadUnknown
}

// LeadRowToEntity is a row as it is worked on at now. idle is whether it is known
// that no agent of it ever connected.
func LeadRowToEntity(m model.LeadRow, idle bool, now time.Time) entity.Lead {
	status := StatusToEntity(m.Status)
	out := entity.Lead{
		OrganizationID: m.OrganizationID, UserID: m.UserID, Status: status, Note: m.Note, Revision: m.Revision,
		ContactedAt: timeToEntity(m.ContactedAt), DoneAt: timeToEntity(m.DoneAt), ContactedAdminID: m.ContactedAdminID, DoneAdminID: m.DoneAdminID,
		Reasons: entity.LeadFacts{
			Status: status, CreatedAt: m.CreatedAt, BeganAt: timeToEntity(m.BeganAt), EndedAt: timeToEntity(m.EndedAt), PaidUntil: timeToEntity(m.PaidUntil),
			PayableUntil: timeToEntity(m.PayableUntil), OpenedAt: timeToEntity(m.OpenedAt), CheckoutPlanID: m.CheckoutPlanID, Idle: idle,
		}.Reasons(now),
	}
	if status == entity.StatusTrial {
		out.TrialEndsAt = timeToEntity(m.PaidUntil)
	}
	return out
}

// LeadTimeToModel is a time of a lead as stored; null for zero.
func LeadTimeToModel(t time.Time) *time.Time { return timeToModel(t) }

// LeadTimeToEntity is one as it is worked on.
func LeadTimeToEntity(t *time.Time) time.Time { return timeToEntity(t) }

// LeadToldToModel are the rows of what the admin is told of at now.
func LeadToldToModel(all []entity.Lead, now time.Time) []model.LeadTold {
	var out []model.LeadTold
	for _, l := range all {
		for _, r := range l.Reasons {
			out = append(out, model.LeadTold{OrganizationID: l.OrganizationID, Reason: leadReasonsToModel[r.Reason], CreatedAt: now})
		}
	}
	return out
}

// LeadReasonToStored is a reason as stored.
func LeadReasonToStored(r entity.LeadReason) model.LeadReason { return leadReasonsToModel[r] }

// LeadQueryToEntity is what of the list is asked for.
func LeadQueryToEntity(reason, page string) entity.LeadQuery {
	n, _ := strconv.Atoi(page)
	return entity.LeadQuery{Reason: LeadReasonToEntity(reason), Page: max(n, 1)}
}

// LeadsToView is a page of the list, for the API.
func LeadsToView(l entity.Leads) view.Leads {
	out := view.Leads{Organizations: make([]view.Lead, len(l.Leads)), Count: l.Count, Page: l.Page, PageSize: entity.LeadPage, Reasons: make([]view.LeadCount, len(entity.LeadReasons)), Free: l.Free, FreeName: l.FreeName, Lacks: l.Lacks}
	for i, lead := range l.Leads {
		out.Organizations[i] = LeadToView(lead)
	}
	for i, r := range entity.LeadReasons {
		out.Reasons[i] = view.LeadCount{Reason: leadReasonsToView[r], Count: l.Counts[r]}
	}
	return out
}

// LeadToView is one of them.
func LeadToView(l entity.Lead) view.Lead {
	out := view.Lead{
		ID: idToView(l.ID()), Organization: l.Organization, Name: l.Name, Email: l.Email, Since: l.Since(), Reasons: make([]view.LeadReason, len(l.Reasons)),
		TrialEndsAt: timeToModel(l.TrialEndsAt), Note: l.Note, ContactedAt: timeToModel(l.ContactedAt), ContactedBy: idToView(l.ContactedAdminID), Done: l.Done(), Unsubscribed: l.Unsubscribed, Revision: l.Revision,
	}
	for i, r := range l.Reasons {
		out.Reasons[i] = view.LeadReason{Reason: leadReasonsToView[r.Reason], Since: r.Since}
	}
	if len(l.Reasons) == 0 {
		out.Standing = standingsToView[l.Status]
		if l.OrganizationID == 0 {
			out.Standing = "person"
		}
	}
	if l.Done() {
		out.DoneAt, out.DoneBy = timeToModel(l.DoneAt), idToView(l.DoneAdminID)
	}
	return out
}

// standingsToView is where an organization stands that is on no list.
var standingsToView = map[entity.Status]string{
	entity.StatusUnknown: "undecided", entity.StatusNone: "noPlan", entity.StatusFree: "free", entity.StatusTrial: "trial", entity.StatusActive: "subscribed",
	entity.StatusPastDue: "pastDue", entity.StatusUnpaid: "unpaid", entity.StatusEnded: "ended", entity.StatusFreeEnded: "freeEnded",
}

// idToView is an id as the API has it, "" for none.
func idToView(id int64) string {
	if id == 0 {
		return ""
	}
	return monoflake.ID(id).String()
}

// IDToEntity is an id of the API's, 0 for none.
func IDToEntity(id string) int64 { return monoflake.IDFromBase62(id).Int64() }

// LeadChangeToEntity is what an admin writes down about the organization id;
// false for what is no JSON.
func LeadChangeToEntity(id, admin string, body []byte) (entity.LeadChange, bool) {
	var rq view.LeadChange
	if json.Unmarshal(body, &rq) != nil {
		return entity.LeadChange{}, false
	}
	return entity.LeadChange{OrganizationID: IDToEntity(id), AdminID: IDToEntity(admin), Note: rq.Note, Done: rq.Done, Contacted: rq.Contacted, Revision: rq.Revision, Found: rq.Found}, true
}

// LetterToEntity is an email to the one of id, as an admin
// wrote it; false for what is no JSON.
func LetterToEntity(id, admin string, body []byte) (entity.Letter, bool) {
	var rq view.Letter
	if json.Unmarshal(body, &rq) != nil {
		return entity.Letter{}, false
	}
	return entity.Letter{ID: IDToEntity(id), AdminID: IDToEntity(admin), Subject: rq.Subject, Body: rq.Body, Bcc: rq.Bcc, ContactedAt: timeToEntity(rq.ContactedAt), Found: rq.Found}, true
}

// LetterToView is the email to begin with.
func LetterToView(l entity.Letter) view.Letter {
	return view.Letter{Organization: l.Organization, Name: l.Name, Email: l.Email, Subject: l.Subject, Body: l.Body, Bcc: l.Bcc, ContactedAt: timeToModel(l.ContactedAt), ContactedBy: idToView(l.ContactedAdminID), Unsubscribed: l.Unsubscribed}
}

// SentToView is the one that was written to, and who got no copy.
func SentToView(s entity.Sent) view.Sent {
	return view.Sent{Lead: LeadToView(s.Lead), NoCopy: append([]string{}, s.NoCopy...)}
}

var unsubscribingsToEntity = map[model.Unsubscribing]entity.Unsubscribing{model.ByLink: entity.ByLink, model.BySettings: entity.BySettings, model.ByAdmin: entity.ByAdmin}

var unsubscribingsToView = map[entity.Unsubscribing]string{entity.ByLink: "link", entity.BySettings: "settings", entity.ByAdmin: "admin"}

// UnsubscribingToEntity is how somebody was unsubscribed, as it is worked on.
func UnsubscribingToEntity(u model.Unsubscribing) entity.Unsubscribing {
	return unsubscribingsToEntity[u]
}

// MailPersonToEntity is what is kept of a person, as it is worked on.
func MailPersonToEntity(p model.MailPerson) entity.MailPerson {
	return entity.MailPerson{BeganAt: p.CreatedAt, OffAt: timeToEntity(p.OffAt), OnAt: timeToEntity(p.OnAt), OffHow: UnsubscribingToEntity(p.OffHow), ContactedAt: timeToEntity(p.ContactedAt)}
}

// PreferenceToView is whether a person gets the admins' emails, for the API.
func PreferenceToView(p entity.Preference) view.Preference {
	return view.Preference{Offered: p.Offered, On: p.On}
}

// PreferenceToEntity is what they chose; false for what does not say it.
func PreferenceToEntity(body []byte) (on, ok bool) {
	var rq view.PreferenceChange
	if json.Unmarshal(body, &rq) != nil || rq.On == nil {
		return false, false
	}
	return *rq.On, true
}

// LeadOffToEntity is whom an admin takes off; false for what is no JSON.
func LeadOffToEntity(body []byte) (entity.LeadOff, bool) {
	var rq view.LeadOff
	err := json.Unmarshal(body, &rq)
	return entity.LeadOff{ID: IDToEntity(rq.ID), Email: rq.Email}, err == nil
}

// LeadsFoundToView is what a search found.
func LeadsFoundToView(f entity.LeadsFound) view.LeadsFound {
	out := view.LeadsFound{Organizations: make([]view.Lead, len(f.Leads)), More: f.More, Missing: append([]string{}, f.Missing...), Addresses: make([]view.LeadAddress, len(f.Addresses))}
	for i, l := range f.Leads {
		out.Organizations[i] = LeadToView(l)
	}
	for i, a := range f.Addresses {
		out.Addresses[i] = view.LeadAddress{Email: a.Email, Unsubscribed: a.Unsubscribed}
	}
	return out
}

// idLength is how long every id of the API's is.
const idLength = 11

// LeadSearchToEntity is what an admin looks for; false for what is no JSON or far
// too long. Ids and addresses stand alone, and what is left between two commas or
// on a line is a name.
func LeadSearchToEntity(body []byte) (entity.LeadSearch, bool) {
	var rq view.LeadSearch
	if json.Unmarshal(body, &rq) != nil || len(rq.Text) > entity.LeadSearchMost {
		return entity.LeadSearch{}, false
	}
	var out entity.LeadSearch
	known := map[entity.LeadTerm]bool{}
	add := func(t entity.LeadTerm) {
		if !known[t] {
			known[t] = true
			out.Terms = append(out.Terms, t)
		}
	}
	for _, part := range strings.FieldsFunc(rq.Text, func(r rune) bool { return strings.ContainsRune(",;\r\n\t", r) }) {
		var name []string
		ids := true
		for _, word := range strings.Fields(part) {
			a, err := mail.ParseAddress(word)
			switch {
			case err == nil && a.Address == word:
				add(entity.LeadTerm{Said: word, Email: word})
			case isID(word) && strings.ContainsAny(word, "0123456789"):
				add(entity.LeadTerm{Said: word, ID: IDToEntity(word)})
			default:
				name, ids = append(name, word), ids && isID(word)
			}
		}
		if !ids {
			name = []string{strings.Join(name, " ")}
		}
		for _, word := range name {
			t := entity.LeadTerm{Said: word, Text: word}
			// A word of letters alone may be either.
			if ids {
				t.ID = IDToEntity(word)
			}
			add(t)
		}
	}
	return out, true
}

func isID(s string) bool {
	return len(s) == idLength && IDToEntity(s) > 0 && idToView(IDToEntity(s)) == s
}

// LeadExportVersion is the shape of LeadExportToSection's JSON.
const LeadExportVersion = 1

// LeadExportToSection is what is kept of a person here, for the export of their
// data; nil for nothing.
func LeadExportToSection(e entity.LeadExport) json.RawMessage {
	out := view.LeadExport{UnsubscribedAt: timeToModel(e.UnsubscribedAt), FollowUps: []view.LeadExported{}}
	for _, l := range e.Leads {
		if l.Note != "" || !l.ContactedAt.IsZero() || !l.DoneAt.IsZero() {
			out.FollowUps = append(out.FollowUps, view.LeadExported{OrganizationID: idToView(l.OrganizationID), Note: l.Note, ContactedAt: timeToModel(l.ContactedAt), DoneAt: timeToModel(l.DoneAt)})
		}
	}
	if p := e.Person; !p.ContactedAt.IsZero() {
		out.FollowUps = append(out.FollowUps, view.LeadExported{ContactedAt: timeToModel(p.ContactedAt)})
	}
	if p := e.Person; !p.BeganAt.IsZero() {
		out.Emails = &view.MailPersonExported{Since: p.BeganAt, TurnedOnAt: timeToModel(p.OnAt), TurnedOffAt: timeToModel(p.OffAt)}
		if !p.OffAt.IsZero() {
			out.Emails.TurnedOffBy = unsubscribingsToView[p.OffHow]
		}
	}
	if out.UnsubscribedAt != nil {
		out.UnsubscribedBy = unsubscribingsToView[e.UnsubscribedHow]
	}
	if len(out.FollowUps) == 0 && out.UnsubscribedAt == nil && out.Emails == nil {
		return nil
	}
	// Nothing in it can fail.
	data, _ := json.Marshal(out)
	return data
}
