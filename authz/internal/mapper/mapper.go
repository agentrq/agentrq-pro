// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package mapper turns what one layer of the authorization add-on holds into
// what the next one takes.
package mapper

import (
	"github.com/agentrq/agentrq-pro/authz/internal/entity"
	"github.com/agentrq/agentrq-pro/authz/internal/model"
	"github.com/agentrq/agentrq/backend/addon"
)

// RequestToEntity is the server's question. A type of a later release keeps
// its name.
func RequestToEntity(r addon.AuthzRequest) entity.Request {
	return entity.Request{UserID: r.UserID, Scope: r.Scope, ObjectType: entity.ObjectType(r.ObjectType), ObjectID: r.ObjectID}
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
