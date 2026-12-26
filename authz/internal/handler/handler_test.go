// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package handler

import (
	"context"
	"errors"
	"testing"

	"github.com/agentrq/agentrq-pro/authz/internal/controller"
	"github.com/agentrq/agentrq-pro/authz/internal/entity"
	"github.com/agentrq/agentrq/backend/addon"
)

type fake struct {
	controller.Controller
	asked entity.Request
	err   error
}

func (f *fake) Check(_ context.Context, r entity.Request) (bool, error) {
	f.asked = r
	return f.err == nil, f.err
}

func TestCheck(t *testing.T) {
	for _, err := range []error{nil, errors.New("down")} {
		f := &fake{err: err}
		ok, got := Check(f)(context.Background(), addon.AuthzRequest{UserID: 7, Scope: "pano:read", ObjectType: addon.ObjectPano, ObjectID: 100})
		if ok != (err == nil) || got != err || f.asked != (entity.Request{UserID: 7, Scope: "pano:read", ObjectType: entity.ObjectPano, ObjectID: 100}) {
			t.Errorf("%v, %v, having asked %+v", ok, got, f.asked)
		}
	}
}
