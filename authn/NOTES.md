# Sign-in: notes for maintainers

> Read before changing how people sign in, the block's settings or its license.

- **The callback paths never change.** They are registered at each provider,
  and AgentRQ had them first. A test pins them.
- **The server keeps the state, the session and the refusals**
  (`Host.SignIn`). The add-on only talks to the provider in between, so a
  person signed in before it was on stays signed in.
- **`accounts.go` is the only place that asks for an account.** The add-on's
  own accounts go in there.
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
