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
	if v == entity.Default {
		return defaultOfKinds
	}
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

// ChangeToModel is the row a change stores, l being what it has of its own.
func ChangeToModel(c entity.Change, l model.Limit) model.Limit {
	l.Kind, l.Value = c.Kind, ValueToModel(c.Value)
	return l
}

// ValueToModel is how v is stored.
func ValueToModel(v entity.Value) int64 {
	if v == entity.Unlimited {
		return model.Unlimited
	}
	return int64(v)
}

// ValueToEntityFromModel is the limit a row holds. One that is no number limits
// nothing, whatever a later release means by it, but for a plan's that follows
// the system's.
func ValueToEntityFromModel(l model.Limit) entity.Value {
	switch {
	case l.Plan != model.SystemDefault && l.Value == model.Default:
		return entity.Default
	case l.Value < 0:
		return entity.Unlimited
	}
	return entity.Value(l.Value)
}

// KindToEntity is a kind without its count.
func KindToEntity(k limit.Kind) entity.Kind {
	return entity.Kind{Key: k.Key, Label: k.Label, Help: k.Help, Unit: k.Unit, Category: entity.Category(k.Category), Least: entity.Value(k.Least), Deletes: k.Deletes}
}

// LimitsToView is the system defaults as the API answers them.
func LimitsToView(l entity.Limits) view.DefaultsResponse {
	out := view.DefaultsResponse{Defaults: limitsToView(l.Set), Kinds: kindsToView(l.Kinds), PlansAway: l.PlansAway}
	for _, p := range l.Plans {
		out.Plans = append(out.Plans, view.Plan{ID: p.ID, Name: p.Name, AgentsIncluded: p.Agents, Limits: limitsToView(p.Set)})
	}
	return out
}

// PlanLimitsToView is a plan's own limits as the API answers them.
func PlanLimitsToView(l entity.Limits) view.PlanLimitsResponse {
	return view.PlanLimitsResponse{Limits: limitsToView(l.Set), Kinds: kindsToView(l.Kinds)}
}

func limitsToView(set []entity.Limit) []view.Limit {
	out := make([]view.Limit, len(set))
	for i, s := range set {
		out[i] = view.Limit{Kind: s.Kind.Key, Value: ValueToView(s.Value), DeletesFrom: s.DeletesFrom}
	}
	return out
}

func kindsToView(kinds []entity.Kind) []view.Kind {
	out := make([]view.Kind, len(kinds))
	for i, k := range kinds {
		out[i] = view.Kind{Key: k.Key, Label: k.Label, Help: k.Help, Unit: k.Unit, Category: view.Category(k.Category), Least: int64(k.Least), Deletes: k.Deletes}
	}
	return out
}

// PlanToEntity is the plan a path names, if it names one.
func PlanToEntity(s string) (int16, bool) {
	n, err := strconv.ParseInt(s, 10, 16)
	return int16(n), err == nil && n > 0
}

// ValuesToEntity are the values of a query, by their kinds.
func ValuesToEntity(query map[string]string) map[string]entity.Value {
	out := make(map[string]entity.Value, len(query))
	for kind, v := range query {
		out[kind] = ValueToEntity(v)
	}
	return out
}

// ImpactToView is the answer that says what numbers would mean.
func ImpactToView(i entity.Impact) view.ImpactResponse { return view.ImpactResponse(i) }

// PreviewToView is the answer that says what a number of days would delete.
func PreviewToView(p entity.Preview) view.PreviewResponse {
	return view.PreviewResponse{Shorter: p.Shorter, Days: p.Days, Tasks: p.Tasks, All: p.All, PlansAway: p.PlansAway}
}

// MembershipsToEntity are the accounts as stored, each with its organization.
func MembershipsToEntity(rows []model.Membership) []entity.Membership {
	out := make([]entity.Membership, len(rows))
	for i, r := range rows {
		out[i] = entity.Membership(r)
	}
	return out
}
