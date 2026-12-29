# Limits

An admin sets how many agent connections, machines and other things an organization may have. When there is no place left, the next one is refused, with a text that says which limit was reached.

Everyone is in the [organization](../authn/README.md#organizations) of their own, and a limit is the organization's, never a person's.

Limits is an AgentRQ add-on, under the [PolyForm Noncommercial License 1.0.0](../LICENSE.md): free for noncommercial use. For a commercial license, email license@agentrq.com with the subject "Commercial License for Limits Add-on".

## Turning it on

It needs the [Sign-in add-on](../authn/README.md) on, which has the organizations. Then turn on **Enabled** in the **Limits** block of the admin config page and restart the server, or set `AGENTRQ_LIMITS_ENABLED=true` and restart.

Any valid AgentRQ Pro license key runs it, whichever add-ons the key names. It is the key Sign-in runs with.

**Without the Sign-in add-on running, this one does not run either,** and nothing is limited. The server's log and the admin config page say why.

**Nothing is limited until you set a limit.** The add-on can be turned off and on again at any time: what you set is kept, and not looked at while it is off. How long finished work is kept waits a day again after a day or longer off. A release without the add-on does not look at it either, so going back to one needs no step by hand.

## What can be limited

| Limit | What is counted |
|---|---|
| Active agent connections | Agents that AgentRQ started on a machine, and that are starting or running. |
| Machines | Machines connected to the organization, online or not. |
| Teams | Teams the organization is in, made or joined. For the [Teams add-on](../teams/README.md). |
| Projects | Projects of the teams the organization is in, whoever made them, without the archived ones. For the [Projects add-on](../projects/README.md). |

- **An agent somebody starts by hand is not counted**: AgentRQ has no session for it.
- **An agent that AgentRQ starts again**, after an update or with a new secret, is never refused.
- **An agent on a machine that has been offline for half an hour is not counted.** When the machine is back, its agents go on, also when the organization is over its limit then. The next agent is refused.
- **An agent on a machine that does not answer cannot be stopped.** Removing the machine frees its place at once, and the refusal says so unless the limit is zero. Removing it does not stop an agent still running there: AgentRQ can no longer stop or count it, and the machine has to be connected again.
- **A person signing an agent in** on a machine takes no agent's place.
- **A team takes a place when it is made or joined.** A refused invitation stays open, so it can be accepted once there is a place.
- **A project takes a place when it is made or taken out of the archive**, in the organization of the person who does it. Joining a team is not refused for its projects.
- **A team's projects count for everybody in it.** So a project somebody else makes can bring an organization to its limit of projects, or over it. Nothing is taken away then, but its people can add none, in any of their teams, until enough are archived or deleted, or they leave a team. The refusal says how many.
- **Lowering one of these limits stops and removes nothing.** It counts from the next one on.
- **A change to one of them counts at once**, on every server on the same database, without a restart. How long finished work is kept is different: see below.
- **The server's own license** may limit the running agents of a user too. Both hold, side by side.

## How long finished work is kept

**Data kept** is no number of places but a time, in days. Once it is set, finished tasks, completed or rejected, that nobody touched for longer are deleted, with their messages and files.

- **Nothing is deleted until you set a number**, and nothing by a new number before it is a day old. Until then, change it back or empty the field, and nothing is lost.
- **The page counts first.** Before it saves a shorter time, it says how many finished tasks would go now and from when, and asks. The time stays beside the field until then.
- **Nothing else is ever deleted**: no open task, workspace, doc, memory or skill. A finished task that a doc links to, or whose file a doc shows, stays too, and one that other tasks sit under, its runs or sub-tasks, until those are gone. So the page says "about" how many.
- **A day without a look counts as a new number.** When the add-on was off, the servers were down or their clock moved on for a day or longer, nothing goes for another day, and the page says from when.
- **Files on the server's own disk still go after 7 days**, as they do without this add-on, also when a doc shows them. How long the server keeps attachments is a setting on the admin config page. Files in S3 stay with their task.
- **Once a day, by one server**, however many are on the database, 20 tasks at a time with a pause in between. The server's log says how many there are before it begins, how many went for each organization, by the id of its account, and how many in all.
- **Emptying the field or changing the number stops it**, also while it is at work.
- A deleted task cannot be brought back, except from a backup of yours.

## The system defaults

Set them on the **Limits** page, which is in the admin pages' menu while the add-on is on. Every limit is there, and nothing changes before **Save**.

A limit is a whole number from 0 to 1000000. An empty field is no limit. With 0, no new one is let in, so the page asks before it saves one. If another admin changed a limit meanwhile, Save stores nothing and says which. Days start from 1.

The page uses the admins' API, for a signed-in admin. There, `unlimited` is a value too:

| Request | What it does |
|---|---|
| `GET /admin/v1/addons/limits/defaults` | The limits that are set, and everything that can have one. |
| `PUT /admin/v1/addons/limits/defaults` with `{"changes": [{"kind": "machines", "value": "3", "was": "unlimited"}]}` | Sets several, all or none. Answers 409 where a limit is no longer what `was` says, and names those in `kinds`. The page saves this way. |
| `PUT /admin/v1/addons/limits/defaults/machines` with `{"value": "3"}` | Sets one, whatever it is now. |
| `DELETE /admin/v1/addons/limits/defaults/machines` | Removes it: no limit. |
| `GET /admin/v1/addons/limits/defaults/data/preview?value=90` | How many finished tasks 90 days would delete now. It deletes nothing. `shorter` is false, and nothing is counted, unless that is less than the time that counts now. `days` is the time it counted with. `all` is false when there are more than it could count in 5 seconds. With `plansAway` nothing was counted, as nothing is deleted now (see below). |

## With plans

The [Stripe add-on](../stripe/README.md) gives organizations plans, and each plan can have limits of its own. Without it everybody has the system defaults, and a plan's limits are kept and not looked at.

- **A plan's limit counts for the organizations on that plan.** Where the plan has none, the system default counts, and so it does for an organization no admin has decided on yet.
- **The active agent connections come from the plan itself**: how many it includes for each user, and the additional ones that are paid for. A plan that includes none has the system default, and the additional ones on top.
- **Changing a plan's limit counts at once** for everybody on it. Lowering it stops and removes nothing.
- **Data kept waits a day** when the plan's number changes, and when an organization comes to another plan.
- **An organization that has no plan any more keeps its data**, and so does one whose subscription is at a price that is not known here.
- **While the Stripe add-on is off, no finished task is deleted at all**, once an organization has come to it: only it knows who is on which plan. The page says so. When it is on again after a day or longer, the numbers of days wait a day, as if set anew.

The Limits page shows what each plan says beside the system default. They are set on the Stripe add-on's **Plans** page, which uses this API:

| Request | What it does |
|---|---|
| `GET /admin/v1/addons/limits/plans/2` | The limits of its own that a plan has. |
| `PUT /admin/v1/addons/limits/plans/2` with `{"changes": [{"kind": "machines", "value": "3", "was": "__DEFAULT__"}]}` | Sets several, all or none. `__DEFAULT__` is the system default. |
| `GET /admin/v1/addons/limits/plans/2/impact?machines=3&agents=5` | How many organizations are on the plan, and how many have more than these numbers. |
| `GET /admin/v1/addons/limits/plans/2/data/preview?value=90` | How many finished tasks of theirs 90 days would delete now. |

## The audit log

Each change is in the audit log, as `admin.limit.save` or `admin.limit.delete`, with the admin who made it.
