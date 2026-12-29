// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package mapper turns what one layer of the authorization add-on holds into
// what the next one takes.
package mapper

import (
	"time"

	"github.com/agentrq/agentrq-pro/authz/internal/entity"
	"github.com/agentrq/agentrq-pro/authz/internal/model"
	"github.com/agentrq/agentrq/backend/addon"
)

// RequestToEntity is the server's question. A type of a later release keeps
// its name.
func RequestToEntity(r addon.AuthzRequest) entity.Request {
	return entity.Request{UserID: r.UserID, AccountID: r.AccountID, OrganizationID: r.OrganizationID, Scope: r.Scope, ObjectType: entity.ObjectType(r.ObjectType), ObjectID: r.ObjectID}
}

// ObjectTypeToModel is how the type is stored; 0, which no type is, for an
// unknown one.
func ObjectTypeToModel(t entity.ObjectType) model.ObjectType {
	switch t {
	case entity.ObjectWorkspace:
		return model.ObjectWorkspace
	case entity.ObjectMachine:
		return model.ObjectMachine
	case entity.ObjectPano:
		return model.ObjectPano
	case entity.ObjectSkill:
		return model.ObjectSkill
	case entity.ObjectEvent:
		return model.ObjectEvent
	case entity.ObjectWorkflow:
		return model.ObjectWorkflow
	case entity.ObjectHook:
		return model.ObjectHook
	case entity.ObjectHookRegistration:
		return model.ObjectHookRegistration
	}
	return 0
}

// CountsToEntity are the counts of one type's objects.
func CountsToEntity(c model.Counts) entity.Counts {
	return entity.Counts{Objects: c.Objects, Related: c.Related}
}

// FillToModel is the row that says the first fill was complete at at.
func FillToModel(at time.Time) model.Fill {
	return model.Fill{ID: model.FillID, CreatedAt: at}
}
