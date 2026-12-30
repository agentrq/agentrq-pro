# Projects

A team's projects collect a piece of work in one place: what it is, who leads it, when it is due, the milestones on the way, the links that belong to it, the workspaces whose agents work on it, and its issues. Every member of the team sees and changes every project; there are no roles.

Projects are an AgentRQ add-on, under the [PolyForm Noncommercial License 1.0.0](../LICENSE.md): free for noncommercial use. For a commercial license, email license@agentrq.com with the subject "Commercial License for Projects Add-on".

## Turning projects on

A server built with this repository's add-ons (its `agentrq-pro` image, or a build after `scripts/link.sh`) lists **Projects** under **Add-ons** on the admin config page. Turn on **Enabled** and restart the server, or set `AGENTRQ_PROJECTS_ENABLED=true` before the block is first created.

Turning projects off again hides the pages, routes and agent tools, and deletes nothing: turn them back on and every project is where it was. While they're off, projects still follow the rest of the server: a member who leaves, or a workspace or task deleted meanwhile, leaves its projects and issues just as it would with them on, and an issue still follows its tasks.

### License key

Projects run only on a server under a licensed edition, `polyform-noncommercial` or `commercial`, chosen on the admin's License tab, with a license key that names this add-on: the server's own key, or one pasted into **License key** in the Projects block of the admin config page (or set as `AGENTRQ_ADDONS_PROJECTS_LICENSE_KEY` before the block is first created). The page refuses a key that is forged or for another add-on. At each start the add-on checks the edition, and that a key, its own first and then the server's, names it and the server's host, and is current or no more than 7 days past its end (the log warns through those days). The server's key is always of the server's edition; an add-on's own key may differ: a commercial one covers either edition, a noncommercial one only a noncommercial server. When the license does not cover it, the add-on stays off, the server starts without it, and its log says why.

### Limits

The Projects block sets every limit; each one's 0 is no limit. The env vars set them before the block is first created.

| Setting | Env var | Default |
|---|---|---|
| Projects a team may have, archived ones included | `AGENTRQ_PROJECTS_MAX_PER_TEAM` | 100 |
| Active projects (backlog, not started, ongoing, blocked) | `AGENTRQ_PROJECTS_MAX_ACTIVE_PER_TEAM` | 20 |
| Issues a project may hold | `AGENTRQ_PROJECTS_MAX_ISSUES_PER_PROJECT` | 2000 |
| Milestones a project may hold | `AGENTRQ_PROJECTS_MAX_MILESTONES_PER_PROJECT` | 50 |
| Links a project may hold | `AGENTRQ_PROJECTS_MAX_LINKS_PER_PROJECT` | 100 |
| Workspaces on a project | `AGENTRQ_PROJECTS_MAX_WORKSPACES_PER_PROJECT` | 50 |
| Links an issue may hold, removed ones included | `AGENTRQ_PROJECTS_MAX_LINKS_PER_ISSUE` | 500 |
| Issues one issue may be blocked by | `AGENTRQ_PROJECTS_MAX_BLOCKERS_PER_ISSUE` | 50 |
| Projects, and apart from them issues, an account may create in a minute (at most one a second) | `AGENTRQ_PROJECTS_MAX_CREATES_PER_MINUTE` | 10 |

A change past a limit is refused, naming it. Issues an event creates don't count against an account's creations, but stop once the project holds its most.

## The issue key

Before its first project, a team picks an **issue key**: three capital letters, such as `ENG`, that its issues are numbered by (`ENG-42`). It is set once and never changes. You can set it from the team's settings, or while creating the first project.

## A project

| Field | What it holds |
|---|---|
| Name | 1 to 128 characters, on one line. |
| Summary | One line, at most 255 characters. |
| Description | Markdown, at most 64 KiB. |
| Icon and color | An emoji or short text; gray, blue, purple, pink, red or sky. |
| Status | Backlog, not started, ongoing, blocked, completed, rejected or archived. |
| Priority | None, urgent, high, medium or low. |
| Lead | A member of the team, or nobody. |
| Start and target dates | Calendar days. |

The list of projects leaves out archived ones unless you ask for them. When two people change the same project at once, the second change is refused with the project's current version: reload it and try again.

**Milestones** are steps on the way, such as "Beta" or "GA", each with a name, a description and a target date, in the order you give them. Each shows its progress: its completed issues out of all its issues but the rejected ones, as the project counts its own. The Issues tab's Milestones layout lists the issues under their milestones, in that order, with No milestone last.

**Links** point to Pano docs and to anything with a URL. Pull requests, issues and runs on code hosts, and tasks and issues on this server, are recognized and named for you (`agentrq#12`); any other URL keeps the title you give it, or its address. A Pano doc of your own is shared with the team as you link it, so every member can read it; removing the link leaves it shared. A teammate's doc can be linked once it is shared with the team. A link to a doc goes when the doc is deleted, expires or is unshared from the team.

**Workspaces**: put one of your workspaces on a project to show that its agent works on it. It must be shared with the team with its tasks visible; a fork counts as its parent. Only you can add your workspace or take it off. It leaves every project when you unshare it, hold its tasks back, archive or delete it, or leave the team.

## Issues

An issue is one piece of a project's work. It is numbered across the team, `ENG-42`, and keeps that identifier when it moves to another project. It has a title, a Markdown description, a status, a priority, an assignee, a due date, and may sit in one of the project's milestones. An issue may have sub-issues, one level deep.

**Work on it** creates a task in one of your workspaces from the issue: its title, and a body with the identifier, a link back and the description, with the agent, model and effort you pick. A workspace not yet on the project is put on it. If the issue has no assignee, you become it.

**An issue follows all its tasks.** Several can work on it at once, in anyone's workspaces. As soon as one starts, the issue is ongoing, and it stays so until every task is completed; while any is blocked, the issue is blocked. A scheduled task counts as not started. A rejected task doesn't hold it up, and an issue whose tasks are all rejected is rejected. From two tasks on, the list, the board and the issue show how many are completed, and the issue names who and which agent worked on each. You can set the status by hand at any time: it holds until its tasks, taken together, reach another status. An agent can't set it while a task is open. Take the last task off the issue and the issue keeps its status.

**An issue can be blocked by other issues** of the same team, in any of its projects. It stays blocked by one until that one is completed or rejected; its own status never changes by itself. Blockers never go round in a loop: the refusal names the chain. Starting work on a blocked issue is allowed; you're told which issues it still waits on.

**An issue collects its links.** When an agent's reply, a card or a message on a task working on the issue holds a link, such as a pull request, a run or a Pano doc, the issue shows it too, with the task and the agent it came from. So does the body of a task started from the issue. You can add a link by hand or remove one; a removed link stays removed when it's mentioned again, until you add it back.

Every change is kept in the issue's history: who changed what, from what, to what.

**An event can create issues.** On an event's page, a trigger can name one of your teams' projects instead of a workspace: each time the event fires, an issue is created in that project, not started, with the trigger's title and description filled in, and you as its creator. The event's Runs tab lists the issues it created. An archived project gets none until it's unarchived; deleting the project, or leaving the team, deletes the trigger.

## Agents

Your **supervisor** works on every project of your teams through its `project` and `issue` tools: it finds, creates and updates projects, milestones, links and issues, starts work on an issue in one of your workspaces (`workOn`), marks issues blocked by others, and reads an issue's history. It can't delete anything. When you're in more than one team it names the team.

A **workspace's agent** works on the projects its workspace is on (its parent's, for a fork), through its own `project` and `issue` tools, as the workspace's owner, and `workspace get` lists those projects. Any other project, and its issues, is not found to it. It can read and update those projects and their milestones, create a project in a team its workspace is shared with, and find, file and update issues. It can't delete anything, archive a project, change links or workspaces, or start work on an issue.

What an agent creates or changes is recorded as its workspace and its agent, and counts against the same limits as yours.

## When someone leaves

When a member leaves, is removed or deletes their account, their projects and issues stay. Projects they led have no lead, issues assigned to them have no assignee, their workspaces leave the team's projects, and links to the docs they shared go with the shares. When a task is deleted, or its workspace is deleted, archived, unshared or holds its tasks back, the task stops working on its issue; so does a task moved to a workspace that is not on the issue's project, though one moved into a fork of a workspace on it stays. Deleting a project deletes its issues; deleting an issue makes its sub-issues top level. Deleting the team deletes its projects, and so does its only member deleting their account.

## Moving an account to another server

The export of an account holds the projects of the person's teams: their
milestones, links and issues, with states, blockers and history. An import
brings them into the teams that came along. Issues keep their keys, such as
`CTX-12`, where the number is free. What other people wrote stays under their
name, which belongs to nobody on the new server.

The check before the import says what to do again by hand:

- choose who leads a project and who has an issue, where that was somebody
  else: invite them into the team first,
- have the others put their workspaces on the projects.

Your triggers that create issues in a project come along with your events, as
long as the project does. The check names each one that will run. A project
left out of one import may find room in a later one; make its older triggers
again then, as the check says.

Projects past a limit of the new server are left out and named, the newest
first.

## REST API

Every route is under `/api/v1`, signed in, and answers 404 for a team you're not in. Ids are base62; dates are calendar days (`"2027-01-15"`, `""` for none). A change sends the `version` it read, in its body or as `?version=` on a `DELETE`; a stale one answers 409 `{"error":{…},"conflict":true,"version":N}`. Every refusal is `{"error":{"message","code"}}`.

| Route | What it does |
|---|---|
| `GET`, `PUT /teams/:teamId/issue-key` | The team's key, `{"issueKey":"ENG"}` (`""` until set); `PUT` sets it once, and 409 for another. |
| `GET`, `POST /teams/:teamId/projects` | Search a team's projects (`q`, `status`, `limit`, `cursor`), or create one. A create may set the team's key with `issueKey`. |
| `GET`, `PATCH`, `DELETE /teams/:teamId/projects/:projectId` | One project with its milestones, links and workspaces. |
| `POST …/milestones`, `PATCH`, `DELETE …/milestones/:milestoneId` | A project's milestones. |
| `POST …/links`, `DELETE …/links/:linkId` | A project's links: a `url` or a `docId`. |
| `POST …/workspaces`, `DELETE …/workspaces/:workspaceId` | Your workspace on a project. |
| `GET`, `POST /teams/:teamId/issues` | Search a team's issues (`q`, `project`, `milestone`, `status`, `priority`, `assignee`, `workedBy`, `parent`, `blocked`, `limit`, `cursor`), or file one. |
| `GET`, `PATCH`, `DELETE /teams/:teamId/issues/:issueId` | One issue, by its id or (to read) its identifier. |
| `POST …/:issueId/work` | Start a task on it in one of your workspaces. |
| `DELETE …/:issueId/tasks/:taskId` | Take a task off it. |
| `GET …/:issueId/history` | Its history, oldest first. |
| `POST …/links`, `DELETE …/links/:linkId` | An issue's links. |
| `POST …/blockers`, `DELETE …/blockers/:blockerId` | The issues it waits on. |
