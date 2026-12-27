<!--
Copyright 2026 Contextual, Inc. https://agentrq.com
This notice may not be modified or removed.
SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

# Upgrading to the new sign-in

From agentrq-pro v0.5.0, which runs on agentrq v0.29.0, the **Sign-in** add-on
(the **Authn** block on the admin config page) signs people in with Google, GitHub and your OAuth2 or
OpenID Connect provider, in place of AgentRQ's own sign-in with them. Turning
it on moves everyone's account into the add-on. It happens by itself, at the
first start with the add-on on. Read this before that start. agentrq v0.31.0
removes AgentRQ's own sign-in with providers, so from the release built on it
a server whose people use one needs the add-on: without it, only root signs
in.

It is on when either is true:

- `AGENTRQ_AUTHN_ENABLED=true` is set. It turns the add-on on at every start,
  even over a block saved as off.
- The variable is not set, and an admin has turned **Enabled** on in the
  Authn block.

`deploy/setup.sh` and the AWS templates set the variable for a new server.
An existing server is left as it is until you say so.

## If you leave the add-on off

v0.5.0 still moves root's account to id 1 at its first start, if it has another
one. So for this server too: [back up the database](#before-you-start), [stop
every older instance](#stop-every-older-instance), and on the way back expect
what [root meets on an older version](#after-going-back). Nothing else moves,
so going back needs no restore start: run the older version.

**On a release built on agentrq v0.31.0 or later, only root signs in while the
add-on is off.** Turn it on before you update to one, or with that update
([on AWS, before it](#turn-it-on)). Nothing is deleted: accounts and data
stay, and agents and tokens go on working.

## Nothing changes at your provider

**Nobody edits anything at Google, GitHub or your OIDC provider.**

- The callback URLs are the same: `/api/v1/auth/google/callback`,
  `/api/v1/auth/github/callback` and `/api/v1/auth/oauth2/<id>/callback`.
- The settings keep their names, and so do the env vars
  (`AGENTRQ_ACCOUNTS_OAUTH2_CLI_GOOGLE_CLIENT_ID` and the rest). The add-on
  takes the providers over from the Auth block by itself.
- People keep their accounts, workspaces and sessions.

One thing is refused now: a token or userinfo address that answers with a
redirect from `https` to plain `http` (localhost aside). If yours does, set
the `https` address it should use in the provider's settings on your server.

## Before you start

**1. Set a root access token of your own.** Without one the admin pages stay
closed: v0.5.0 has no default, and does not take one from an example. Make one
with `openssl rand -hex 24`, set it as `AGENTRQ_AUTH_ROOT_ACCESS_TOKEN` in the
server's `.env`, and make the container again (`docker rm -f agentrq`, then
your `docker run`). Every admin signs in once more. A server set up with the
deploy kit's `setup.sh` or the AWS templates has one. If you gave the kit an
example value, run its `setup.sh` again: it makes a random one, in
`secrets.env`. With a standby, then make a new bundle on the leader and run
`setup.sh` with it on the standby ([A hot
standby](../deploy/README.md#a-hot-standby)), so that both have the same.

**If your JWT secret is an example from a guide,** there is nothing to do
before: at its first start, v0.5.0 makes new secrets by itself, on every kind of
server, and the log says so. People then sign in once more, MCP clients connect
again, and each agent is started again by hand, so choose the time for it. A
server with a secret of its own notices nothing.

**2. A license key.** The add-on runs with any valid AgentRQ Pro license key,
on a server under a licensed edition (`polyform-noncommercial` or
`commercial`). See the admin's License tab, and set it there, then restart: a
server that has started before does not read a key from its environment, or
from `setup.sh`. **Turned on without one, only root can sign in**, and no
account is moved. Root signs in with the root
access token, and the admin pages, at `/admin/login`, take it too. While the
add-on runs, the login page takes it only with **Root login enabled** on in the
Auth block.

**The accounts move only with a license that is valid today.** Renew one that
has ended before you upgrade. For a license that ends after the accounts have
moved, see the [sign-in add-on's README](../authn/README.md).

**3. Note the version you run**, in case you go back:

```sh
# The deploy kit: the image tag, such as 0.4.11-rp0.6.5
sudo docker inspect -f '{{index .Config.Labels "org.opencontainers.image.version"}}' agentrq-app-1

# The agentrq-pro image: the image tag, such as v0.4.11-491d8a0
docker inspect -f '{{index .Config.Labels "org.opencontainers.image.version"}}-{{printf "%.7s" (index .Config.Labels "com.agentrq.agentrq.revision")}}' agentrq
```

With AgentRQ's own image, `agentrq/agentrq`, the second command prints its
version and a dash: the tag is the version alone. If it prints `latest-`, note
the commit instead:

```sh
docker inspect -f '{{index .Config.Labels "org.opencontainers.image.revision"}}' agentrq
```

**4. Anything of your own on the `users` table** (a view, a trigger, a foreign
key, a row policy, a publication, an added column) stops the move, and the log
names it. Remove it first, and make it again on `addon_authn_users` after the
move. Indexes and checks you added to `users`, and grants you gave your own
database users on it, are lost with the table, and nothing warns you: make them
again on `addon_authn_users`.

**5. Back up the database.** Keep the server's secrets with the backup:
without the encryption key, `AGENTRQ_SECRETS_ENCRYPTION_KEY`, the database
cannot be read. **Do not change it during this upgrade**, and never edit it by
hand: once you are on v0.7.0 or later it can be changed with the
[deploy kit](../deploy/README.md#change-the-encryption-key), the
[AWS templates](../deploy/aws/README.md#change-the-encryption-key) or
[`agentrq rekey`](https://github.com/agentrq/agentrq/blob/main/docs/ENCRYPTION_KEY.md). A server
set up earlier may have it under its old name: `WORKSPACE_TOKEN_KEY` in the
deploy kit's `secrets.env`, `AGENTRQ_AUTH_WORKSPACE_TOKEN_KEY` elsewhere.

```sh
# The deploy kit, with the database on this server (with a standby: on the leader)
sudo sh -c 'umask 077; cd /srv/agentrq-rp-pro/deploy && f=../before-sign-in-$(date +%F-%H%M).dump && docker compose exec -T postgres pg_dump -U agentrq -Fc agentrq >$f.part && mv $f.part $f && ls -l $f'

# AWS
aws rds create-db-snapshot --db-instance-identifier <instance> --db-snapshot-identifier agentrq-before-sign-in
aws rds wait db-snapshot-available --db-snapshot-identifier agentrq-before-sign-in

# agentrq-pro on SQLite: stop it, then copy its storage
docker stop agentrq && sudo cp -a _storage _storage.before-sign-in
```

The deploy kit's command ends by listing the file. After an error there is no
backup: delete the file ending in `.part`, which is not one.

With an external Postgres, take a snapshot or a `pg_dump` of it.

**A standby that was promoted** is the leader, but its database's service is
`postgres-follower`: use that name in place of `postgres` in the commands here.

## Stop every older instance

**No instance of an older version, or of the new one with the add-on off, may
run while the new one starts, or after.** An older one goes on writing accounts
where the new one no longer looks, and can give a person a second, empty
account.

This includes **a rolling deploy of a single server**, which starts the new
instance before it stops the old one. Stop first, then start:

- `docker`: `docker stop` the old container before `docker run`.
- The deploy kit: `docker compose` stops the old container before it starts
  the new one. A standby runs no agentrq-pro.
- The AWS templates: deploy with `Rollout=stop-first`
  (`rollout = "stop-first"`), then `rolling` once it serves. Templates from
  before that setting always stop the old task first.
- Kubernetes: the `Recreate` strategy, not `RollingUpdate`.
- [Cluster mode](CLUSTER-MODE.md#upgrading-with-it-on): stop all instances,
  start one, wait until it serves, then start the others.

## Turn it on

Do one of these, after the backup. Choose a moment between scheduled tasks: one
that comes due while the server is stopped is skipped, not run later.

**The deploy kit**, from the new kit's folder (the `deploy/` folder of this
repository at the v0.5.0 tag):

```sh
sudo ./setup.sh --yes --no-upgrade --sign-in yes && sudo agentrq-rp-pro update  # update pulls the new version, if it is not there yet
```

A server set up with `--image` naming one version: add `--image` with the new
one to the `setup.sh` command.

Run without `--sign-in`, `setup.sh` leaves an existing server as it is; at a
terminal, without `--yes`, it asks. With a standby, run that `setup.sh` command
on the standby too: otherwise a later `promote` starts without the variable, and
only root may be able to sign in.

**With no internet access:** load the new [offline
bundle](../deploy/offline/README.md), then
`sudo ./setup.sh --yes --no-upgrade --sign-in yes --image docker.io/agentrq/agentrq-rp-pro:<version>`.

**The `agentrq-pro` image** (coming from AgentRQ's own, use `agentrq/agentrq-pro`
in place of `agentrq/agentrq`, with the same settings): add `AGENTRQ_AUTHN_ENABLED=true` to `.env`, then
pull the new image, stop and remove the old container, and run the new one as
before.

**AWS**, in two deploys. **Never turn it on in the same deploy as the new
image**: if that first start failed, ECS would bring the older image back by
itself, after the accounts may have moved.

1. Deploy v0.5.0's template or module, and its image, with
   `SignInEnabled=false` (CloudFormation) or `sign_in_enabled = false`
   (Terraform). Wait until the service is steady.
2. Take the RDS snapshot, then deploy again with `true`. With a template that
   has `Rollout`, deploy this with `stop-first`, then `rolling` once it serves.

Neither setting has a default, so a deployment from an earlier template is
never turned on unasked.

**Do both before you deploy an image built on agentrq v0.31.0 or later**: with
the add-on off, that one signs in only root. From an image older than v0.5.0,
deploy v0.6.1 in step 1. Once the add-on is on, a newer image is one deploy,
with the setting left `true`.

**The admin page**: turn on **Enabled** in the Authn block, then restart the
new version. With several instances, stop them all first; on the AWS templates
with `Rollout`, see [After the first
deploy](../deploy/aws/README.md#after-the-first-deploy).

## What happens at the first start

Before it answers any request, the server:

1. Moves root's account to id 1, if it has another one and no earlier upgrade
   has done it.
2. Takes the providers over from the Auth block into the Authn block.
3. Moves every account but root's from the `users` table to
   `addon_authn_users`, with the same ids, compares them row by row, and drops
   `users`. This is one transaction: on any difference nothing is moved, the
   server does not start, and the log says why.
4. Gives everyone an organization of their own, named Personal, on the Free
   plan, and counts them. If any account would be left without one, the server
   does not start, and the log says why. **The accounts are moved by then**:
   see [Going back](#going-back) before you start an older version.

A later start moves nothing. It only makes an organization for an account
that has none.

## How long it can take

The server answers nothing, and nobody can sign in, until the first start is
done. It is quick: the add-on's authors measured 100,000 accounts, on SQLite
and on Postgres, at under a second for the move. That whole first start usually
takes seconds, longer on a slow server.

Don't stop it. A start stopped during the move has moved nothing, and the next
one does it again. On AWS, ECS stops a task that is not healthy after about five
and a half minutes (two and a half with an earlier template or module), and
after several such tries rolls back to the earlier task definition.

## Check it worked

Read the log: `docker logs agentrq`, the CloudWatch log group, or for the
deploy kit the whole log, as `agentrq-rp-pro logs` shows only its last lines:

```sh
sudo sh -c 'cd /srv/agentrq-rp-pro/deploy && docker compose logs --no-log-prefix app' | grep -F '[authn]'
```

It has, in order:

```
[authn] licensed
[authn] moved the accounts to addon_authn_users and dropped the users table
[authn] every account has its Personal organization
```

The second is there once, and says how many accounts it moved and how long it
took. The third says how many organizations there are and how many it made.
A container that was replaced since the first start, as `update` can do, took
its log with it: the second line is then gone. Then:

- The login page shows the same provider buttons as before.
- Someone already signed in still is. Signing in again reaches the same
  account and workspaces.
- **Settings**, **Organization** shows Personal.

Nobody has to sign in again. MCP clients are back within seconds, and
`agentrqd` within about a minute. A workspace page left open can show "Failed
to fetch workspace" until it is reloaded.

## If it does not start, or only root can sign in

- **The log says `only root can sign in`:** the license does not cover the
  server (see [Before you start](#before-you-start)), and a line above it says
  why. Set the key and restart. If this is the first start, no account was
  moved; if the license ended after the move, see the [sign-in add-on's
  README](../authn/README.md).
- **It stopped before the log says the accounts moved:** nothing was moved.
  Fix what the log says and start again, or go back to the older version.
- **On Postgres, something else has the `users` table open**, such as a dump
  still running: the start stops after a minute, and the log says how to find
  it.
- **It stopped after that:** fix what the log says and start the new version
  again, or go back as below. **Do not start the older version as it is**: it
  finds no accounts and makes new, empty ones.
- **An older version is running after the accounts moved:** stop it at once
  (on AWS, `aws ecs update-service --cluster <cluster> --service <service>
  --desired-count 0`). If nobody but root signed in there, the next start of
  the new version tidies up by itself. Otherwise it does not start with the
  add-on on, and says people have accounts in both tables: restore the backup,
  or follow "An older release ran after the move" in the add-on's
  `authn/README.md`, which keeps what was made in both. On AWS, point the
  service at the new image before you raise the count, as in step 3 of [Going
  back](#going-back) but with the new image, or the next deploy starts the older
  one first.

## Going back

Going back to an older version takes **one start of the new version with
`AGENTRQ_AUTHN_RESTORE_ACCOUNTS=true`**, which puts the accounts back where
the older one reads them, then ends. It serves nothing, and needs no license
key. Everything done since the upgrade is kept. Read [what root meets
there](#after-going-back) before you start.

**Remove the variable again.** While it is set, every start ends there and the
server never comes up.

Stop every instance and back up the database first. The run ends with exit
status 0; on any other, nothing has changed, and the log says why. Then:

**The deploy kit** (with the older version's image tag):

```sh
sudo sh -ec '
cd /srv/agentrq-rp-pro/deploy
docker compose stop app cert
docker compose run --rm --no-deps -e AGENTRQ_AUTHN_RESTORE_ACCOUNTS=true --entrypoint /agentrq app </dev/null
echo "accounts are back"'
```

Paste it as one command. The log ends: "put the accounts back in the users
table". Go on only when it has then said `accounts are back`, from the kit's
folder:

```sh
sudo ./setup.sh --yes --no-upgrade --sign-in no --image docker.io/agentrq/agentrq-rp-pro:<older version>
```

The variable is given to that one run only, so there is nothing to remove. On a
server set up with `--region`, add `-e AGENTRQ_REGION=<its label>` to that run:
the proxy, which it goes around, is what passes the region on.

**With a standby, go back there too**: after the leader, run the same
`setup.sh ... --sign-in no --image ...` on the standby. Otherwise a later
`promote` starts the new version with the add-on on, and moves the accounts
again.

**The `agentrq-pro` image**:

```sh
docker stop agentrq && docker rm agentrq
docker run --rm --env-file .env -e AGENTRQ_AUTHN_RESTORE_ACCOUNTS=true \
  -v ./_storage:/_storage agentrq/agentrq-pro:<new version>
```

Add the network and other flags you run the server with.

Then take `AGENTRQ_AUTHN_ENABLED=true` out of `.env` and run the older image
as before.

**v0.4.4 and older read the encryption key under its old name only.** If your
`.env` has it as `AGENTRQ_SECRETS_ENCRYPTION_KEY`, add
`AGENTRQ_AUTH_WORKSPACE_TOKEN_KEY` with the same value before you start one, or
it cannot read the stored settings. The deploy kit and the AWS templates give
both names.

**AWS**:

> **Warning: on AWS, deploying an older image can start the newer version**,
> first while the count is 0, or again when CloudFormation rolls a failed
> deploy back. It would move the accounts again. Do all of step 3 before you
> deploy.

1. Set the service's desired count to 0.
2. Make a revision of its task definition with the entry point `/agentrq`, no
   health check, and `AGENTRQ_AUTHN_RESTORE_ACCOUNTS=true` added. Run one task
   of it on the service's subnets and security group, and check its log.
3. Point the service at the older image, with the count still 0. Register one
   more revision, copied from the one the service uses (not the one from step
   2), with the older image and without `AGENTRQ_AUTHN_ENABLED`, and, for an
   image from before cluster mode, without `AGENTRQ_RP_CLUSTER`, which it
   refuses to start with. Then:

   ```sh
   aws ecs update-service --cluster <cluster> --service <service> \
     --task-definition <that revision> --desired-count 0
   ```

   With CloudFormation, also deregister the stack's own task definition, which
   has the newer image. Otherwise, if step 4 fails, the stack's rollback starts
   the newer version again:

   ```sh
   aws ecs deregister-task-definition --task-definition "$(aws cloudformation \
     describe-stack-resource --stack-name <stack> --logical-resource-id TaskDefinition \
     --query StackResourceDetail.PhysicalResourceId --output text)"
   ```

4. Deploy the older image with `SignInEnabled=false` or
   `sign_in_enabled = false`, and check that the tasks run again. With a
   template that has `Rollout`, add `stop-first`, then `rolling` once it
   serves; an image from before cluster mode needs the [template from before
   it](../deploy/aws/README.md#updating).
   - **CloudFormation:** a failed deploy now stops at `UPDATE_ROLLBACK_FAILED`
     with nothing newer started. Run `aws cloudformation
     continue-update-rollback --stack-name <stack> --resources-to-skip Service`,
     fix the cause and deploy again.
   - **Terraform:** `apply` does not wait for the deployment, so check it in
     ECS. A failed one goes back to step 3's revision.

Take `AGENTRQ_AUTHN_ENABLED` out of an older version's settings too, and if the
add-on was turned on on the admin page, turn **Enabled** off in the Authn block
before you stop the server. A version without the add-on ignores both, but the
next upgrade would move the accounts before you are ready.

### After going back

On the older version, **root signs out and in again before doing anything
else**, or opens a new browser window. A browser still signed in shows an empty
account, as if everything were gone, and what is made there is not in root's
account, also after the next upgrade.

**Root also connects its agents and MCP clients again**: its sessions and
tokens from before the upgrade no longer match there. Everyone else's go on
working.

After going back and then forward again, start root's agent again on the
**Machines** page. Its machine reconnects by itself.

### Or restore the backup

This loses everything done since the backup, and dropping the database cannot
be undone: use a backup whose command ended without an error. For the deploy
kit, paste this as one command. It reads the whole backup first, and stops at
the first error:

```sh
sudo sh -ec '
cd /srv/agentrq-rp-pro/deploy
docker compose exec -T postgres pg_restore -f /dev/null </srv/agentrq-rp-pro/<backup>.dump
docker compose stop app cert
docker compose exec -T postgres dropdb -U agentrq --maintenance-db=postgres --force --if-exists agentrq </dev/null
docker compose exec -T postgres createdb -U agentrq --maintenance-db=postgres agentrq </dev/null
docker compose exec -T postgres pg_restore -U agentrq -d agentrq --exit-on-error </srv/agentrq-rp-pro/<backup>.dump
echo restored'
```

Go on only when it has said `restored`. Then, from the kit's folder:

```sh
sudo ./setup.sh --yes --no-upgrade --sign-in no --image docker.io/agentrq/agentrq-rp-pro:<older version>
```

With a standby, run the last command there too.

**If the encryption key has been changed since the backup was made**, do not
run that `setup.sh` line yet. The server does not start on such a database: its
log says `cannot decrypt it with auth.secretsEncryptionKey`, and to `set
AGENTRQ_SECRETS_ENCRYPTION_KEY to the key this server has run with`. Do not
change the key. On the release the server has, run:

```sh
sudo agentrq-rp-pro rekey --restored
```

The server keeps its key, and starts ([what the command
does](../deploy/README.md#restore-a-backup-from-before-a-change-of-the-key)).
To go back a release as well, then follow all of [Going back](#going-back): once
the server has started, the `setup.sh` line above is not enough by itself.

> **Warning: on AWS, deploying an older image can start the newer version**,
> which moves the accounts of the restored database again.

On AWS, set the desired count to 0 and restore the snapshot to a new instance
([steps 1 and 2](../deploy/aws/README.md#run-on-a-restored-database)); deploy
nothing yet. Then do steps 3 and 4 of the AWS list in [Going
back](#going-back), with the new instance's address as
`AGENTRQ_POSTGRES_HOST` in the revisions of step 3, and as `DatabaseAddress`
(`database_address`) in step 4's deploy. That needs an image with cluster
mode: an earlier template has no such setting. On SQLite, put the copy of `_storage` back.
