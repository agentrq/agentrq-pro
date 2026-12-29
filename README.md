# AgentRQ Pro

[AgentRQ](https://github.com/agentrq/agentrq) with its paid add-ons built in:
one server, and the `agentrq-pro` image. Each add-on is a feature an admin
turns on from the admin config page.

| Add-on | What it does |
|---|---|
| [Webhooks](webhook/README.md) | Sends a workspace's events to endpoints it registers, signed as Standard Webhooks signs them. |
| [Teams](teams/README.md) | Accounts that share their work: workspaces, tasks, memory, skills and Pano docs. |
| [Projects](projects/README.md) | A team's projects and issues: milestones, links, sub-issues and blockers, worked on by its agents' tasks. |
| [Sign-in](authn/README.md) | Signs people in with Google, GitHub and any OAuth2 or OpenID Connect provider. |
| [Authorization](authz/README.md) | Checks each request for a workspace, a machine, a document and the like against the organization it belongs to. Needs Sign-in. |
| [Limits](limits/README.md) | Lets an admin set how many active agent connections, machines and other things an organization may have. Needs Sign-in. |
| [Stripe](stripe/README.md) | Keeps what an organization bought through Stripe. Needs Sign-in. Not finished yet. |

## Running it

The `agentrq-pro` image runs as AgentRQ's own does, with the same settings
(AgentRQ's [DOCKER.md](https://github.com/agentrq/agentrq/blob/main/DOCKER.md)):

```sh
mkdir -p _storage && chmod 0777 _storage
docker run -d --name agentrq --restart unless-stopped \
  -p 2026:2026 --env-file .env -v ./_storage:/_storage \
  agentrq/agentrq-pro:latest
```

A new server opens the admin pages on a setup step, where the admin chooses the
server's license. The add-ons run only under a licensed edition,
`polyform-noncommercial` or `commercial`, with a license key that names them
(see [License keys](#license-keys)); Sign-in, Authorization and Limits run with
any valid key, whichever add-ons it names. The key is the server's own, on the
admin's License tab or in `AGENTRQ_LICENSE_EDITION` and `AGENTRQ_LICENSE_KEY`
before the first start, or an add-on's own key in its block. Each add-on is off
until an admin turns it on, in its block on the admin config page, and takes
effect at the next start. One the license does not cover stays off, the server
starts without it, and its log says why.

To run several instances as one server, behind the cluster proxy, see
[Cluster mode](docs/CLUSTER-MODE.md).

To run it behind the agentrq-rp proxy, in the one `agentrq-rp-pro` image, on
a server that one script sets up (TLS from Let's Encrypt, an encrypted
volume, and an optional hot standby or an external database), see
[deploy/README.md](deploy/README.md).

## Upgrading

Back up the database first.

**To the release that brings Sign-in, from an older one:** stop every instance
before you start the new version, and don't restart them one at a time. Whether
Sign-in is on or off, that first start gives root's account the id 1, and what
an older instance still writes for root is lost. On an older version after that,
root signs out and in again before doing anything else, as an open browser shows
an empty account, and connects its agents and MCP clients again.

**The first start with Sign-in on** moves the accounts into the add-on, and an
older release can't read them there. Read [the upgrade
guide](docs/SIGN-IN-UPGRADE.md) before that start: what to stop, what to
check, and how to go back.

**From the release built on agentrq v0.31.0, only root can sign in while
Sign-in is off.** If people sign in to your server with Google, GitHub or
another provider, turn Sign-in on, with a license key, before you update to it
or with that update ([on AWS, only before it](docs/SIGN-IN-UPGRADE.md#turn-it-on)).

## AgentRQ

`agentrq/` is [agentrq/agentrq](https://github.com/agentrq/agentrq) as a
pinned git submodule: the add-ons build against that agentrq release.

```sh
git submodule update --init
```

## Building

Each add-on registers itself with AgentRQ's public `backend/addon` package,
as AgentRQ's [docs/ADDONS.md](https://github.com/agentrq/agentrq/blob/main/docs/ADDONS.md)
describes. `scripts/link.sh` builds every add-on here into the submodule:

```sh
(cd agentrq/frontend && npm ci)
sh scripts/link.sh
(cd agentrq/frontend && npm run build)
go build -o agentrq-server github.com/agentrq/agentrq/backend/cmd/server
```

The server is built from this module, so the add-ons resolve here. The
`Dockerfile` does the same and makes the `agentrq-pro` image, which each
release publishes (see [Releases](#releases)). `go.mod` names the server as a
`tool`, so `go.sum` keeps every module it needs.

How the code is laid out, the lint and the tests are in [AGENTS.md](AGENTS.md).

### Developing

`make dev` builds the add-ons in (`scripts/link.sh`, installing the submodule
and its frontend dependencies if missing), then runs the server on :3000 and
the frontend dev server on :5173, as `make dev` in AgentRQ does. `make stop`
stops them.

### A new route

Every route needs a case in `internal/peopleproof/routes_test.go`, or "Test and
build" fails on the pull request that adds it. The case says whom the route is
about: the account worked on (`ids("workspace task")`, `with(…)` for ids named
in the body, `list` for one that names nothing), the signed-in person (`own`),
the operator (`operator`) or nobody (`nobody`); `.not(why)` is one a member is
refused. Something served beside the REST router gets its case in
`outside_test.go`. The check alone:

```sh
sh scripts/link.sh
go test -tags agentrq_qa -count=1 -run 'TestEveryRouteHasACase|TestEveryRegistration|TestEveryNamedTest|TestEveryActionOfTheAgentDoor' ./internal/peopleproof
```

### License keys

A commercial license is a key: a JWT signed with the add-ons' Ed25519
private key, which Contextual, Inc. holds, and which each add-on's own
checker verifies against the public key it embeds. It names the server's
host and the add-ons it covers. The private key file never goes in this
repository. To issue one:

```sh
go run ./scripts/sign-license -key agentrq-pro-license.key \
  -server agentrq.example.com -addons webhook,teams,projects -max-users 25 \
  -days 365 -subject "Acme"
```

`-server` is the host the customer's server runs on, `-addons` the add-ons
bought, `-days 0` a key that never expires. `-max-users` is required: how many
people the server may have, or `unlimited` for no limit. It prints the key, and
on stderr what the key allows: people, agents, add-ons and end. Read that before
handing the key out. A key that names `projects` covers Teams too, which
Projects need.

The same key licenses AgentRQ itself, as the server's license key
(`AGENTRQ_LICENSE_KEY`, or the admin's License tab), and an add-on with no
key of its own uses that one; one with a key of its own
(`AGENTRQ_ADDONS_WEBHOOKS_LICENSE_KEY`, `AGENTRQ_ADDONS_TEAMS_LICENSE_KEY`,
`AGENTRQ_ADDONS_PROJECTS_LICENSE_KEY`, or its block on the admin config page)
uses that. The config page does not show the add-on's own key while the
server's covers it. Teams, with neither, use the key set for Projects. `-type`
is the server's edition, `commercial` or `polyform-noncommercial`;
`-max-users` limits the server's accounts, and `-max-running-agents-per-user`
the agents one account runs at once (0, or left out, is no limit). Keys issued
without a number of people keep working, with no limit.

At each start an add-on checks the server's edition, and the key: genuine,
covering the add-on and naming the server's host, and current or no more than 7 days
past its end, as AgentRQ allows its own key before it locks. The add-on's own
key comes first and the server's second. The server's key is always of the
server's edition, since AgentRQ refuses any other. An add-on's own key may
differ: a commercial one covers either edition, a noncommercial one only a
noncommercial server. Sign-in has no key of its own: it runs with the server's,
or with one set for another add-on. A key for the server alone names no add-on,
and runs Sign-in only:

```sh
go run ./scripts/sign-license -key agentrq-pro-license.key \
  -server agentrq.example.com -type commercial -max-users 25 \
  -max-running-agents-per-user 4 -days 365 -subject "Acme"
```

### End-to-end checks

They run on AgentRQ's own Playwright rig (`agentrq/qa`), with the add-ons they
walk turned on (`qa/playwright.config.js`), against the server built as above
but with `-tags agentrq_qa`. That build verifies license keys with a QA key
instead of the real one, and the checks sign their server's key with its
private half, published as `qa/license-qa.key`. Never ship a build with the
tag.

```sh
go build -tags agentrq_qa -o agentrq-server github.com/agentrq/agentrq/backend/cmd/server
(cd agentrq/qa && npm ci && npx playwright install chromium)
agentrq/qa/node_modules/.bin/playwright test -c qa/playwright.config.js
```

## Releases

Every change merged to `main` that changes the image is released as
`agentrq-pro` (`release.yml`); docs, CI, tests and `deploy/` are not. Pro has
a version of its own: each release bumps its patch, or the part a merged pull
request's `minor` or `major` label names, from v0.1.0. The image is tagged
`v<version>-<agentrq commit>`, the short sha of the agentrq release the
submodule pins (`agentrq-pro:v0.1.0-0302e84` is Pro v0.1.0 on agentrq
v0.24.0), and `latest` moves to it. The release's notes and the image's
labels name the agentrq version too. The server's log lines carry all three
in one `service.version`: this version when the server starts under a
licensed edition, agentrq's, and the agentrq commit, as
`v0.1.0-0.24.0-0302e84`.

- **A release says whether a server may take it by itself.** Its notes carry
  `Deploy: by hand` when a pull request in it is labelled `deploy:by-hand` (it
  needs a stop first, or a step by hand), and `Deploy: rolling` when none is
  and the release pull request (the one into `main`) is labelled
  `deploy:rolling`: its commits were checked to run beside the release before
  it. On any other pull request `deploy:rolling` counts for nothing.
  `scripts/release-mark.sh` writes the line.
- **The `automerge` label merges a pull request once CI is green**
  (`automerge.yml`), squashed, and deletes its branch. Only mustafaturan can
  arm it; a label anybody else adds, or a push by anybody else, takes it off.
  It merges with `AGENTRQ_PRO_BOT_TOKEN`, so the merge is released as any is.
- **agentrq's releases are followed** (`follow-agentrq.yml`): once agentrq
  publishes one, a pull request moves the pin to it and is merged when its
  checks pass, which releases the next patch. When a check fails it stays
  open, and nothing ships on that release until the add-ons are fixed on its
  branch. A daily run catches a release it missed.
- **`agentrq-rp-pro` ships with every release**: the image with the
  agentrq-rp proxy in front, which runs agentrq-pro on loopback and is the
  only way in. After the `agentrq-pro` image is out, the release job adds
  the latest agentrq-rp release's binary to it, from that release's
  published image and by the recipe it carries, and pushes
  `agentrq-rp-pro:<version>-rp<agentrq-rp version>`, `:<version>` (both
  without the v) and `latest`. Nothing of agentrq-rp is built or kept here;
  how to run it is agentrq-rp's README ("One image with agentrq-pro"). A
  failure there leaves the release as it is.
- **The desktop app builds the add-ons' screens in**, from the release on
  the agentrq version it pairs with: each release tells agentrq-desktop it is
  out, and its Follow agentrq workflow pairs with it.
- It needs the `AGENTRQ_PRO_BOT_TOKEN` secret, here, in agentrq and in
  agentrq-desktop: a fine-grained token with contents and pull requests write
  on this repository and agentrq-desktop. A pull request the workflow's own
  token opens runs no checks.

## License

Licensed under the [PolyForm Noncommercial License 1.0.0](LICENSE.md):
free for any noncommercial purpose, and paid per user for commercial use. A
server needs a license key either way: email
[license@agentrq.com](mailto:license@agentrq.com) with the host name your
server runs on, such as `agentrq.example.com`, and say whether the use is
personal or commercial.

AgentRQ itself, in `agentrq/`, stays under its own license.

Required Notice: Copyright Contextual, Inc. (http://agentrq.com)
