# Sign-in

People sign in with Google, GitHub, or any OAuth2 or OpenID Connect provider, such as Okta, Keycloak or GitLab. AgentRQ by itself signs in only root, with the root access token; from agentrq v0.31.0 this add-on is what signs everyone else in. It [keeps the accounts](#where-the-accounts-are). Sessions and the root access token stay AgentRQ's.

Everyone also gets an [organization](#organizations) of their own.

Sign-in is an AgentRQ add-on, under the [PolyForm Noncommercial License 1.0.0](../LICENSE.md): free for noncommercial use. For a commercial license, email license@agentrq.com with the subject "Commercial License for Sign-in Add-on".

## Turning it on

**Back up the database first**: the first start with the add-on on [moves the accounts](#where-the-accounts-are).

Turn on **Enabled** in the **Sign-in** block of the admin config page and restart the server, or set `AGENTRQ_AUTHN_ENABLED=true` and restart. The variable turns the add-on on at every start, even over a block saved as off. To turn the add-on off on the admin page, unset the variable first.

It starts with the providers the server has:

- **Set by an admin or by env vars**, they are taken over from the server's **Auth** block. Nothing is entered again.
- **At the provider, nothing changes.** The callback URLs are the ones registered there now.
- **People keep their accounts and sessions.** An account is found by its email address, whichever provider names it.

**Check one thing before you upgrade: a provider that redirects from `https` to plain `http` stops signing people in.** A redirect of its `tokenUrl` or `userInfoUrl` to an `http` address, other than localhost, is no longer followed, because it would send the access token, or the code and the client secret, over the network unencrypted. AgentRQ's own sign-in, up to v0.30.0, followed it. Every sign-in with that provider then ends at the login page, and the server's log says "the provider redirects to plain http and must be set to its https address", with the address you set and the server it redirects to. Set `tokenUrl` or `userInfoUrl` to the `https` address the provider answers at itself; often only a `/` at its end is missing. To check before the upgrade, run `curl -sI <address>` for each of the two and look for a `Location:` that starts with `http://`. Google and GitHub are not affected.

They are the add-on's from then on: change them in the Sign-in block.

**Turned off again, only root can sign in.** Everyone else is refused at once, those signed in too, and their agents and tokens go on working. The accounts are the add-on's by then, and the server makes nobody a second one. They are kept, and once it is on everyone can sign in again. To have an older release sign people in, [put the accounts back](#going-back-to-an-older-release) first.

### License key

Any valid AgentRQ Pro license key runs it, whichever add-ons the key names, on a server under a licensed edition (`polyform-noncommercial` or `commercial`). It uses the server's own key, or else one set for Teams, Projects or Webhooks, so a server licensed for any of them needs no new key. The key must name the server's host, and be current or no more than 7 days past its end; the log warns through those days.

**Turned on without such a key, the add-on does not run, and only root can sign in.** Everyone else is kept out, those already signed in too, until the server restarts with a valid key. Their accounts and sessions are kept. The server's log and the admin config page say why.

#### My license ended

For 7 days everything goes on, and the log warns at every start. After that, only root can sign in from the next start on. Everyone's account and data are kept. Renew the key and restart, and everyone is back.

To go on without a license, turning the add-on off is not enough: this release then signs in only root. Go back to a release built on agentrq v0.30.0 or earlier, which signs people in with the Auth block's providers. Stop every instance, and:

1. Start once with `AGENTRQ_AUTHN_RESTORE_ACCOUNTS=true`. This [puts the accounts back](#going-back-to-an-older-release) and ends. It needs no license key.
2. Start that release without that variable and with the add-on off: `AGENTRQ_AUTHN_ENABLED` unset, and **Enabled** off in the Sign-in block.

The server's log and the admin config page name these steps too.

The root access token always signs in to the web app while the add-on is off or not licensed. While it runs, only if **Root login enabled** is on in the Auth block, which is off by default. The admin pages, at `/admin/login`, take the token either way.

While the add-on runs, the login page shows the button of every provider set up, whether **Root login enabled** is on or off.

## Where the accounts are

The first start with the add-on on moves every account from the server's `users` table to the add-on's own, `addon_authn_users`, and then drops `users`. There is nothing to run by hand.

- **Everyone keeps their account**, under the same id, with their workspaces, sessions, agents and tokens. Deleted accounts move too. Root's is part of the server and is not in the table.
- **It is all or nothing.** Every column of every row is compared before `users` is dropped. On any difference, or when the server is stopped half way, nothing has changed, and the start ends with the reason in the log.
- **It is quick.** With 100,000 accounts the move took under a second, on SQLite and on Postgres. That first start usually takes seconds, longer on a slow server. Nobody can sign in during the move.
- **Only a [license key](#license-key) that is valid that day moves them**, not one in the 7 days after its end. The add-on then does not run, only root can sign in, and the log and the admin config page say why. Renew the key and restart. Until then the release you ran before, with the add-on off, still signs everyone in, as nothing has moved.

### Before the upgrade

1. **Stop every instance**, of the older release or of this one with the add-on off. One left running answers with errors after the move, so don't restart them one at a time.
2. **Back up the database**: a copy of its files for SQLite, once the server is stopped, or `pg_dump` for Postgres.
3. If anything of your own reads the `users` table, change it to read `addon_authn_users`. A view, trigger, foreign key, row policy or publication of yours on `users` stops the move, and the log names it: remove it, and make it again on `addon_authn_users` after the move. On SQLite that is any trigger with the word `users` in it. Indexes and checks you added to `users`, and grants you gave your own database users on it, go with it without a word: make them again too.
4. Start the new release with the add-on on. Several instances may start at once: one moves the accounts and the others wait. On Postgres, a session that has the `users` table open, such as a dump still running, stops the start after a minute, and the log says how to find it.

**Where a failed start brings the older release back by itself**, as on [AWS](../deploy/aws/README.md#updating), don't turn the add-on on in the same deploy as a new release. Otherwise the older release could start [without its accounts](#an-older-release-ran-after-the-move). Turn it on while you run a release from v0.5.0 to v0.6.1, and only then go on to one built on agentrq v0.31.0 or later: there, only root can sign in while the add-on is off.

The log then says `moved the accounts to addon_authn_users`, with how many.

### Going back to an older release

An older release looks for the accounts in `users`. **Started without this step, it finds none and gives people new, empty accounts.** So first run the *new* release once with `AGENTRQ_AUTHN_RESTORE_ACCOUNTS=true` and its usual settings. It puts every account back in `users`, those made since the move too, removes its own table and ends without serving. It needs no license key.

1. Stop every instance.
2. Back up the database.
3. Put the accounts back, once, whatever the number of instances:

   With Docker, with the options your server runs with, but `--rm` in place of `--restart`:

   ```sh
   docker run --rm --env-file .env -e AGENTRQ_AUTHN_RESTORE_ACCOUNTS=true \
     -v ./_storage:/_storage agentrq/agentrq-pro:<the new version>
   ```

   The image with the proxy in it needs `--entrypoint /agentrq` too: see [Going back](../docs/SIGN-IN-UPGRADE.md#going-back) in the upgrade guide, for one host and for AWS.

   Without Docker:

   ```sh
   AGENTRQ_AUTHN_RESTORE_ACCOUNTS=true ./agentrq-server
   ```

   The log says `put the accounts back in the users table`, with how many, and the command's exit status is 0. On any other status nothing has changed, and the log says why.
4. Start the older release, without that variable.
5. On an older release, **root signs in again, and connects its agents and MCP clients again**: their sessions and tokens from before the upgrade name an id that root no longer has there. Everyone else's go on working.

When you upgrade again, the accounts move again. People's organizations are kept meanwhile.

### An older release ran after the move

If an older release was started without that step, it made a new `users` table. If nobody but root signed in there, the next start of the new release drops it, with a warning in the log. If anyone did, **the new release does not start with the add-on on**, as the same person may now have two accounts, and it changes nothing until you decide. With the add-on off it does start, and signs in only root.

1. Stop every instance, and back up the database.
2. See who signed in to the older release since, and whether they had an account before (`had_one` is then its id):

   ```sql
   SELECT u.id, u.email, u.created_at, a.id AS had_one
   FROM users u LEFT JOIN addon_authn_users a ON a.email = u.email
   WHERE u.email <> 'root@agentrq.local';
   ```

3. Run this. People who are new keep the account they made. People who had one get that one back, and it is the only one they can sign in to. The older release's table is kept under another name:

   ```sql
   BEGIN;
   INSERT INTO addon_authn_users (id, created_at, updated_at, email, name, picture, deleted_at, cleared_at)
   SELECT id, created_at, updated_at, email, name, picture, deleted_at, cleared_at
   FROM users u
   WHERE u.email <> 'root@agentrq.local'
     AND NOT EXISTS (SELECT 1 FROM addon_authn_users a WHERE a.id = u.id OR a.email = u.email);
   DROP INDEX idx_users_email;
   DROP INDEX idx_users_deleted_at;
   ALTER TABLE users RENAME TO users_of_older_release;
   COMMIT;
   ```

4. Start the new release.

What somebody did in a second account stays in the database, under that account's id, which `users_of_older_release` has. Nobody can sign in to it.

## Settings

| Setting | Env var | |
|---|---|---|
| `enabled` | `AGENTRQ_AUTHN_ENABLED` | Off by default. Read at every start. |
| `google.clientId`, `google.clientSecret` | `AGENTRQ_AUTHN_OAUTH2_CLI_GOOGLE_CLIENT_ID`, `AGENTRQ_AUTHN_OAUTH2_CLI_GOOGLE_CLIENT_SECRET` | Read at the first start. With no client id there is no Google button. |
| `github.clientId`, `github.clientSecret` | `AGENTRQ_AUTHN_OAUTH2_CLI_GITHUB_CLIENT_ID`, `AGENTRQ_AUTHN_OAUTH2_CLI_GITHUB_CLIENT_SECRET` | Read at the first start. With no client id there is no GitHub button. |
| `oauth2Providers` | none | Any other providers, each with a button. |
| `invitePeople` | none | Off by default. On, the admins of an organization can invite others to it. |

Each entry of `oauth2Providers` has:

- `id`: 1-32 lowercase letters, digits or `-`. It is part of the callback URL, so don't change it once registered.
- `name` and `iconUrl`: what its button shows. The icon is optional.
- `clientId` and `clientSecret`: the app you registered at the provider.
- `authUrl`, `tokenUrl` and `userInfoUrl`: `https` addresses (`http` only for localhost). An `https` one of the last two must not redirect to an `http` one.
- `scopes`: usually `openid`, `email` and `profile`.

Register these callback URLs at the provider, on the address people open the server at:

| Provider | Callback URL |
|---|---|
| Google | `https://<server>/api/v1/auth/google/callback` |
| GitHub | `https://<server>/api/v1/auth/github/callback` |
| Any other | `https://<server>/api/v1/auth/oauth2/<id>/callback` |

With [regions](https://github.com/agentrq/agentrq/blob/main/docs/SETUP_PRODUCTION.md), a sign-in finishes at the address it started at, so every provider needs a callback URL at each region's host, and the home region's a second one at the app's own, such as `https://us.app.example.com/...`, `https://app.example.com/...` and `https://eu.app.example.com/...`. One Google client holds them all; a GitHub OAuth app takes up to ten, or make one per region. Each region stores its own settings, so add the provider on each region's `/admin/config`: the **Sign-in** block there shows that region's callback URLs.

## Organizations

Everyone has an organization of their own, named **Personal**, and is its admin. Where people can be invited, [they can make more](#more-than-one-organization). The **Organization** tab of a person's Settings page shows its name, its plan and its people with their role. While nobody can be invited and nobody else is in, it is to read only, but for [deleting it](#deleting-an-organization). The plan is **Licensed (Commercial)** or **Licensed (Noncommercial)**: everybody works on the license the add-on runs on, and the word is the type of its key, not the edition chosen on the License tab. A new key is told from the next start on, as the add-on runs on the one it started with. While the [Stripe add-on](../stripe/README.md) runs, the tab names no plan, and the **Billing** page does.

- **People who have an account already** get theirs at the first start with the add-on on, root too. So does anyone whose account an older release made since. The server's log says how many there are and how many it made. If any account would be left without one, the server does not start, and the log says why.
- **New people** get theirs at their first sign-in.
- **Deleting an account** deletes the organizations the person founded, with the add-on on or off. While others are in one of them, that is refused: remove them first. With the add-on off, what their accounts in their other organizations hold is deleted once it is on again. What the person has in other people's organizations is closed, as when they are removed.

**Each person in an organization has an account there of their own.** Joining makes it, empty: what is in it is that person's, and nobody else sees or uses it, an admin neither. To share work, use [teams](../teams/README.md). The profile menu switches between a person's accounts.

**Who is removed or leaves finds it closed.** Their next request is refused, what they have open closes within a minute, and nothing runs in it. Nothing in it is deleted: invited again and joined, they have it all back. Public links they created keep working. A person's own account is never closed by this. With [Teams](../teams/README.md), the closed account leaves every team that others are in and its open invitations are withdrawn, so nobody reads anything of it there; joining again does not put it back in those teams.

- `GET /api/v1/organization` answers the organization of the account the person works on, their own unless they switched. It says whether people can be invited (`invitePeople`), how many are joined or invited (`people`) and how many of them are invited (`invited`), how many seats there are (`seats`, 0 for no limit), for how many an order is open that is not paid yet (`ordered`), with the page that has more (`plansUrl`), since when each member is in (`joinedAt`), and whether it still has no name of its own (`unnamed`).
- `GET /api/v1/organizations` lists their accounts, as `{accounts: [{accountId, name, role, founder}], canCreate, unsubscribed}`, their Personal one first. `founder` is there, and true, where the organization is their own. `unsubscribed` is `{accountId, name, url}` of an organization of theirs without a subscription when that is why they cannot make one, and absent otherwise. Another person's organization goes by that person's name while it is still called Personal.
- `POST /api/v1/organization` with `{name}` makes an organization, and answers it with the person's `accountId` in it. With no name it makes their own where they have none, and answers that.

### More than one organization

With `authn.invitePeople` on, the profile menu has **Create organization** below the user's organizations, for whoever may make one. It asks for a name, by the rules for a name below, and the user is the new one's admin and moves to it.

- **It starts empty**, with an account of its own for the founder, as every member has: nothing of one organization is seen from another. Inviting, roles, seats, limits, the plan and the bill are its own. The free trial stays once for each user.
- **The Personal one stays what it is.** Only its account holds what the person made before.
- **A user has at most 10** of their own, the Personal one among them. Deleted ones do not count.
- **While plans are on sale, at most one of their own is without a subscription.** A subscription that runs, a trial, a payment that is late but still tried, and a plan an admin of the server gave count as one; never subscribed, unpaid and ended do not. One that Billing sells nothing to is left out: no admin of the server has decided on it, it is paid at a price unknown here, or it is unpaid in another account of Stripe's. Until it has one or is deleted, **Create organization** is not in the menu, and the page at its address names that organization and leads to its Billing. Those there are stay. Organizations they were invited to are not theirs. With no plans on sale nothing changes.
- **Somebody with none**, having deleted theirs or only ever joined others', makes theirs the same way, whether people can be invited or not.
- **Root has one**, as root works on its own account alone.
- **The export** on the Profile tab is of the organization the person is working on.

### Several people in one organization

With `authn.invitePeople` on, an organization's admins invite others by email, as an admin or a member:

- **It needs a name of its own first.** Every organization begins as Personal, and nobody is invited to one still called that: whoever invites the first person is asked for a name where they invite. Admins change it in the settings. A name is 1 to 60 characters, without a web address or characters that hide or turn text, and not one that reads as Personal or has AgentRQ in it, as it goes into emails.
- **Nobody is in before they said yes.** The invitation's email has a link to a page that says who invites them, to what, as what and until when. A sign-in started there is the yes. Somebody who is signed in answers with a button. Only the invited address counts: the link alone lets nobody in.
- **Somebody who signs in without the link** is asked once whether they join. If they answer later, the invitation stays open until it ends.
- **A server that sends no email** gives the admin the link, to pass on. So does one that has emailed an address three times within a day, from any organization.
- **Somebody new who is invited** has no organization of their own. They get one when they answer no or later, go on without the invitation, or once it is gone. Somebody in no organization at all can make their own, and none is made by itself.
- **Somebody in no organization** reaches only their invitations and making their own, beside what the server itself leaves them: exporting their data, deleting the account and signing out. Every other request is refused with `no_account`.
- **A sign-in** starts in the only organization somebody has. With several, in their own if its plan lets it work, else in the first they joined that can. A browser keeps the one it was on last.
- **Sending again** makes a new link, and the one before is of no use. An organization sends at most 50 invitations a day, and the same one again after a minute.
- **An invitation** ends after 7 days. Until then it takes one of the seats of the organization's plan, and one of the server's license while the address has no account.
- **Joining needs a free seat** where the plan counts them. The seats can be fewer than people and invitations, as after they were lowered in Stripe. Then the first to say yes get in. Nobody joins an organization without a running plan either, nor while nobody can say how many seats there are, as during a change of them. While an order is not paid yet, its seats count. The others read one sentence whatever the reason is: that they can’t join right now, and whom to ask. Their invitation stays open and works later. Nobody who is in is removed. The admins see how many can join now, and how many seats there are too few.
- **When the license has no room**, people can still be invited. Somebody new is told at the sign-in that there is none, and can sign in once there is. The admin is not told, as the answer would tell which addresses have an account.
- **With sign-ups closed** (`account.signUpsOff`), an invitation from before still lets its address sign up until it ends. One made since does not: it is for people who have an account, and the form says so above the address, whatever is typed.
- **Where no plan limits the people**, an organization has at most 20 open invitations.
- **Admins** invite, change roles, take invitations back and remove people. A member reads the list and can leave. Whoever founded the organization always stays an admin, and cannot leave or be removed. The open invitations of an admin who goes, or is made a member, go too.
- **Turned off again**, nobody is invited and nobody joins. Who is in stays, and can be removed.

The **Organization** tab is where all this is done. It says how many seats are taken where the plan counts them, an open invitation among them, and why nobody more can be invited when none is free or there is no plan. The profile menu lists a person’s accounts, and the invitations they have not answered. The invitation's page is at `/organization-invitation`, and opens signed out.

Somebody who is in no organization gets the page at `/no-organization` instead of the app: their open invitations, making an organization of their own, exporting their data, deleting their account and signing out. Nothing is made until they ask.

| Route, under `/api/v1/organization` | |
|---|---|
| `PUT /` | `{name}` renames it, for its admins |
| `GET /invitations` | `{invitePeople, people, seats, invitations: [{id, email, role, invitedBy, createdAt, expiresAt}]}`: `people` are joined and invited, `seats` is 0 for no limit |
| `POST /invitations` | `{email, role}`, the role `admin` or `member`. Answers `{invitation, link}`, the link only when no email was sent |
| `POST /invitations/:id/send` | Sends it again, and answers the same |
| `DELETE /invitations/:id` | Takes an invitation back |
| `PUT /members/:userId` | `{role}` |
| `DELETE /members/:userId` | Removes a member |
| `DELETE /membership` | Leaves the organization |
| `POST /workspaces/:id/move` | `{accountId}`: moves a workspace to another account of the person's. Needs an `X-Requested-With` header |
| `GET /move/:accountId` | `{name, refusals, staying: [{title, names}], merges: [{workspaceId, otherId, name, forkOfId, allowsAll, says}], apart: [{name, why, otherName}]}`: what moving everything to that account of the person's would leave behind, why it cannot be, and which workspaces it merges or keeps as two |
| `POST /move` | `{accountId, name, merges}`: begins to move everything there, `name` being that organization's name and `merges` the list the person was shown. If others would be merged by now, nothing moves. Needs an `X-Requested-With` header |
| `GET /move` | `{state, accountId, why}`: how far the latest move is, `stopping`, `moved`, `failed` or empty |

They work on the account the person is on. A refusal has a `reason`, such as `notAdmin` or `noSeat`, and with `noSeat` the `url` of the page with the plans. A yes that lets nobody in now is refused with `notNow`, and a change while others hold the organization with `busy`: both can be tried again.

| Route, under `/api/v1/organization-invitations` | The signed-in person's side, whichever account they work on |
|---|---|
| `GET /` | `{invitations: [{id, organizationName, invitedByName, role, email, expiresAt}]}`, the open ones to their address, which is masked |
| `POST /open` | `{token}`, the part of the link after `#`. Answers `{invitation, emailMatches}` |
| `POST /:id/accept` | Joins, and answers the `accountId` to work on |
| `POST /:id/decline` | Ends the invitation |
| `POST /later` | Signing in does not ask about the open ones again |

Before a sign-in, `POST /api/v1/auth/invitation` with `{token}` answers the invitation of a link, and `POST /api/v1/auth/invitation/yes` keeps the yes for the sign-in that is started next with `invitation=yes`. A link that is of no use, for whatever reason, is answered with 410 and `invitationGone`.

While the database cannot be read, requests are refused with a 503 and nobody is signed out.

### Moving a workspace to another organization

Somebody in two or more organizations has an **Organization** tab in the settings of each of their workspaces. It moves the workspace, with its forks, to another of their organizations: it is then no longer in the one it was in. Everybody in an organization has workspaces of their own, so each person moves theirs, and it needs no admin.

- **What goes along** is its tasks with their messages and files, its memory, presets, settings, webhooks and statistics. Its address stays.
- **What stays behind** belongs to the organization: machines, skills, Pano docs, event triggers, workflow steps, the Slack channel, Git Sync, shared websites, teams and projects. Moving it back does not bring these back.
- **Afterwards** its agent is connected again, and each person turns its browser notifications on again. Tasks an agent was working on start over, and its open questions are closed.
- **It is refused** while an agent runs in the workspace or a fork, while an open task of it waits on one in another workspace or holds one back, and to an organization without a running plan. The supervisor workspace cannot be moved, and a fork moves with the workspace it was made from.

### Moving everything to another organization

Somebody in two or more organizations can also take all they have in one of them to another, on the **Organization** tab of their settings. They choose where to, read what will happen and what stays, and type the organization's name. Each person moves their own account, and nobody another's.

- **Their agents stop first**, on all their machines, and none starts there until the move is over. A machine that is off does not hold it up. They start the agents again themselves afterwards.
- **Everything goes along**: every workspace, archived ones and forks too, the supervisor, machines, skills, Pano docs, events with their triggers, workflows, presets, Git Sync, Slack channels, shared websites and webhooks. Ids and addresses stay. Of two things with the same name both are kept, except workspaces.
- **Two workspaces of the same name become one**, and so do their forks of the same name. It holds the tasks, memories, skills and webhooks of both, with the settings of the one that moves. Each is listed before they confirm, with a word on those whose agent runs commands without asking that the other asks for, and on those whose webhooks then send the events of both. A webhook of the one that was there is turned off if the other sends the same events to the same address. If both have a Slack channel or Git Sync, those of the one that moves stay. An old address of the one that was there leads to the one that is left. It can't be undone. If the list changes before all has moved, nothing moves and they are asked again with the new one.
- **Not merged** is one whose namesake there is shared with a team, as the team would see the moved tasks. Both stay, and the page says why. A supervisor there that is shared becomes an ordinary workspace named after the organization.
- **The supervisor** becomes the one of the organization it comes to, and takes in the one they had there, unless that is shared with a team.
- **What is other people's too stays**, and is listed before they confirm: teams, projects, and what they shared with them. They are still in those teams, and a member of the organization, with an empty account. No subscription changes.
- **All of it moves or nothing does**, also when the server restarts meanwhile. The page can be closed. Older messages and statistics may take a few minutes more to follow.
- **It is refused** to an organization without a running plan, or whose [limits](../limits/README.md) leave no place for their machines or would delete finished tasks of theirs that are kept now, with how many. An import, an export or a deletion that is running has to end first. Root's account cannot be moved.
- **Without a plan it can still be left.** Somebody whose organization has none takes everything to one that has a plan, as they can export their data.
- **A GitLab connection** is one per account. If they have one in both organizations, the one they had here is removed, and Git Sync uses the other from then on. The dialog says so.
- **What was connected by hand** with the token of a workspace or of the supervisor needs a new one afterwards. A machine keeps its own.

### Deleting an organization

Whoever founded an organization can delete it, on the **Organization** tab while working on it, once they belong to another one and nobody else is in it. Open invitations are taken back. They type its name to confirm.

- **Nobody works in it from that moment**, and its agents stop. The server then deletes everything their account holds, for good, as an account's deletion does, and goes on with it after a restart. It goes over the account again for ten minutes, for what was being written as it closed.
- **The person stays**, with their sign-in, their settings and their other organizations. Their next sign-in takes them to one of those.
- **A subscription** of it ends at once, where the [Stripe add-on](../stripe/README.md) sells them, and unused days are not refunded, except where the law gives that right. The dialog offers to cancel it for the end of the paid time instead.
- **The export** on the Profile tab holds the account's data. Take it first.

It is `DELETE /api/v1/organization` with `{name}`. Somebody who has only this one organization deletes their account instead. Root's organization cannot be deleted.

Somebody who deleted their organization and later leaves their last other one, or is removed from it, is in none: they can create a new organization, which starts empty, export their data, delete their account, or be invited again. A new one can be made from a minute after the deletion. While they are still in another organization, **Create organization** in the profile menu makes it.

## What a sign-in needs

- **An email address the provider has verified.** Another provider's userinfo answer must hold `email` and `email_verified: true`. Without them the sign-in is refused. Microsoft Entra ID does not send `email_verified`, so it can't be used here directly.
- **The browser it started in**, within a few minutes, and once.
- **An account, or room for one.** A new person's account is made by the server's own rules: its license's seats, and the region they chose to sign up in.

When a sign-in fails, the login page says so where the person can act on it, and the server's log has the reason. Neither ever holds a client secret, a code or a token.
