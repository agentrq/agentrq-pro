// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mapper

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/limits/internal/entity"
	"github.com/agentrq/agentrq-pro/limits/internal/model"
	"github.com/agentrq/agentrq-pro/limits/internal/view"
)

func TestSaveRequestToEntity(t *testing.T) {
	for body, want := range map[string]entity.Value{
		`{"value":"3"}`: 3, `{"value":" 0 "}`: 0, `{"value":"unlimited"}`: entity.Unlimited, `{"value":"__DEFAULT__"}`: entity.Default,
		`{"value":""}`: entity.Unknown, `{}`: entity.Unknown, `{"value":"-1"}`: entity.Unknown, `{"value":"+3"}`: entity.Unknown,
		`{"value":"3.5"}`: entity.Unknown, `{"value":"many"}`: entity.Unknown, `{"value":"9223372036854775808"}`: entity.Unknown,
	} {
		if got, ok := SaveRequestToEntity([]byte(body)); !ok || got != want {
			t.Errorf("%s is %d, %v, want %d", body, got, ok, want)
		}
	}
	for _, body := range []string{"", "3", `{"value":3}`} {
		if _, ok := SaveRequestToEntity([]byte(body)); ok {
			t.Errorf("%q was taken", body)
		}
	}
}

// A value is stored as the number it is, and what a later release may store
// for a system default is no limit here.
func TestValues(t *testing.T) {
	for v, stored := range map[entity.Value]int64{0: 0, 3: 3, entity.Unlimited: model.Unlimited} {
		if got := ValueToModel(v); got != stored || ValueToEntityFromModel(got) != v {
			t.Errorf("%d is stored as %d, and read as %d", v, got, ValueToEntityFromModel(got))
		}
	}
	for _, stored := range []int64{model.Default, -9} {
		if got := ValueToEntityFromModel(stored); got != entity.Unlimited {
			t.Errorf("%d is read as %d", stored, got)
		}
	}
}

func TestLimitsToView(t *testing.T) {
	agents, machines := KindToEntity(limit.Kind{Key: "agents", Label: "Active agents", Help: "All.", Unit: "each", Category: limit.Category{Title: "Agents", Help: "To run."}, Least: 1, Deletes: true}), entity.Kind{Key: "machines", Label: "Machines"}
	for want, l := range map[string]entity.Limits{
		`{"defaults":[],"kinds":[]}`: {},
		`{"defaults":[{"kind":"agents","value":"3"},{"kind":"machines","value":"unlimited"}],"kinds":[{"key":"agents","label":"Active agents","help":"All.","unit":"each","category":{"title":"Agents","help":"To run."},"least":1,"deletes":true},{"key":"machines","label":"Machines","help":"","category":{"title":"","help":""},"least":0,"deletes":false}]}`: {
			Set: []entity.Limit{{Kind: agents, Value: 3}, {Kind: machines, Value: entity.Unlimited}}, Kinds: []entity.Kind{agents, machines}},
	} {
		if got, err := json.Marshal(LimitsToView(l)); err != nil || string(got) != want {
			t.Errorf("answered %s, %v, want %s", got, err, want)
		}
	}
}

func TestPreviewToView(t *testing.T) {
	if got := PreviewToView(entity.Preview{Shorter: true, Tasks: 3, All: true}); got != (view.PreviewResponse{Shorter: true, Tasks: 3, All: true}) {
		t.Errorf("answered %+v", got)
	}
}

// What a page saves at once: each change with the value it was made over, a
// missing one being none at all.
func TestSaveAllRequestToEntity(t *testing.T) {
	got, ok := SaveAllRequestToEntity([]byte(`{"changes":[{"kind":"agents","value":"3","was":"unlimited"},{"kind":"machines","value":"unlimited"}]}`))
	unlimited, missing := entity.Unlimited, entity.Unknown
	want := []entity.Change{{Kind: "agents", Value: 3, Was: &unlimited}, {Kind: "machines", Value: entity.Unlimited, Was: &missing}}
	if !ok || !reflect.DeepEqual(got, want) {
		t.Errorf("read %+v, %v", got, ok)
	}
	if got, ok := SaveAllRequestToEntity([]byte(`[]`)); ok || got != nil {
		t.Errorf("no request: %+v, %v", got, ok)
	}
}

func TestChangeToModel(t *testing.T) {
	over := entity.Unlimited
	row := model.Limit{ID: 1}
	got := ChangeToModel(entity.Change{Kind: "agents", Value: entity.Unlimited, Was: &over}, row)
	if got.ID != 1 || got.Kind != "agents" || got.Value != model.Unlimited || got.Was == nil || *got.Was != model.Unlimited {
		t.Errorf("made %+v", got)
	}
	if got := ChangeToModel(entity.Change{Kind: "agents", Value: 4}, row); got.Value != 4 || got.Was != nil {
		t.Errorf("over whatever there is: %+v", got)
	}
}
