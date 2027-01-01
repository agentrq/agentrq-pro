# Teams: notes for maintainers

> Read before changing teams, invitations, shares, team mode, team skills or
> team memory. What admins and members see is in [README.md](README.md).

Teams is an add-on, registered from `teams.go` and using AgentRQ's public
`backend/addon` package; its web app code is `frontend/`
([README](frontend/README.md)). Its tables are `addon_teams_*`. "Core" here is
AgentRQ, the `agentrq` submodule.

## Teams (`team`, `teamrepo`)

- **A team, invitation or member the caller cannot see answers 404, never 403 or 409.** A 403 tells a stranger the id exists; so would a version conflict, which is why `changeTeam` reads the membership before it reports one.
- **Every member is equal: there are no roles.** Who may do what is decided outside AgentRQ, so no check here may grow one back. The last member leaving deletes the team.
- **Every team change starts with `changeTeam`** (`UPDATE teams SET version = version + 1 WHERE id = ? AND version = ?`), the version the client loaded. A mismatch is 409 `{conflict, version}`. The UPDATE also holds the row (Postgres's row lock, SQLite's write lock) until the transaction ends, so the membership and caps read after it see every change committed before. Accept and decline name no version (the invitee never loaded one) and use `bumpTeam`, which locks the same way.
- **Membership a write depends on is read in the write's own transaction, after the lock, never before it.** Older changes read it in the repository; a change moved to its controller reads it through the `tx` of `Transaction`, after `tx.ChangeTeam`, and its plain writes (`SaveGitSync`, `SaveTeamWorkspaceTexts`) check nothing. `whileLocked` in `team_rules_test.go` proves a check sees a change committed while it waited.
- **Every change writes its `addon_teams_management_activities` row in the change's own transaction**, so a refused or rolled-back change leaves none. Rows outlive the team on purpose: they are the record an outside permission system audits.
- **Teams' audit actions are its own (`teamentity/audit.go`), named by the server's convention** ([docs/agents/audit.md](https://github.com/agentrq/agentrq/blob/main/docs/agents/audit.md)): `team.create`, `team.rename`, `team.delete`, `team.export`, `team.import`, `team.member.remove`, `team.leave`, `team.invitation.create`/`.revoke`/`.accept`/`.decline`/`.expire`, `team.workspace.update`, `team.workspace.skill.give`/`.import`/`.delete`, `team.workspace.skill.file.save`/`.delete`, `workspace.team_skill.update`, `team.workspace.git_sync.save`/`.delete`; each constant is `Audit` and every word in CamelCase. Sharing a workspace or a doc with a team, leaving a teammate's memory out and copying a teammate's task are a person's own choices: not audited. `teamentity/audit_test.go` holds the names and keeps the old ones and the dropped ones gone; core's `backend/audit` declares no team action.
- **An invitation is accepted only while its inviter is still in the team.** Checked at accept, so a removed inviter's invitations die without being revoked.
- **The daily cap counts every invitation created in the last 24 hours, revoked and declined ones included.** Otherwise revoking would reset it.
- **The per-account cap locks the inviter's `users` row too (`lockUser`, after `changeTeam`).** The team lock alone lets one account's parallel invites to two teams both pass it on Postgres.
- **The team cap (`teams.maxTeamsPerUser`) is checked only when an account creates or joins a team, counted under `lockUser`.** It never removes anyone: an account past a lowered cap keeps its teams.
- **An organization's limit is asked for with `limit.Take` once the member's row is in** (`Teams`, `teamrepo/limit.go`), after every other lock: it holds the organization's row. An accept into a team the account is already in asks for nothing. Its refusal reaches the person with `OrganizationLimitReason`: a 403 without a reason reads as an invitation for another email.
- **Inviting answers the same whether the address has an account or not**, also with the license full and when a read fails: anybody may make a team and could ask for any address. An invitation made without room is `Unreserved`, or those held would lock each other out as they sign in. (With exactly one account free, signing up a second person still tells.)
- **The emails to an address are counted in a table of their own** (`InvitationEmails`), not by the invitations, which go with their team.
- **Only the SHA-256 of an invitation token is stored.** The link carries the token in its `#fragment`, so it never reaches a server log. It is shown once, in the answer to the invite, whether or not a mail was sent.
- **Read access goes through `CanReadWorkspaceInTeam`, never through an owner check.** It sees a fork through its parent's share and hides archived workspaces. The existing owner checks must stay as they are.
- **Only a parent workspace is shared; a fork follows its parent's share** and shows under its parent's name.
- **A team workspace is a `addon_teams_workspaces` row, and a share belongs to it by `team_workspace_id`, never by name.** A new share joins the one whose `name_key` (`teamview.WorkspaceKey`, computed in Go: SQLite's `LOWER` folds ASCII only) matches its name, or creates it under the team lock, so a rename later moves nothing. The row outlives its last share, so what it owns survives; it goes with the team.
- **A workspace takes its agent's mission and self-learning note from one team at most** (`oneTeamText`, under a lock on the workspace row). A new share into a second team starts on its own text (`own_*`, stored negated: opt-in by default), and turning it on there is refused. The agent reads them only through `workspaceTexts` in `app`, so MCP clients need no new tool.
- **A share change takes the team, workspace, linked tasks, then share.** Use NOWAIT for the workspace and tasks and wait only after rollback. Emptying takes tasks, workspaces, then the last member’s team, so waiting inside the change deadlocks.

## Team mode (`teamview`, `teamapi/routes_team_view.go`)

- **A read of one row passes `CanReadWorkspaceInTeam` on the row's own workspace; a read across the team takes its workspaces from `ListTeamWorkspaces` and nothing else.** Never select by a workspace id the client sent. `TeamWorkspaceInfo` after the check filters nothing on purpose: a second filter would hide a broken check from the mutation tests.
- **After the check, read as the owner through the owner's own crud method** (`GetTask`, `GetMemory`, `GetAttachment`…). That is how a fork, an archive or storage behaves as it does for the owner. The `System*` crud methods check nothing: call them only with ids a check allowed.
- **A teammate sees only the Pano docs shared with the team** (`addon_teams_pano_doc_shares`), never through a task: `GetTask` drops `panoDocs`, and the tasks it is linked to (`blockedBy`, `blocks`), which may be in a workspace the team does not see. A shared doc is read as its owner after `PanoDocOwnerInTeam`, without comments, tasks or writing workspaces, which name the owner's workspaces; its files go on the team's route, like a task's.
- **A shared task keeps the ids of the people who worked on it (`createdByUserId`,
  `byUserId`), also of somebody not in the team, and never their names**: the page
  says "Member", and without the id it would credit the owner with their work.
- **A team's skills are the ones its team workspaces own; teammates' own skills are never listed to the team** (links and their listing were retired). There is no list across the team: team mode reaches them from a team workspace's task list. See [Team skills](#team-skills).
- **A team has no memory of its own.** In a workspace shared with a team, the workspace MCP's `memory.md` is an index built at each load (`controller/agentworkspace/memory.go`), and `<workspaceId>/<name>` reads a member's memory, read-only, after `CanReadWorkspaceInTeam`. Never store the index: it must follow every share and removal. It loads at `mcp.BuiltMemoryVersion`, offering no version, and a plain `memory.md` save there is refused with the agent's own `<id>/memory.md`: else a version-0 save conflicts and "load it again" shows the index again.
- **Each owner chooses whose memory their own workspace's index lists (`addon_teams_memory_exclusions`, no row = included).** `teamview.MemoryPeers` is the one filter, for the index and for `<workspaceId>/<name>` alike, given to the memory tool and Git Sync as the Teams add-on's parts' `WorkspaceMemory` (`teamparts`); a row never touches the teammate's side. A row outlives an unshare, but leaving, a removal and a team's deletion drop every row between two people who no longer share a team (`dropStaleExclusions`), so a teammate who comes back starts included.
- **A person reads a teammate's memory from their own workspace (`teammateWorkspace`): its `TeamPeers`, then `CanReadWorkspaceInTeam`, then the owner's own `ListMemories`/`GetMemory`.** Not `MemoryPeers`: a row in `addon_teams_memory_exclusions` is what your agent reads, never what you may.
- **A share can hold its tasks or memory back (`hide_*`, stored negated so an old row shares both; a `default:true` would drop a false on INSERT).** Tasks: `CanReadTasksInTeam`, `ListTeamReaders` and the task list; memory: `ListTeamPeerWorkspaces`, which keeps the workspace itself. `CanReadWorkspaceInTeam` ignores them, since the memory read uses it. `hide_skills` is no longer set: only the startup link conversion reads it, so a share change leaves it as it was.
- **A file's link in team mode is the team's route** (`/api/v1/teams/:teamId/tasks/:taskId/attachments/:id`), in every response and event. The public `/storage` link has no session, so a teammate would keep the file after the share ends. A card names its images by the same links, inside the message's metadata: they change with the files', or the page refuses them as no file of the message.
- **Team task events go on the account stream as `team.<type>` with `teamId`.** The plain type would land in the Me pages, which list and cache the account's own tasks. Readers are queried at every event, never cached, so an unshare, a removal or an archive stops them at once. They are the readers of the task's current workspace: an event for a task that has moved since goes to no team.
- **A team workspace's skills write activity only for create, delete, give and opt changes**: each writes a management activity and a `team.skill.*` event; a file save writes neither, or an agent's edits flood both. See [Team skills](#team-skills).
- **The team REST routes are the add-on's (`teamapi.Routes`), added on the signed-in `/api/v1` router after every core route, as an add-on's `Parts.Routes` are.** Core's handler has no team route: `TestServer_NoRouteOfTheServersTakesATeamRoute` (`server_api_test.go`) fails when a core route would answer a team route's method and path first. A team error is answered by `teamErrorBody` with the status and body core answered it with when the routes were its own (`teamapi/errors_test.go` pins them); core's error mapping no longer knows team errors.
- **Every change that ends shares goes through `keeping` in `team`** with the copies `teamskill`'s `KeepTeamSkills` planned; a new path that ends a share without it drops the person's team skills. The team's own skills are deleted with the team, blobs purged after the commit.

## Team skills

`teamskill`, and `teamparts/skills.go` for what the skills tool says. Core's
account skills are in [AgentRQ's notes on skills](https://github.com/agentrq/agentrq/blob/main/docs/agents/skills.md).

- **A team skill's file is replaced only on the version its writer read.** `UpsertTeamSkillFile` updates `WHERE version = ?`, so a race is a conflict, not a lost write; without a version it may only create.
- **A team workspace owns skills of its own**, in the Teams add-on's tables (`addon_teams_skills`, `addon_teams_skill_files`) and its own file store (kept like skills: `<storage.dir>/addon-files/teams/` on disk, `addon-teams` on S3; keys `t-<team workspace>/skill-<id>/<blob>`, never served publicly): they belong to no member, so they outlive any of them. Team skills that are still in core's `skills` table (rows with a `team_workspace_id`) are moved into those tables, ids and versions kept, by the migration step `handOverTeamSkills` (`internal/app/team_skill_handover.go`), which lists their files' keys in `team_skill_file_moves`; at start, `moveTeamSkillFiles` copies each from the skill store to the add-on's under the same key, then deletes it from the skill store. A key leaves the list only once moved or when the skill store answers `fs.ErrNotExist` (`addon.Files`' not-found, S3's `NoSuchKey` too); any other read error keeps it for the next start, or a store down for a moment loses the file for good. A deleted team's files are purged from the add-on's store (`PurgeTeamSkillBlobs`); a kept copy's, which are the account's, from the skill store (`PurgeSkillBlobs`). Giving a skill to a team moves it the same way: the account's skill is deleted through `addon.AccountSkills.Delete` in the same transaction. A shared workspace is opted in to all of them while its share's `auto_opt_in_skills` is on; a `TeamSkillChoice` row records an opt-out (or an opt-in that wins a name clash), and an update never clears it. `skillStore` merges them into search with the own skill winning a clash, and opted in means readable *and* writable by the agent. They reach it as the Teams add-on's parts' `WorkspaceSkills` (`addons/teams/teamparts/skills.go`), which also places a new skill (`team`/`teamWorkspace`, added to `skills save` as `SaveFields`) and words every team sentence the tool says; `skillStore` and `controller/mcp/skill.go` name no team.
- **An agent's new skill in a shared workspace goes to the team workspace** unless `team:false`; with two, `teamWorkspace` is required and the refusal lists them. An agent's delete opts its workspace out; the skill goes when no workspace is opted in. Over `teams.maxSkillsPerWorkspace` the agent is told to improve an existing skill, not to make room itself.
- **Losing a team workspace (leaving, removal, unshare, the team deleted) copies what the workspace was opted into to its owner's account**, on in that workspace: their own skill of the name when its files are the same, else a copy, renamed `<name>-<team workspace>` on a clash. The blobs are written before the change and the plan is checked again under the team's lock (`ErrTeamSkillsChanged` → plan again); without that check a file saved meanwhile is lost from the copy.

## A deleted account (`teamrepo/account.go`, `serverHooks`)

- **It runs while Teams is off too, so it has only the transaction**: no
  host, so no new id (the "left" activity takes the membership's) and no file
  store. A deleted team's files are noted in `addon_teams_deleted_files`,
  and the worker deletes them once Teams is on.
- **The address is erased in `AccountDeleting`, the rest in
  `AccountDeleted`**: after the first, nothing knows the address. The second
  runs again in the days after and monthly, so it must find nothing then: no
  version moved, no activity more.
- **A new column or detail that names a person goes in
  `deleteAccountRows`**, and a thing of theirs in `deleteOwnThings`, or it
  outlives the account it was promised to go with. The log of a team they
  deleted goes too: nobody can read it. A team workspace, and its name in the
  log, is the team's.
- **Its tasks and teams are locked before its first workspace goes**
  (`lockDeleted`, in Teams' `WorkspaceDeleting`, which runs before Projects'):
  locked at the end, a teammate starting work on an issue would deadlock.
- **When an account was deleted is `addon.AccountsDeletedAt`**, in a hook's
  transaction too: the host leaves a deleted account out as it does one that is
  gone. The locks, how long an address was theirs, and a member's
  `<id>@deleted` address go by it.

## An emptied account (`teamrepo/account.go`, `EmptyAccount`)

- **Its person stays, so it stays a member**: only the teams it is alone in
  end, as on a deletion. In any other, the invitations it sent stay, and its
  own things go (`deleteOwnThings`, which a deletion runs too).
- **It never runs again by itself**, as a deletion does: what is written
  behind it is a new thing of an account that is still there.
- **It holds no team that stays**: a busy one would refuse it again and again,
  and a teammate would wait for a long emptying. A team that ends is written,
  so somebody who joined meanwhile refuses that, and the server starts again.
- **A share writes its workspace's or doc's row** (`holdOwn`). A lock alone lets an earlier repeatable-read snapshot miss the share and its log when emptying the account.
- **A new table of Teams, Projects or Webhooks says there what becomes of
  it**: `internal/accountid/emptied_test.go` fails until it does.

## A team's file, and an account's (`teamdata`)

- **A team has a file of its own**, a kind of AgentRQ's data files
  (`addon.DataFile`, `team_data.go`): AgentRQ writes, sends and counts it. It
  has all any member sees of the team, whoever's it is, so any member exports
  it, and to anybody else the team is not found.
- **Addresses are of those who are members now** (the list `members`). Whoever
  left is a name in `people`; one whose account is gone is not even an id. Of
  open invitations there is how many, as the address is of somebody who said
  nothing yet.
- **It names workspaces, tasks and docs by their ids and holds none of them**:
  they are their owner's, in the owner's account file. An archived workspace's
  name is left out, as the team does not see it. Nor is it in the file who opted
  out of a skill, or where Git Sync pushes, only that it does.
- **The file is written in portions**, a skill or a page of issues at a time.
  An add-on on Teams writes its own lists into it (`Hooks.TeamData`) and says
  whom it named, or that it is off (`Missing`), which whoever exports is told.
  So `people` come last, and no list may have another's name.
- **An export's notes are sent in one header**, of which a proxy may take 4 KB:
  few, and with names cut short.
- **A server's admin can keep teams or projects out of every file**
  (`addon.ExportWithout`): AgentRQ refuses the file and leaves out the sections
  of what is off, but cannot see what one add-on writes of another. Without
  projects, a team's file has none of Projects' lists and says so, and a later
  file that has them brings them in.
- **The team's activity says who exported it before anybody has the file**: an
  export that cannot be recorded fails. The audit line (`team.export`) comes
  from AgentRQ's `Exported`, with ids and counts, and a code for an error, whose
  words may name a row.
- **A skill whose file is lost stays out with a note**, looked for twice: one
  saved meanwhile has a new file.
- **An account's section has the names of its teams alone**, and is there for an
  account in no team too: AgentRQ asks an add-on of an import only when the file
  has its section, and Teams has to be told what the workspaces became.
- **`addon_teams_imported_workspaces` keeps that**, for a team's file, which
  names workspaces by their old ids and may come later. Each row is one
  account's own, says nothing to anybody else, and goes with the workspace or
  the account.
- **An import trusts nothing of its file** (`import.go`). It makes a new team
  with the account alone in it, or adds to the one it became before, and only
  while the account is in that. An address in it adds nobody. Only workspaces,
  tasks and docs of the account's own are connected, and the check names each
  that others will see by it.
- **`addon_teams_organization_teams` says which team a file's team became, for
  one organization**, so that two members who both import make one team. One who
  is not in it is told whom of their colleagues to ask, and nobody of another
  organization learns that the team is here, but who is in it: for a member the
  file is always that team, whoever imported it first. In no organization an account
  stands for itself (`internal/organization`), so the column moves with it.
  A team deleted here may come back with its file.
- **`addon_teams_imported_rows` says what each team workspace and skill of a file
  became**, as Projects' table does, so one renamed here is found again and one
  deleted here stays deleted.
- **`addon_teams_imported_members` keeps who a file names, with their address,
  for 30 days**, or 37 while an invitation sent by then is open, so that the
  team can invite them from its members page. It invites nobody and gives nobody
  access. After that the row has ids and counts only: Projects keeps what came
  under the id of the file, and a later import has to say how much would be
  theirs. Whoever accepts an invitation to that
  address is linked in the same transaction (`linkImported`, the hook
  `MemberLinked`), and the row then has their account and no name or address.
- **Only colleagues of whoever imports are said to be here.** Of any other
  address the check and the page show what the file says, the same with an
  account and without one. The account that matched is in the audit log alone.
- **Who joined before is linked by a later file at once** (`Linked`), and what
  waits for a member has it when they join again, by their account; who is in
  the team by another way stays a name, as nobody asked them.
- **The check runs again inside the write, and must say the same**: AgentRQ
  compares both. So it reads the file and the database alone, in a fixed order,
  and says nothing with a clock or a new id in it. What went in between is
  `ErrMeanwhile`, and AgentRQ runs the import again.
- **All that an agent may read is in the check's texts, whole**: skills with all
  their files, notes for agents, projects and issues. A new text in the file has
  to be added there, or it is approved unseen.
- **The files of skills are stored before the transaction**, under new keys each
  time, and dropped when it does not commit (`Store`, `Drop`).
- **The order that works for everybody is the team, the account, and the same team
  file once more** (`teamentity.ImportOrder`, the same words everywhere). A
  trigger whose project is not here is left out for good, and the workspaces of
  the account are connected once they are here. So many imports a day are allowed.
- **Both shapes (`teammapper`) are read for years**: add fields, never rename
  one, and raise the version when one changes its meaning.

## People (`internal/people`)

- **No SQL names the server's accounts table**: `TestNoSQLNamesTheAccountsTable`
  (`internal/people/sql_test.go`) reads every add-on's strings for it. A
  repository's rows hold account ids; the controller names everyone on a page
  in one `people.Users.Name`, which is the host's `Users`, after its last read.
- **After a change is stored, a name that cannot be read is left out**, unless
  the answer reads other things too: an error would tell of a change that failed.
- **An address is looked up before the change it decides** (`accountAt`), never
  in its transaction: on SQLite, the change holds the database.

## A workspace whose id is reset (`teamrepo/hooks.go`, `teamrepo/start.go`)

- **Its rows move in the reset's transaction, on or off**, and at a start for
  the resets a server without Teams made. Its owner, who saw it shared with
  nobody since, may have shared it again: what is at the new id is their last
  word. A row that would break a unique index goes, and a share that moves
  beside one using its team's mission or note keeps the workspace's own.
- **A start follows the whole log, by the ids** (`internal/workspaceid`), never
  by its order or times: those are the instances' clocks'.
- **A start holds only the workspaces with a row to move**, as `SetWorkspaceShare`
  does, so no share made meanwhile brings a second team's mission.

## Two workspaces that become one (`teamrepo/account_move.go`, `WorkspaceMerged`)

- **Only a share of the one already there keeps them apart** (`SharedApart`):
  its team would see the moved tasks. The moved one's share ends with the move
  before they are merged, so it counts for nothing.

## An account whose id is reset (`teamrepo/account_id.go`, `internal/accountid`)

- **The server moves root's account to id 1, and Teams' rows go with it**, in
  the `AccountIDReset` hook, in the server's own transaction, on or off. A
  server without Teams runs no hook, so each build moves them by the server's
  whole log of resets too: moving a row moved already changes nothing. The
  add-ons on Teams move with it (`Hooks.AccountIDReset`), as one that is off
  is not built. In `Build`, never `Start`: the server's events reach the
  add-ons before their start, and would find root in no team.
- **A column that names an account is called `...UserID` or `...By`**, and
  moves by that alone. An id or text called anything else fails
  `TestEveryAccountColumnMoves` until it says what it holds.
- **Where the new id has a row already, the one created first stays**, and
  the other is deleted: a membership, or a memory left out, says the same
  twice. A table without `created_at` keeps the new id's. An account in a new
  unique index must be as safe to drop.

## Its tests

- **Read the log with `internal/logtest`, never by setting `zlog.Logger`.** A
  server stopped by an earlier test may still be logging, so setting it is a
  data race that fails whichever test runs, now and then. A test refuses it
  in every package whose tests start a server.

## Another add-on on Teams (`api.go`, `hooks.go`)

- **Another add-on reads and writes Teams' rows through `api.go` only, in its own transaction**: `Member`, `LockTeam` (the team's row, version unmoved), `SharePanoDoc`, and the queries `Members`, `Teams`, `WorkspaceShares`, `TeamWorkspaces` and `PanoDocShares`, each selecting the columns it names. Its SQL names none of the `addon_teams_*` tables, so a change to them changes these and nothing of the other add-on's. Name nothing of that add-on's here, but its license key.
- **Teams' changes run the hooks other add-ons add with `AddHooks`** (from their init): team deleting, a member leaving, a workspace unshared or its tasks held back, a Pano doc unshared, in the change's transaction, in the order added; a deleted account runs the first two while Teams is off as well. A deleted Pano doc is the server's `addon.Hooks.PanoDocDeleted`.
- **Teams' license is checked by its own copy of the checker** (`internal/license`, `licensed.go`), as each add-on's is. Keys are tried in turn: Teams' own, the server's, then `projects.licenseKey`; a key naming `teams` or `projects` covers. The one place Teams reads another add-on's block.
- **`Built` is whether Teams was built in this start.** An add-on that needs Teams answers `addon.ErrDependencyOff` from its Build when it is not, and the server starts without it.

## The REST API's description

`openapi.yaml` here describes the add-on's routes: a fragment of the server's
`backend/openapi.yaml`, of the same OpenAPI version, whose `$ref`s name either
document's components. AgentRQ's `backend/addon/apitest` merges the two, and
refuses a path or component both give. `server_contract_test.go` calls every
operation here on the released server and holds each answer to the merged
document, and `TestOpenAPIDescribesTheRoutes` each route to a description.

## End-to-end checks

The browser specs in `qa/` run on AgentRQ's own Playwright rig (this
repository's README, "End-to-end checks"), importing its `qa/lib` by relative
path.

| Spec | Checks |
| --- | --- |
| `teams.spec.js` | Two people: the owner creates a team and invites; the invitee accepts by the link and reads the shared workspace's tasks, live, with files from the team's route only (an SVG is a download). Clone, team memory from two tabs, unsharing, removal. The invitation cap answers 429. |
| `teams-roles.spec.js` | Someone not in the team gets 404 from every team route and sees nothing of it. Settings offer owners, admins and members only what their role allows, and the server refuses the rest (403). Leaving unshares the leaver's workspaces; deleting sends everyone back to Me. A fork is seen through its parent and never shared alone; an archived workspace leaves the team. A teammate's skill is added to your own, once. |
| `team-skills.spec.js` | Two people in one team workspace: an agent's new skill there is the team's; the other's agent reads it and improves it on the version it read, and she reads that on the team's Skills page. A workspace opted out of it from its Skills tab no longer sees it; one of the owner's own skills is given to the team; with auto opt-in off, what the agent saw stays and a later skill is not on; a member deletes the first for everyone; she leaves and keeps the rest, on in her workspace. |
| `team-pano.spec.js` | The owner shares one Pano doc with a team from its page; a teammate finds it on the team's Pano from the team sidebar and reads it, and its picture, on the team's route, never the owner's other docs or shares. Switched off, the doc and its file answer 404. |
| `team-switch.spec.js` | The Me \| Team switch keeps Kanban, Pano and a workspace shared under its name, either way, and the team bar's Back to Me does too; with no such page it returns to the last page seen on that side in this tab. |
| `team-analytics.spec.js` | A team's analytics: the Analytics button on the team's tasks opens the panels a workspace has, summed over every member's workspace in the team workspace on screen, or over the whole team. |
