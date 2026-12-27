// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mapper

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
)

func TestFreeColumns(t *testing.T) {
	now, ends := time.Unix(10, 0).UTC(), time.Unix(20, 0).UTC()
	s := entity.Subscription{OrganizationID: 1, Status: entity.StatusFree, FreeEndsAt: ends, FreeTold: entity.ToldFirst, FreeToldAt: now, Readings: 4}
	want := model.Subscription{OrganizationID: 1, UpdatedAt: now, Status: model.StatusFree, FreeEndsAt: &ends, FreeTold: model.ToldFirst, FreeToldAt: &now, FreeNoticeAt: 20, Readings: 4}
	if got := FreeToModel(s, ends, now); !reflect.DeepEqual(got, want) {
		t.Errorf("stored %+v", got)
	}
	if got := FreeToModel(s, time.Time{}, now); got.FreeNoticeAt != 0 {
		t.Errorf("seen to again at %d", got.FreeNoticeAt)
	}
	if got := EndFreeToModel(entity.EndFree{OrganizationID: 1, Was: ends}); got.OrganizationID != 1 || !got.EndsAt.Equal(ends) {
		t.Errorf("names %+v", got)
	}
	if at := TimeToModel(time.Time{}); at != nil {
		t.Errorf("no time is %v", at)
	}
	// Each of the emails is read as it was stored.
	for told, stored := range toldToModel {
		if toldToEntity[stored] != told {
			t.Errorf("%d is stored as %d, and read as %d", told, stored, toldToEntity[stored])
		}
	}
	if len(toldToModel) != int(entity.ToldEarlier)+1 {
		t.Errorf("%d of the emails can be stored", len(toldToModel))
	}
}

func TestEndFreeRequest(t *testing.T) {
	at := time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)
	for body, want := range map[string]entity.EndFree{
		`{"endsAt":"2027-01-02T03:04:05Z"}`:                       {EndsAt: at},
		`{"endsAt":null,"was":"2027-01-02T03:04:05Z"}`:            {Was: at},
		`{"endsAt":null,"organizationId":"` + IDToView(77) + `"}`: {OrganizationID: 77},
	} {
		if got, ok := EndFreeRequestToEntity([]byte(body)); !ok || got != want {
			t.Errorf("%s: %+v, %v", body, got, ok)
		}
	}
	// None of these may be read as all organizations.
	for _, body := range []string{"{", `{"organizationId":"` + IDToView(0) + `"}`, `{"organizationId":"7"}`, `{"organizationId":"no id"}`} {
		if got, ok := EndFreeRequestToEntity([]byte(body)); ok {
			t.Errorf("%s: %+v", body, got)
		}
	}
	if email, ok := FindRequestToEntity([]byte(`{"email":"ada@example.com"}`)); !ok || email != "ada@example.com" {
		t.Errorf("looks for %q, %v", email, ok)
	}
	for _, body := range []string{"{", "{}"} {
		if _, ok := FindRequestToEntity([]byte(body)); ok {
			t.Errorf("%s names somebody", body)
		}
	}
}

func TestFreePlan(t *testing.T) {
	at := time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)
	all, endings := FreeEndingsToEntity([]model.FreeEnding{{Organizations: 3, Untold: 3}, {EndsAt: &at, Organizations: 2, Untold: 1}})
	if want := []entity.FreeEnding{{EndsAt: at, Organizations: 2, Untold: 1}}; all != 5 || !reflect.DeepEqual(endings, want) {
		t.Errorf("%d of them, %+v", all, endings)
	}
	found := FreeOrganizationsToEntity([]model.FreeOrganization{{ID: 7, Name: "Acme", FreeEndsAt: &at}, {ID: 8, Name: "Borealis"}})
	for want, got := range map[string]any{
		`{"organizations":5,"endings":[{"endsAt":"2027-01-02T03:04:05Z","organizations":2,"untold":1}],"mail":true,"changed":2}`: EndedFreeToView(entity.FreePlan{Organizations: all, Endings: endings, Mail: true}, 2),
		`{"organizations":0,"endings":[],"mail":false}`: FreePlanToView(entity.FreePlan{}),
		`{"organizations":[{"id":"` + IDToView(7) + `","name":"Acme","endsAt":"2027-01-02T03:04:05Z"},{"id":"` + IDToView(8) + `","name":"Borealis"}]}`: FreeOrganizationsToView(found),
	} {
		if b, err := json.Marshal(got); err != nil || string(b) != want {
			t.Errorf("%s, %v, want %s", b, err, want)
		}
	}
	if got := DecidedToView(entity.Plans{Undecided: 1}, 4); got.Decided != 4 || got.Undecided != 1 {
		t.Errorf("decided %+v", got)
	}
}
