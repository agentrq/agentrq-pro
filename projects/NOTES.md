# Projects: notes for maintainers

> Read before changing projects, issues, their links, blockers or tools.

A team's projects, their milestones, links and workspaces, and the issues in
them, which a member's task works on.

- **Projects are an add-on**, using only AgentRQ's public `backend/addon`
  package. Its tables are `addon_projects_*`. What it keeps of AgentRQ's own
  rows is its own: an issue's tasks are `addon_projects_issue_tasks` (one row
  a task), a team's key and issue counter `addon_projects_team_keys`, and a
  trigger into a project an `event_triggers` row whose `target_kind` is
  `project` and `target_id` the project's.
- **AgentRQ's tables are read through `internal/coremodel`**, row structs
  naming only the columns used, never migrated here. Tests build AgentRQ's
  schema with `addontest.Migrate`, and `coremodel`'s drift test fails when a
  column read here is renamed or dropped there. SQL on AgentRQ's tables is
  in `projectrepo` and `coredb` only.
- **The Teams add-on's rows are read and written through its Go API only**
  (package `teams`, `teams/api.go`), in the add-on's
  own transactions: `teams.Member`, `teams.LockTeam`, `teams.SharePanoDoc`,
  and its queries (`Members`, `Teams`, `WorkspaceShares`, `TeamWorkspaces`,
  `PanoDocShares`) joined as derived tables, `(?) AS workspace_shares`. No
  SQL here names an `addon_teams_*` table. Tests seed team rows with
  `teammodel`, which `addontest.Migrate` makes.
- **A team or project the caller can't see is 404**, never 403 or 409.
  Membership is read inside each write's own transaction.
- **Every write names the version it read.** A mismatch answers 409
  `{conflict, version}`; a tool's refusal says `(version now N)`.
- **The team's key is `[A-Z]{3}`, set once, and apart from the team's
  version.** Setting the key it has changes nothing. A project create may set
  it in its own transaction, 409 for another; `teamVersion` is read and
  ignored. It is `varchar(3)`, not `char(3)`, which a database may pad.
- **Lock order is task rows, then the team row, then the project row, then
  issue rows in id order, then the team's `addon_projects_team_keys` row**,
  on every path, AgentRQ's hooks included. A task's row lock guards its
  `addon_projects_issue_tasks` row. Anything else deadlocks against the task
  follower or an issue move.
- **A share change is the one exception** (`WorkspaceUnshared`): it holds the
  team and workspace, so it takes the linked tasks with NOWAIT and Teams
  releases both before waiting. Blocking there deadlocks.
- **A task paused as somebody left is still to be begun**: its issue keeps
  it. `followTaskChange` locks no issue for one paused before it began, or
  started again (`pausedOrBack`), as many go in task order, not issue order.
  One already begun is paused as it is reopened: that one its issue follows.
- **A scheduled task counts as not started, whichever kind of schedule**: an
  edit from one kind to the other runs no hook, so a rule that told them apart
  would leave the status and the progress saying two things.
- **Each cap is counted under a row lock**: projects under the team row,
  milestones, links and workspaces under the project row, issues under the
  project row, blockers under the key row. A reached cap is 429, naming it.
- **An organization's limit is asked for with `takePlace` once the project,
  and the workspace made with it, are saved** (`projectrepo/limit.go`), after
  every lock above: it holds the rows of organizations. A project made archived
  asks for nothing, and one taken out of the archive asks, whatever its new
  status.
- **Only whoever does it is asked, but everybody in the team is held**: the
  project counts for them all. Holding one's own organization alone lets two
  team-mates, each in another team they share, both take the last place.
- **The issue follows all its tasks in `Hooks.TaskChanged`**, in the task's
  transaction (`projectmodel.IssueStatusOfTasks` is the rule). A task on no
  issue costs one read by key of `addon_projects_issue_tasks`: AgentRQ's task
  row knows no issue.
- **A status set over the tasks' is kept with the one it stands over**
  (`held_over_status`), not with a flag: it holds until the tasks' own status
  is another. 0 is no hold, so issues from before the column need no migration.
- **A completed task that expires still counts** (`expired_tasks`): without it
  an issue under way would go back to not started, and its progress with it.
- **Only a person sets a status over an open task**: an agent would close an
  issue others still work on.
- **A task moved leaves its issue in `Hooks.TaskMoved`** unless its new
  workspace, or a fork's parent, is on the issue's project: a fork works for
  its parent, so a merge keeps its tasks on their issues.
- **Work on it is `Host.CreateTask`**, so every task rule holds; its store
  locks the issue, maps the workspace onto the project and writes the issue
  task row in the task's transaction. The links in its body are copied after
  it commits. AgentRQ's refusal, a task limit say, is an `addon.Refusal`:
  REST answers its status and message, a tool its message, never a 500.
- **A part goes in the same transaction as what it rests on**, through the
  hooks: task delete, workspace archive, delete and id reset and a doc
  deleted are AgentRQ's (`addon.Hooks`, `Hooks`); team delete, a member
  leaving, an unshare or tasks held back and a doc unshared are Teams'
  (`teams.AddHooks` from `init`, `TeamHooks`). A deleted doc's links go
  through `PanoDocDeleted`, so they go while Teams is off too.
  A trigger into a project goes with the project, the team and its owner
  leaving; AgentRQ's own sweep never deletes it. Archiving keeps it.
- **An account's reset id moves by its column's name**, `...UserID` or
  `...By` (`internal/accountid`), in the `AccountIDReset` hook and again at
  each build, for the resets a server without Projects made: not in `Start`,
  as an event before it would delete root's trigger. An activity's
  from and to values move only under `projectmodel.AccountActions`: a new
  action whose values are accounts goes there, and a test asks.
- **A workspace's reset id moves in the `WorkspaceIDReset` hook, and at each
  start for a reset no hook saw** (`project.FollowResets`), made by a server
  without Projects: after Teams' start, whose shares say what a team can still
  read. A place on a project put back since stays, and the former one goes; so
  does one in a team that cannot read the workspace's tasks any more, and
  those tasks leave its issues. What
  fails is logged and tried at the next start, and stops no server.
- **Hooks never publish.** What they change is told through
  `addon.AfterCommit`, so a rolled-back change tells nothing, to the
  `HookSlot`'s notifier read when it runs.
- **Open pages are told on AgentRQ's live stream** as `team.project.*` and
  `team.issue.*`, `{id, action}`, scoped to the team (`LiveEvent.Scope`),
  to members with a page open; nobody
  listening reads nothing. A change naming no project (a part dropped, a key
  set, an owner's workspace or doc changed) sends `team.project.updated`
  with no id. A task's events, followed from `Host.Events`, tell its issue.
- **A trigger's check runs before AgentRQ saves it**, apart from the save:
  one whose project or owner goes meanwhile is deleted when it next fires,
  since no later delete can find it.
- **The links a task's messages hold are copied onto its issue after the
  message commits**: a failure is never returned, and the copy is tried again
  in the background for 10 minutes (`internal/again`), then logged. A
  removed link keeps its row, so the next mention does nothing.
  `linkclass` mirrors `classifyLink` in AgentRQ's
  `frontend/src/composables/useTaskLinks.js`; both are tested against
  `linkclass/testdata/classify.json`, so change both together.
- **A linked task's title is for whoever may read the task**: its owner, or a
  team that may read its workspace's tasks (`reach.LinkReader`). An agent,
  the supervisor's too, reads as the team, never as its owner. Anyone else gets
  the stored id, which the page shows as "Unavailable task".
- **Blockers never close a loop**, checked under the team's key row after
  both issues' rows, with a recursive CTE.
- **Tools call the controllers REST calls**, so every rule and cap holds;
  there are no deletes. Their payloads live in `teamtools`, shared by the
  supervisor's (`projectmcp`) and a workspace's (`workspacetools`). A
  workspace's agent reaches only the projects its workspace is on, read again
  on every call.
- **People are named by the controllers, never in SQL**: rows hold account
  ids, and one `people.Users.Name` a page puts the names in, after its last
  read ([Teams' notes](../teams/NOTES.md#people-internalpeople)).
- **A member is an account**, whose id is not always the signed-in person's:
  a page's "me" is the member row marked `you`.
- **Without Teams built in the start, `Build` answers
  `addon.ErrDependencyOff`** (`teams.Built`, not Teams' setting), and the
  server starts without the add-on; `Check` never refuses for it.
- **Off, the add-on is not built, but its hooks still run**: AgentRQ's
  are on `AddOn` and run whatever the settings, since its tables are there
  either way and its rows must follow AgentRQ's. Its part in Teams' own
  changes (`TeamHooks`: a team deleted, a member leaving, a workspace or
  doc unshared) is on Teams' hook list through `teams.AddHooks`, and runs
  while Teams is on, or when a member's account is deleted, on or off. What
  they tell goes
  through the `HookSlot` Build sets: off, they tell nobody and name no
  agent in an issue's history.
- **An emptied account needs no hook here**: its person stays in the team, so
  what they lead and what is assigned to them stays, and its workspaces',
  tasks' and docs' parts go with those
  (`internal/accountid/emptied_test.go`). A team it was alone in ends, which
  is `TeamDeleting`.

## A team's file, and an account's (`projectdata`)

Projects writes its lists into the team's file (`teams.Hooks.TeamData`), and
[Teams' rules](../teams/NOTES.md#a-teams-file-and-an-accounts-teamdata) hold
here as well.

- **The file has the team's projects, whole**, with everybody's workspaces and
  tasks on them by their ids, as each member sees them. People are ids too,
  whom Teams' part names. While Projects is off the file has no projects.
- **Issues are read a page at a time, by their number** (`IssueRows`), and never
  with the projects: a team may have tens of thousands. One on a project made
  since the projects were read is left out with it.
- **What a project is called is its team's**: while the server's admin lets no
  team into a file, the account's section has the projects' ids alone, by which
  a trigger still finds its project.
- **An account's section has the names of its projects alone**, so that AgentRQ
  asks Projects where the file's triggers go. A trigger goes to what its project
  became in a team the account is in (`ImportedProjects`). It is AgentRQ's to
  import: whoever approves it is shown the name the project has here. One whose
  project is not here is named in the check.

What follows is the import of a team's file, which Teams calls in its own
transaction (`teams.Hooks.ImportTeamData`), once to check and once to write.
While Projects is off, whoever imports is told that no project comes in.

- **What somebody else did stays theirs, by name** (`ImportedPerson`): the row
  names them by an id no account has, where it names an account otherwise.
  `WithImported` puts their names in, wherever `people.Users` does. The name is
  the file's word, like all in it. A lead or an assignee is a member, so there
  others become nobody until they join, and the check says how many.
- **What the file names is looked for among the account's own**: a task, a doc
  or a workspace of somebody else is left out. A doc or a workspace also has to
  be shared with the team by then: Teams' part says which it shares.
- **What others see at once is a count of its own**, with the names it has here,
  for a team somebody else is in or invited to (`count`). A sentence would not
  do: AgentRQ shows only so many, and an edited file could fill them.
- **An issue follows the tasks that came along, as they are here** (`follow`):
  an open one comes in blocked. The file's status stands where it was set by
  hand, or where only finished tasks are left of an issue that is not done.
- **Somebody of a file is a row in `addon_projects_imported_people`, for good.**
  Rows of issues and history name that id. Once they join, `linkMember` sets
  their account on it, and the pages show the account. They go on saying
  "(imported)" after the name, as a file can be edited and says who did what.
- **What they led or were to do waits in `addon_projects_imported_choices`**, as
  only a member may have it. It is theirs as they join, but for what somebody
  else was given meanwhile.
- **An issue keeps its number where it is free** in the team, else it has the
  next one, and the check names it. A team here keeps the issue key it has.
- **`addon_projects_imported_rows` says what a project of a file became, and each
  milestone, issue, link, workspace and task of it.** It outlives them, so that
  one deleted here does not come back, and goes with the team. A later file adds
  to a project; it changes nothing there, not a status either: an issue that
  gets its tasks keeps its status, and theirs is held over (`connect`). Of an
  issue that is here only tasks and links to Pano docs come in later, as they
  need the account's own data.
- **An import holds its tasks with `NOWAIT`** (`OwnTasks`): a task's row is taken
  before its team's everywhere else, and an import has the team by then. One that
  somebody is changing is `limit.ErrMeanwhile`, and the import runs again.
- **What is over a cap stays out with a sentence**, as a project past the
  organization's limit does: the oldest come first.
- **A link to a page of the old server leads to that page here** when it came
  along. The export says which links are its own (`own`), as this server cannot
  know the old one's address.
- **An id stands for one thing in the whole file**, as all of them are in that
  one table: a file with an id twice is refused.
- **The agents' names do not come along.**
- **2,000 issues with 3 MB of text, 40,000 lines of history and 6,000 links
  are 9 MB, 1.8 MB packed** (measured 2026-12-29); a section may have 64 MB.
