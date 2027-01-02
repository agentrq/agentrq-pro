// Copyright 2027 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"fmt"
)

// WhyNotMove says in sentences why the organization of the account to has no
// place for everything of the account from, and by how much; none when it has.
// Agents are not among them: they are stopped for a move, and each asks for a
// place when it is started again. short is how many of more machines the
// account to has no place for.
func (d *Data) WhyNotMove(ctx context.Context, from, to int64, short func(ctx context.Context, to, more int64) (int64, error)) ([]string, error) {
	var out []string
	machines, err := d.Repository.CountMachines(ctx, from)
	if err != nil {
		return nil, err
	}
	if machines > 0 {
		over, err := short(ctx, to, machines)
		if err != nil {
			return nil, err
		}
		if over > 0 {
			out = append(out, fmt.Sprintf("You would have %s too many there. Remove %s first.", amount(over, "machine"), amount(over, "machine")))
		}
	}
	tasks, days, err := d.tooOld(ctx, from, to)
	if err != nil {
		return nil, err
	}
	if tasks > 0 {
		out = append(out, fmt.Sprintf("Finished tasks are kept for %s there, and %s of yours nobody touched for longer would be deleted. Delete what you no longer need, or ask for a plan there that keeps data for longer.",
			amount(days, "day"), amount(tasks, "finished task")))
	}
	return out, nil
}

// tooOld is how many finished tasks of the account from its new organization
// would delete, and after how many days it does; 0 when it deletes none, or none
// that the one it leaves keeps. A number of days that does not count yet will
// soon.
func (d *Data) tooOld(ctx context.Context, from, to int64) (tasks, days int64, err error) {
	if away, err := d.PlansAway(ctx); err != nil || away {
		return 0, 0, err
	}
	plan, err := d.PlanOf(ctx, to)
	if err != nil || plan.KeepsData {
		return 0, 0, err
	}
	set, err := d.kept(ctx)
	if err != nil {
		return 0, 0, err
	}
	days, due := set.days(plan, d.Now())
	if days == 0 {
		return 0, 0, nil
	}
	here, err := d.PlanOf(ctx, from)
	if err != nil {
		return 0, 0, err
	}
	if now, counts := set.days(here, d.Now()); !here.KeepsData && now > 0 && now <= days && (counts || !due) {
		return 0, 0, nil
	}
	tasks, err = d.Count(ctx, from, before(d.Now(), days))
	return tasks, days, err
}

// amount is n of a thing, as in "3 machines".
func amount(n int64, one string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %ss", n, one)
}
