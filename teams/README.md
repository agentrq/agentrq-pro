# Teams

A team is a group of accounts on one server that share their work: each member
shares workspaces with the team, and the other members read their tasks, live,
with their files, and their memory, unless the share holds those back; team
workspaces own skills of their own, which the members' agents read and
improve; and Pano docs are shared with the team one by one. Every member is
equal: there are no roles.

Teams are an AgentRQ add-on, under the
[PolyForm Noncommercial License 1.0.0](../LICENSE.md): free for noncommercial
use. For a commercial license, email license@agentrq.com with the subject
"Commercial License for Teams Add-on".

## License key

Teams run only on a server under a licensed edition, `polyform-noncommercial`
or `commercial`, chosen on the admin's License tab, with a license key that
covers them: one that names `teams`, or `projects`, since Projects need Teams.
It may be the server's own key, one pasted into **licenseKey** in the teams
block of the admin config page (or set as `AGENTRQ_ADDONS_TEAMS_LICENSE_KEY`
before the first start of a release that has the setting; the page's value
wins after it), or the one set for Projects alone
(`AGENTRQ_ADDONS_PROJECTS_LICENSE_KEY`).
They are tried in the order: Teams' own, the server's, Projects'.

The page refuses a key that is forged or does not cover Teams. At each start
Teams check the edition, and that a key covers them, names the server's host,
and is current or no more than 7 days past its end (the log warns through
those days). When none does, Teams stay off, the server starts without them,
and its log says why. Nothing is deleted: the teams are back at the next
start with a key that covers them. Projects stay off meanwhile too.

## Turning teams on

A server built with this repository's add-ons (its `agentrq-pro` image, or a
build after `scripts/link.sh`) lists the **teams** block under **Add-ons** on
the admin config page. Turn on **enabled** and restart the server, or set `AGENTRQ_TEAMS_ENABLED=true`
before the block is first created (after the first start the stored config
wins over env vars).

Off, which is the default, the server serves none of Teams: no team pages,
routes or invitations, and nothing is shared through a team, so a member's
agents and pages see only their own account's work. Nothing is deleted: the
teams, members, shares, team skills and team memory choices made stay, and
are all back when Teams is turned on again. While Teams is off, its rows
still follow the rest of the server: a workspace or Pano doc deleted
meanwhile, or a member's account, leaves its teams just as it would with
Teams on.

## When a member deletes their account

They leave every team, and their workspaces, docs, Git
Sync and invitations go with them. A team with other members stays, with its
team workspaces, skills and projects. A team workspace started from one of
theirs keeps its name, mission and self-learning note, which are the team's.
What the person did stays in the team's activity as "Someone", without what
they shared and connected. A team they
were the only member of is deleted, with its skills, projects and activity.
While Teams is off, the files of such a team's skills stay in storage until
the server next starts with Teams on.

### Moving a team to another server

A team has a file of its own, with its members, team workspaces, skills and
projects. Any member exports it, in the team's settings, and it is imported
where a new team is made. One member does it for all:

1. Export your account (Settings, Your Data) and the team on the old server.
2. On the new server, import the team, then your account, then the same team file
   once more. A trigger that creates issues comes in only when its team is there,
   and the last import adds what came with your account, such as the workspaces
   you share with the team.
3. Invite the others: the team's members page lists them, with the addresses of
   the file, for 30 days, or until an invitation sent by then ends. Whoever joins
   with that address gets back what they did, led and were to do.
4. Each of them imports their own account and then the same team's file, which
   shares their workspaces with the team again.

Before you approve, the page lists what comes in, what others will see and what
is left out, and shows every text that agents can read. What other people wrote
stays under their name until they join, and is marked as imported after that
too, as a file can be edited. Nobody comes into the team by a file, and the page
says of nobody outside your organization whether they have an account.

Importing the same file twice makes no second team, also when two members of one
organization do it; a later file adds what is new, and changes nothing that is
here. Set up the Git Sync of a team workspace again.

### Upgrading a server that already has teams

Until v0.27.19 Teams were part of AgentRQ itself and always on. The first
release that has them here moves every team, with its members, shares,
invitations and skills, at its first start. Before that start:

1. **Back up the database**, and the stored files. There is no way back
   without one: on SQLite the old release refuses to start on the upgraded
   database, and on Postgres it starts and shows no teams. Upgrading again
   brings them back.
2. **Set `AGENTRQ_TEAMS_ENABLED=true`.** The old release had no such setting,
   so without it Teams come up off, and Projects with them. It counts at that
   first start only; later, turn on **enabled** on the admin config page and
   restart.
3. **Have a license key that covers Teams** (above). One that names `projects`
   does.
4. **In cluster mode, stop every instance** before starting any on the new
   release: the old one uses the tables this one renames.

A server that upgrades on plain AgentRQ, without these add-ons, shows no teams
and keeps their data. It gets them back when it moves to a build with the
add-ons, by the same steps.

### Invitations

Members join by invitation. An invitation goes by email when the server sends
email (`AGENTRQ_SMTP_HOST`) and **emailInvites** is on; either way the inviter
is given the link to share, which is the only way in without email. A link is
`<AGENTRQ_BASE_URL>/invite#<token>` and works once, for the invited address,
for 7 days.

- **One address gets at most three invitation emails a day**, from all teams
  together. Whoever invites it once more has only the link to share.
- **On a server whose license limits its accounts**, an open invitation to a new
  address holds one of them while there is one left. Without one, people can
  still be invited: somebody new is told at the sign-in that there is no room,
  and can sign in once there is. The inviter is not told, as the answer would
  tell which addresses have an account. Revoke the invitation and invite again
  to hold an account that is free by now.
- **With sign-ups closed** (`account.signUpsOff`), an open invitation from before
  still lets its address sign up. One made since is for people who have an
  account, and the form says so. **Resend** makes a new one, so it takes that
  right from an address without an account.

### Limits

The teams block sets every limit; the env vars set them before the block is
first created. The server refuses to start on a negative value.

| Setting | Env var | Default |
|---|---|---|
| **maxInvitesPerDay**: invitations one team may create in any 24 hours, revoked and declined ones included. `0` turns invitations off. | `AGENTRQ_TEAMS_MAX_INVITES_PER_DAY` | 10 |
| **maxInvitesPerUserPerDay**: invitations one account may create in any 24 hours across all its teams, revoked and declined ones included, so creating more teams sends no more. `0` is no per-account cap. Both caps apply: the first one reached answers 429, saying which. | `AGENTRQ_TEAMS_MAX_INVITES_PER_USER_PER_DAY` | 20 |
| **maxTeamsPerUser**: teams one account may be in. Past it, creating a team or accepting an invitation answers 403; an account already past it, after the cap is lowered, keeps its teams. `0` is no cap. | `AGENTRQ_TEAMS_MAX_TEAMS_PER_USER` | 0 |
| **emailInvites**: email each invitation when the server sends email. Off, none is sent and the inviter shares the link by hand. Other emails are unaffected. | `AGENTRQ_TEAMS_EMAIL_INVITES` | true |
| **maxSkillsPerWorkspace**: skills one team workspace may hold. An agent saving a new team skill over it is told to improve an existing skill or ask the human; a member importing is refused the same way. `0` is the default. | `AGENTRQ_TEAMS_MAX_SKILLS_PER_WORKSPACE` | 100 |

## Team skills

A team workspace has its own settings page: the cog beside it in the team
sidebar, or **Team settings → Workspaces**. **General** holds its mission and
self-learning strategy, **Skills** the skills it owns, and **Git Sync** pushes
those skills as a workspace's Git Sync does ([Skills](https://github.com/agentrq/agentrq/blob/main/docs/SKILLS.md#git-sync)).
Any member can start, change or stop it, and the push goes through that
member's own GitHub App installation or GitLab connection, to
`.agentrq/skills/<teamWorkspaceId>/<name>/`, so team workspaces whose skills
share a name keep a folder each. If that member leaves the team, the push
fails until another member saves the sync again with their own connection.

A workspace's **Settings → Skills** lists the skills of the team workspaces
it is shared into, under **Team skills**, each with this workspace's switch:
turning one off keeps it out of this workspace's agents' reach. When one of
your own skills of the same name is on there, yours wins; **Use the team's
instead** turns yours off in that workspace. A team's skills are changed on
the team's **Skills** page. An agent's new skill in a workspace shared with a
team goes to the team workspace.

An import into a team workspace reads a private repository through the
importing member's own GitHub or GitLab connection, so each member imports
only what they have connected themselves.

Because several people write a team skill, `skills.load` shows each file's
version and `skills.save` must send it to replace the file. A save made on an
older version is refused with the version there is now, to read and merge
first. Adding a new file needs no version.

## More

- What a teammate reads of a shared workspace, team mode and its pages, and
  sharing a Pano doc: [Pano](https://github.com/agentrq/agentrq/blob/main/docs/PANO.md) and the app's own pages.
- For developers: [NOTES.md](NOTES.md), the REST API's team routes in
  [openapi.yaml](openapi.yaml) (a fragment of the server's
  [`backend/openapi.yaml`](https://github.com/agentrq/agentrq/blob/main/backend/openapi.yaml)),
  the browser specs in [`qa/`](qa), and the web app's part in
  [`frontend/`](frontend/README.md).
