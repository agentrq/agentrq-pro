# Sign-in: notes for maintainers

> Read before changing how people sign in, the block's settings or its license.

- **The callback paths never change.** They are registered at each provider,
  and AgentRQ had them first. A test pins them.
- **The server keeps the state, the session and the refusals**
  (`Host.SignIn`). The add-on only talks to the provider in between, so a
  person signed in before it was on stays signed in.
- **`internal/controller/accounts.go` is the only place that asks for an
  account** by its id. The list of every one is `repository.AccountIDs`.
- **`Check` never refuses what the server's `auth` block accepts.** It runs
  at every start, on settings copied from there: stricter, the provider would
  be dropped at an upgrade. It reads no database, either.
- **A sign-in is checked as it was in AgentRQ, and no more**: the state bound
  to the browser by its cookie, the code exchanged with the client secret, and
  a verified email from userinfo. PKCE, a nonce, and an ID token's signature,
  issuer and audience are not used. Each is possible later hardening, but could
  refuse people a provider signs in today, so none comes with an upgrade.
- **The one exception: no redirect from https to plain http is followed**, but
  to localhost, as it would show a token or the client secret to the network.
  `checkRedirect` is on the client of every request of a sign-in, the renewal
  of a token too. The README warns admins of it. A provider set at `http` on
  localhost is followed anywhere, as before.
- **Provider calls use Go's default client, not the host's `HTTPClient`**,
  which refuses private addresses: a company's own provider is often on one.
  Only an admin sets these URLs, and they are https but for localhost.
- **A provider's answer never reaches the log.** A failed exchange's error
  from `x/oauth2` holds the whole body, and so does that of a token it renews
  before userinfo, so `withoutAnswer` keeps their status and error code only,
  and of an address it redirected to, the server. A reason Go words with a
  piece of the answer becomes `ErrGarbled`; only those in `quotesNothing` are
  kept.
- **A provider an admin names `google` is not Google**: its sign-ins are
  started as `oauth2:google`, so neither's callback finishes the other's.
- **Any genuine key covers it**, unlike the other add-ons', whose keys must
  name them: sign-in was free before it moved here, and no customer should
  need a new key for it.
- **`AGENTRQ_AUTHN_ENABLED` is the add-on's `EnabledEnv`, not a default of
  `enabled`**: a default is read only when the block is first stored, and an
  upgraded server has stored it as off.
- **Turned off after the move, or on but not licensed, the server lets in root
  alone.** Off, it has no `users` table and makes nobody a second account. The
  README and the admin page say so.

## Layers

- **Every decision is the controller's; the repository is storage.** A step
  there reads or writes one thing, and `Transaction` gives the controller the
  same steps. For the server's hooks, `repository.Within` takes them on the
  server's transaction: opened without `Within`, a nested one is a savepoint
  the server's never had.

## Accounts

- **A table is dropped only when nothing of the operator's uses it.** Postgres
  drops a trigger with it in silence, and SQLite leaves a view broken and, by
  `ON DELETE CASCADE`, may empty another table.
- **`users` is dropped, never left empty.** An older release then makes a new
  one, which is how the next start tells that it ran. Both tables with people
  in them stop the start: the same person may have two accounts, and only the
  operator can say which stays. The README has the SQL, and a test runs it.
  An add-on that is off runs nothing at a start, so the server then starts on
  what the older release made, and `AccountCreated` refuses new people.
- **The move holds two locks.** `Host.LockAccounts` holds out this release's
  instances, the table lock on Postgres those of an older one, which never
  heard of the first. A sign-up in between would be in the dropped table.
  A start with nothing to move takes only the first: a table lock that waits
  for a backup would have every sign-in wait behind it.
- **It reads at READ COMMITTED on Postgres**, whatever the database's default:
  a snapshot taken before the wait for the locks misses what was written
  during it.
- **The comparison names ids, never a name or an email**: it goes to the log.
- **The columns are written out**, in one list for the copy, the comparison and
  the way back. A `users` with others stops the start rather than lose them.
- **Root is never in the table.** Its row in a restored `users` is made from
  constants, as `Host.Users` may not know root by then.
- **The restore drops `addon_authn_users`**: a new instance left running then
  fails, rather than going on with accounts the older release no longer sees.
- **A license in its days of grace moves nothing**: the server would be left
  with the accounts where it can't use them a few days later. One that has
  moved goes on through them, and may still drop an older release's empty
  `users`.
- **The restore comes before the config and the license are read**: a server
  must be able to go back without either.

## Organizations

- **A membership's id is that person's account in that organization**: all
  they make there is under it. Their Personal organization's is their user id;
  any other is from the server's generator. The primary key then keeps it to one
  own each, so two sign-ins or two
  starts at once can't make two, and a later membership is never taken for it.
  Never ask for the default by `user_id`.
- **The founder's membership is `id = user_id` or `founded`** (`founders`).
  Never take a founder's account for the person's id: asked that way, another
  organization of theirs has no founder, and its admin can be removed, its
  subscription is never cancelled and nobody is told its data is deleted.
- **One organization without a subscription** (`mayOwn`) is asked under the
  person's lock, of the plans add-on (`limit.Unsubscribed`) in the same
  transaction. Asked before it, two requests at once make two.
- **That id moves with the account.** When root becomes id 1, the membership's
  `id` moves as well as its `user_id`; with `user_id` alone, root would get a
  second organization. An organization's own id is not an account's, and stays.
- **At a start, moves come before the missing organizations**
  (`Organizations.CatchUp`): the other way around, an account moved while the
  add-on was off would have two.
- **The start counts what it read, in the transaction that made the rows.** On
  Postgres that is one snapshot, and a start that meets another one's rows
  tries again. On SQLite its first statement writes, as an operator's own DSN
  may lack `_txlock=immediate`. A mismatch stops the start and leaves nothing behind.
- **`Authenticate` never lets a request in without its organization.** It makes
  a missing one, and a failure is an error, which the server answers with a
  503. Only an account that is gone is `addon.ErrNotSignedIn`, as that signs
  the person out.
- **`Authenticate` is not asked about root**, whose session is the server's
  own. Root's organization comes from the start, or from opening the tab.
- **A sign-in goes on when its organization can't be made.** The next request
  makes it.
- **The API takes no organization id.** One that does must check that the
  person is a member. `/organization` goes by the account worked on, which the
  server has asked `WorksOn` about, and `/organizations` by the person. A
  workspace's move names the account it goes to, and asks for the membership
  behind both accounts again in the write, with the organizations held.
- **`WorksOn` reads the row each time, and keeps nothing.** It is asked at
  every request on an account that is not the person's id, agents' too: a cache
  would let somebody removed go on, on the other instances most of all. A read
  that fails is an error, never a no, which would close what everybody has open.
- **Nobody works on an account but its person**, so `Shared` is always false.
- **Who is out is frozen, never deleted**: the membership moves to
  `addon_authn_frozen`, and joining again takes it back under the same id. A new
  id would lose them everything. A frozen account is in `ClosedAccounts`, and a
  session of it is `addon.ErrNotSignedIn`: it must never be taken for a new
  person and given an organization.
- **Whatever ends a membership calls `ClosedChanged`**, or what runs in the
  account goes on until the list is next read.
- **The founder is the one membership whose id is its `user_id`.** Never take
  the first to join, or an admin, for them.
- **An invitation is a row of its own, never a member's with a mark.**
  Authorization and an older server give rights by the member rows.
- **Whatever changes how many are in, or goes by a role, begins with
  `HoldOrganization`** and reads after it. Without it two take the last seat,
  or somebody removed meanwhile still invites. Ask the server for accounts and
  its license before the transaction: they come on another connection.
- **A member's row is written only at their yes** (`Invitees`), never by a
  sign-in or a list being read, and only for an address a provider verified. A
  link's token is a secret that proves no address.
- **A token stays out of addresses, logs and the sign-in's state**, which the
  provider sees: in the link it is in the fragment, then in a body or in the
  cookie of a yes. The database has its hash.
- **A yes is for the sign-in it was said by**: its cookie is bound to that
  one's state, or another in the same browser would join.
- **Inviting answers the same whether the address has an account or not**, also
  with the license full: anybody may invite to their own organization, and could
  ask for any address. (With exactly one account free, signing up a second
  person still tells: the server counts a kept place only without an account.)
  An invitation made without room is `Unreserved`, or those
  kept would lock each other out as they sign in. With sign-ups off the server
  answers `Seats` as full, so this same path keeps new ones from signing up.
- **An answer by button passes `ownPage`**: it has no body, and a sibling host's
  page sends the session's cookie too.
- **Addresses are compared by `FoldEmail`**, never `strings.ToLower`, by which
  two mailboxes can be one.
- **A link of no use has one answer**, whatever the reason: anybody may ask.
- **An admin's open invitations go with their role**, or they come back by one
  made to another address of theirs.
- **Who joins is counted after the membership is written** (`hasSeat`), in the
  transaction that holds the organization: a refusal undoes all of it, and who
  was in already is never refused. Invitations are not counted there: with more
  of them than seats, nobody could join.
- **The plan is read once, after the wait for the organization** (`PlanOf`): it
  can end, or get fewer seats, while a yes waits. "Closed" is an answer of its
  own there, as a closed plan has no number of seats and that is "no limit"
  elsewhere: everybody invited could be in before one seat is paid for.
- **The end of an invitation is looked at as it is used** (`UseInvitation`), in
  the same transaction: it can pass while a yes waits.
- **Who is invited is told one thing** (`ErrNotNow`), on the page and after
  signing in: they are not in, and what was bought is not theirs to know.
- **Who holds an organization waits 5 seconds at most for any row** on Postgres
  (`HoldWait`), as everybody who joins or goes waits for them.
- **Invitations end, and where no plan has seats their number is limited**: each
  keeps an account of the license, and everybody has an organization to invite to.
- **Whoever makes somebody another organization holds their Personal one**, so
  does the deletion of their account: the cap of 10 and the list of what goes
  with them would miss one otherwise.
- **A founded organization of a deleted account is marked, never removed**, and
  `Accounts.Get` still answers its account: the server empties only an account
  it can read.
- **Who has no organization of their own has a row in `addon_authn_guests`.**
  With neither, it is made: at a sign-in, a request or a start, so that an
  account from before and a write that failed get theirs. Whatever ends
  somebody's own on purpose must store the row, or the next request makes it
  again.
- **The founder stays an admin**, or the next start stops (`CountPersonal`).
- **A name that reads as AgentRQ or a disguised Personal is refused**, our own
  team's too: its invitation would seem to be from us, or to the invited's own.
- **Deleting the founder's account is refused in `AccountDeleting`, not
  later**: the rows go with the organization, and others are still in it.
- **The move of an account knows no other add-on**: what stays, what has no
  place and what uses a supervisor it asks of `internal/accountmove`, which
  each sets in its `Build`. Limits are asked before anything stops and not
  again: a machine added there meanwhile can make one too many.
- **Whether two workspaces are merged is also an add-on's word there**
  (`Part.Apart`), set in `init` and not only in `Build`: a team's share is
  there while Teams is off, and the server asks again as the move ends.
- **The page sends back the merges it showed**, never ones read anew: the
  server compares them, and a fresh list would agree to what nobody saw.
- **What was merged is told from the tab's own storage** (`merged.js`), to the
  account it went to alone: the page is loaded anew on the way there.
- **Its check runs again as the move ends**, long after the request: with the
  request's context it is cancelled, and every move fails.
- **A deleted organization keeps its row and its founder's membership**, or
  the next start makes the person a new one. It is marked, not removed, and
  whatever lists or joins organizations leaves marked ones out.
- **The deletion holds the organization before it counts the people**, as a
  join does: so none lands in a deleted one.
- **The server allows one `ClosedAccounts`, and it is this add-on's.** Another
  adds its own to it (`AlsoClose`), and its `Message` then stands for every
  account on the list, the frozen ones too.
- **Whoever deleted theirs is in no organization** (`HasNone`), which the
  server asks before anything a closed account is told: the routes left open to
  them are `NoAccount`'s, not `ClosedAccounts`'.
- **The mark is the job**: every server empties what is marked, at its start
  and every minute, and `EmptyAccount` asks for the mark again inside its
  transaction.
- **An account is emptied again until ten minutes after the deletion**
  (`settle`): another server hears of the closing late, and what it writes
  behind the only emptying would stay for good.
- **Making one anew empties and removes the old one first** (`Forget`), and
  stores the guest row in the same transaction: a marked row left behind empties
  the new organization's account too. Not for a minute after the deletion
  (`heard`), while a server that has not heard may still write to it.
