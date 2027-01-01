# Stripe

An organization buys its plan through [Stripe](https://stripe.com). This add-on keeps what each one bought, as Stripe has it.

**It is not finished.** An admin of an organization subscribes under **Settings → Billing**. There an admin also chooses the number of seats, one for each user: more count at once, fewer from the next payment on, and in the trial both at once. An open invitation holds a seat too: to give that back, the invitation is taken back first. Nobody joins without a free seat. Billing says before paying who of those invited could not join, and afterwards how many can join and how many seats are missing. The server's admins make the plans on the **Plans** page. Nobody is told by email of a payment that failed, and nothing is done yet about somebody who leaves an organization they pay for.

Stripe is an AgentRQ add-on, under the [PolyForm Noncommercial License 1.0.0](../LICENSE.md): free for noncommercial use. For a commercial license, email license@agentrq.com with the subject "Commercial License for Stripe Add-on".

## Turning it on

It needs the [Sign-in add-on](../authn/README.md) on, which has the organizations, and the key of a Stripe account. Any valid AgentRQ Pro license key runs it.

1. Set the keys in the server's environment. They are read from there only: never put them in the config file or on an admin page.

   | Variable | What it is |
   |---|---|
   | `AGENTRQ_STRIPE_ACCOUNT_ID` | The id of the account, `acct_...`. |
   | `AGENTRQ_STRIPE_ACCOUNT_SECRET` | The secret key, of a sandbox. A restricted one needs write access to Products, Prices, Customers, Checkout Sessions, Subscriptions, Invoices and the Customer portal, read access to Payment Methods, and has to be allowed to read its own account. |
   | `AGENTRQ_STRIPE_WEBHOOK_SECRET` | The signing secret of the webhook endpoint. Without it every webhook is refused, and the log says so at the start. |

2. Turn on **Enabled** in the **Stripe** block of the admin config page, or set `AGENTRQ_STRIPE_ENABLED=true`.
3. Restart the server.

**Without Sign-in or without a usable key it does not run,** and nobody needs a plan. The server's log and the admin config page say why, without a word of the key.

**A live key is refused**, as it charges real money, unless **allowLiveKey** is on in the block.

**Stripe tells the server what changes** with webhooks. A script makes the webhook, with the first two variables set, and writes its signing secret into a file that only you can read. It never shows the secret:

```bash
go run ./scripts/stripe-setup -server https://agentrq.example.com -secret-file ~/stripe-webhook.env
```

- **The file has the line for the server's environment**, `AGENTRQ_STRIPE_WEBHOOK_SECRET=...`. Keep the file out of any repository.
- **Run it again** and it makes nothing twice. Stripe tells a secret only once: if you lost it, add `-replace` and name another file. That makes a new webhook with a new secret, and the old one stays, so that the server misses nothing. Give the server the new secret, restart it, and run the script again without `-replace`: it removes the old one.
- **The server's address** has to be reachable from the internet over https. Without one there are no webhooks, and what is changed in Stripe itself is seen once a day.
- A restricted key also needs write access to Webhook Endpoints for this. For a live account set the live key and add `-live`: it asks once more, with the account and the address. Without it a live key is refused.

You need not make anything else in Stripe. The server makes the products and prices when a plan goes on sale, and the settings of Stripe's own pages when they are first needed.

**Promotion codes** are off by default. Set `promotionCodes: true` in the Stripe block or `AGENTRQ_STRIPE_PROMOTION_CODES=true` and restart. Create codes in Stripe. Stripe checks them on its checkout page. Turning this off leaves existing discounts in place.

A once-only 100% coupon can cover a whole annual invoice. For one month’s value, use a once-only fixed amount in the billing currency, or restrict the coupon to a separate monthly-only product. A product restriction covers all its prices, including annual prices. Check trial timing and Managed Payments in a dedicated sandbox before enabling codes.

**Stripe is the seller**, with its Managed Payments, which take care of the taxes. Turn **managedPayments** off in the block to sell yourself. The add-on then adds no tax to the prices: the taxes are yours to see to. Only cards are taken then, as a change of a subscription is paid at once. A change of this setting counts from the next start of the server on, for new subscriptions. Those that run keep their seller.

**Terms to accept.** Set **app.termsUrl** of the server to the https address of your terms, which the sign-in page links to as well, and **termsVersion** of this add-on to what tells one version from another, such as their date. With only one of the two, nobody can subscribe and nobody needs a plan; the log and the admins' **Plans** page say why. Whoever subscribes then has to tick that they accept them, beside which stands: "Payments are not refunded, except where the law gives you that right." Everybody has to tick that the subscription starts at once and renews by itself, also without terms of yours. The server keeps what was agreed to, by which account and when, with the price, the seats and the words that were shown. Change the version whenever the terms change: the next one to subscribe accepts the new ones.

## Who has which plan

| Organization | What it has |
|---|---|
| Made while the add-on is on, for somebody who comes to the web app | No plan, until it subscribes. |
| There before, made while the add-on was off, or made by a start of the server for an account without one | Nothing is decided: it stays as it is until an admin gives it the Free plan or no plan. |

The admins' **Plans** page says how many organizations nothing is decided on, and gives all of them Free or no plan at once. It asks once, with the number. When another admin changes what is on sale meanwhile, it asks again.

## Without a plan

**As long as a plan is on sale, an organization without one cannot work.** Its people are sent to the **Billing** page, and its agents are refused. Its data stays, unless you turned on [deleting it](#deleting-their-data) where a subscription ended, or [set a date for it](#deleting-the-data-after-free) with the end of Free, and whoever created it can export it, or delete their account, in their settings. Everybody can export the teams they are in, on the Billing page or the one they are sent to. It works again as soon as it has a plan.

- **So it is once Stripe has stopped trying to collect a payment**, until the open invoice is paid. While Stripe still tries, everything works.
- **Without a clear answer from Stripe nobody is stopped.** What was last read counts.
- **While no plan is on sale, nobody needs one.** Before you put the first one on sale, its page says how many organizations stop working with it.

## Turning it off, and on again

While it is off, everybody works. **Stripe goes on charging** those that subscribed: pause or cancel their subscriptions in Stripe first, if they are not to pay.

When it was off for a day or longer, organizations that had no plan before are not stopped as it is turned on again. They count as not decided on, and the **Plans** page asks once more: Free, or no plan. After less than a day they stand where they stood. Who still has an open invoice that Stripe no longer tries to collect is not asked about.

- **A Free plan that was to end meanwhile, or in the week after, ends a week later.** Its admins are told the new date by email, if the server sends any.
- **Who still had a subscription that ended in Stripe meanwhile** is asked about too, once the server has read that.

## The end of Free

An admin can have Free end later, for all organizations or for one, which they find by the email address of one of its admins: **Plans → Free → End Free**. The date is at least 7 days ahead. Until it has come it can be moved and taken back.

- **After it, an organization has no plan** until it subscribes, with the trial if it never had one. Its data stays for as long as it has none, unless you [set a date for it](#deleting-the-data-after-free): else nothing deletes it but whoever created the organization, who can export it first. With a plan again, that plan's limits count, also for how long finished tasks are kept.
- **Every admin of the organization gets an email** when the date is set, 7 days before and 1 day before, and one when it is taken back. As long as the first cannot be sent to any of them, as when none has an email address, the plan goes on: it ends 7 days after one was sent. It is tried again every hour, and the page says how many are not told yet.
- **A server that sends no email** ends the plan on the date all the same. The page says so before a date is saved, and the Billing page shows the date.
- **An organization can keep Free for good**: find it by an admin's email address, then **Keep Free for good**. No date reaches it, and its data is never deleted for want of a plan. It also gets Free back this way if it has none any more. It has the limits of Free, which you can lift for it once nobody else is on Free.
- **Once nobody has Free, and nobody is left to decide on**, it is no longer among the plans, here or on the Limits page.

### Deleting the data after Free

**Without a date nothing is deleted.** An admin can set one with the end of Free, or later, on the same page: **Their data → Is deleted**. It is for whoever has no plan by then, and no setting in the environment turns it on or off. It needs email on the server and a plan on sale, and is at least 14 days ahead and not before the end. Until it has come it can be moved and taken back, also after Free has ended.

- **The page says before you save how many organizations lose their data**, and **Organizations → Show them** lists each with its admins, its plan and its dates.
- **Every admin gets an email that names both dates**, a reminder of the end 7 days and 1 day before it, and one 3 days before the data goes. Without a plan the Billing page says the date too. If the first email that names the date goes out late, or the reminder does, the date moves: it is never less than 14 days after the one and 3 days after the other. A date less than 3 days after the end of Free moves for that reason too.
- **The rest is as for [subscriptions that ended](#deleting-their-data)**: whoever cannot be told loses nothing, Stripe is asked again on the day about who was ever a customer, and nothing goes while a payment page is open or an invoice is not paid.
- **At most 4 every five minutes**, one at a time and on all servers together, which is about 1,000 in a day. The 10 a day below do not count for them. The files go from the disk or the bucket a little later, as when somebody deletes a task.
- **Whoever had a trial or a subscription** after Free is not among them. What ended there has its own date.

## Emails about payments

If the server sends email, every admin of the organization gets one, once each:

- **3 days before the first payment after a trial**, or at once if the trial is shorter: the day, the amount and how to cancel.
- **35 days before a yearly subscription renews**, with the same.
- **When the subscription is cancelled**: until when everything works.

### For buyers in the United Kingdom

The law there asks for more, for contracts with private buyers from January 1, 2027 on. Who is a private person is not known, so everybody gets it whose address is there: on their last invoice, of what they pay with, or their own. Without any address the country of their card counts, and whoever Stripe knows no country of gets it too. Nobody else does. Whoever subscribed before that day gets the reminders, but not the two emails that name the money back.

- **At once after they subscribed: what they agreed to**, for the person who did to keep (the sentence about money back that stood beside the terms is kept with the consent, and not repeated): the plan, the seats, the price and the terms as they were then, what they paid and pay next, what they are promised to be told later (every reminder, also where the page showed fewer), how to cancel, and until when they get money back. It goes once the payment is through, and is tried again until it can go.
- **The two reminders above say more**: the amount with the tax, what was paid for the period that runs, when the payment after it is due and what is paid at least.
- **One more reminder, 7 days before**: a payment for a year, the first after a trial too, and of what is paid by the month the last payment in each six months.
- **When a payment came that they can take back**: the first after a trial, and each for another year. They have 14 days to cancel with money back. If the email goes more than a day late, the 14 days begin with it, and all of the money goes back.

**The page to subscribe on says of reminders what holds where the buyer lives.** Where somebody has paid before and Stripe said a country for an email, that decides. Else the browser's time zone does: on a British one the page says them without naming the United Kingdom, on another it leaves them out, and where the browser says no place it says them for the United Kingdom, naming it. Who gets which email never goes by the time zone, and the email after subscribing has all of them.

**Set supportEmail** in the add-on's block to the address where they can write to. Without it those emails name the support of Link where Stripe is the seller. **The server pays nothing back by itself**: when somebody asks in time, refund the payment in Stripe within 14 days, less the share for the days used unless the email was late, and cancel the subscription there at once.

### What Stripe sends

Stripe, as the seller, sends the others itself: that a trial has begun, that one of more than 7 days ends, receipts, and one 15 days before a yearly renewal. So before the end of a longer trial there are two, one from Stripe and one from this server. The amount is asked for at Stripe right before an email goes out. While Stripe or the mail server does not answer, it is tried again every hour, up to the day itself. If a server stops right after it sent an email, that one can come twice.

## After a subscription has ended

**An organization is cancelled from the moment Stripe says that its trial or its subscription ended.** While Stripe still tries to collect a payment, it is not. Its **Billing** page says so, and it goes on as before once it subscribes again.

- **Every admin of the organization gets an email** as soon as it ended. While no plan is on sale everything works without one, so the email waits until there is one. One that cannot be sent is tried again every hour.
- **Plans → Cancelled** lists them for the server's admins.
- **Nothing is deleted unless the server's environment says so** (below). Until then the list only says what would be. It has the date for each, 14 days after its admins were told; it moves as it would if it counted, such as while no plan is on sale. On that date Stripe is asked again, and only when it says that the subscription is over, the list says that the data would have been deleted. **Count what is in it** says how many workspaces, tasks, files and other records that would be now. Nobody but the server's admins sees that date, and the emails say that the data is still there.

### Deleting their data

With `AGENTRQ_STRIPE_DELETE_CANCELED_DATA=true` in the environment of every server, and a restart, the data of an organization whose subscription ended is **deleted for good, 14 days after its admins were told by email**. It is off by default, and no page turns it on.

- **Nothing is deleted on the day it is turned on.** Everybody whose subscription ended before gets an email with a date first, and has the full 14 days. Three days before the date a second email follows. Whoever got none of the two loses nothing: without email on the server, nothing is ever deleted.
- **On the date Stripe is asked again.** Only when it says that this very subscription is over, the data goes. While Stripe's answer is not clear, while somebody has a payment page open, and for ten minutes after, or while another subscription of theirs can still be paid, it stays.
- **A date counts only while they could have subscribed.** When Stripe did not answer for about an hour on the date, or no server ran for that long, they get the second email again, with three more days. After a shorter break it is only tried again. Once a plan is on sale again after none was, or the terms are complete again, everybody gets a new date, with the full 14 days.
- **The person whose account it is has to be told.** While an email with a date cannot be sent to them, nobody else gets it and nothing is deleted; it is tried again every hour, or every day where the mail server does not answer, and the log says so. Only where they have no address, or are no admin any more, do the other admins count.
- **Turned off, every date is dropped at once.** Turned on again, everybody has the full 14 days anew.
- **One organization at a time, and at most 10 a day** on all servers together. The others wait, and the log says how many; the emails say "from this date on" for that reason. Each deletion is a line in the audit log, `billing.data.delete`.
- **What goes**: the workspaces, tasks, files, docs, agents and everything else in the account, as if the person had deleted it. It cannot be undone, so keep backups for as long as you want to be able to help somebody.
- **What stays**: the person, how they sign in, their other organizations, and the billing records. With a new plan they start anew.

## Following up on who has no subscription

Off by default. With it on, **Plans → Follow up** shows the server's admins who has no subscription, and lets them write to one person at a time. Set these in the add-on's block, under **Config**, and restart the server:

| Setting | What it is |
|---|---|
| `followUp` | Turns it on. |
| `followUpReplyTo` | Where the answers go: one address that somebody reads. |
| `followUpCompany`, `followUpAddress` | The company that sends the emails and its postal address, at the end of each. Without these three and email, **Write** is off and the page says what is missing. |
| `followUpBcc` | Who gets a copy of each of these emails: up to 5 addresses, with commas between them. Empty for none. |
| `followUpAlerts`, `followUpAlertsTo` | Sends an email to that address when somebody new is on the list: at most one an hour, several organizations together. It has no email address in it. |

- **Who is on the list**: organizations that signed up and have no plan, also once a subscription or the plan that an admin gave has ended; that opened the payment page and did not finish; whose trial ends within 3 days; and in a trial to which no agent has ever connected, nor to another organization of whoever founded it, as far as the server's statistics say. Whoever subscribes leaves by themselves, and the note stays.
- **Who is not**: those on the plan that an admin gives, until it ends (their number is below the list), deleted ones, those without a decision, and people who were only invited.
- **For each** there is a note in plain text, when and by which admin they were contacted, and **Done**, which ends once a new reason comes.
- **Find people** looks for email addresses, names, and ids of accounts or organizations, up to 100 at once, among all accounts. Whoever it finds that is not on the list is shown with where they stand, such as "has a subscription", and can be written to by the same rules.
- **`{{name}}`** in the subject or the text becomes the person's first name. Without one that can be used, "Hi {{name}}," becomes "Hi,". Anything else in `{{ }}` is refused before the email is sent.
- **A copy** goes out after the person's email, to the addresses of `followUpBcc` or those that the admin writes for this one email. The person does not see it, and it has no link to unsubscribe. When it fails the person's email still counts as sent, and the admin is told.
- **Nothing is sent by itself.** One click on **Send email** is one email to one person. Who was contacted in the last 14 days is said before, and of two admins who write at once only one sends.
- **Every such email has a link to unsubscribe**, which works without signing in. Opening it only asks; the button, or that of a mail program (RFC 8058), unsubscribes. It counts for the address, in every organization and after a new sign-up. Emails that an account needs still come.
- **One choice for these emails and AgentRQ's own news**, in each person's settings under **Notifications → Emails from our team**: on until they unsubscribe or turn it off. So with `followUp` on and set up, a news email that an admin sends under **Email** in the config goes to everybody who has not said no, where it otherwise goes only to who turned it on. Whoever had turned the news off before, there or with the link in one, stays out of both, and either link ends both. News ends with the same company and postal address, and while one of these settings is missing none can be sent. An admin can turn it off for somebody who asks, also for an address without an account, and only the person, signed in, can turn it on again. Whoever signs up reads in one line that they may get such emails. Nothing of this shows while `followUp` is off.
- **What is kept**: the note, when they were contacted and when it was done go with the organization, and are in the person's own export of their data, the note too. So is since when they have the choice, and when and how they last turned it off or on; this goes with their account. That an address unsubscribed is kept with no end, also after the account is deleted, as otherwise a new sign-up would be written to again. It is kept as a hash made with a key of the server's, not as the address.
- **The audit log** has every look at the list, search, change, preview, email and copy, and every time that somebody is unsubscribed or turns the emails on again, without the text and without the address.

## Plans

The plans are the add-on's own: it starts with **Free**, which only an admin gives, and **Pro**, a draft that nobody can buy yet.

**Free can have another name**, such as "Beta", under **Plans → Free → Name**. The admins' pages, the **Billing** page and the emails about its end call it that from then on; this text goes on calling it Free. Name it before you set its end. If you name it anew after the first email went out, the later ones say that it is the same plan, unless it is called Free again.

An admin makes the plans on the **Plans** page, and the add-on makes them in Stripe, never the other way round. What is changed in Stripe's dashboard is not read, and the next save of a plan on sale writes its name and description there again, as a start of the server does its names.

| State | Who has it |
|---|---|
| Draft | Nobody. It is not in Stripe. |
| On sale | Whoever subscribes. Saving it makes its product and its prices in Stripe. |
| Not on sale | Nobody new. Who has it keeps it. It cannot be a draft again. |

- **Whoever pays already is told 30 days before their price changes**, as the page and the email after buying say in your name. The server changes nobody's price and sends no such notice: if you change one in Stripe, write to them in time.
- **A new price is for new customers.** Stripe cannot change a price, so a new one is made. Who subscribed before goes on paying theirs, for more users and for additional agent connections too, also for the first of those, and also where the new price is lower. Who subscribed while the plan sold no additional agent connections buys the first ones at the price of today. Leave old prices active in Stripe: whoever has one buys their first additional agent connections at it. Another plan, or the other period, is bought at its price of today.
- **Lowering a limit asks first** when organizations are on the plan: how many they are, and how many of them have more. **Copy plan instead** makes a new draft with the new numbers, so that the old plan can go off sale and its customers keep what they have.
- **When Stripe does not answer, or refuses the key, nothing is saved here.** Saving again goes on where it broke off: no product or price is made twice.
- **A plan can be deleted** as long as no organization has it, had it last, or has Stripe's page open to buy it, which is an hour at most. Take it off sale otherwise. Free cannot be deleted. The request names the plan's revision (`DELETE …/plans/{id}?revision=N`), so a plan that another admin saved meanwhile stays.
- **Products are in the tax category "Software as a service, business use"**, and tax comes on top of the prices, which are in US dollars.

The page also says how many organizations pay a price that was made in Stripe and is none of these plans. Nothing is closed there.

Every change is in the audit log, with what it was before.

With the [Limits add-on](../limits/README.md#with-plans) on, each plan can have limits of its own, set on the same page, and its active agent connections are enforced: as many for each user as the plan includes, and the additional ones that are paid for. Without it, nothing is limited, whatever the plan says.

## Subscribing

An admin of the organization picks a plan, by the month or by the year, and pays on Stripe's own page. The server never sees a card. Somebody who works on another person's account sees and pays for that organization, if they are an admin of it. A member who is none is told to ask an admin. When somebody is no admin any more, a payment page that they left open is closed within five minutes.

**To link to it from a website, use `/billing?period=year` or `/billing?period=month`** on the server's address. Who is not signed in signs in or makes an account first, and comes back to that page.

- **The trial** is as long as the plan says, once for each organization, and once for each user who starts one, however many organizations they have. While a page for it is open for one of them, the others are offered none, and a page left to expire gives it free again. Should two get through, the second is cancelled at once, with nothing charged, and that organization subscribes without a trial. Stripe asks for a card at its start and charges it at its end.
- **An organization has one subscription.** Opening Stripe's page again ends the page that was opened before.
- **Every user in the organization is paid for.**
- **More counts at once**: a bigger plan, more agent connections, or by the year instead of by the month. Stripe charges the rest of the paid period, and the price is shown before. If it is another one by the time somebody confirms, nothing is charged and it is shown again. If the payment does not go through, nothing changes, until it is paid on Stripe's page within a day or taken back.
- **Less counts from the next payment on**, as it is paid for until then: a smaller plan, fewer agent connections, or by the month instead of by the year. Until then it can be taken back. One change can wait at a time.
- **In a trial every change counts at once** and costs nothing.
- **Who stays on a plan keeps their price**, also when they buy more agent connections, or their first ones.
- **Amounts are shown without the tax**, as "$20.00 + tax" where Stripe adds one and as "$20.00" where it does not. How much the tax is, Stripe's page and the invoice say.
- **How it is paid, the invoices and cancelling** are on Stripe's page, which **Manage subscription** opens, or **Invoices** once the subscription is over. AgentRQ neither keeps nor shows anything of a card. With Stripe as the seller, another one is charged only once it is chosen for the plan there, under **Change payment method**: one that is only added to the wallet is not. Whoever cancels keeps the plan until the paid time ends. A change that waits has to be taken back before cancelling: Stripe allows no cancelling with one.
- **Whoever is about to delete an organization or their account can cancel instead**, in the same dialog. It says until when each subscription is paid for, or its trial goes on, that unused days are not refunded except where the law gives that right, and what becomes of the data after that day: with `AGENTRQ_STRIPE_DELETE_CANCELED_DATA` on, and email, it is deleted 14 days after an email said so, and else it stays. **Cancel the subscription** has Stripe end it on that day; nothing is deleted. A change that waits is taken back first. **Delete now** is beside it. One that is cancelled already, whose last payment did not go through or that was set up in Stripe itself is only explained. Whoever founded an organization can do this wherever they work, nobody else can, and the audit log has it as `billing.subscription.cancel`. It is `GET /api/v1/billing/founded`, and `POST /api/v1/billing/founded/{organizationId}/cancel` with `{until}`, the day that the first one gave.
- **When an account is deleted**, or an organization is [on its own](../authn/README.md#deleting-an-organization), its subscription is cancelled within seconds and nothing is charged any more. If Stripe does not answer, the account is deleted all the same, and cancelling is tried again every five minutes until Stripe confirms it. The customer in Stripe stays, and so do the few facts about each subscription that tax law asks for: the organization's id, the plan and its dates, Stripe's ids, and whether it began with a trial. No name, email address or other data of a person is kept with them here. What somebody agreed to when they subscribed stays as long, under the number of their account. All of it is deleted seven years after the subscription ended. This needs the add-on to be on. The dialogs that delete an account or an organization say that it is kept. Where plans are sold a new organization is closed until it has one: the page that creates it says so, and somebody working in a closed one can still create theirs.

What an organization bought is read from Stripe after each of its webhooks, and once a day. When Stripe does not answer, or not clearly, or names a price that was not made here, the last known state stays.

**A key of another account than the one that is set** makes nothing and cancels nothing: the log says that they do not fit.

**Changing to another Stripe account, or from a sandbox to the live mode:** who subscribed in the first keeps the last known state, as the new key does not know them. The log says at the start how many they are. Who had a page of a live account open just before cannot subscribe until that page was read with the first key, as they may have paid there; the log names them. The plans on sale have to be saved once more, which makes them in the new account; the log names them, and the plans' API marks them as `missing`.

Turning the add-on off keeps what it knows, and nobody needs a plan while it is off. **Stripe goes on charging**: cancel the subscriptions there first.
