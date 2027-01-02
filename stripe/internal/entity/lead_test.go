// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package entity

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestReasons(t *testing.T) {
	now := time.Unix(1700000000, 0).UTC()
	made, ended, opened := now.Add(-48*time.Hour), now.Add(-24*time.Hour), now.Add(-2*time.Hour)
	day := 24 * time.Hour
	for name, tc := range map[string]struct {
		is   LeadFacts
		want []LeadSince
	}{
		"no plan":                  {LeadFacts{Status: StatusNone, CreatedAt: made}, []LeadSince{{LeadNoPlan, made}}},
		"ended":                    {LeadFacts{Status: StatusEnded, CreatedAt: made, EndedAt: ended}, []LeadSince{{LeadNoPlan, ended}}},
		"the given plan ended":     {LeadFacts{Status: StatusFreeEnded, CreatedAt: made, EndedAt: ended}, []LeadSince{{LeadNoPlan, ended}}},
		"ended, nobody knows when": {LeadFacts{Status: StatusEnded, CreatedAt: made}, []LeadSince{{LeadNoPlan, made}}},
		"the page is over":         {LeadFacts{Status: StatusNone, CreatedAt: made, OpenedAt: opened, PayableUntil: opened.Add(time.Hour)}, []LeadSince{{LeadPayment, opened.Add(time.Hour)}}},
		"nobody knows its end":     {LeadFacts{Status: StatusNone, CreatedAt: made, OpenedAt: opened}, []LeadSince{{LeadPayment, opened}}},
		"the page is open":         {LeadFacts{Status: StatusNone, CreatedAt: made, OpenedAt: opened, CheckoutPlanID: 2, PayableUntil: now.Add(time.Minute)}, []LeadSince{{LeadNoPlan, made}}},
		// Stripe may say yet that it was paid.
		"Stripe was not asked": {LeadFacts{Status: StatusNone, CreatedAt: made, OpenedAt: opened, CheckoutPlanID: 2, PayableUntil: opened.Add(time.Hour)}, []LeadSince{{LeadNoPlan, made}}},
		// That page was paid, or is of another time without a plan.
		"a page before the end":  {LeadFacts{Status: StatusEnded, CreatedAt: made, EndedAt: ended, OpenedAt: ended.Add(-time.Hour)}, []LeadSince{{LeadNoPlan, ended}}},
		"a trial that goes on":   {LeadFacts{Status: StatusTrial, CreatedAt: made, PaidUntil: now.Add(4 * day)}, nil},
		"a trial without an end": {LeadFacts{Status: StatusTrial, CreatedAt: made}, nil},
		"a trial ends":           {LeadFacts{Status: StatusTrial, CreatedAt: made, PaidUntil: now.Add(3 * day)}, []LeadSince{{LeadTrialEnds, now}}},
		"no agent":               {LeadFacts{Status: StatusTrial, CreatedAt: made, BeganAt: ended, Idle: true}, []LeadSince{{LeadTrialIdle, ended}}},
		"no agent, an older row": {LeadFacts{Status: StatusTrial, CreatedAt: made, Idle: true}, []LeadSince{{LeadTrialIdle, made}}},
		"both, the latest first": {LeadFacts{Status: StatusTrial, BeganAt: made, PaidUntil: now.Add(3 * day), Idle: true}, []LeadSince{{LeadTrialEnds, now}, {LeadTrialIdle, made}}},
		"pays":                   {LeadFacts{Status: StatusActive, CreatedAt: made}, nil},
		"has the given plan":     {LeadFacts{Status: StatusFree, CreatedAt: made}, nil},
	} {
		if got := tc.is.Reasons(now); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}

func TestLead(t *testing.T) {
	now := time.Unix(1700000000, 0).UTC()
	l := Lead{OrganizationID: 1, Reasons: []LeadSince{{LeadTrialEnds, now}, {LeadTrialIdle, now.Add(-time.Hour)}}}
	if l.Done() || !l.Since().Equal(now) || !l.Has(LeadTrialIdle) || !l.Has(LeadUnknown) || l.Has(LeadPayment) {
		t.Errorf("%+v", l)
	}
	if l.DoneAt = now; !l.Done() {
		t.Error("it is not done")
	}
	// Something new came since.
	if l.DoneAt = now.Add(-time.Minute); l.Done() {
		t.Error("it is done")
	}
	if none := (Lead{}); !none.Since().IsZero() || none.Has(LeadUnknown) {
		t.Error("one that is not on the list is")
	}
	all := []Lead{{OrganizationID: 3, Reasons: []LeadSince{{LeadNoPlan, now.Add(-time.Hour)}}}, l, {OrganizationID: 2, Reasons: l.Reasons}}
	SortLeads(all)
	if all[0].OrganizationID != 2 || all[1].OrganizationID != 1 || all[2].OrganizationID != 3 {
		t.Errorf("sorted %+v", all)
	}
}

func TestChecksOfWhatAnAdminWrites(t *testing.T) {
	long := strings.Repeat("ä", LeadNoteMost)
	if err := (LeadChange{Note: &long}).Check(); err != nil {
		t.Error(err)
	}
	long += "ä"
	field := func(err error) string {
		var wrong WrongError
		errors.As(err, &wrong)
		return wrong.Field
	}
	if err := (LeadChange{Note: &long}).Check(); field(err) != "note" {
		t.Error(err)
	}
	if err := (LeadChange{}).Check(); err != nil {
		t.Error(err)
	}
	for _, tc := range []struct{ subject, body, field string }{
		{"Hello", "Hi,\n\nhow are you?", ""},
		{" ", "b", "subject"},
		{strings.Repeat("s", LeadSubjectMost+1), "b", "subject"},
		{"Hello\r\nBcc: bob@example.com", "b", "subject"},
		{"s", "\n", "body"},
		{"s", strings.Repeat("b", LeadBodyMost+1), "body"},
	} {
		if err := (Letter{Subject: tc.subject, Body: tc.body}).Check(); field(err) != tc.field {
			t.Errorf("%.20q, %.20q: %v", tc.subject, tc.body, err)
		}
	}
}

func TestFollowUp(t *testing.T) {
	full := FollowUp{Company: "Example Ltd", Address: "1 Example Street", ReplyTo: "help@example.com", AlertTo: "ada@example.com"}
	for _, tc := range []struct {
		with func(*FollowUp)
		on   bool
		says string
	}{
		{func(*FollowUp) {}, true, ""},
		{func(f *FollowUp) { *f = FollowUp{} }, false, ""},
		{func(f *FollowUp) { f.AlertTo = "" }, true, "followUpAlertsTo"},
		{func(f *FollowUp) { f.AlertTo = "ada" }, true, "followUpAlertsTo"},
		{func(f *FollowUp) { f.ReplyTo = "Help <help@example.com>" }, false, "followUpReplyTo"},
		{func(f *FollowUp) { f.Company = strings.Repeat("c", companyMost+1) }, false, "followUpCompany"},
		{func(f *FollowUp) { f.Address = "1 Example Street\nExampletown" }, false, "followUpAddress"},
	} {
		f := full
		tc.with(&f)
		if err := CheckFollowUp(f, tc.on); (err == nil) != (tc.says == "") || err != nil && !strings.Contains(err.Error(), tc.says) {
			t.Errorf("%+v: %v", f, err)
		}
	}
	for _, tc := range []struct {
		f    FollowUp
		want string
	}{
		{full, ""},
		{FollowUp{Address: "a", ReplyTo: "r"}, "Nobody can be written to yet. Set the company's name under Config, and restart the server."},
		{FollowUp{Company: "c"}, "Nobody can be written to yet. Set its postal address and an address for the answers under Config, and restart the server."},
		{FollowUp{Company: " "}, "Nobody can be written to yet. Set the company's name, its postal address and an address for the answers under Config, and restart the server."},
	} {
		if got := tc.f.Lacks(); got != tc.want {
			t.Errorf("%+v lacks %q", tc.f, got)
		}
		if got, want := tc.f.NewsLacks(), strings.Replace(tc.want, "Nobody can be written to", "News cannot be sent", 1); got != want {
			t.Errorf("for news %+v lacks %q", tc.f, got)
		}
	}
	for want, f := range map[string]FollowUp{"c, a": {Company: "c", Address: "a"}, "": {Company: "c"}} {
		if f.Sender() != want || (FollowUp{Address: "a"}).Sender() != "" {
			t.Errorf("%+v is %q", f, f.Sender())
		}
	}
	if (ErrWriteOff{Lacks: "x"}).Error() != "x" {
		t.Error("it does not say why")
	}
}
