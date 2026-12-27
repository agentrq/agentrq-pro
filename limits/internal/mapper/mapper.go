// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package mapper turns what one layer of the limits add-on holds into what
// the next one takes.
package mapper

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/limits/internal/entity"
	"github.com/agentrq/agentrq-pro/limits/internal/model"
	"github.com/agentrq/agentrq-pro/limits/internal/view"
)

// How the API writes a value that is no number.
const (
	unlimited      = "unlimited"
	defaultOfKinds = "__DEFAULT__"
)

// ValueToEntity is the value an admin wrote; entity.Unknown for one that is
// none.
func ValueToEntity(s string) entity.Value {
	switch s = strings.TrimSpace(s); s {
	case unlimited:
		return entity.Unlimited
	case defaultOfKinds:
		return entity.Default
	}
	// Digits alone: a sign or a point is no number of things.
	if n, err := strconv.ParseUint(s, 10, 63); err == nil {
		return entity.Value(n)
	}
	return entity.Unknown
}

// ValueToView is how the API writes v.
func ValueToView(v entity.Value) string {
	if v < 0 {
		return unlimited
	}
	return strconv.FormatInt(int64(v), 10)
}

// SaveRequestToEntity is the value in a request to save one; false for a body
// that is none.
func SaveRequestToEntity(body []byte) (entity.Value, bool) {
	var rq view.SaveDefaultRequest
	if json.Unmarshal(body, &rq) != nil {
		return entity.Unknown, false
	}
	return ValueToEntity(rq.Value), true
}

// SaveAllRequestToEntity are the changes in a request to save several; false
// for a body that is none.
func SaveAllRequestToEntity(body []byte) ([]entity.Change, bool) {
	var rq view.SaveDefaultsRequest
	if json.Unmarshal(body, &rq) != nil {
		return nil, false
	}
	out := make([]entity.Change, len(rq.Changes))
	for i, c := range rq.Changes {
		was := ValueToEntity(c.Was)
		out[i] = entity.Change{Kind: c.Kind, Value: ValueToEntity(c.Value), Was: &was}
	}
	return out, true
}

// ChangeToModel is a change as the repository makes it, l being its row when
// it has none.
func ChangeToModel(c entity.Change, l model.Limit) model.Change {
	l.Kind, l.Value = c.Kind, ValueToModel(c.Value)
	out := model.Change{Limit: l}
	if c.Was != nil {
		was := ValueToModel(*c.Was)
		out.Was = &was
	}
	return out
}

// ValueToModel is how v is stored.
func ValueToModel(v entity.Value) int64 {
	if v == entity.Unlimited {
		return model.Unlimited
	}
	return int64(v)
}

// ValueToEntityFromModel is the system default a row holds. One that is no
// number limits nothing, whatever a later release means by it.
func ValueToEntityFromModel(v int64) entity.Value {
	if v < 0 {
		return entity.Unlimited
	}
	return entity.Value(v)
}

// KindToEntity is a kind without its count.
func KindToEntity(k limit.Kind) entity.Kind {
	return entity.Kind{Key: k.Key, Label: k.Label, Help: k.Help, Unit: k.Unit, Category: entity.Category(k.Category), Least: entity.Value(k.Least), Deletes: k.Deletes}
}

// LimitsToView is the system defaults as the API answers them.
func LimitsToView(l entity.Limits) view.DefaultsResponse {
	out := view.DefaultsResponse{Defaults: make([]view.Limit, len(l.Set)), Kinds: make([]view.Kind, len(l.Kinds))}
	for i, s := range l.Set {
		out.Defaults[i] = view.Limit{Kind: s.Kind.Key, Value: ValueToView(s.Value), DeletesFrom: s.DeletesFrom}
	}
	for i, k := range l.Kinds {
		out.Kinds[i] = view.Kind{Key: k.Key, Label: k.Label, Help: k.Help, Unit: k.Unit, Category: view.Category(k.Category), Least: int64(k.Least), Deletes: k.Deletes}
	}
	return out
}

// PreviewToView is the answer that says what a number of days would delete.
func PreviewToView(p entity.Preview) view.PreviewResponse {
	return view.PreviewResponse{Shorter: p.Shorter, Tasks: p.Tasks, All: p.All}
}
