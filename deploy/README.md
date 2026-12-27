<!--
Copyright 2026 Contextual, Inc. https://agentrq.com
This notice may not be modified or removed.
SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

# Deploying agentrq-rp-pro

`setup.sh` sets up one server running the **agentrq-rp-pro** image, which
holds the agentrq-rp proxy with one agentrq-pro beside it. agentrq-pro listens
on loopback inside the container and is never published: every request goes
through the proxy. The proxy serves TLS on 443 with a certificate it obtains
and renews itself (Let's Encrypt, HTTP-01 on port 80), and answers port 80
with a redirect.

One agentrq-pro serves one database. A server keeps that database itself
(the **leader**), or uses one elsewhere (**external**). A second server can
keep a hot copy (the **follower**), ready to take over with one command.

| Layout | Server 1 | Server 2 |
|---|---|---|
| One server | `--db leader`: agentrq-rp-pro, Postgres | |
| With a hot standby | `--db leader --follower-addr B`: agentrq-rp-pro, Postgres | `--db follower`: Postgres following server 1; agentrq-rp-pro starts on `promote` |
| External database | `--db external`: agentrq-rp-pro | |

**On AWS**, run the image as is instead, with no server to set up: ECS on
Fargate, RDS, S3 and Secrets Manager, from one CloudFormation stack or a
Terraform module ([aws/README.md](aws/README.md)).

## What you need

- A server with **Ubuntu** (or another apt-based system) and systemd, and
  root. setup.sh installs Docker, cryptsetup and the rest with apt when they
  are missing.
- Ports **80 and 443** open to the internet, and DNS for `app.<domain>` and
  `mcp.<domain>` pointing at the server (`<region>.app.<domain>` with
  `--region`).
- An **S3 bucket**, on AWS S3 or a compatible store: agentrq-pro keeps skills,
  artifacts, Pano files and hooks there, and the proxy keeps its certificate
  there. MinIO is used only in this kit's tests.
- An **agentrq-rp licence key** (`--licence-key-file`). The proxy refuses to
  start without one. agentrq-pro's own licence key is optional
  (`--pro-licence-key-file` with `--pro-licence-edition`), but a new server
  lets only root sign in without it ([The new sign-in](#the-new-sign-in)).
  They count at the server's very first start only. Later, and with an
  existing database, set the license on `/admin`, License, and restart.

## One server

```sh
sudo ./setup.sh \
  --domain example.com \
  --licence-key-file ./agentrq-rp.key \
  --s3-endpoint https://s3.eu-west-1.amazonaws.com --s3-region eu-west-1 \
  --s3-bucket example-agentrq \
  --s3-access-key-file ./s3-access-key --s3-secret-key-file ./s3-secret-key
```

Leave out any answer and setup.sh asks for it; with `--yes` it never asks,
and a missing answer is an error. Before it changes anything it shows what
it will do, the kernel settings included, and asks to go on. It prints the
encrypted volume's **recovery passphrase** once: write it down. Then:

```sh
agentrq-rp-pro status     # the containers, and the proxy's readiness
agentrq-rp-pro logs app   # the proxy's and agentrq-pro's logs
agentrq-rp-pro update     # pull the image again (:latest) and restart
```

The first start with Sign-in on moves the accounts to where an older image
does not find them. Read the [upgrade guide](../docs/SIGN-IN-UPGRADE.md) before
that start. To run an older image again, follow its
[Going back](../docs/SIGN-IN-UPGRADE.md#going-back), a server with a region
(`--region`) or a standby too.

`https://app.example.com` serves once the certificate is issued, usually
within a minute. The admin console is at `https://app.example.com/admin/login`:
sign in with `ROOT_ACCESS_TOKEN` from `/srv/agentrq-rp-pro/deploy/secrets.env`.
To let people sign in with Google, GitHub or your own provider, turn on
**Sign-in** there, on the config page, and restart (see
[Sign-in](../authn/README.md)).

Run setup.sh again to change an answer. Your earlier answers and the
secrets it made are kept, on the volume. To change the root access token, edit
`ROOT_ACCESS_TOKEN` in `secrets.env` first, and give a standby a new bundle. The JWT secrets are in the database
from the first start: change them in the Auth block on `/admin/config`, then
restart.

## The new sign-in

A new server is set up with `AGENTRQ_AUTHN_ENABLED=true`, which turns on
agentrq-pro's [sign-in add-on](../docs/SIGN-IN-UPGRADE.md) at every start, in
the releases that have it. **It needs a license key**: without one, only root can sign
in. Give it when you set the server up (`--pro-licence-key-file`), or set it on
the admin's License tab, then restart. A server that has started before takes
it only on the License tab. `--sign-in no` leaves it to the admin page.

**A server set up before is left as it is, and from the release built on agentrq
v0.31.0 only root can sign in while the add-on is off.** Turn it on before you
update to that release, or with it. Its first start with the add-on
moves every account, so back up the database first and read the
[upgrade guide](../docs/SIGN-IN-UPGRADE.md), then:

```sh
sudo ./setup.sh --yes --no-upgrade --sign-in yes
```

## Several containers

setup.sh runs one agentrq-rp-pro per server. To run several containers of it
on one database, so that an update or a failed one does not stop the service,
use the [AWS templates](aws/README.md), or follow agentrq-rp's README ("Several
containers on one database").

## A hot standby

On the leader, name the follower's private address and the leader's own:

```sh
sudo ./setup.sh --follower-addr 10.0.0.12 --addr 10.0.0.11   # with the answers above
sudo agentrq-rp-pro follower-bundle >/srv/agentrq-rp-pro/bundle
```

The bundle holds every secret of the deployment. Copy it to the follower
only, into memory, and delete it on both servers once used:

```sh
scp leader:/srv/agentrq-rp-pro/bundle /dev/shm/bundle         # on the follower
sudo ./setup.sh --db follower --join-bundle-file /dev/shm/bundle --addr 10.0.0.12
rm /dev/shm/bundle                                            # and on the leader
```

The follower copies the leader's database (pg_basebackup over TLS, checked
against the leader's certificate) and then streams every change. Its
agentrq-rp-pro is installed but not started, because one database serves one
agentrq-pro.

After you change a secret on the leader, make a new bundle and run `setup.sh`
with it on the follower: it takes the leader's encryption key, root access
token and JWT secret, and makes none of its own. The agentrq-rp licence key and
the sign-in setting come with the bundle too. **Everything else it keeps as it
was set up, without a word**, so change it on both servers: the S3 keys
(`--s3-access-key-file`, `--s3-secret-key-file`), the Prometheus token, and
answers such as the domain, the S3 bucket or the image.

When the leader is gone for good, run this on the follower:

```sh
sudo agentrq-rp-pro promote
```

Its Postgres becomes the leader and agentrq-rp-pro starts, with the
certificate already in the bucket. Point DNS at it. The old leader must never
serve again: set it up anew, as the new leader's follower.

If the admin pages stay closed after `promote`, the follower had no root access
token that agentrq accepts: run `setup.sh` on it once more, and sign in with
the `ROOT_ACCESS_TOKEN` it then has in `secrets.env`.

On the leader, Postgres is published on `--addr` alone, and only for the
follower: `pg_hba.conf` admits replication from `--follower-addr` alone,
over TLS, with a password. Docker's published ports bypass ufw, so keep that
address on a private network, or filter it in the `DOCKER-USER` chain.

## An external database

```sh
sudo ./setup.sh --db external --postgres-host db.internal --postgres-port 5432 \
  --postgres-user agentrq --postgres-db agentrq --postgres-password-file ./pg-password \
  --postgres-tls verify-full --postgres-ca-file ./db-ca.pem \
  --postgres-empty yes   # with the answers above
```

`--postgres-empty yes` says that nothing of AgentRQ's is in that database, so
setup.sh may make a new encryption key. If there is, leave it out and give that
server's secrets with `--import-secrets` ([Files](#files)): another key cannot
read what is stored there. A server set up before needs neither.

agentrq-pro connects to the database itself. With `--postgres-tls verify-full`
it does so over TLS and checks the database's certificate against
`--postgres-ca-file`; with `require`, over TLS, checking the certificate only
when a CA file is given. The file is mounted read-only as `db-ca.pem`. For
AWS RDS, it is AWS's bundle,
[`global-bundle.pem`](https://truststore.pki.rds.amazonaws.com/global/global-bundle.pem):
RDS's CAs are not among the image's public roots. The database needs
Postgres 14 or later.

A server set up by a kit that ran PgBouncer for this moves to the direct
connection when setup.sh runs again: it keeps the CA it was given, and
removes PgBouncer and its files.

## The server

setup.sh prepares the server as for any that holds many open connections.
Each of these is asked, and kept for the next run:

| Question | Flag | Default |
|---|---|---|
| Upgrade the system's packages first | `--no-upgrade` skips it | yes |
| Where the encrypted volume is mounted (asked once) | `--mount` | `/srv/agentrq-rp-pro` |
| Its file, and its size | `--volume-file`, `--volume-size` | `/agentrq-rp-pro.img`, 40% of the free space |
| Open files per container | `--nofile` | 262144 |
| Tune the kernel and the container | `--tuning yes\|no`, `--no-tuning` | yes |
| A user to run docker without sudo | `--operator` (`-` for none) | none |
| Turn on the firewall | `--firewall yes\|no`, `--no-firewall` | yes |

**Open files.** Every container gets `--nofile` open files, and so do Docker
and containerd themselves (`LimitNOFILE` in their drop-ins). Docker restarts
when the limit changes.

**Tuning.** agentrq-rp-pro runs on a Docker bridge, so that agentrq-pro's
ports stay unpublished, and its network settings are its own: the host's TCP
settings never reach it. Its TCP settings are in `deploy/tuning.yaml`, which
compose adds to the app:

| Setting | Value | Why |
|---|---|---|
| `net.core.somaxconn` | 8192 | the accept queue: after a restart every client reconnects at once (default 4096) |
| `net.ipv4.tcp_max_syn_backlog` | 8192 | the half-open connections such a burst queues |
| `net.ipv4.ip_local_port_range` | 10240 65535 | the proxy dials agentrq-pro on loopback for each stream: 55,000 source ports, not 28,000 |
| `net.ipv4.tcp_tw_reuse` | 1 | reuse TIME-WAIT ports for new outgoing connections |
| `net.ipv4.tcp_fin_timeout` | 15 | free a closed stream's FIN-WAIT-2 socket after 15 s, not 60 |
| `net.ipv4.tcp_keepalive_time`, `_intvl`, `_probes` | 120, 15, 4 | find a dead client in three minutes, not two hours; the first probe comes under the proxy's 150 s idle limit |
| `net.ipv4.tcp_rmem` | 4096 131072 6291456 | the most autotuning may grow a busy stream's buffer to |

The host keeps what no container can set, in
`/etc/sysctl.d/90-agentrq-rp-pro.conf`: `fs.nr_open` (at least `--nofile`),
`fs.file-max` (four times it) and `net.netfilter.nf_conntrack_max` (524288:
Docker's NAT tracks every connection to a published port). These limits are
only raised. Where the host already has as much, the drop-in says so and
leaves it alone. The host's values from before the first tuning are kept in
`/etc/agentrq-rp-pro/tuning.previous`. `--no-tuning` removes both files and the
container's settings, and puts those values back.

**Operator.** That user joins the `docker` group, which is as good as root,
from their next login. `--operator -` takes them out again.

**Firewall.** ufw denies what comes in except SSH, 80 and 443. The SSH ports
are those sshd and its socket listen on, plus the port of the session you run
setup.sh from. An ufw already on keeps its rules, and these are added. Docker's
published ports pass through Docker's own rules, ahead of ufw's. That is why
only 80 and 443 are published (plus, on a leader with a follower, 5432 on its
private address), and agentrq-pro's ports never are. `--no-firewall` leaves
ufw as it is.

## The encrypted volume

Everything the server keeps sits on a LUKS2 volume mounted on
`/srv/agentrq-rp-pro` (`--mount`): the database, the env files with every secret, the
licence key, and Docker's own state (`/var/lib/docker` and
`/var/lib/containerd`), because a container's environment is written there.
By default the volume is a file, `/agentrq-rp-pro.img`, sized at 40% of the
free space (10G to 200G; `--volume-size`). `--volume-device` uses a disk
instead, and erases it. Off the volume there is only what opens it:
`/etc/agentrq-rp-pro/volume.conf` (no secret) and the keyfile.

It unlocks at boot without a prompt, in one of two ways:

| Unlock | How | Protects against | Does not protect against |
|---|---|---|---|
| **TPM2**, on a server with a TPM | bound to PCR 7, the Secure Boot state | a copied volume, a stolen disk | someone who boots this server, or reads its memory while it runs |
| **keyfile**, otherwise | 4 KiB in `/etc/agentrq-rp-pro/keys/volume.key`, root's alone | a copied volume file, or a backup of it | a stolen disk: the keyfile is on it too |

A recovery passphrase is enrolled as well. setup.sh prints it once and stores
it nowhere.

Two units handle the boot. `agentrq-rp-pro-volume` unlocks the volume, checks
it, mounts it, and binds Docker's state onto it. `agentrq-rp-pro` then starts
the containers. Docker and containerd `Require` the volume unit, and refuse to
start unless their state is the volume's, so no container ever runs on the
bare disk.

For each health check, every few seconds, containerd writes the container's
environment to a temporary file too, and deletes it. A drop-in keeps those
files in memory (`/run/agentrq-containerd`), not in `/tmp`, which is off the
volume.

A server set up by a kit without that drop-in gets it when this kit's setup.sh
runs again (Docker restarts once, and AgentRQ with it). Or add it by hand:

```sh
sudo tee /etc/systemd/system/containerd.service.d/20-agentrq-memory.conf <<'EOF'
[Service]
RuntimeDirectory=agentrq-containerd
RuntimeDirectoryMode=0700
RuntimeDirectoryPreserve=yes
Environment=TMPDIR=/run/agentrq-containerd
EOF
sudo systemctl daemon-reload
sudo systemctl stop docker.socket docker containerd   # the containers stop too
sudo systemctl start agentrq-rp-pro
```

### Recovery

If the TPM refuses (after a firmware or Secure Boot change) or the keyfile is
lost, nothing starts. Open the volume with the recovery passphrase and start
the server:

```sh
sudo cryptsetup open /agentrq-rp-pro.img agentrq-rp-pro   # asks for the passphrase
sudo systemctl start agentrq-rp-pro
```

Then enrol a new key, so the next boot needs no passphrase:

```sh
# TPM2
sudo systemd-cryptenroll --wipe-slot=tpm2 --tpm2-device=auto --tpm2-pcrs=7 /agentrq-rp-pro.img
# keyfile
sudo sh -c 'head -c 4096 /dev/urandom >/etc/agentrq-rp-pro/keys/volume.key && chmod 0400 /etc/agentrq-rp-pro/keys/volume.key'
sudo cryptsetup luksAddKey /agentrq-rp-pro.img /etc/agentrq-rp-pro/keys/volume.key
```

## Files

| Where | What |
|---|---|
| `/srv/agentrq-rp-pro/deploy/` | the compose project: `compose.yaml`, `tuning.yaml` (the app's TCP settings), `.env`, `rp.env` (the proxy's), `pro.env` (agentrq-pro's), `cert.env` (the renewer's), `postgres.env`, `setup.env` (your answers), `secrets.env` (the secrets setup.sh made), `licence.key`, `acme-ca.pem`, `db-ca.pem` (an external database's CA), `pg/`, `ctl.sh` |
| `/srv/agentrq-rp-pro/data/postgres` | the database |
| `/usr/local/sbin/agentrq-rp-pro` | `ctl.sh` |
| `/usr/local/sbin/agentrq-rp-pro-volume` | opens and closes the volume (`volume.sh`) |
| `/etc/agentrq-rp-pro/` | `volume.conf`, `keys/volume.key`, `tuning.previous` (the host's limits before the tuning) |
| `/etc/sysctl.d/90-agentrq-rp-pro.conf` | the host's limits |
| `/etc/systemd/system/{docker,containerd}.service.d/10-agentrq-rp-pro.conf` | the volume first, and `LimitNOFILE` |
| `/etc/systemd/system/containerd.service.d/20-agentrq-memory.conf` | containerd's temporary files in memory |

Keep a copy of `secrets.env` somewhere safe.
`AGENTRQ_SECRETS_ENCRYPTION_KEY` encrypts agentrq's settings in the database,
so a database restored without it cannot be read. After a
[change of the key](#change-the-encryption-key), `old-keys.env` beside it holds
the earlier ones, for the backups made before; while a change is under way,
`rekey.state` is there too. To run an existing database
under this kit, give its secrets with `--import-secrets FILE` (`JWT_SECRET`,
`AGENTRQ_SECRETS_ENCRYPTION_KEY`, `ROOT_ACCESS_TOKEN`, `PROMETHEUS_TOKEN`).
A root access token or a JWT secret that is agentrq's old default or an example
is replaced by a random one, and `setup.sh` says so.

### The encryption key

**`AGENTRQ_SECRETS_ENCRYPTION_KEY` is its name.** What the server has stored
can be read with its value only, and with another one the server does not
start: never edit it by hand.
[`agentrq-rp-pro rekey`](#change-the-encryption-key) changes it.

Its old name is still beside it, with the same value: `WORKSPACE_TOKEN_KEY` in
`secrets.env`, and `AGENTRQ_AUTH_WORKSPACE_TOKEN_KEY` for the server
(`pro.env`, and the task in the AWS templates). **Leave both lines.** The
server's log says at each start that the old name can be removed; here it
cannot yet, as you may go back to a version that knows no other:

- agentrq-pro v0.4.4 and older read the old name alone, and cannot read the
  stored settings without it.
- A kit from before this change knows the old name alone. Its `setup.sh`,
  here or on a standby, makes a **new** key when it does not find it.

A server set up by an earlier kit gets the new name when this kit's `setup.sh`
runs again; the key stays the same. `--import-secrets` takes either name.

`setup.sh` makes a key only for a new server. It stops, and changes nothing,
when:

- a server was set up here before and `secrets.env` has lost its key, or its
  database's or its standby's password: put your copy of the file back;
- `secrets.env` or `--import-secrets` has another key than the server runs
  with, or two different ones;
- a new server is to use an [external database](#an-external-database), and
  you have not said that it is empty.

### Change the encryption key

```sh
sudo agentrq-rp-pro rekey
```

It makes a new key, encrypts everything the server stored with it, and
restarts the server twice on the way. Before it:

- The server runs **agentrq-pro v0.7.0 or later**. An older one cannot change a
  key, and rekey says so and changes nothing. To get there,
  `sudo agentrq-rp-pro update` (from a release before the new sign-in, read the
  [upgrade guide](../docs/SIGN-IN-UPGRADE.md) first).
- `agentrq-rp-pro` is this kit's: run its `sudo ./setup.sh --yes --no-upgrade`
  once, which installs it.
- Back up the database.

**Until it has finished, run no `setup.sh` of an earlier release**, here or on
a standby: it takes one of the two keys off the server, which then cannot read
all of its database and does not start. Nothing is lost by it: run this kit's
`sudo ./setup.sh --yes --no-upgrade` again, then `sudo agentrq-rp-pro rekey`.

`setup.sh`, `rekey`, `promote` and `follower-bundle` take turns: while one
runs, the others say which it is and change nothing.

What it does, and what is left if it stops there:

| Step | Stopped there |
|---|---|
| Checks that the server answers, that its image can change a key, that it runs with the key in `pro.env`, and that every stored value opens | Nothing changed |
| Saves the new key in `rekey.state`, and the old one in `old-keys.env` | The server is as before |
| With a [standby](#a-hot-standby), stops until the standby has both keys | The server is as before |
| Writes both keys to `secrets.env` and `pro.env`, and restarts | The server reads everything: it has both |
| Encrypts everything with the new key, and checks that nothing is left under the old one | The same: all of it is changed, or none |
| Takes the old key off the server, and restarts | Everything is under the new key, which the server has |

**Whatever stops it** (a kill, a full disk, a server that does not start), fix
that and run `sudo agentrq-rp-pro rekey` again: it goes on from where it was.
Until it has finished, `agentrq-rp-pro status` says so. Do not go back to an
earlier release in between: that knows one key only. After it, going back works
as before.

If some stored values cannot be read even now, rekey changes nothing and says
so; `--skip-unreadable` leaves those as they are and changes the rest.

**Afterwards** keep a new copy of `secrets.env`. A backup of the database made
before the change opens only with the key of its time: `old-keys.env` (root
only) has them, and any key `setup.sh` has since taken off this server. Keep it for as long as you keep such a backup, and a copy of it
with those of `secrets.env`. To run on such a backup, see
[Restore a backup from before a change of the key](#restore-a-backup-from-before-a-change-of-the-key).

**With a hot standby**, its database is a copy of the leader's, so it gets the
new key before the leader uses it. Its image has to be agentrq-pro v0.7.0 or
later as well, or setup.sh there gives no code:

1. On the leader, `sudo agentrq-rp-pro rekey`. It makes the key, stops, and
   says what follows.
2. On the leader:
   `sudo sh -c 'umask 077; agentrq-rp-pro follower-bundle >/dev/shm/bundle'`,
   and copy the file into the standby's `/dev/shm`.
3. On the standby, from this kit:
   `sudo ./setup.sh --yes --no-upgrade --join-bundle-file /dev/shm/bundle`.
   It ends with a code of eight characters. Delete the bundle on both.
4. On the leader, `sudo agentrq-rp-pro rekey --standby-ready <code>`.

If the leader is lost on the way, [promote](#a-hot-standby) the standby and run
`sudo agentrq-rp-pro rekey` there: it has both keys, and finishes the change.
If the standby is gone already, or will be set up anew, use
`rekey --no-standby` and set it up again from a new bundle: until then it has
the old key only, and must not be promoted.

### Restore a backup from before a change of the key

Such a database opens with the key of its time, not the server's, so the server
does not start on it: its log says `cannot decrypt it with
auth.secretsEncryptionKey`.

1. Restore the database, as in the upgrade guide's [block for the
   kit](../docs/SIGN-IN-UPGRADE.md#or-restore-the-backup): it stops the server,
   and ends with `restored`. Leave out the `setup.sh` line after it, which goes
   back a release.
2. Run:

   ```sh
   sudo agentrq-rp-pro rekey --restored
   ```

**The server keeps its key.** The command tries the keys in `old-keys.env` on
the restored database, gives the server the one that opens it as a second key,
to read with only, encrypts everything with the server's own key and takes the
second one off again. Then it starts everything. Edit no file by hand. Stopped
at any point, run it again with `--restored`. The backup's key stays in
`old-keys.env`, as the backup still needs it. A standby that has the server's
key needs nothing for this; one set up before a change made with `--no-standby`
has an older key, and needs a new bundle before it is ever promoted. A change
that was still waiting for its standby is dropped, and the command says so:
begin it again.

If it says that no key opens the settings, or some values, nothing was changed:
add the `old-keys.env` that goes with the backup to the server's, as below, and
run it again. `--skip-unreadable` is for values that could not be read before
the backup either.

A backup made while a change of the key was unfinished can have values under
two earlier keys, and one run takes one of them. The command says so: run it
with `--skip-unreadable`, and when it has ended, run `rekey --restored` once
more. If the settings themselves are under two earlier keys, it cannot open
that backup: restore one made before or after that change.

**On a new server**, set it up with your copy of `secrets.env`
(`--import-secrets`), add your copy of `old-keys.env` to its own with the line
below, which only adds to it, then do the two steps above.

```sh
sudo sh -c 'umask 077; cat old-keys.env >>/srv/agentrq-rp-pro/deploy/old-keys.env'
```

**To go back a release as well**, do the two steps first, on the release the
server has, and then [go back](../docs/SIGN-IN-UPGRADE.md#going-back): a
release older than v0.7.0 reads one key only.

A copy of the whole volume brings back its own key files with its database, and
needs none of this. Before you put one back, keep a copy of `secrets.env` and
`old-keys.env`: the backups made since a change open with the keys in them.

## With no internet access

[`offline/`](offline/README.md) is the agentrq-rp-pro image as one signed
file per architecture: `install.sh` checks its signature and every layer's
SHA256, then loads it into Podman or Docker with nothing fetched. Give
setup.sh the image it names with `--image`.

## Tests

- `test/offline-test.sh` builds an offline bundle, tampers with it in every
  way `install.sh` must refuse, and loads it. CI runs it on every pull
  request.
- `test/render-test.sh` runs setup.sh `--render` in every layout, as any
  user, and checks the files it writes and the answers it refuses. Where
  Docker's compose plugin is installed, it also checks that compose reads
  each result. CI runs it on every pull request, with shellcheck.
- `test/e2e.sh` runs everything end to end on two servers booted as servers
  boot (systemd, in privileged containers), with a MinIO bucket and Pebble,
  Let's Encrypt's test CA. It checks:
  - setup.sh itself, with its packages (upgraded first), the volume and Docker's state on it;
  - the open-files limit in Docker, containerd and the app, the app's TCP
    settings in its own namespace, `--no-tuning` undoing them, and a new
    limit restarting Docker;
  - the firewall: SSH, 80 and 443 in, and a port it does not list closed
    from outside while open on the server;
  - the health checks' temporary files in memory and never in `/tmp`, on a
    new server, after a reboot, and on one an earlier kit set up;
  - the operator running docker without sudo, and the follower's volume on
    another `--mount`;
  - the certificate issued and served, and agentrq-pro's ports unreachable;
  - a reboot, and Docker refusing to start without the keyfile;
  - the follower copying and streaming over TLS, and a failover by
    `promote`.

  It needs an agentrq-rp-pro image and a licence key that image accepts:

  ```sh
  E2E_IMAGE=docker.io/agentrq/agentrq-rp-pro:latest E2E_LICENCE_FILE=./rppro.test.key deploy/test/e2e.sh
  ```

TPM2 unlocking is written but untested: the test servers have no TPM.
