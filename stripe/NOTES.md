# Stripe: notes for maintainers

> Read before changing the table, a reading or the webhook.

- **No row means that no admin has decided, and is never closed.** Do not write
  rows for organizations that are there already, at a start or anywhere else
  but in an admin's answer: turning the add-on on would lock people out.
- **An organization made while the add-on is on gets its row in the
  transaction that makes it** (`authn.OnNewOrganization`). Those that Sign-in
  makes at a start, for accounts already there, do not.
- **A webhook only says whose subscription to read.** What it says of the
  subscription is not used: webhooks come late, twice and in any order.
- **A reading is saved only if no other was since it began** (`readings`).
  Without that, a slow answer from before an end opens the organization again.
- **Anything but a clear answer is `ErrNoAnswer`, and changes nothing**: a
  status this release does not know, a customer Stripe does not know, a
  subscription without a price of ours. Never take one for "ended".
- **A price is recognized by `addon_stripe_prices` alone**, not by what is
  written at it in Stripe. A row there is never deleted while somebody may pay
  that price.
- **A plan's id is never used again**: the Limits add-on keeps the plan's
  limits under it, as a smallint, where 0 is no plan's. So a deleted plan's row
  stays, as `PlanDeleted`.
- **A product's id is ours, stored before Stripe is asked** (`products`), and a
  price's lookup key is made of it, the period and the amount. That is what
  makes a save that broke off safe to do again. Do not send an idempotency key
  of ours instead: Stripe forgets it after a day, and until then repeats its
  first answer, also when that was an error.
- **Stripe is asked before the plan is saved, and outside a transaction**: a
  plan on sale that is not in Stripe could not be bought, and SQLite would hold
  up everybody while Stripe thinks. A save that then loses to another one has
  Stripe hold the stored plan again (`putBack`).
- **Every change of a plan holds Free's row** (`changePlans`): on Postgres two
  admins could otherwise give two plans one name.
- **A deleted plan is archived in Stripe after it is deleted here**, never
  before: a plan that stays would be on sale here and off sale there.
- **A price in the table is never changed**: a new amount is a new row, as who
  bought at the old one is recognized by it. Of two for the same the one offered
  last (`offered_at`) is sold.
- **A save asks Stripe for every price of the plan, and compares it** (`fits`):
  a lookup key can be moved to another price in the dashboard, and an archived
  price keeps it. Do not trust the key, or our row, for what is charged.
- **Free's row is never deleted**: it tells a later start that the first plans
  were made, so that a deleted Pro does not come back.
- **Free that an admin ended is not a subscription that ended.** The two have
  a status each, as data is deleted only after the second.
- **The keys are read from the environment in `Build`, never named in
  `Defaults`**: the server stores a block's settings, placeholders filled in,
  and shows them to admins.
- **Never log an error of Stripe's library as it is**: its text can hold a part
  of the key. `noAnswer` says what may be said.
- **The row of an organization that is gone stays while it has a customer**, also
  one that stands at Ended: a subscription made by hand in Stripe may still
  run. Only Stripe's own word that nothing does may take the row away.
- **"Not clear" is not "away"** (`service.ErrAway`). One customer that Stripe
  says nothing clear of must not end a round of readings, and its webhook is
  answered with success: Stripe turns off an address that keeps failing.
- **Only a trial of a plan here uses up the one trial**: the customer may have
  tried another product of the same Stripe account.
- **What an admin decided stands against a subscription that was over before**
  (`apply`): Stripe goes on naming the old one at every reading.
- **A customer and a price are of one Stripe account**, sandbox or live
  (`stripe_account`). Another account's are never asked for or closed: that a
  key does not know them says nothing of them.
- **What is decided is decided in `internal/controller`**: which subscription
  counts (`reading.go`), who gets which row (`organization.go`), when a plan is
  made (`plan.go`), and what an admin may save (`plans.go`). The repository is storage with small steps, the service
  only asks Stripe, and the mapper only maps.
- **The library's own types stay in `internal/service`** (the lint checks it).
- **`handler.Public` is not on the server yet**: AgentRQ has no public routes
  for an add-on so far.
