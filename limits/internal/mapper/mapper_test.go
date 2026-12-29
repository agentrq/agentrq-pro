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
		if got := ValueToModel(v); got != stored || ValueToEntityFromModel(model.Limit{Value: got}) != v {
			t.Errorf("%d is stored as %d, and read as %d", v, got, ValueToEntityFromModel(model.Limit{Value: got}))
		}
	}
	for _, stored := range []int64{model.Default, -9} {
		if got := ValueToEntityFromModel(model.Limit{Value: stored}); got != entity.Unlimited {
			t.Errorf("%d is read as %d", stored, got)
		}
	}
}

func TestLimitsToView(t *testing.T) {
	agents, machines := KindToEntity(limit.Kind{Key: "agents", Label: "Active agent connections", Help: "All.", Unit: "each", Category: limit.Category{Title: "Agents", Help: "To run."}, Least: 1, Deletes: true}), entity.Kind{Key: "machines", Label: "Machines"}
	for want, l := range map[string]entity.Limits{
		`{"defaults":[],"kinds":[]}`: {},
		`{"defaults":[{"kind":"agents","value":"3"},{"kind":"machines","value":"unlimited"}],"kinds":[{"key":"agents","label":"Active agent connections","help":"All.","unit":"each","category":{"title":"Agents","help":"To run."},"least":1,"deletes":true},{"key":"machines","label":"Machines","help":"","category":{"title":"","help":""},"least":0,"deletes":false}]}`: {
			Set: []entity.Limit{{Kind: agents, Value: 3}, {Kind: machines, Value: entity.Unlimited}}, Kinds: []entity.Kind{agents, machines}},
	} {
		if got, err := json.Marshal(LimitsToView(l)); err != nil || string(got) != want {
			t.Errorf("answered %s, %v, want %s", got, err, want)
		}
	}
}

// A plan's value that follows the system's is read, and written, as that.
func TestPlansValues(t *testing.T) {
	for stored, want := range map[int64]entity.Value{model.Default: entity.Default, model.Unlimited: entity.Unlimited, -9: entity.Unlimited, 4: 4} {
		if got := ValueToEntityFromModel(model.Limit{Plan: 2, Value: stored}); got != want {
			t.Errorf("%d is read as %d", stored, got)
		}
	}
	for v, want := range map[entity.Value]string{entity.Default: "__DEFAULT__", entity.Unlimited: "unlimited", 4: "4"} {
		if got := ValueToView(v); got != want || ValueToEntity(got) != v {
			t.Errorf("%d is written as %q", v, got)
		}
	}
	for path, want := range map[string]int16{"2": 2, "0": 0, "-1": 0, "x": 0, "40000": 0} {
		if got, ok := PlanToEntity(path); ok != (want > 0) || ok && got != want {
			t.Errorf("%q is the plan %d, %v", path, got, ok)
		}
	}
	if got := ValuesToEntity(map[string]string{"agents": "3", "machines": "many"}); !reflect.DeepEqual(got, map[string]entity.Value{"agents": 3, "machines": entity.Unknown}) {
		t.Errorf("a query is %v", got)
	}
}

func TestPlansToView(t *testing.T) {
	machines := entity.Kind{Key: "machines"}
	const kind = `{"key":"machines","label":"","help":"","category":{"title":"","help":""},"least":0,"deletes":false}`
	l := entity.Limits{Set: []entity.Limit{{Kind: machines, Value: 3}}, Kinds: []entity.Kind{machines}, Plans: []entity.Plan{{ID: 2, Name: "Pro", Agents: 10, Set: []entity.Limit{{Kind: machines, Value: 4}}}, {ID: 3, Name: "More"}}, PlansAway: true}
	for want, answer := range map[string]any{
		`{"defaults":[{"kind":"machines","value":"3"}],"kinds":[` + kind + `],"plans":[{"id":2,"name":"Pro","agentsIncluded":10,"limits":[{"kind":"machines","value":"4"}]},{"id":3,"name":"More","agentsIncluded":0,"limits":[]}],"plansAway":true}`: LimitsToView(l),
		`{"limits":[{"kind":"machines","value":"3"}],"kinds":[` + kind + `]}`: PlanLimitsToView(l),
		`{"shorter":true,"tasks":0,"all":false,"plansAway":true}`:             PreviewToView(entity.Preview{Shorter: true, PlansAway: true}),
		`{"organizations":3,"over":{"agents":1},"all":true}`:                  ImpactToView(entity.Impact{Organizations: 3, Over: map[string]int64{"agents": 1}, All: true}),
	} {
		if got, err := json.Marshal(answer); err != nil || string(got) != want {
			t.Errorf("answered %s, %v, want %s", got, err, want)
		}
	}
}

func TestPreviewToView(t *testing.T) {
	if got := PreviewToView(entity.Preview{Shorter: true, Days: 30, Tasks: 3, All: true}); got != (view.PreviewResponse{Shorter: true, Days: 30, Tasks: 3, All: true}) {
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
	row := model.Limit{ID: 1}
	got := ChangeToModel(entity.Change{Kind: "agents", Value: entity.Unlimited}, row)
	if got.ID != 1 || got.Kind != "agents" || got.Value != model.Unlimited {
		t.Errorf("made %+v", got)
	}
	if got := ChangeToModel(entity.Change{Kind: "agents", Value: 4}, row); got.Value != 4 {
		t.Errorf("over whatever there is: %+v", got)
	}
}

func TestMembershipsToEntity(t *testing.T) {
	got := MembershipsToEntity([]model.Membership{{ID: 7, OrganizationID: 1}})
	if len(got) != 1 || got[0] != (entity.Membership{ID: 7, OrganizationID: 1}) {
		t.Errorf("%+v", got)
	}
}
