# Sign-in

People sign in with Google, GitHub, or any OAuth2 or OpenID Connect provider, such as Okta, Keycloak or GitLab. This add-on takes over those buttons from AgentRQ's own sign-in. Accounts, sessions and the root access token stay AgentRQ's.

Everyone also gets an [organization](#organizations) of their own.

Sign-in is an AgentRQ add-on, under the [PolyForm Noncommercial License 1.0.0](../LICENSE.md): free for noncommercial use. For a commercial license, email hi@agentrq.com with the subject "Commercial License for Sign-in Add-on".

## Turning it on

Turn on **Enabled** in the **Authn** block of the admin config page and restart the server, or set `AGENTRQ_AUTHN_ENABLED=true` and restart. The variable turns the add-on on at every start, even over a block saved as off. To turn the add-on off on the admin page, unset the variable first.

It starts with the providers the server has:

- **Set by an admin or by env vars**, they are taken over from the server's **Auth** block. Nothing is entered again.
- **At the provider, nothing changes.** The callback URLs are the ones registered there now.
- **People keep their accounts and sessions.** An account is found by its email address, whichever provider names it.

**Check one thing before you upgrade: a provider that redirects from `https` to plain `http` stops signing people in.** A redirect of its `tokenUrl` or `userInfoUrl` to an `http` address, other than localhost, is no longer followed, because it would send the access token, or the code and the client secret, over the network unencrypted. AgentRQ's own sign-in follows it. Every sign-in with that provider then ends at the login page, and the server's log says "the provider redirects to plain http and must be set to its https address", with the address you set and the server it redirects to. Set `tokenUrl` or `userInfoUrl` to the `https` address the provider answers at itself; often only a `/` at its end is missing. To check before the upgrade, run `curl -sI <address>` for each of the two and look for a `Location:` that starts with `http://`. Google and GitHub are not affected.

Until a server has run with the add-on on, its providers follow the Auth block. After that they are its own: change them in the Authn block.

**When an admin turns the add-on off, the server signs people in with the Auth block's providers again**, where its version still has them. A change made in the Authn block never reaches the Auth block, so when you remove a provider or replace a secret, do it in both.

### License key

Any valid AgentRQ Pro license key runs it, whichever add-ons the key names, on a server under a licensed edition (`polyform-noncommercial` or `commercial`). It uses the server's own key, or else one set for Teams, Projects or Webhooks, so a server licensed for any of them needs no new key. The key must name the server's host, and be current or no more than 7 days past its end; the log warns through those days.

**Turned on without such a key, the add-on does not run, and only root can sign in.** Everyone else is kept out, those already signed in too, until the server restarts with a valid key or with the add-on turned off. Their accounts and sessions are kept. The server's log and the admin config page say why.

The root access token signs in to the web app with the add-on on, off or not licensed, while **Root login enabled** is on in the Auth block. It is off by default. The admin pages, at `/admin/login`, take the token either way.

While the add-on runs, the login page shows the button of every provider set up, whether **Root login enabled** is on or off. AgentRQ's own sign-in, with the add-on off, hides the Google button while it is on.

## Settings

| Setting | Env var | |
|---|---|---|
| `enabled` | `AGENTRQ_AUTHN_ENABLED` | Off by default. Read at every start. |
| `google.clientId`, `google.clientSecret` | `AGENTRQ_ACCOUNTS_OAUTH2_CLI_GOOGLE_CLIENT_ID`, `AGENTRQ_ACCOUNTS_OAUTH2_CLI_GOOGLE_CLIENT_SECRET` | Read at the first start. With no client id there is no Google button. |
| `github.clientId`, `github.clientSecret` | `AGENTRQ_ACCOUNTS_OAUTH2_CLI_GITHUB_CLIENT_ID`, `AGENTRQ_ACCOUNTS_OAUTH2_CLI_GITHUB_CLIENT_SECRET` | Read at the first start. With no client id there is no GitHub button. |
| `oauth2Providers` | none | Any other providers, each with a button. |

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

## Organizations

Everyone has one organization, named **Personal**, on the **Free** plan, and is its admin. The **Organization** tab of a person's Settings page shows its name, its plan and its people with their role. It is to read only.

- **People who have an account already** get theirs at the first start with the add-on on, root too. So does anyone whose account was made while it was off. The server's log says how many there are and how many it made. If any account would be left without one, the server does not start, and the log says why.
- **New people** get theirs at their first sign-in.
- **Deleting an account** deletes its Personal organization, with the add-on on or off.

`GET /api/v1/organization` answers the signed-in person's own organization, and no one else's. While the database cannot be read, requests are refused with a 503 and nobody is signed out.

## What a sign-in needs

- **An email address the provider has verified.** Another provider's userinfo answer must hold `email` and `email_verified: true`. Without them the sign-in is refused. Microsoft Entra ID does not send `email_verified`, so it can't be used here directly.
- **The browser it started in**, within a few minutes, and once.
- **An account, or room for one.** A new person's account is made by the server's own rules: its license's seats, and the region they chose to sign up in.

When a sign-in fails, the login page says so where the person can act on it, and the server's log has the reason. Neither ever holds a client secret, a code or a token.
