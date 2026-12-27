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
  one that bought nothing: a page of Stripe's may still be open. `endGone` ends
  the open pages first and the subscriptions after, and deletes the row only
  once Stripe shows that nothing is left.
- **The address of a checkout is given out last**, after the older pages are
  ended and the subscriptions read again (`Checkout`). In another order two tabs
  can buy two subscriptions, or somebody pays for an account just deleted.
  Whatever fails before that needs no undoing: nobody knows the address.
  That the person is still an admin is asked last of all: a deleted account's
  row stays until `endGone` was there, so the row alone does not tell.
- **A plan is sold for what the page showed alone** (`ErrAmount`): the order
  says for how many people, the price of one and the days of the trial.
- **Of two pages made in the same second the greater id is the newer one**
  (`openCheckouts`): Stripe's times are whole seconds, and by the list's order
  two servers could each give out a page.
- **`checkout_plan_id` stays until Stripe was read after the page was over**:
  until then somebody may have paid that no row tells of. So its plan is not
  deleted, and a customer of another live account is not replaced.
- **An unfinished subscription is ended by voiding its invoice, not by
  cancelling it**: Stripe refuses that once it is paid, and cancels one that
  was paid this second.
- **`endGone` goes on after the last one that failed**: beginning anew each
  time, two that always fail would keep all others paying.
- **No reading is moved past the end of a page that can be paid**
  (`payable_until`): who pays there and closes the tab is known by it alone.
- **Never write the address of a checkout or of the portal to the log**: whoever
  has it can pay, or cancel.
- **The portal cannot change people, agents or the plan**: Stripe knows none of
  their rules. A change of what it allows needs a new `portalVersion`.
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
- **Whose the key is, is asked before the first thing is made in Stripe and
  before a customer is taken for gone** (`own`). A key of another account knows
  no customer either: a deleted account's row would go, and its subscription
  would be charged on.
- **Of a customer deleted in Stripe, its ended subscriptions are still listed**,
  and only a new checkout or the portal is refused. So `Checkout` makes a new
  one then.
- **Root's session names no organization** (`admin`): it is found by the
  account.
- **What is decided is decided in `internal/controller`**: which subscription
  counts (`reading.go`), who gets which row (`organization.go`), when a plan is
  made (`plan.go`), what an admin may save (`plans.go`), and who may buy what
  (`billing.go`). The repository is storage with small steps, the service
  only asks Stripe, and the mapper only maps.
- **The library's own types stay in `internal/service`** (the lint checks it).
- **`handler.Public` is not on the server yet**: AgentRQ has no public routes
  for an add-on so far.
