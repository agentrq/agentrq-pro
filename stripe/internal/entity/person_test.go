// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package entity

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestCheckBcc(t *testing.T) {
	for said, want := range map[string][]string{
		"": nil, " , ": nil, "a@example.com": {"a@example.com"}, "a@example.com, b@example.com;c@example.com\nA@Example.com": {"a@example.com", "b@example.com", "c@example.com"},
	} {
		if got, err := CheckBcc(said); err != nil || !slices.Equal(got, want) {
			t.Errorf("%q is %v, %v", said, got, err)
		}
	}
	for said, want := range map[string]string{
		"nobody": "addresses alone", "Ada <a@example.com>": "addresses alone", "a@example.com\r\nBcc:b": "addresses alone",
		"a@x.y,b@x.y,c@x.y,d@x.y,e@x.y,f@x.y": "at most 5",
	} {
		var wrong WrongError
		if _, err := CheckBcc(said); !errors.As(err, &wrong) || wrong.Field != "bcc" || !strings.Contains(wrong.Text, want) {
			t.Errorf("%q: %v", said, err)
		}
	}
	if err := CheckFollowUp(FollowUp{Bcc: "nobody"}, false); err == nil || !strings.Contains(err.Error(), "followUpBcc") {
		t.Errorf("a setting with none: %v", err)
	}
}

func TestChecksOfASearch(t *testing.T) {
	for n, want := range map[int]string{0: "Type", 1: "", LeadTermsMost: "", LeadTermsMost + 1: "at most 100"} {
		if err := (LeadSearch{Terms: make([]LeadTerm, n)}).Check(); (err == nil) != (want == "") || err != nil && !strings.Contains(err.Error(), want) {
			t.Errorf("%d: %v", n, err)
		}
	}
	for _, tc := range []struct {
		who LeadOff
		ok  bool
	}{{LeadOff{ID: 1}, true}, {LeadOff{Email: "a@example.com"}, true}, {LeadOff{Email: "a@"}, false}, {LeadOff{}, false}} {
		if err := tc.who.Check(); (err == nil) != tc.ok {
			t.Errorf("%+v: %v", tc.who, err)
		}
	}
	if (Lead{OrganizationID: 1, UserID: 2}).ID() != 1 || (Lead{UserID: 2}).ID() != 2 {
		t.Error("an id is another's")
	}
}
