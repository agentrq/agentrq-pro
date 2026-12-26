# Limits

An admin sets how many agents, machines and other things an organization may have. When there is no place left, the next one is refused, with a text that says which limit was reached.

Everyone is in the [organization](../authn/README.md#organizations) of their own, and a limit is the organization's, never a person's.

Limits is an AgentRQ add-on, under the [PolyForm Noncommercial License 1.0.0](../LICENSE.md): free for noncommercial use. For a commercial license, email hi@agentrq.com with the subject "Commercial License for Limits Add-on".

## Turning it on

It needs the [Sign-in add-on](../authn/README.md) on, which has the organizations. Then turn on **Enabled** in the **Limits** block of the admin config page and restart the server, or set `AGENTRQ_LIMITS_ENABLED=true` and restart.

Any valid AgentRQ Pro license key runs it, whichever add-ons the key names. It is the key Sign-in runs with.

**Without the Sign-in add-on running, this one does not run either,** and nothing is limited. The server's log and the admin config page say why.

**Nothing is limited until you set a limit.** The add-on can be turned off and on again at any time: what you set is kept, and not looked at while it is off. A release without the add-on does not look at it either, so going back to one needs no step by hand.

## What can be limited

| Limit | What is counted |
|---|---|
| Active agents | Agents that AgentRQ started on a machine, and that are starting or running. |
| Machines | Machines connected to the organization, online or not. |
| Teams | Teams the organization is in, made or joined. For the [Teams add-on](../teams/README.md). |
| Projects | Projects of the teams the organization is in, whoever made them, without the archived ones. For the [Projects add-on](../projects/README.md). |

- **An agent somebody starts by hand is not counted**: AgentRQ has no session for it.
- **An agent that AgentRQ starts again**, after an update or with a new secret, is never refused.
- **An agent on a machine that has been offline for half an hour is not counted.** When the machine is back, its agents go on, also when the organization is over its limit then. The next agent is refused.
- **A person signing an agent in** on a machine takes no agent's place.
- **A team takes a place when it is made or joined.** A refused invitation stays open, so it can be accepted once there is a place.
- **A project takes a place when it is made or taken out of the archive**, in the organization of the person who does it. Joining a team is not refused for its projects.
- **A team's projects count for everybody in it.** So a project somebody else makes can bring an organization to its limit of projects, or over it. Nothing is taken away then, but its people can add none, in any of their teams, until enough are archived or deleted, or they leave a team. The refusal says how many.
- **Lowering a limit stops and removes nothing.** It counts from the next one on.
- **A change counts at once**, on every server on the same database, without a restart.
- **The server's own license** may limit the running agents of a person too. Both hold, side by side.

## The system defaults

Set them on the **Limits** page, which is in the admin pages' menu while the add-on is on. Every limit is there, and nothing changes before **Save**.

A limit is a whole number from 0 to 1000000. An empty field is no limit. With 0, no new one is let in, so the page asks before it saves one. If another admin changed a limit meanwhile, Save stores nothing and says which.

The page uses the admins' API, for a signed-in admin. There, `unlimited` is a value too:

| Request | What it does |
|---|---|
| `GET /admin/v1/addons/limits/defaults` | The limits that are set, and everything that can have one. |
| `PUT /admin/v1/addons/limits/defaults` with `{"changes": [{"kind": "machines", "value": "3", "was": "unlimited"}]}` | Sets several, all or none. Answers 409 where a limit is no longer what `was` says, and names those in `kinds`. The page saves this way. |
| `PUT /admin/v1/addons/limits/defaults/machines` with `{"value": "3"}` | Sets one, whatever it is now. |
| `DELETE /admin/v1/addons/limits/defaults/machines` | Removes it: no limit. |

Each change is in the audit log, as `admin.limit.save` or `admin.limit.delete`, with the admin who made it.
