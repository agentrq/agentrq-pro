// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mapper

import (
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/authz/internal/entity"
	"github.com/agentrq/agentrq-pro/authz/internal/model"
	"github.com/agentrq/agentrq/backend/addon"
)

func TestRequestToEntity(t *testing.T) {
	got := RequestToEntity(addon.AuthzRequest{UserID: 7, OrganizationID: 70, Scope: "pano:read", ObjectType: addon.ObjectPano, ObjectID: 100})
	if want := (entity.Request{UserID: 7, OrganizationID: 70, Scope: "pano:read", ObjectType: entity.ObjectPano, ObjectID: 100}); got != want {
		t.Errorf("%+v, want %+v", got, want)
	}
}

// Every type of the server's is stored under its own number, which never
// changes, and one of a later release under none.
func TestObjectTypeToModel(t *testing.T) {
	want := map[addon.ObjectType]model.ObjectType{
		"workspace": 1, "machine": 2, "pano": 3, "skill": 4, "event": 5, "workflow": 6, "hook": 7, "hookRegistration": 8,
	}
	for _, of := range addon.ObjectTypes() {
		if want[of] == 0 {
			t.Errorf("%s has no number: give it one here and in ObjectTypeToModel, or every request for one is refused", of)
		}
	}
	for _, of := range append(addon.ObjectTypes(), "project") {
		if got := ObjectTypeToModel(entity.ObjectType(of)); got != want[of] {
			t.Errorf("%s is stored as %d, want %d", of, got, want[of])
		}
	}
}

func TestCountsAndFill(t *testing.T) {
	if got := CountsToEntity(model.Counts{Objects: 3, Related: 2}); got != (entity.Counts{Objects: 3, Related: 2}) {
		t.Errorf("%+v", got)
	}
	at := time.Now()
	if got := FillToModel(at); got != (model.Fill{ID: model.FillID, CreatedAt: at}) {
		t.Errorf("%+v", got)
	}
}
