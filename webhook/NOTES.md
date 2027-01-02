# Webhooks: notes for maintainers

> Read before changing webhooks, their events, deliveries or endpoint checks.

A workspace's **webhooks** are sent its events (`task.created`, `workspace.merged`
…) as Standard Webhooks signs them. These go *out*; AgentRQ's hooks come *in*.

- **Webhooks are an add-on**, using only AgentRQ's public `backend/addon`
  package: its tables are `addon_webhook_webhooks` and
  `addon_webhook_webhook_deliveries`, its tab `addon-webhook-webhooks`.
- **Events are the host's `Events`**, AgentRQ's own list under public names.
  A new event there fails a test here until `events.go` gives it a code.
- **`data` is the host's `Snapshot`**: the resource as the REST API returns
  it, read after the event, never with a secret, a task's whole
  conversation, or a Pano doc's markdown.
- **A fork's events go to its parent's webhooks**, as its other settings do,
  with `workspaceId` the parent's and `forkId` the fork's.
  A deleted workspace keeps its webhooks until the hourly sweep, or
  `workspace.deleted` would reach nobody; the sweep waits for a day without a
  delivery and for every one still to be sent, 3 days at most. A deleted
  or emptied account's go at once, on or off: its data is sent nowhere any
  more.
- **The message waits in its delivery's row, never in the queue's files.**
  A file on an instance's disk cannot be deleted with its webhook: fq takes
  out no single job, and a hook has no disk while the add-on is off. The
  last attempt's status write deletes the message, so there is no redeliver.
- **An account's reset id moves in the rows and in the messages waiting**
  (`repository.MoveAccountID`), in the `AccountIDReset` hook and again at
  each build, before a delivery is sent, for the resets a server without the
  add-on made. Only a message's writer (`data.message.userId`) names an
  account: another field of the host's `Snapshot` that does must move there
  too. A job queued before messages waited in rows carries its own, and is
  sent as it is.
- **A workspace's reset id moves its webhooks** (`repository.MoveWorkspaceID`),
  in the reset's own transaction. Left under the old id, they are sent
  nothing, and the sweep deletes them after a quiet day. A message is stored
  as it was made, and names the ids as they are now when it is sent, so no
  reset can pass one by. Only the resets of the webhook's own account count,
  since another's new id is a secret, and only the id fields of the event and
  its resource change: a text, a card or a file's link stays.
  An event from before the reset finds its workspace by the id it has now
  (`loadHooks`).
- **A reset no hook saw is caught up on** (`followResets`): one made by a
  server without the add-on built in, an older version included, as long as it
  logged the reset (AgentRQ v0.28.0 on; an earlier one cannot be). It reads the
  whole reset log at each start, before the first event, and before every
  sweep. An instance without the add-on may run beside this one, so the sweep
  reads the log again before it deletes a gone workspace's webhooks, and a
  request, or a dispatch that finds none, moves any left under a former id
  (`moveStragglers`). A webhook saved while its workspace was reset is moved
  as it is stored. The log goes by the ids
  (`internal/workspaceid`),
  never by its order: that is the instances' clocks'.
- **A webhook made again meanwhile replaces the former one** (`moveWebhooks`):
  its owner saw none at the new id. Where the two share an address and an
  event the server sends, the older by id comes off as it moves (never for one
  an import brought in, which was never on here), with the reason `replaced`, or its
  endpoint would get those events twice. Never deleted: that could not be
  undone. What waited on it is still sent, as the newer one was not there for
  it. Its owner may turn it on again, and it stays on.
- **Merged with another workspace, its webhooks come off only if the one that
  stays sends their every event there** (`WorkspaceMerged`), newer or not: one
  that sends more than that stays on, as a lost event is worse than one sent
  twice.
- **A delivery row is kept 3 days**: its status is the last HTTP code, 0
  before an attempt, -1 for no answer, -2 skipped. A crash between a send and
  its status write can send twice: receivers drop a `webhook-id` they have
  seen.
- **A job taken off its queue is held in a file until it is done, never
  pushed back.** fq gives a job up when it is popped, and a retry can wait
  10 hours: in memory only, a crash would lose it, and pushing it back on a
  stop would put it behind later jobs in a queue read as due in order.
- **Each server on the folder has a place of its own** (`internal/repository/slots`),
  with its own queue and held files: fq is for one process, and a start
  removes what is half written. The first place is the folder itself, where
  a server alone keeps them as before; the others are `server-<n>` in it.
  A server holds its place by a lock on its `lock` file, which the system
  drops when the process ends, so no one has to say who is alive (AgentRQ
  tells an add-on nothing of other instances). Claiming single files by a
  rename would not say that, nor share the queue.
- **A running server takes over the places nobody holds**, at its start and
  every 5 seconds (`handover.go`), one server at a time, moving all of them
  before it sends any, since a move cut short can leave a job in two places.
  **A held file that cannot be read is kept**, never removed as half written
  is: a passing error would lose its delivery.
  A clean stop moves what waits to the first place, where an older version
  looks, unless a server runs on it. Without file locks, or where the
  first lock file cannot be made (a full disk, a folder that takes no new
  file), a server takes the first place and looks at no other: a setup that
  ran before must still start.
- **A queue on a disk that goes with its server is lost with it.** The AWS
  templates give each task its own disk and no shared folder, so an update, a
  scale-in, a zone rebalance or a failed task drops what that task had waiting:
  retries due up to about 18 hours after their event, and jobs not yet tried.
  Nothing sends them later; the delivery's row keeps its last status. Taking
  over needs the folder, so only a queue in the database would keep them.
- **Workers never send; a lane per webhook does**, 2 at a time and 256
  waiting at most, so one slow endpoint cannot take every sender. A job a
  full lane turns away goes back on a queue with the attempts it had: a
  held file is named by its due time too, so the two never clash.
- **A read that fails spends no attempt**, since nothing was sent: the job
  is read again, ever less often (5s, then 5m, then 30m) and logged once, for
  as long as the reads fail. Counted, a
  database that was away dropped deliveries never made. The delivery is read
  before its webhook, so the retries end with its row (a job that carries its
  message asks whether the row is there); one that ends so after failed reads
  is logged, as never sent or not retried.
- **An event whose reads or insert fail is tried again until it is 10 minutes
  old** (`dispatch`, `internal/again`), and only then logged as lost: nothing
  else sends it, and one ended database connection is enough to fail it. It
  keeps its delivery ids meanwhile and the insert skips those stored, so a
  commit whose answer was lost sends nothing twice. A read that fails is never
  "there is none".
- **Each workspace has a line of its own** (`toLine`): an event that waits
  holds up its workspace's later ones, which stay in order, and no other's.
  The line is in memory: a stop tries each once more, a kill loses it.
- **An event code is stored, so it is never renumbered or reused.** A new
  event takes the next code; a test pins a few.
- **A webhook failing for a day is turned off once, and its owner emailed.**
  `failing_since` is set by the first failure and cleared by any success,
  and restarts after a gap longer than the longest retry wait: failures
  days apart are no stretch, and must not turn a webhook off at once.
- **A person's change writes only the columns it changed**, guarded by the
  state it read, so it cannot turn back on a webhook the server just turned
  off, or undo a rotation; it answers 409 instead.
- **An expired license key never stops a start.** AgentRQ runs `Check` at
  every start, not only at save: it refuses a forged key, and the log says
  one has ended.
- **Turning a webhook on, or moving it while on, checks its endpoint**: a
  signed `webhook.verification` must come back with its challenge. Without
  the echo, any URL that answers 2xx — someone else's — could be flooded.
  Checks are rate limited per account and per workspace (a fork counts as
  its parent): each makes the server call a URL the account chose.
- **Every call goes through the host's `HTTPClient`**, which dials only the
  address it checked and follows no redirect: resolving again would let a
  rebinding name reach the private network.
- **Loopback is refused always**, `allowPrivateNetworks` or not: in the URL
  check here by name (`localhost`, `*.localhost`, a loopback IP), and by the
  host's client by address. Tests address their receivers as
  `receiver.test`, or serve on a private address.
- **The secret is sealed, never hashed:** the server needs it to sign. On
  rotation the old one keeps signing beside the new one for a day, so a
  receiver can switch without missing a message.
- **An account's export and import carry its webhooks** (`controller/account_data.go`),
  never a secret: the section has no field for one. Each comes in off, with a
  secret of its own and the reason `imported`, which its page explains.
  - **Held to what a typed one is** (`apply`), and left out with the reason
    where that refuses: an honest file from a server with private networks on
    may hold an `http://` URL. The endpoint check is left to turning it on, as
    the server's transaction calls nobody; the host's client then refuses a
    private address. So nothing is sent to an imported address before that.
  - **No sentence names a URL**, which may hold a token: the server emails them.
    The texts for the approval do (`agentText`): the supervisor's tool reads
    URL and description, and AgentRQ shows those on the page alone.
  - **No table says what came in.** One made before the last file is not
    brought in again, nor one of the same workspace made in the same
    millisecond: a file's time is that of the export's start, and a webhook
    made while it ran is newer.
  - **An export reads as the tab does**: by the account's workspaces, and
    those under a workspace's former id too (`ExportAccountData`), or a reset
    no hook saw would leave them out without a word.
  - **The workspaces are read in the import's transaction** (`OwnWorkspaces`):
    the host's `Workspace` reads outside it, and does not see one that has just
    come in.
