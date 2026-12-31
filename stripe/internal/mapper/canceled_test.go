// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mapper

import (
	"reflect"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq-pro/stripe/internal/view"
)

func TestCanceledColumns(t *testing.T) {
	now, ended, date := time.Unix(30, 0).UTC(), time.Unix(10, 0).UTC(), time.Unix(20, 0).UTC()
	told := entity.Canceled{EndedAt: ended, Told: entity.CanceledToldDate, DeletesAt: date, WouldDeleteAt: now, ConfirmedAt: ended, WouldWarn: true, DueAt: date, DeletingAt: now, DeletedAt: ended}
	want := model.Subscription{OrganizationID: 1, UpdatedAt: now, Status: model.StatusEnded, CanceledEndedAt: &ended, CanceledTold: model.CanceledToldDate, CanceledDeletesAt: &date, CanceledWouldDeleteAt: &now, CanceledConfirmedAt: &ended, CanceledWouldWarn: true, CanceledNoticeAt: 20, CanceledDueAt: &date, CanceledDeletingAt: &now, CanceledDeletedAt: &ended}
	stored := CanceledToModel(entity.Subscription{OrganizationID: 1, Status: entity.StatusEnded, Canceled: told}, date, now)
	if !reflect.DeepEqual(stored, want) {
		t.Errorf("stored %+v", stored)
	}
	if got := SubscriptionToEntity(stored).Canceled; got != told {
		t.Errorf("read as %+v", got)
	}
	if got := CanceledToModel(entity.Subscription{}, time.Time{}, now); got.CanceledNoticeAt != 0 || got.CanceledEndedAt != nil || got.CanceledDeletesAt != nil {
		t.Errorf("nothing told is %+v", got)
	}
	// Each of the emails is read as it was stored.
	for told, stored := range canceledToModel {
		if canceledToEntity[stored] != told || CanceledToldToModel(told)[0] != stored {
			t.Errorf("%d is stored as %d, and read as %d", told, stored, canceledToEntity[stored])
		}
	}
	if len(canceledToModel) != int(entity.CanceledDeleted)+1 || len(canceledToEntity) != int(model.CanceledLast)+1 {
		t.Errorf("%d of the emails can be stored", len(canceledToModel))
	}
}

func TestCanceledOrganizations(t *testing.T) {
	ended, date := time.Unix(10, 0).UTC(), time.Unix(20, 0).UTC()
	list := CanceledOrganizationsToEntity([]model.CanceledOrganization{{ID: 1, Name: "Acme", EndedAt: ended, ToldOf: &ended, DeletesAt: &date}, {ID: 2, EndedAt: ended, WouldDeleteAt: &date, ConfirmedAt: &ended, DeletedAt: &date}})
	if want := []entity.CanceledOrganization{{ID: 1, Name: "Acme", EndedAt: ended, ToldOf: ended, DeletesAt: date}, {ID: 2, EndedAt: ended, WouldDeleteAt: date, ConfirmedAt: ended, DeletedAt: date}}; !reflect.DeepEqual(list, want) {
		t.Errorf("read as %+v", list)
	}
	list[0].Admins = []string{"ada@example.com"}
	got := CanceledToView(entity.CanceledPlan{Organizations: list, Count: 5, Deletes: true})
	want := view.CanceledResponse{Count: 5, Deletes: true, Organizations: []view.CanceledOrganization{{ID: "00000000001", Name: "Acme", Admins: []string{"ada@example.com"}, EndedAt: ended, DeletesAt: &date}, {ID: "00000000002", Admins: []string{}, EndedAt: ended, WouldDeleteAt: &date, Confirmed: true, DeletedAt: &date}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("shown as %+v", got)
	}
}

// What the server counts goes by the names of its tables, and those that are
// not named here are still told of.
func TestContents(t *testing.T) {
	got := ContentsToEntity(map[string]int64{"workspaces": 1, "tasks": 2, "files": 3, "messages": 4, "events": 5})
	if got != (entity.Contents{Workspaces: 1, Tasks: 2, Files: 3, Others: 9}) {
		t.Errorf("%+v", got)
	}
	if v := ContentsToView(got); v != (view.ContentsResponse{Workspaces: 1, Tasks: 2, Files: 3, Others: 9}) {
		t.Errorf("%+v", v)
	}
	if id := OrganizationIDToEntity(IDToView(7)); id != 7 {
		t.Errorf("an id comes back as %d", id)
	}
}
