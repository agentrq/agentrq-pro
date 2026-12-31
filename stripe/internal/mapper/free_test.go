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
	which, dates := EndFreeToModel(entity.EndFree{OrganizationID: 1, Was: ends, WasDeletes: now, EndsAt: now, DeletesAt: ends})
	if want := (model.FreeWhich{OrganizationID: 1, FreeDates: model.FreeDates{EndsAt: &ends, DeletesAt: &now}}); !reflect.DeepEqual(which, want) || !reflect.DeepEqual(dates, model.FreeDates{EndsAt: &now, DeletesAt: &ends}) {
		t.Errorf("names %+v, and sets %+v", which, dates)
	}
	// The end keeps what is to become of the data, and when they were first told.
	s.Status, s.EndedAt, s.FreeEndsAt, s.FreeDeletesAt, s.FreeDeletesTold = entity.StatusFreeEnded, now, time.Time{}, ends, ends
	s.Canceled = entity.Canceled{EndedAt: now, Told: entity.CanceledToldDate, DeletesAt: ends}
	want = model.Subscription{OrganizationID: 1, UpdatedAt: now, Status: model.StatusFreeEnded, EndedAt: &now, FreeDeletesAt: &ends, FreeToldAt: &now, Readings: 4,
		CanceledEndedAt: &now, CanceledTold: model.CanceledToldDate, CanceledDeletesAt: &ends, CanceledNoticeAt: 20}
	if got := FreeEndedToModel(s, ends, now); !reflect.DeepEqual(got, want) {
		t.Errorf("ended, stored as %+v", got)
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
	if len(toldToModel) != int(entity.ToldNobody)+1 {
		t.Errorf("%d of the emails can be stored", len(toldToModel))
	}
}

func TestEndFreeRequest(t *testing.T) {
	at := time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)
	for body, want := range map[string]entity.EndFree{
		`{"endsAt":"2027-01-02T03:04:05Z"}`:                                                                        {EndsAt: at},
		`{"endsAt":null,"was":"2027-01-02T03:04:05Z"}`:                                                             {Was: at},
		`{"endsAt":null,"organizationId":"` + IDToView(77) + `"}`:                                                  {OrganizationID: 77},
		`{"endsAt":"2027-01-02T03:04:05Z","deletesAt":"2027-01-02T03:04:05Z","wasDeletes":"2027-01-02T03:04:05Z"}`: {EndsAt: at, DeletesAt: at, WasDeletes: at},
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

func TestFreeRequests(t *testing.T) {
	at := time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)
	if got, ok := DeleteFreeRequestToEntity([]byte(`{"deletesAt":"2027-01-02T03:04:05Z","was":null}`)); !ok || got != (entity.DeleteFree{DeletesAt: at}) {
		t.Errorf("deletes %+v, %v", got, ok)
	}
	if _, ok := DeleteFreeRequestToEntity([]byte("{")); ok {
		t.Error("no JSON deletes")
	}
	id := `"organizationId":"` + IDToView(77) + `"`
	if got, ok := KeepFreeRequestToEntity([]byte(`{` + id + `,"keep":true}`)); !ok || got != (entity.KeepFree{OrganizationID: 77, Keep: true}) {
		t.Errorf("keeps %+v, %v", got, ok)
	}
	for _, body := range []string{"{", "{" + id + "}", `{"keep":true}`, `{"organizationId":"7","keep":true}`} {
		if got, ok := KeepFreeRequestToEntity([]byte(body)); ok {
			t.Errorf("%s: %+v", body, got)
		}
	}
	for v, want := range map[string]int{"": 0, "100": 100, "-1": -1, "x": -1} {
		if got, ok := MostToEntity(v); ok != (want >= 0) || ok && got != want {
			t.Errorf("%q asks for %d, %v", v, got, ok)
		}
	}
}

func TestFreePlan(t *testing.T) {
	at := time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)
	later := at.Add(24 * time.Hour)
	all, kept, endings := FreeEndingsToEntity([]model.FreeEnding{{Organizations: 3, Untold: 3}, {Kept: true, Organizations: 4}, {EndsAt: &at, DeletesAt: &later, Organizations: 2, Untold: 1}})
	if want := []entity.FreeEnding{{EndsAt: at, DeletesAt: later, Organizations: 2, Untold: 1}}; all != 5 || kept != 4 || !reflect.DeepEqual(endings, want) {
		t.Errorf("%d of them and %d exempt, %+v", all, kept, endings)
	}
	deleted, ended := FreeDeletionsToEntity([]model.FreeDeletion{{Deleted: true, Organizations: 6}, {SetAt: &later, Organizations: 2}, {SetAt: &at, ToldAt: &later, Organizations: 1}, {Organizations: 1}})
	if want := []entity.FreeEnding{{Organizations: 1}, {DeletesAt: later, Organizations: 3, Untold: 2}}; deleted != 6 || !reflect.DeepEqual(ended, want) {
		t.Errorf("%d are deleted, %+v", deleted, ended)
	}
	found := FreeOrganizationsToEntity([]model.FreeOrganization{{ID: 7, Name: "Acme", Status: model.StatusFree, FreeEndsAt: &at, FreeDeletesAt: &later}, {ID: 8, Name: "Borealis", Status: model.StatusFreeEnded, FreeKept: true, FreeDeletesAt: &later, CanceledTold: model.CanceledDeleted, CanceledDeletedAt: &at}})
	if got := FreeOrganizationsToEntity([]model.FreeOrganization{{Status: model.StatusFreeEnded, FreeEndsAt: &at, FreeDeletesAt: &at, CanceledDeletesAt: &later}, {Status: model.StatusEnded, FreeDeletesAt: &at}}); got[0].DeletesAt != later || !got[0].EndsAt.IsZero() || !got[1].DeletesAt.IsZero() {
		t.Errorf("after the end: %+v", got)
	}
	listed := entity.FreeOrganizations{Organizations: []entity.FreeOrganization{{ID: 7, Name: "Acme", Admins: []string{"ada@example.com"}, Status: entity.StatusEnded}}, Count: 101}
	for want, got := range map[string]any{
		`{"organizations":5,"kept":4,"endings":[{"endsAt":"2027-01-02T03:04:05Z","deletesAt":"2027-01-03T03:04:05Z","organizations":2,"untold":1}],"ended":[{"organizations":1,"untold":0},{"deletesAt":"2027-01-03T03:04:05Z","organizations":3,"untold":2}],"deleted":6,"mail":true,"selling":true,"changed":2}`: EndedFreeToView(entity.FreePlan{Organizations: all, Kept: kept, Endings: endings, Ended: ended, Deleted: deleted, Mail: true, Selling: true}, 2),
		`{"organizations":0,"kept":0,"endings":[],"ended":[],"deleted":0,"mail":false,"selling":false}`: FreePlanToView(entity.FreePlan{}),
		`{"organizations":[{"id":"` + IDToView(7) + `","name":"Acme","admins":[],"status":"free","kept":false,"endsAt":"2027-01-02T03:04:05Z","deletesAt":"2027-01-03T03:04:05Z"},{"id":"` + IDToView(8) + `","name":"Borealis","admins":[],"status":"freeEnded","kept":true,"deletedAt":"2027-01-02T03:04:05Z"}]}`: FreeOrganizationsToView(found),
		`{"organizations":[{"id":"` + IDToView(7) + `","name":"Acme","admins":["ada@example.com"],"status":"ended","kept":false}],"count":101}`:                                                                                                                                                                     FreeListToView(listed),
	} {
		if b, err := json.Marshal(got); err != nil || string(b) != want {
			t.Errorf("%s, %v, want %s", b, err, want)
		}
	}
	if got := DecidedToView(entity.Plans{Undecided: 1}, 4); got.Decided != 4 || got.Undecided != 1 {
		t.Errorf("decided %+v", got)
	}
}
