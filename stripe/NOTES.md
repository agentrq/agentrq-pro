# Stripe: notes for maintainers

> Read before changing the table, a reading or the webhook.
> The add-on was never released: there is no older page, server or row to care for.

- **No row means that no admin has decided, and is never closed.** Do not write
  rows for organizations that are there already, at a start or anywhere else
  but in an admin's answer: turning the add-on on would lock people out.
- **So one with no row is not "without a subscription"** (`Unsubscribed`):
  it cannot subscribe, and counting it locks its owner out of a new one. An
  organization made with the add-on on that got no row would never count.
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
  price's lookup key is made of it, the period and the amounts. That is what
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
- **A person's price says what an extra agent cost with it** (`AgentAmount`),
  so another price of the agents makes another price for people too. That is how
  who subscribed before gets the first extra agent at their old price
  (`BoughtAt`), however the plan came to them: later, or after a payment. The
  price in Stripe says it too, in its metadata, as two of them cost the same.
- **A save asks Stripe for every price of the plan, and compares it** (`fits`):
  a lookup key can be moved to another price in the dashboard, and an archived
  price keeps it. Do not trust the key, or our row, for what is charged.
- **Free's row is never deleted**: it tells a later start that the first plans
  were made, so that a deleted Pro does not come back.
- **No text for people says "Free"**: an admin can name that plan anew, so an
  email takes its name from the row as it is sent (`tell`, `planCalled`), and a
  page from the server's answer. Logs, the audit log and the API say Free.
- **What Free was called before is not kept, only when it was saved.** An email
  says that it may have had another name if it was saved since the first one and
  is not called "Free". `free_told_at` is of the first one for that reason, and
  stays when the date moves or is taken back, when the plan has ended and when
  an admin gives it back. An email that only may have gone sets it too.
- **Free that an admin ended is not a subscription that ended.** The two have
  a status each. After the first the data goes on a date that an admin set for
  it (`free_deletes_at`) and never by a number of days, nor by
  `AGENTRQ_STRIPE_DELETE_CANCELED_DATA`: without that date it stays, however
  long ago it was.
- **From the end of Free on, a date for the data is seen to as a cancelled one's**
  (`stepCanceled`, `SaveFreeEnded` fills its columns): one way to delete, one set
  of safeguards. Do not write a second one.
- **`free_deletes_told` is the date in the last email, not whether one went.** It
  is 1970 while an email may have gone and nobody knows: any date is told anew
  then. Empty would have a date that was changed there and back count as told.
- **Those of Free do not wait for the 10 a day** (`itsTurn`): 840 with one date
  would take three months. At most `mostAfterFree` go in each `soon`, on all
  servers, and who waits is not asked about at Stripe until it is their turn.
- **Whether an invoice is open is asked of the customer, not of the newest
  one** (`Service.Owes`): an unpaid one can stand behind a later draft. It is
  asked after Free alone: Stripe leaves the last one of a subscription open that
  it gave up on, and those would never be deleted.
- **The list of who loses their data is read whole, never by an offset**
  (`ListFree`): whoever was deleted goes to its end, and a page would skip those
  that moved up.
- **`free_kept` stands above every date**: no date for all reaches such an
  organization, and what they bought later and cancelled deletes nothing of
  theirs either. An admin gives them Free again then: it does not come back by
  itself. Root's own never gets a date for its data.
- **What the admins of a cancelled organization were told is of one end**
  (`canceled_ended_at`), and counts for that one alone (`DeletesAt`). Without
  that, who subscribed and cancelled again while the server was away would lose
  their data by the date of the first time.
- **There is a date only once an email told it**, and never less than 14 days
  after the first or 3 after the second (`stepCanceled`). A date that passed
  while the add-on was off does not count: they are warned again.
- **Nobody is told a date while `Params.Deletes` is off**, and nothing without a
  date, or without the second email, is ever deleted.
- **An answer of Stripe's with no subscription in it leaves the row at "ended"**
  (`apply`). `deleteData` therefore wants Stripe to name that subscription, with
  that end: do not go by the row's status there.
- **What decides is `SaveDeleted`, inside the transaction that deletes.** It asks
  for the same end, the same `readings` as Stripe's answer, and no page that can
  be paid. A check before it is too early: somebody may pay in between.
- **A page made in Stripe is not in the row yet**, so `Checkout` looks for a
  deletion after it stored the page, and gives its address to nobody who was not
  shown that the data is gone (`KnowsDeleted`).
- **`HoldDeletions` is what makes it one at a time**: without it two servers count
  the same on Postgres, and both begin.
- **Who waits for their turn is not warned again** as long as a server sees them
  (`CanceledDueAt`); whoever nobody saw for a day is, as they would lose their
  data long after they were told.
- **`SaveDeleted` counts a reading too**: a checkout that asked Stripe before
  the deletion would otherwise save its answer after it, and give an address.
- **Whoever sees to a row next drops its `canceled_deleting_at`**: of a server
  that was killed it would count as a deletion under way, and hold up all others.
- **A page is payable for `clocks` longer than its time**, and nothing is deleted
  before Stripe was asked after that (`checkout_plan_id` is 0 then).
- **A date counts only while they could have acted on it.** Nothing on sale
  (`SavePlan`), or terms that lack something (`dropDates`): the date goes, and
  all have the full time anew, as they worked on. No answer from Stripe for about
  an hour (`heard`), or no server for one (`seen`): only whoever's date came
  meanwhile is warned again, or a server that is off each night warns them for
  ever. Going on with a subscription made by hand: all is forgotten
  (`ForgetCanceled`), as the end before it counts again once that one is over.
- **One request that failed is not Stripe being away**, nor is one that a server
  broke off as it stopped: each would be an email too many. `away_since` and
  `away_at` are the first and the last that failed, whoever asked, on all servers
  together; two that are far apart are two breaks, not one.
- **The answer that ends an outage warns too, before it clears `away_since`**: a
  date may have come after the last request that failed.
- **An export takes the signed-in person's own account**, and each member has
  one: never tell an admin "you can export it" of the organization's data.
- **Plan, days kept and deletion go by every account of the organization**, the
  frozen ones of who left too (`ListAccountsIn`), and never by another one of
  the same person. Root's organization is open in every account.
- **The deletion takes the founder's account last, with `SaveDeleted`**: it
  marks the organization done, and a failure before it is tried again. The first
  account emptied is the point of no return (`canceled_emptied_at`): a reading
  stops nothing from then on, and no plan is sold until all are.
- **`canceled_deleted_at` outlives whatever else is forgotten** (`goneColumns`):
  only a server that saw data again (`hasData`), or a new end, drops it. Without
  it an email says that data is there which was deleted.
- **`dropDates` runs once in a server's life**, not each round: another server
  that still has complete terms writes new dates, and the two would send an email
  every five minutes. What it drops is due `later`, for the same reason.
- **Whoever waits for their turn is asked about at Stripe too**: an outage
  meanwhile counts for them as for the one whose turn it is.
- **An email with a date goes to whose account it is first**, and counts for
  nothing if that one fails (`tell`): any other admin's would do otherwise.
- **`OthersOpen`, not `Unfinished`, keeps the data**: `Unfinished` knows only our
  prices, and one made by hand in Stripe can be paid for a day.
- **The setting of the plans and the admins are asked again in the deletion's
  transaction**: asking Stripe takes long. Do not hold the plans' row there, as
  every checkout waits for it.
- **Whoever could work after a deletion may have data again** (`hasData`, which
  leaves out telemetry, as a sign-in makes some): then
  they are told anew, else a restart would write to all whose data is gone.
- **Dates that are taken back are told an hour later**, or a server that has yet
  to restart with the switch off writes new ones.
- **Root's organization never gets a date** (`deletes`): root is never closed
  out, so nothing would tell them on their screen.
- **Whoever sees to the end of a Free plan claims its row first**
  (`free_notice_at`), and saves only while the claim is theirs: of two servers
  one writes the emails, and a date moved meanwhile is not written over.
- **The first email comes before the end, not only before the date**: with email
  on, `stepFree` ends nothing that nobody was told of.
- **What was told is saved though a reading came between, the end is not**: the
  email went, and would go again, but who subscribed meanwhile has no end.
- **Do not wait for the mail server without a limit** (`send`): AgentRQ's sender
  ignores its context, and one silent server would keep Free from ending. One
  address that hangs is not the server: only the second stops a round.
- **`Host.Email` answers nil for somebody without an address**: that is nobody
  told, not somebody (`ErrNoAddress`).
- **An organization's id of 0 in a request is refused**, never read as none: no
  id means all of them.
- **The keys are read from the environment in `Build`, never named in
  `Defaults`**: the server stores a block's settings, placeholders filled in,
  and shows them to admins.
- **Never log an error of Stripe's library as it is**: its text can hold a part
  of the key. `noAnswer` says what may be said.
- **What stays of an organization that is gone are the records of its
  subscriptions, and they name no person** (`Record`, `forget`). They are written
  from Stripe's answer, which it gives of a deleted customer too: the row says
  what an admin decided since. A new customer
  takes the old one's place in the row, so that one's record is written then.
  Stripe's customer is never deleted.
- **A trial is one for a person too** (`Trial`): a new organization would get
  another. It is of who made the page that was paid, so that name stands in the
  row until then, and `ForgetPerson` takes both with the account. It adds to
  `readings`, and `forget` deletes the row before it stores the trial, or what
  is under way would bring the person back. One of the sandbox counts for good,
  for the person as for the organization.
- **One trial for a person at a time**: an open page with a trial
  (`checkout_user_id`, `payable_until`) takes it from their other
  organizations, or two pages give two. Writing a page down holds the person
  first (`HoldPerson`), then looks again, so of two at once one gets no page.
  A first page paid and not heard of for as long as it was open can still let a
  second through: the one heard of second is cancelled in its trial, where
  nothing is paid (`Refuse`), and Stripe's cancellation comment has it read as
  never bought. Without that comment it reads as their own ended trial, with
  its data deleted in time.
  Where two admins of one organization open a page in the same second, the
  trial can be counted for the wrong one of them: which page Stripe kept is
  only known there, and our own clock does not tell.
- **An email about a payment goes once for each date** (`Notice`): its row is the
  claim of one server, and says what became of it: sent, skipped as nobody is to
  be told, or still open. Those are three: one that is taken for another never
  goes. The amount is Stripe's, not reckoned here. What Stripe sends by itself is
  not sent again (`notices`).
- **Once cannot be promised by email, never none can**: a server that stops, or
  gets no answer, after the mail server took one and before that is stored sends
  it again. The other way round it would be lost.
- **The emails for the United Kingdom are the law's, not ours to shorten**
  (`asTheLawHasIt`, `canTakeBack`; the sections stand at `contractsFrom`). The
  notice that a payment can be taken back goes alone: with anything else in it,
  it does not count, and they have a year longer. The payment it is about
  (`renewed_at`) stays known while others follow, so one that could not go still
  goes, late.
- **No "Money back" line on the page, and no `entity.Refunds` in an email** (the
  human). It stands beside the terms box and in the consent; the United
  Kingdom's text in the emails is the law's and stays.
- **To people it is "active agent connections" and "additional agent
  connections", "per user"** (the human): "agents" alone reads as if AgentRQ
  provided them. Code, API and database say agent and extra. A start writes the
  products' names in Stripe anew (`rename`), so new words reach them.
- **An amount in an email is in US dollars, and may not be what is charged.**
  Stripe turns it into the buyer's currency at each payment's own rate, which
  nobody knows before; `Currency` says for whom (`inTheirs`).
- **The email that a subscription has begun says what is in the consent**
  (`begun`, `GetConsent`), not what holds by now: it is the buyer's own proof,
  and it can go late. None goes for one made in Stripe, which has no page of ours.
  Stripe can name a subscription before the page it was bought on, and before its
  payment is through: until both are clear it is open, and asked for once a day
  after the first (`stillOpen`).
- **What is promised and what is sent are one rule** (`PromisesOf`,
  `RemindsBeforeFirst`): the page shows the server's sentences, the order sends
  them back, the consent keeps them and the email quotes them. A reminder that
  comes at another time needs another sentence there.
- **The buyer's country is asked at Stripe, never stored.** Each address counts,
  not the newest one alone: at a renewal the last invoice is a year old, and one
  email too many costs less than one that never came. Whoever lives
  elsewhere has their notice skipped, and is so asked about every six
  months only. Whoever no country is known of is told: they may live there, and
  a notice that never came gives them a year.
- **A change to the year in the middle of a month renews nothing**
  (`renewedAt`): a renewal begins when the period known before ended, or whole
  years later if nobody read it since. The end of
  a trial counts whenever it is first read, or a server that was off then would
  never tell.
- **Only the newest payment is told of.** An earlier one that nobody was told of
  goes to the log (`warnOfUntold`), also if there is no notice of it at all, as
  while email was off: those have to be written to by a person.
- **Two emails about one payment never go on one day** (`toldBefore`): they say
  the same, and the law wants two that are apart.
- **The words on refunds and of the second box are the server's**
  (`entity.Refunds`, `entity.Renewal`): the page shows what it was sent and sends
  it back, and a page with older words sells nothing. So the proof holds what
  stood there. "Starts at once" has to stay in them: without it, nothing can be
  kept for the days used when a buyer in the United Kingdom takes money back.
- **What stands above the button is the law's list** (`orderFacts`; the same Act,
  Schedule 23, Part 1), all together and right above it. It is for everybody: no
  country is known before Stripe's page.
- **The ticks are for one exact order**: whatever of it changes clears them, also
  to the same total. Four people at $10 are not two at $20.
- **The customer's address changes after the page before is closed**: until then
  somebody could pay on it with another admin's address. Who finds a newer page
  after that ends that one too: it has the wrong address now.
- **A member is told to ask an admin, not whom**: a name can be an address.
  They have no Billing tab or page, and `/no-plan` in its place when closed.
  Every `/billing` route refuses them itself, with or without permissions.
- **The consent is asked for here, not on Stripe's page** (`Consent`): Stripe's
  box is for the terms alone, and it does not keep which version they were. It
  is stored before the page's address is given out, for pages nobody pays too,
  and names the person by their id even once they are gone: it is the proof.
- **Billing goes by the account somebody works on (`Host.AccountID`), never by
  the organization in `Host.Identity`**, which is always their own: a member
  would see, and buy, a plan for theirs on the page of another's. Whether they
  may is `admin`, at every request.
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
  says for how many people, the price of one, the price of an extra agent, which
  they keep, and the days of the trial. A change of plan or period names that
  price before it is confirmed.
- **Of two pages made in the same second the greater id is the newer one**
  (`openCheckouts`): Stripe's times are whole seconds, and by the list's order
  two servers could each give out a page.
- **`checkout_plan_id` stays until Stripe was read after the page was over**:
  until then somebody may have paid that no row tells of. Archiving does not
  close an open page: tried in the sandbox, it was paid with its product, its
  price or both archived, and the subscription ran. So its plan is not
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
- **A price is always sent with its quantity**: Stripe takes a new price without
  one for 1, and the bought agents would be gone.
- **What is charged is what was shown** (`Change`): the change is reckoned again
  from the moment of the quote, with which Stripe comes to the same amount, and
  any other amount is shown again. In a trial `Due` is never asked: where a
  change makes no invoice, Stripe previews the next regular one.
- **A change for less is a subscription schedule in Stripe**, so it comes also
  while this server is away. Stripe replaces the phases with what it is sent:
  whatever `phase` leaves out, such as a discount, is gone.
- **A schedule stays for a period after its change came**, and while there is
  one, Stripe lets nobody cancel and its dates are not those of what is bought
  next. So one with nothing to come goes before a change and before the portal.
- **An empty schedule may be one that is being made** by another request:
  `ChangeLater` takes two steps. So it is let go only once it is some minutes
  old (`leftOver`).
- **Nobody is told "taken back" where nothing waited**: the change may have been
  made meanwhile.
- **A schedule that was made in Stripe by hand is left alone** (`Ours`): it may
  end the subscription on a day.
- **An error of a change does not say that nothing changed**: its answer may
  have been lost after the card was charged. Stripe is read again first.
- **Compare plans by what the organization pays**, not by what its plan costs
  others today, and only by prices of one period (`smaller`).
- **Two changes at once charge once**: a second item at the same price is
  refused by Stripe, and a repeated one costs nothing.
- **One change at a time has the row** (`alone`, `changing_until`), from the
  reading to the last write: each sends all that the subscription is to have,
  and would undo another that was paid in between. The hold has an end, as its
  server may die, and is left to run out after `ErrUnclear`: Stripe may still
  be at work.
- **"Nothing was charged" is said for Stripe's own refusal alone**
  (`ErrUnsure`): after a lost connection, a 409 or a 5xx it may have been.
- **A schedule names no card**: the subscription's is charged when the change
  comes, also one that was given meanwhile.
- **A declined change is dropped before a deleted account's subscription is
  cancelled**: its invoice has a page of its own, which still takes money.
- **Without Managed Payments only cards are taken** (`CreateCheckout`): a change
  is paid at once or not made, which a bank debit cannot do.
- **Fewer seats than people is refused, never raised to fit**: whoever asked for 3
  would pay for 5 without a word. Only a change that names no seats takes
  everybody there is.
- **Seats are not given back while open invitations hold them** (`heldError`):
  who was invited could not join any more. More
  seats can still be bought while there are fewer than people and invitations.
  Not while `authn.invitePeople` is off: nobody can take one back then.
- **A change holds the organization as it begins** (`HoldChange`), and nobody
  joins until it is through (`limit.Plan.SeatsUnknown`): whoever joins at that
  moment is counted by it, or waits. Else they could take a seat that goes. The
  hold's time begins once there is one, and not with the wait for it.
- **A change that nobody could read stays unknown until Stripe was read**, also
  when another try fails before it asked for anything: `EndHold` puts back the
  end of the earlier hold. Each hold has Stripe be read a minute after it, as a
  server can die right after taking it, and counts as a reading itself: one that
  began earlier would put the next one off by a day.
- **At a price that is not known here nobody new joins** (`UnknownPrice`): what
  is stored is from before it. Whoever is in stays, and Billing says it.
- **What Stripe reports is written while nobody joins** (`SaveReading` holds the
  organization): whoever is joining is in by then, or is measured against it.
- **An order that can be paid counts** (`limit.Plan.Ordered`): on Free, or where
  no plan is needed, nobody joins beyond its seats, as they would be in without
  one once it is paid. The people are counted in the transaction that writes
  the order down, and one that is refused, or whose page another admin's order
  ended, is forgotten. Of two made at once the second gives up: Stripe's newest
  page may not be the last that was written down. It counts until Stripe was read after the page is over, longer
  while a first payment can still go through, and for two days at most, as one
  of another Stripe account is never read.
- **The first payment of a trial names only the amount Stripe gave**, and no
  amount for later payments: a credit or a discount makes our own sum wrong, and
  the first payment smaller than the next.
- **A discount is Stripe's to reckon, and it ends.** Of what is charged with one
  only Stripe's next payment is named, and beside it the prices without it, as
  they were agreed to or are paid (`begun`, `withoutDiscount`), not added up
  anew. Never put
  Stripe's `recurring` preview into an email: it leaves out a discount for one
  payment, has one for some months in it as if it stayed, and is not made for
  trials.
- **A discount for one payment can be gone from the subscription** while the
  checkout still names it: `begun` looks at both. The code itself is not kept.
- **Without codes and without a discount nothing says "discount"**: page, emails
  and requests are as they were before there were codes. So the page is told of
  each (`promotionCodes`, `discounted`), and says nothing by itself.
- **The end of a trial is said once, in the headline, and not as a warning**:
  whoever just bought has done nothing wrong.
- **`limit.Plan` has `Seats` beside `People`**: the agents count by what is paid
  for, and who may still join by the smaller number while seats are being given
  back. One number for both takes agents away early, or lets in one too many.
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
- **What is decided is decided in `internal/controller`**: which subscription
  counts (`reading.go`), who gets which row (`organization.go`), when a plan is
  made (`plan.go`), what an admin may save (`plans.go`), and who may buy what
  (`billing.go`), and what a change is (`change.go`). The repository is storage with small steps, the service
  only asks Stripe, and the mapper only maps.
- **The limits ask for an organization's plan in the transaction that takes a
  place** (`PlanOf`), so it reads the row here and never asks Stripe.
- **`PlansOf` reads ahead and has `PlanOf` decide.** What `PlanOf` newly reads
  has to be added to `ahead`, or a page of accounts asks for it one by one.
- **Only a plan that runs has limits.** Whoever has none any more, or a price
  that is not known here, `KeepsData`: how old data goes is not the limits' to
  decide then.
- **So does one that may have another plan by now** (`unsure`): a checkout
  that was not read after, a payment that waits, a change whose answer was lost,
  or a plan that runs and was not read for two days. The row may say a plan that
  keeps data for less long than the one paid for, and a deleted task stays
  deleted.
- **What was to come counts as come at its time** (`cameSince`): a subscription
  that was cancelled deletes nothing from its end on, read or not.
- **A change that was made and not read keeps its hold** (`alone`), and each
  reading during a hold plans one right after it. Ended early, the old plan's
  number of days would go on deleting.
- **Two plans are compared by what they allow the organization** (`agents`), not
  by the number on the plan: 0 there is the system default, and may be no limit.
- **`plan_since` is set when a subscription begins to give a plan, not only when
  the plan is another**: who comes back to a plan with fewer days than their
  data is old has a day to see it. A price that is known again counts as a
  new plan too: nothing was deleted while it was not.
- **The library's own types stay in `internal/service`** (the lint checks it).
- **`handler.Public` is not on the server yet**: AgentRQ has no public routes
  for an add-on so far.
- **After an unclear answer to a change the page does not offer it again**
  (`ChangeDialog`): it may have been made, and paid. The person looks first.
  Only a 4xx other than 424 says for certain that it was not made.
- **The Billing page asks Stripe at each opening** where there is a customer:
  people cancel and pay on Stripe's pages, and do not always come back by its
  link. Without a webhook the row alone is up to a day old.
- **Whoever is leaving for Stripe can click nothing more**: a second checkout
  ends the first, which is the page that is opening.
- **The amount on the button is the server's quote**, and goes back with the
  change. Never add one up in the page.
- **On the Plans page the plan is saved first, and its limits after it**: Stripe
  may refuse the plan. When only the limits fail, the page says so, and the next
  save makes no second plan.
- **A form is compared with the stored plan read back as a form** (`stored`):
  the two differ where a number is empty, and Save would be on at once.
- **What a save sends is taken before its first request**, and the fields are
  disabled meanwhile (`save`): a limit typed while Stripe thinks would be stored
  without the question.
- **A number of agents per person is never compared with the system default**
  (`lowered`): that is for the whole organization, so the server's count tells.
- **A new card in the portal's wallet is not charged, although it says
  "Default" there**: the subscription has its own, which a checkout sets. With
  Managed Payments the API may not change it, only the customer, at the plan in
  the portal. Stripe's direct link (`payment_method_update`) does not help: it
  says "added successfully" and the old one is charged. So the button opens the
  whole portal. Without Managed Payments the link would work.
- **Nothing of how somebody pays is kept, logged or shown.**
  `TestNothingOfThePayerIsKept` looks through every table.
- **An amount is told without its tax, and that there is one** (`Amount`): the
  tax may be another one by the day it is paid. Whether there is one is Stripe's
  to say, of its preview: a subscription keeps its seller when the setting
  changes, so the setting counts only where Stripe was not asked yet.
- **`Amount.Total` is compared, and shown in the reminders for the United
  Kingdom alone**, where the law wants what is charged: with a credit,
  "$0.00 + tax" can be 1 dollar when it is shown and 3 when it is charged.
- **An active subscription may not be paid yet** (`OnItsWay`): with a payment from
  a bank account Stripe has it active at once, and the payment can still fail.
- **An organization still called Personal goes by its owner's name** (`call`), as
  in its invitations: in an email or a list Personal tells nobody whose it is.
- **What was unsure on the Billing page stays so until Stripe has answered**
  (`fresh`), and `changing` says it in every other window: offered again too
  early, a change could be made twice.
- **A change is taken back by what was shown of it** (`waits`): an older page
  would otherwise drop one that was planned since. The id of the price tells the
  plan, the period and what extra agents cost.
- **The prices of the agents are stored before those of a person** (`wanted`):
  whoever has a price for a person can buy agents at the one that it names, also
  if making them broke off and the plan is off sale by then.
- **A deleted organization is cancelled as a deleted account is**
  (`organizationDeleted`), in the deletion's transaction. Its row here is found
  by the organization not being there, never by its mark: whoever makes a new
  one before Stripe confirmed removes the marked row (`anew_test.go`).
- **What is lost with a subscription is said in `keptAtDeletion`**, the one
  sentence of an add-on that the server's own dialog for an account shows. Both
  dialogs read it, so the Organization tab says nothing of its own. It is for
  founders (`isFounder`): another's organization goes on without who leaves.
- **Who is closed is read from the database alone** (`ClosedAccounts`), never
  from Stripe: a Stripe that does not answer would close everybody.
- **A closed account keeps the answers to its person's invitations and the ways
  out** (`authn.AnswerRoutes`, `RemovalRoutes`, the machine list among them):
  without them somebody who
  signed up before saying yes can join nothing, and an organization with no
  plan cannot be emptied.
- **Nobody is closed while no plan is on sale** (`closing`): there would be no
  way back in. So it is while the terms lack a version (`Terms.Lacks`): nobody
  could tell what was accepted, so nothing is sold.
- **That the add-on was off is told by `seen_at` alone**, which each round
  writes: nothing of the add-on runs while it is off. So a server that is down
  for longer than `away` reads as one that ran without it, which leaves people
  open, not closed. Do not make `away` shorter than a night.
- **The ends of Free are moved in the same step** (`delayFree`). The first round
  would otherwise end those that came meanwhile, and close people who heard of
  it long ago or never. So it is when a server ran on but could write nothing
  for as long (`seen`), which is why each round begins with that.
- **The Organization tab names no plan while this add-on runs** (`limit.HasPlans`):
  the one in the row of `authn` is what everybody began with, "Free" also for
  who pays or has none.
- **`reopened` is also set on those with a subscription that runs**, as it may
  have ended in Stripe meanwhile. It counts only once they have no plan.
- **An unpaid subscription of another account of Stripe's closes nobody**
  (`stuck`): it can neither be paid here nor another one be bought beside it.
- **It also takes back the date of a deletion** (`SaveReopened`): they worked
  on. After an admin's decision they are told anew, with the full time.
- **An admin's answer names what the dialog said** (`Decision.Selling`,
  `Plan.Warned`), checked where no plan can change. Of two admins, one gives no
  plan while nothing is on sale, the other puts the first plan on sale: the
  organizations would stop working, and neither read so.
- **While nothing is deleted, the date it would have been is another column**
  (`canceled_would_delete_at`, `stepKept`). In `canceled_deletes_at` it would
  reach the organization's page, and turning the deletion on would find a date
  that nobody was told.
- **Nobody is told that a subscription ended while no plan is on sale**
  (`stepCanceled`): everything works without one, and nobody could keep their
  data by choosing one. The first plan on sale has them be told.
- **`reopened` goes with the first plan that runs** (`apply`). Left on the row it
  would keep the organization open for good once that plan is over.
- **`ReadClosed` runs after the commit** (`addon.AfterCommit`): inside a
  transaction SQLite answers that it is locked, and Postgres with the state
  before.
- **The webhook's secret goes into the file and nowhere else** (`SetUp`): not on
  the screen, into a log or an error. The place for it is made before the
  webhook, as Stripe tells a secret only once.
- **A replaced webhook stays until the script is run again**: the server knows
  one secret, the old one's, until it is restarted, and refuses the new one's
  events so long.
- **The page's reminders go by where the buyer lives, the emails by Payer alone.**
  The order sends the server's words and those shown, each kept in a column of
  its own, so a server of the release before takes it and emails all of them.
  `british` is set by `SaveBritish`, cleared by a new customer, never by a
  reading.
- **Cancelling instead of deleting (`CancelFounded`) goes by who founded the
  organization, not by the account worked on**, as the deletion of an account
  does: a founder may be a member alone where they are now. So its routes are not
  in authz's table of the admins' routes, and `ListFounded` is the check.
- **It cancels for the date that was shown, or not at all** (`ErrOtherDate`): a
  renewal in between would have charged them, and end a period later.
- **What waits is taken back first** (`clear`): Stripe cancels nothing beside a
  schedule, and it would count only once the subscription is over. If Stripe goes
  silent after that, the person is told that the change may be gone
  (`ErrOnlyTakenBack`), never that nothing changed.
- **The dialog is `deletionDialog`**, which AgentRQ's account settings and authn's
  Organization tab both draw in the place of their own. The sentence of
  `keptAtDeletion` stands under "Delete now" there, and says only what is lost.
- **Each organization that is seen to is an `addon.Round` of its own**
  (`seeToDue`): maintenance waits 30 seconds for a round and then holds it at its
  next write, for hours maybe. After such a wait the time ends there, and `seen`
  comes first in what follows: going on would end plans and delete data that came
  due meanwhile, though nobody could have chosen a plan. Never put a round
  around `seeToDue`: one within another hangs.
- **What was told is written down without a time limit** while the server runs
  (`saving`): in maintenance that write waits, and lost, they are told again.
- **One that ends only after another payment counts as running** (`PaysAgain`):
  cancelling moves its end to the paid day. Tried in the sandbox with Managed
  Payments, as was cancelling twice and taking it back.
- **The list to follow up on is made at each look, from the subscriptions**
  (`LeadFacts.Reasons`): only what an admin wrote is stored. That a payment page
  is over is known by `CheckoutPlanID` being 0, which a webhook or the look at
  Stripe every few minutes sets. Do not go by `PayableUntil` alone: it may have
  been paid, with the webhook missed.
- **An admin's id in `addon_stripe_leads` is called `...AdminID`**, not `...By`:
  an admin is no account, and would move with an account's id reset.
- **Who is written to is written down before the email goes** (`claim`), with the
  person held: after it two clicks would send two. Only a mail server that
  certainly did not take it puts that back (`ErrMaybeSent` does not), and not in
  the time the email had: that may be over.
- **Without the key of `addon_stripe_mail_keys` nobody is written to**: who
  unsubscribed is known only by a hash made with it. Never make a new one while
  there is a row, nor take an error for "nobody unsubscribed".
- **The page to unsubscribe is there also with `followUp` off**: links that are
  out have to work. Its GET changes nothing, as mail scanners open links.
- **A copy is an email of its own, after the person's** (`copies`), never a Bcc
  of theirs: an address that the mail server refuses would fail both, and the
  copy would carry the person's link to unsubscribe. It never puts `claim` back.
- **Whoever is on no list is written to only with `found`**: without it a page
  left open would offer a plan to somebody who has subscribed since.
- **The unsubscribe and AgentRQ's news setting are one choice** (`addon.News`):
  a no here is written there too (`noNews`), and one from there here (`carry`,
  each round and before an email goes). Both are kept: the setting goes with the
  account, the hash stays, and holds for addresses without one.
- **AgentRQ asks here before it saves that somebody turned the emails on**, so
  `carry` may still read the old no: for a while (`justNow`) their word counts,
  asked while the person is held. A no counts for the address, unless another
  account with it turned the emails on by itself.
- **The search compares in Go, not with `LOWER`**: SQLite's leaves letters beyond
  ASCII, and so does Postgres in some locales.
- **The unsubscribe decides, not `addon_stripe_mail_people`**: that one holds
  only when and how, and goes with the account. What a search was for is in no
  URL and no log line.
- **The first look of the emails to the admin sends none**, nor one after a day
  without: all who are on the list then are taken as told (`begin`).
