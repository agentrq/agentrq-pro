# Cluster mode

Cluster mode runs several AgentRQ instances as one server. They sit behind
the cluster proxy, and share one Postgres database and one S3 bucket. Each
instance is the same `agentrq-pro` image, set up with the env vars below.

Cluster mode needs the cluster proxy, which is licensed separately. Ask at
[agentrq.com](https://agentrq.com). This page covers AgentRQ's side only:
what each instance needs to start in cluster mode.

It is off by default. Off, none of it runs.

> **Turn it on only once the cluster proxy is in front of the instances.**
> In cluster mode an instance gets no TLS certificates of its own, and
> refuses an agentrqd connection that does not name its account. Without the
> proxy, nothing serves HTTPS.

## Env vars

Set these on every instance.

| Env var | What it is |
|---|---|
| `AGENTRQ_CLUSTER_ENABLED` | `true` turns cluster mode on. Default `false`. |
| `AGENTRQ_CLUSTER_SECRET` | Signs and checks the calls between the proxy and the instances. At least 32 bytes. The same on every instance and on the proxy. |
| `AGENTRQ_CLUSTER_SECRET_PREVIOUS` | Set only while you rotate the secret: the old one, still accepted. At least 32 bytes when set. Unset it once every instance and the proxy have the new one. |
| `AGENTRQ_CLUSTER_UPSTREAM_ADDR` | The `host:port` the proxy sends this instance's public traffic to. |
| `AGENTRQ_CLUSTER_INTERNAL_ADDR` | A private `host:port` for the proxy's calls to `/internal/v1/*`. Never the public port, and never reachable from outside. |
| `AGENTRQ_INSTANCE_ID` | Optional. The instance's name. Unset, it is `node-<node>`, from the node number it holds. Two live instances never share one. |
| `MONOFLAKE_NODE` | Best left unset. Each instance then leases a free node number (1-1023) from Postgres, and every host runs the same config. A set number (1-1023) works too, and is refused while another live instance holds it. |

Either address may be a port alone, such as `:8080`. The host is then found
at start-up: the address this instance reaches Postgres from. Give the full
`host:port` when that is loopback, as when Postgres runs on the same host.

An instance that cannot renew its node lease for 25 s, as when Postgres is
away, stays up but takes nothing: it answers 503, `/healthz` stays 200, and it
goes on by itself once it can renew. Do not restart it meanwhile. After 10
minutes without a renewal it exits, and at once if another instance holds its
number. Run instances with a restart policy, such as
`--restart unless-stopped`.

```sh
PORT=2026
AGENTRQ_CLUSTER_ENABLED=true
AGENTRQ_CLUSTER_SECRET=<32 bytes or more, the same everywhere>
AGENTRQ_CLUSTER_UPSTREAM_ADDR=:2026
AGENTRQ_CLUSTER_INTERNAL_ADDR=:9090
AGENTRQ_TRUSTED_PROXIES=10.0.0.5,10.0.0.6

AGENTRQ_POSTGRES_ENABLED=true
AGENTRQ_POSTGRES_HOST=db.internal
AGENTRQ_POSTGRES_USER=agentrq
AGENTRQ_POSTGRES_PASSWORD=<password>
AGENTRQ_POSTGRES_DBNAME=agentrq

AGENTRQ_ARTIFACTS_STORAGE=s3
AGENTRQ_SKILLS_STORAGE=s3
AGENTRQ_PANO_STORAGE=s3
AGENTRQ_HOOKS_STORAGE=s3
AGENTRQ_S3_ENDPOINT=https://s3.example.com
AGENTRQ_S3_BUCKET=agentrq
AGENTRQ_S3_ACCESS_KEY=<key>
AGENTRQ_S3_SECRET_ACCESS_KEY=<secret>

AGENTRQ_SSL_ENABLED=false
```

## Requirements

The env vars for trusted proxies, the stores, S3 and SSL count only on a new
server's first start. On a server that has started before, set these on
/admin/config instead: Network and SSL under Security, S3 and Artifacts
under Storage, Skills, Pano and Hooks under Features. See
[Set on /admin/config too](#set-on-adminconfig-too).

- **Postgres**, 14 or later: `AGENTRQ_POSTGRES_ENABLED=true` and its DSN
  (`AGENTRQ_POSTGRES_HOST`, `_USER`, `_PASSWORD`, `_DBNAME`, `_PORT`).
  SQLite cannot run cluster mode: it is one instance's file.
- **S3 for every store**: `AGENTRQ_ARTIFACTS_STORAGE`,
  `AGENTRQ_SKILLS_STORAGE`, `AGENTRQ_PANO_STORAGE` and
  `AGENTRQ_HOOKS_STORAGE` set to `s3`, plus `AGENTRQ_S3_ENDPOINT` and
  `AGENTRQ_S3_BUCKET`. One instance reads what another wrote.
- **Trusted proxies** naming the cluster proxy's hosts:
  `AGENTRQ_TRUSTED_PROXIES`, or /admin/config, Network. An instance
  believes what the proxy tells it only from those addresses.
- **Sign-in** needs nothing more: one instance can finish a sign-in another
  started. Turned on or changed on /admin/config, it takes effect as each
  instance restarts.
- **SSL off** (`AGENTRQ_SSL_ENABLED=false`). TLS ends in front of the
  instances. The auth cookie stays Secure: `app.cookieSecure`
  (`AGENTRQ_COOKIE_SECURE`), left unset, is on in cluster mode.
- **Docker host networking** (`--network host`). An instance publishes its
  own addresses for the proxy to reach, so it must see the host's.

## Why it is not on /admin/config

The `cluster` block, like `idgen`, `postgres` and `sqlite`, is read from env
vars only and never stored. The stored config is shared by every instance,
through the database. But each instance has its own id and its own
addresses, so they cannot live there.

## Set on /admin/config too

The other settings cluster mode needs are ordinary stored settings, not
env-only: trusted proxies, the four stores, S3 and SSL. On its first start
the server stores them from their env vars. After that, change them on
/admin/config: Network and SSL under Security, S3 and Artifacts under
Storage, Skills, Pano and Hooks under Features.

- **After the first start, the stored value wins.** Changing the env var
  then does nothing. A server that ran before cluster mode keeps what it
  stored then: set these on /admin/config before you turn cluster mode on.
- **One save reaches every instance.** The database is shared, so each
  instance picks up the change at its next restart. Restart them one at a
  time, but for turning [Sign-in](../authn/README.md#before-the-upgrade) on
  the first time: stop them all before that start, which moves the accounts.
- **A save is checked as a start is.** On a cluster instance, /admin/config
  refuses a save that cluster mode could not start with, such as clearing
  the trusted proxies, setting a store to local, or turning SSL on. A save
  cannot stop the next start.

## Start-up refusals

An instance in cluster mode that lacks something it needs does not start.
Its log says why, in one of these messages. Some add detail after the text shown.

| Message | What to fix |
|---|---|
| `cluster: postgres.enabled (AGENTRQ_POSTGRES_ENABLED) must be true, SQLite cannot run cluster mode: it is one instance's file, and instances send each other events through Postgres` | Set `AGENTRQ_POSTGRES_ENABLED=true`. |
| `cluster: postgres.dsn must be set: instances send each other events through Postgres` | Give the Postgres connection settings. |
| `cluster: <store>.storage (AGENTRQ_<STORE>_STORAGE) must be s3` | Set that store to `s3`. `<store>` is `artifacts`, `skills`, `pano` or `hooks`. |
| `cluster: <block>: ...` | A block cluster mode reads could not be read. The message names it, and why. Fix that block. |
| `cluster: s3.endpoint and s3.bucket (AGENTRQ_S3_ENDPOINT, AGENTRQ_S3_BUCKET) must be set, for avatars and sign-in icons` | Set both. |
| `cluster: cluster.secret (AGENTRQ_CLUSTER_SECRET) must be at least 32 bytes` | Use a longer secret, the same as the proxy's. |
| `cluster: cluster.secretPrevious (AGENTRQ_CLUSTER_SECRET_PREVIOUS) must be at least 32 bytes when set` | Fix it, or unset it when you are not rotating. |
| `cluster: ssl.enabled (AGENTRQ_SSL_ENABLED, or /admin/config once stored) must be off in cluster mode: TLS is terminated in front of the instances, which obtain no certificates` | Turn SSL off, on /admin/config if it was saved there. |
| `cluster: network.trustedProxies (AGENTRQ_TRUSTED_PROXIES) must name the cluster proxy's addresses` | List the proxy's hosts. |
| `cluster: cluster.upstreamAddr (AGENTRQ_CLUSTER_UPSTREAM_ADDR) must be the host:port the cluster proxy reaches this instance on, or :port to detect the host` | Set it to `host:port` or `:port`. |
| `cluster: cluster.internalAddr (AGENTRQ_CLUSTER_INTERNAL_ADDR) must be a host:port, or :port to detect the host` | Set it to `host:port` or `:port`. |
| `cluster: cluster.internalAddr (AGENTRQ_CLUSTER_INTERNAL_ADDR) must not use the public port` | Pick a port other than the server's own (`PORT`). |
| `cluster: cluster.internalAddr (AGENTRQ_CLUSTER_INTERNAL_ADDR) "..." has no host: the internal listener never binds every interface` | The host could not be filled in. Give the full `host:port`. |
| `cluster: listen on cluster.internalAddr: ...` | The internal address could not be bound: the port is taken, or the host is not this machine's. |
| `cluster: the membership pool: ...` | The instance could not open its Postgres connection. Check the database is reachable. |
| `cluster: idgen.node (MONOFLAKE_NODE) must be 1-1023, or unset to lease one` | Set it to 1-1023, or unset it. |
| `cluster: no node number is free: all of 1-1023 are held, pinned by a configured idgen.node, or released within the quarantine. Stop an instance, or wait for a released number` | Stop an instance, or wait for a released number. |
| `cluster: name this host for its node lease: set cluster.instanceId (AGENTRQ_INSTANCE_ID)` | Set `AGENTRQ_INSTANCE_ID`. |

With `MONOFLAKE_NODE` set, three more:

| Message | What to fix |
|---|---|
| `cluster: idgen.node (MONOFLAKE_NODE) is held by a live instance: give every instance its own number, or leave it unset to lease one` | Give every instance its own number, or unset it. |
| `cluster: idgen.node (MONOFLAKE_NODE) was held by another instance until recently: give this instance another number, or leave it unset to lease one` | Give this instance another number, or unset it. |
| `cluster: idgen.node (MONOFLAKE_NODE) is held by another live instance with this instance's name: give each instance on this host its own cluster.instanceId (AGENTRQ_INSTANCE_ID)` | Give each instance on this host its own `AGENTRQ_INSTANCE_ID`. |

Two more come from Postgres itself:

| Message | What to fix |
|---|---|
| `cluster: cluster mode needs Postgres 14 or later` | Upgrade Postgres. |
| `cluster: another live instance uses the instance id` | Give every instance its own `MONOFLAKE_NODE` (or leave it unset to lease one), and its own `AGENTRQ_INSTANCE_ID` if one is set. An unset id is `node-<node>`. |

A port alone that cannot be completed also stops start-up, with a message
that names the setting and why, such as Postgres being reached over
loopback. Give that setting a full `host:port`.

## Upgrading with it on

**Upgrade the cluster proxy first**, then the instances; its release notes say
when that matters.

Some first starts must have no older instance beside them: the first with
[Sign-in](../authn/README.md#before-the-upgrade) on, and an older server's
first on a release that moves root's account to id 1.
Back up the database, stop every instance, start one, wait until its log says
`[cluster] in the list in force`, then start the others.

### On AWS ECS with CloudFormation

For a service that several instances run in, do it in this order, each step an
update of its own:

1. Set the desired count to 0. Wait until no task runs, then take the RDS
   snapshot.
2. Change the image, with `AGENTRQ_AUTHN_ENABLED=true` if Sign-in comes with
   it, and turn off the deployment circuit breaker's rollback. Keep the count
   at 0 in the template too: CloudFormation sends it with every update.
3. Set the count to 1, and wait for the log line.
4. Set the count you run, and turn the circuit breaker's rollback back on.

- **Don't change the image and raise the count from 0 in one update.** ECS
  can then start a task of the previous task definition first, beside the new
  one.
- **CloudFormation rolls a failed update back too**, whatever the circuit
  breaker does, and `--disable-rollback` doesn't work for a new task
  definition. With the count 0 as the last update that finished, a rollback of
  step 2 ends with no task running. Don't let one go back to the older image
  once the new one has started: it finds no accounts.
- **A service with no load balancer and no container health check** counts a
  task as healthy once it runs, not once it serves. Go by the log line.

### One image, several tasks

The **agentrq-rp-pro** image, the cluster proxy with agentrq-pro beside it,
runs cluster mode across containers with two settings: `AGENTRQ_RP_CLUSTER=true`
and the same `AGENTRQ_CLUSTER_SECRET` in each. It sets the instance's env vars
above itself, and agentrq-pro trusts `127.0.0.1` only. A server that ran
before keeps its stored trusted proxies: `127.0.0.1` must be among them.

The [AWS templates](../deploy/aws/README.md) run it this way, and say what the
first update of an earlier deployment needs.

## Upgrading with it off

Nothing changes. Cluster mode is off by default, and an upgrade does not
turn it on. A server without `AGENTRQ_CLUSTER_ENABLED=true` runs as it did.
