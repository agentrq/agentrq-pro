// Copyright 2027 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/limits/internal/model"
)

// What the other organization has no place for is said with by how much, and
// so are the tasks it would delete.
func TestWhyNotMove(t *testing.T) {
	const deletes = "Finished tasks are kept for 30 days there, and 3 finished tasks of yours nobody touched for longer would be deleted. Delete what you no longer need, or ask for a plan there that keeps data for longer."
	down := errors.New("down")
	// The organization that is left keeps everything.
	keeps := map[int64]limit.Plan{7: {KeepsData: true}}
	for name, c := range map[string]struct {
		change func(o *old)
		from   int64
		over   int64
		want   []string
	}{
		"machines and data": {from: 7, over: 2, want: []string{"You would have 2 machines too many there. Remove 2 machines first.", deletes}},
		"one machine":       {from: 7, over: 1, change: func(o *old) { o.tasks = nil }, want: []string{"You would have 1 machine too many there. Remove 1 machine first."}},
		"data alone":        {from: 7, want: []string{deletes}},
		"no machines":       {from: 0, over: 5},
		"deleted here too":  {from: 7, change: func(o *old) { o.plans = nil }},
		"kept for less here, from tomorrow on": {from: 7, want: []string{deletes}, change: func(o *old) {
			o.plans = map[int64]limit.Plan{7: {Since: o.now}}
		}},
		"data is kept there":  {from: 7, change: func(o *old) { o.plans = map[int64]limit.Plan{8: {KeepsData: true}} }},
		"nothing is deleted":  {from: 7, change: func(o *old) { o.rows = []model.Limit{{Kind: "agents", Value: 1}} }},
		"no plans to ask for": {from: 7, change: func(o *old) { o.noPlans = true }},
	} {
		o := newOld()
		o.plans = keeps
		if c.change != nil {
			c.change(o)
		}
		var asked int64
		got, err := o.data().WhyNotMove(context.Background(), c.from, 8, func(_ context.Context, to, more int64) (int64, error) {
			asked = more
			if to != 8 {
				t.Errorf("%s: asked about %d", name, to)
			}
			return c.over, nil
		})
		if err != nil || !slices.Equal(got, c.want) || asked != 2*c.from {
			t.Errorf("%s: %q, %v, asked for %d machines", name, got, err, asked)
		}
	}
	for step, fail := range map[string]func(o *old){
		"places":   func(*old) {},
		"machines": func(o *old) { o.fake.fail = map[string]error{"machines": down} },
		"plans":    func(o *old) { o.fail["plans"] = down },
		"plan":     func(o *old) { o.fail["plan of 8"] = down },
		"own plan": func(o *old) { o.fail["plan of 7"] = down },
		"limits":   func(o *old) { o.err = down },
		"count":    func(o *old) { o.fail["count 7"] = down },
	} {
		o := newOld()
		o.plans = keeps
		fail(o)
		if _, err := o.data().WhyNotMove(context.Background(), 7, 8, func(context.Context, int64, int64) (int64, error) {
			if step == "places" {
				return 0, down
			}
			return 0, nil
		}); !errors.Is(err, down) {
			t.Errorf("%s: %v", step, err)
		}
	}
}
