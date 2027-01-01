# Limits: notes for maintainers

> Read before changing how a place is taken, the table or the hooks.

- **Every decision is the controller's; the repository is storage**, one read or
  write a method, joined by its `Transaction`. What the server calls in a
  transaction of its own gets the repository `Within` it (`hooks.go`). The
  tests of what the add-on does with a database are at the top folder.
- **An add-on asks through `internal/limit`, never through this package**:
  `limit.Register` from its `init`, `limit.Take` once the thing is saved, in
  the same transaction. Without Limits `Take` always says yes, so nothing
  depends on this add-on.
- **`Take` comes after the save, not before.** It holds the organization's
  row, then counts with the new one in. Counting first lets two requests
  through for one last place.
- **The organization's row is held by a write that changes nothing**
  (`authn.HoldOrganization`). It works on SQLite too, and for every instance on
  the database. A lock in memory would not.
- **A thing that counts for others too holds their organizations as well**
  (`Take`'s `others`), always in the order of the organizations and after
  every other lock. Any other order deadlocks.
- **With REPEATABLE READ as the database's default, who waited for that row is
  asked to try again** (`limit.ErrMeanwhile`, a 409): Postgres ends their
  transaction, and it is the server's, so it cannot be started over here.
- **Every limit is counted per account, and each member has one.** Only the
  extra agents are the organization's: what every account, frozen ones too, runs
  above the plan's number is taken from them, under the organization's row. A
  refusal never says who has them.
- **An agent that is `away` is not counted, and comes back without a hook.**
  It waits to be started again, or its machine has been silent for half an
  hour. No page shows such an agent and nobody can stop it, and it stays for 7 days:
  counted, it locks out a person whose laptop is asleep. The price is that an
  organization is over its limit once that machine is back.
- **The limits are read from the table each time**, never kept in memory: an
  admin's change counts at once on every instance.
- **`plan` 0 is the system default, any other the id of a plan** of the add-on
  that has them, asked for through `internal/limit` (`HavePlans`). Rows of a
  plan that is not known stay as they are, and limit nothing.
- **A plan's number of agents is never a row here**: it is what people pay for,
  and has one place, the plan (`ErrPlansAgents`).
- **A plan's limit that is set back to the default keeps its row**, as `-2`:
  its `updated_at` has the number of days wait a day, also for the default.
- **Whose number of days cannot be told loses nothing.** While the add-on with
  the plans does not run, but knows of organizations (`limit.PlansAway`), no task
  is deleted at all, and never one of an organization that `KeepsData`. Do not
  fall back to the system default there: it may be shorter than what somebody
  pays for. It is no look at the job either, so a day is waited afterwards.
- **An organization that comes to a plan has its number of days from then on**
  (`Plan.Since`), so it too waits a day.
- **`value` below 0 is no number.** -1 is unlimited and -2 the system default;
  any other is a later release's, and is taken for unlimited.
- **One Save is one request and one transaction**, each change with the value
  it was made over (`was`): where that is another by now, nothing is written.
  Saved one by one, or without `was`, an admin overwrites another unseen.
- **A change to what is there already is not refused**, whatever its `was`: a
  save whose answer was lost is sent again.
- **A reload after a refusal keeps a typed field's old `was`.** Given the new
  one, the next Save would overwrite a change the admin never saw.
- **The plan preview asks about a page of accounts at a time**: a kind's
  `CountEach` and `limit.Plans.OfEach` beside its `Count` and `Of`. A kind
  without `CountEach` is counted one account at a time, and the preview then runs
  out of its time at about a thousand accounts.
- **A kind's words, category and order are the server's** (`limit.Kind`), so a
  new kind needs no change to the page. Register one only once it is enforced:
  the page shows every kind there is.
- **The hooks run while the add-on is off.** `build` sets the keeper, so they
  give every place then.
- **`model.Session` and `model.Machine` are the server's tables.** The tests
  run on the server's own migration, so a renamed column fails there.
- **A number of days is looked at only once it is a day old**, by the row's
  `updated_at`: what it deletes cannot be brought back, and a typed 3 for 365
  can be corrected until then. A changed number waits for a day again.
- **A number no server looked at for a day counts as set now**: the add-on
  was off, the servers were down or the clock moved on, and nobody could see or
  change it on the way. Saving what is there already is no change, or a script
  that saves daily would keep it from ever deleting.
- **A server that stops waits for the few tasks it is deleting, not for a
  step.** Not one by one: the server lists the tasks anew each time, which on
  Postgres reads the whole table.
- **The job is a row in `addon_limits_jobs`, given to one run at a time** by a
  conditional update. A run that says nothing for 10 minutes loses it. Two at
  once would do no harm: a task is deleted once.
- **The number is read again before every step**, so that an admin can stop it.
- **What counts as finished and untouched is the server's to say**
  (`Host.CountFinishedTasks`, `DeleteFinishedTasks`), and so is the audit line
  of each task. Never delete a task's rows from here.
