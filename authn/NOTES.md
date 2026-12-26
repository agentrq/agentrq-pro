# Sign-in: notes for maintainers

> Read before changing how people sign in, the block's settings or its license.

- **The callback paths never change.** They are registered at each provider,
  and AgentRQ had them first. A test pins them.
- **The server keeps the state, the session and the refusals**
  (`Host.SignIn`). The add-on only talks to the provider in between, so a
  person signed in before it was on stays signed in.
- **`accounts.go` is the only place that asks for an account**, by its id or
  for the list of every one. The add-on's own accounts go in there.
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
- **Turned off, the server's own `auth` providers sign people in again**,
  where that release has them. Nothing is copied back there, so a provider
  removed here only is live again. On but not licensed, the server lets in
  root alone (`SignsIn`). The README and the admin page say both.

## Organizations

- **A person's default organization is the one whose membership has their
  account's id.** There is no flag for it: `addon_authn_members.id` is the
  account id for that membership, and an id from the server's generator for
  any other. The primary key then keeps it to one each, so two sign-ins or two
  starts at once can't make two, and a later membership is never taken for it.
  Never ask for the default by `user_id`.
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
  person is a member.
