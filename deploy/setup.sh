#!/usr/bin/env bash
# Copyright 2026 Contextual, Inc. https://agentrq.com
# This notice may not be modified or removed.
# SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
#
# Sets up one host of an agentrq-rp-pro deployment (deploy/README.md): the
# agentrq-rp-pro image (the agentrq-rp proxy with one agentrq-pro beside it),
# its certificate renewer, and the database this host keeps, all on an
# encrypted volume.
#
#   sudo deploy/setup.sh                       asks what it needs
#   sudo deploy/setup.sh --yes --domain ...    every answer as a flag
#
# The database, --db:
#   leader     Postgres here (the default). --follower-addr A lets a follower
#              at A replicate from it, over TLS, on --addr.
#   follower   Postgres here, following the leader at --leader, from the
#              bundle `ctl.sh follower-bundle` wrote there
#              (--join-bundle-file). agentrq-rp-pro is set up but not started:
#              one database serves one agentrq-pro. `ctl.sh promote` makes
#              this host the leader and starts it.
#   external   no Postgres here: --postgres-host, --postgres-port,
#              --postgres-user, --postgres-password-file, --postgres-db.
#              --postgres-tls require|verify-full (with --postgres-ca-file)
#              reaches it over TLS: agentrq-pro connects with TLS itself.
#              A new server on it needs --postgres-empty yes, when nothing of
#              AgentRQ's is in it, or --import-secrets, when there is: another
#              encryption key cannot read what is stored there.
#
# The encrypted volume (LUKS2), mounted on /srv/agentrq-rp-pro, holds the
# database, every file with a secret, and Docker's own state. It unlocks at
# boot with the TPM, or a keyfile when there is none, never at a prompt; a
# recovery passphrase is printed once, and stored nowhere.
#   --volume-file F            the volume, a file (default /agentrq-rp-pro.img)
#   --volume-size S            its size (default 40% of the free space there,
#                              10G to 200G)
#   --volume-device D          a block device instead: everything on it is erased
#   --unlock auto|tpm2|keyfile how it unlocks at boot (auto: tpm2 with a TPM)
#   --volume-name N            its device-mapper name (default agentrq-rp-pro):
#                              another only where hosts share a kernel (tests)
#   --mount M                  where it is mounted (default /srv/agentrq-rp-pro)
#
# The new sign-in (agentrq-pro's sign-in add-on, docs/SIGN-IN-UPGRADE.md):
#   --sign-in yes|no           AGENTRQ_AUTHN_ENABLED=true turns it on at every
#                              start; without it the admin page decides. A new
#                              server gets it. One set up before keeps what it
#                              has until you say yes: back up the database
#                              first, as its first start moves every account.
#                              It needs a license key: without one, only root
#                              can sign in.
#
# The host, as for any server that holds many open connections:
#   --nofile N                 open files per container (default 262144); Docker
#                              and containerd get the same limit
#   --tuning yes|no            tune the kernel and the container for many
#                              connections (default yes; --no-tuning is no, and
#                              undoes an earlier tuning): deploy/README.md lists
#                              each setting and why
#   --operator U               a user put in the docker group, to run docker
#                              without sudo (as good as root; default none,
#                              and - takes the last one out)
#   --firewall yes|no          turn on ufw: only SSH, 80 and 443 come in
#                              (default yes; --no-firewall is no, which leaves
#                              ufw as it is)
#   --no-upgrade               skip upgrading the system's packages first
#
# Options (each asked when missing, unless --yes):
#   --domain D                 the deployment's domain: app.D, mcp.D
#   --licence-key-file F       the agentrq-rp licence key (needed)
#   --pro-licence-key-file F   agentrq-pro's licence key, and
#   --pro-licence-edition E    its edition (both optional, and for a server's
#                              very first start: later, set the licence on
#                              /admin, License, and restart)
#   --s3-endpoint URL --s3-region R --s3-bucket B
#   --s3-access-key-file F --s3-secret-key-file F
#   --s3-path-style on|off     off for AWS S3; on for an S3-compatible store
#                              that needs it (default off)
#   --s3-public-url URL        where clients read public files (optional)
#   --admin-email E            the CA account's contact (default admin@D)
#   --acme-directory URL       the CA (default Let's Encrypt)
#   --acme-ca-certs F          roots for the CA's directory, for a test CA
#   --region R --region-home yes|no   a regional deployment (optional)
#   --addr A                   this host's private address (a leader with a
#                              follower, and a follower)
#   --import-secrets F         KEY=VALUE lines: JWT_SECRET,
#                              AGENTRQ_SECRETS_ENCRYPTION_KEY (32 bytes),
#                              ROOT_ACCESS_TOKEN, PROMETHEUS_TOKEN (32): those of
#                              the deployment an existing database belongs to
#   --image I                  default docker.io/agentrq/agentrq-rp-pro:latest
#   --public-bind A            the address 80 and 443 are published on (default all)
#   --no-start                 write everything, start nothing
#   --render D                 write the files into D, as any user, and touch
#                              neither Docker nor the system (tests)
#   --yes                      never ask: a missing answer is an error
#
# Run it again to change an answer: what it was told is kept, and so are the
# secrets it made (setup.env and secrets.env on the volume). The encryption key
# is changed with `ctl.sh rekey`, never here.

set -euo pipefail
umask 077

HERE=$(cd "$(dirname "$0")" && pwd)

POSTGRES_IMAGE=postgres:19.0-alpine@sha256:6b82e2d3451fb17269ec8993e3aaad8e02f8d729c8c207a0a3cb83a3e938b6b8
DEFAULT_IMAGE=docker.io/agentrq/agentrq-rp-pro:latest
LETS_ENCRYPT=https://acme-v02.api.letsencrypt.org/directory
# The uids the images run as: agentrq-rp-pro's nobody, Postgres's and
# PgBouncer's postgres (alpine).
APP_UID=65534
PG_UID=70
# Off the volume: what opens it.
CONF_DIR=/etc/agentrq-rp-pro
VOLUME_CONF=$CONF_DIR/volume.conf
VOLUME_BIN=/usr/local/sbin/agentrq-rp-pro-volume
UNIT_DIR=/etc/systemd/system
SYSCTL_FILE=/etc/sysctl.d/90-agentrq-rp-pro.conf
TUNING_PREVIOUS=$CONF_DIR/tuning.previous
# containerd's folder for temporary files, in memory.
CONTAINERD_TMP=/run/agentrq-containerd

say() { printf 'setup: %s\n' "$*" >&2; }
die() {
	printf 'setup: %s\n' "$*" >&2
	exit 1
}

# ---- options

KNOWN="domain licence-key-file pro-licence-key-file pro-licence-edition s3-endpoint s3-region s3-bucket s3-access-key-file s3-secret-key-file s3-path-style s3-public-url admin-email acme-directory acme-ca-certs region region-home db addr follower-addr leader join-bundle-file postgres-host postgres-port postgres-user postgres-password-file postgres-db postgres-tls postgres-ca-file postgres-empty import-secrets image public-bind render volume-file volume-size volume-device volume-name unlock nofile tuning operator firewall mount sign-in"
declare -A OPT=()
YES=no START=yes UPGRADE=yes
while [ $# -gt 0 ]; do
	k=""
	case $1 in
	--yes) YES=yes ;;
	--no-start) START=no ;;
	--no-upgrade) UPGRADE=no ;;
	--no-tuning) OPT[tuning]=no ;;
	--no-firewall) OPT[firewall]=no ;;
	-h | --help)
		sed -n '5,/^$/p' "$0" | sed 's/^# \{0,1\}//'
		exit 0
		;;
	--*=*)
		k=${1%%=*} k=${k#--}
		OPT[$k]=${1#*=}
		;;
	--*)
		k=${1#--}
		[ $# -ge 2 ] || die "--$k needs a value"
		OPT[$k]=$2
		shift
		;;
	*) die "unknown argument: $1 (--help)" ;;
	esac
	if [ -n "$k" ]; then
		case " $KNOWN " in *" $k "*) ;; *) die "unknown option --$k (--help)" ;; esac
	fi
	shift
done
opt() { printf '%s' "${OPT[$1]:-}"; }
interactive() { [ "$YES" = no ] && [ -t 0 ]; }

RENDER=$(opt render)
if [ -n "$RENDER" ]; then
	MOUNT=$RENDER
else
	[ "$(id -u)" = 0 ] || die "run it as root (sudo), or with --render DIR to only write the files"
	# Set up before: where the volume says. Otherwise asked, once: the
	# volume is made there.
	MOUNT=""
	[ ! -f /etc/agentrq-rp-pro/volume.conf ] || MOUNT=$(sed -n 's/^MOUNT=//p' /etc/agentrq-rp-pro/volume.conf)
	if [ -z "$MOUNT" ]; then
		MOUNT=$(opt mount)
		if [ -z "$MOUNT" ] && interactive; then
			read -r -p "Where to mount the encrypted volume [/srv/agentrq-rp-pro]: " MOUNT
		fi
		MOUNT=${MOUNT:-/srv/agentrq-rp-pro}
		[[ $MOUNT =~ ^/[A-Za-z0-9._/-]+$ ]] && [[ $MOUNT != */ ]] && [[ $MOUNT != *..* ]] ||
			die "--mount: $MOUNT is not an absolute path"
		case $MOUNT in /bin* | /boot* | /dev* | /etc* | /lib* | /proc* | /run* | /sbin* | /sys* | /usr* | /var/lib/docker* | /var/lib/containerd*)
			die "--mount: $MOUNT is a system directory" ;;
		esac
		if [ -d "$MOUNT" ] && ! mountpoint -q "$MOUNT" && [ -n "$(ls -A "$MOUNT")" ]; then
			die "--mount: $MOUNT has files in it, which the volume would hide: name an empty or new directory"
		fi
	elif [ -n "$(opt mount)" ] && [ "$(opt mount)" != "$MOUNT" ]; then
		die "--mount: the volume is mounted on $MOUNT, set up before; it stays there"
	fi
fi
DIR=$MOUNT/deploy
DATA=$MOUNT/data
# With --render, what goes outside the volume lands beside it, to be read.
if [ -n "$RENDER" ]; then
	SYSCTL_FILE=$RENDER/host/90-agentrq-rp-pro.conf
	TUNING_PREVIOUS=$RENDER/host/tuning.previous
fi

# kv FILE KEY: a KEY=VALUE file's value, or nothing.
kv() {
	[ -f "$1" ] || return 0
	local line
	while IFS= read -r line || [ -n "$line" ]; do
		case $line in "$2="*) printf '%s' "${line#*=}" ;; esac
	done <"$1"
}
SAVED=$DIR/setup.env
SECRETS=$DIR/secrets.env
saved() { kv "$SAVED" "$1"; }
secret() { kv "$SECRETS" "$1"; }

# lock: ctl.sh's rekey, promote and follower-bundle wait while this runs, from
# before anything of this server's files is read, and this stops while one of
# them runs: the last to write would undo the other, and could take the only
# copy of a new encryption key with it. The lock goes with the process,
# however that ends.
LOCKED=no
lock() {
	[ "$LOCKED" = no ] && [ -d "$DIR" ] && [ -w "$DIR" ] || return 0
	local who
	exec 9>>"$DIR/rekey.lock"
	if ! flock -n 9; then
		who=$(cat "$DIR/rekey.lock" 2>/dev/null || true)
		die "${who:-another run} is working on this server's files: wait until it has ended, or end it, then run this again. Nothing was changed"
	fi
	printf 'setup.sh (process %s)\n' $$ >"$DIR/rekey.lock"
	LOCKED=yes
}
# The files with the keys, as they are now.
keys_now() { cat "$SECRETS" "$DIR/pro.env" 2>/dev/null || true; }

# ask VAR PROMPT DEFAULT [CHECK [FLAG]]: the flag's value, else the answer,
# else the default (the last run's answer first). With --yes, no answer is
# the default, and no default an error. FLAG defaults to VAR, lowercased.
ask() {
	local var=$1 prompt=$2 def=$3 check=${4:-true} flag=${5:-} v
	[ -n "$flag" ] || flag=$(tr '_' '-' <<<"${var,,}")
	v=$(opt "$flag")
	if [ -z "$v" ] && interactive; then
		read -r -p "$prompt${def:+ [$def]}: " v
	fi
	v=${v:-$def}
	[ -n "$v" ] || [ "$check" = optional ] || die "--$flag is needed"
	if [ -n "$v" ] && [ "$check" != true ] && [ "$check" != optional ]; then
		"$check" "$v" || die "--$flag: $v $("${check}_why")"
	fi
	printf -v "$var" '%s' "$v"
}
is_domain() { [[ $1 =~ ^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$ ]]; }
is_domain_why() { echo "is not a lowercase DNS name"; }
is_db() { [[ $1 =~ ^(leader|follower|external)$ ]]; }
is_db_why() { echo "is not leader, follower or external"; }
is_ip() { [[ $1 =~ ^[0-9]{1,3}(\.[0-9]{1,3}){3}$ ]]; }
is_ip_why() { echo "is not an IPv4 address"; }
is_url() { [[ $1 =~ ^https?://[^[:space:]]+$ ]]; }
is_url_why() { echo "is not an http(s) URL"; }
is_onoff() { [[ $1 =~ ^(on|off)$ ]]; }
is_onoff_why() { echo "is not on or off"; }
is_yesno() { [[ $1 =~ ^(yes|no)$ ]]; }
is_yesno_why() { echo "is not yes or no"; }
is_tls() { [[ $1 =~ ^(off|require|verify-full)$ ]]; }
is_tls_why() { echo "is not off, require or verify-full"; }
is_port() { [[ $1 =~ ^[0-9]+$ ]] && [ "$1" -ge 1 ] && [ "$1" -le 65535 ]; }
is_port_why() { echo "is not a port"; }
is_file() { [ -r "$1" ] && [ -s "$1" ]; }
is_file_why() { echo "is not a readable, non-empty file"; }
is_name() { [[ $1 =~ ^[A-Za-z_][A-Za-z0-9_]*$ ]]; }
is_name_why() { echo "is not a plain Postgres name"; }
is_label() { [[ $1 =~ ^[a-z][a-z0-9]{0,10}$ ]]; }
is_label_why() { echo "is not a short lowercase label"; }
is_host() { [[ $1 =~ ^[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?$ ]]; }
is_host_why() { echo "is not a host name or address"; }
is_nofile() { [[ $1 =~ ^[0-9]{5,8}$ ]] && [ "$1" -ge 65536 ] && [ "$1" -le 16777216 ]; }
is_nofile_why() { echo "is not a number from 65536 to 16777216"; }
is_user() { [[ $1 =~ ^[a-z_][a-z0-9_-]{0,31}$ ]]; }
is_user_why() { echo "is not a user name"; }
is_size() { [[ $1 =~ ^[0-9]+[GgTt]$ ]]; }
is_size_why() { echo "is not a size such as 40G"; }
is_abs() { [[ $1 =~ ^/[^[:space:]]+$ ]]; }
is_abs_why() { echo "is not an absolute path"; }

# first LINE of a file, without its newline.
first_line() {
	local l=""
	IFS= read -r l <"$1" || true
	printf '%s' "$l"
}

# ---- the host: packages, and the volume when it exists already

has_tpm() { [ -c /dev/tpmrm0 ] || [ -c /dev/tpm0 ]; }
compose_ok() { docker compose version >/dev/null 2>&1; }

# upgrade: the system's packages, as on any new server (skipped with
# --no-upgrade, or where there is no apt).
upgrade() {
	[ "$UPGRADE" = yes ] && command -v apt-get >/dev/null || return 0
	if interactive; then
		local a
		read -r -p "Upgrade the system's packages first (apt-get upgrade)? [Y/n] " a
		[[ ! $a =~ ^[Nn] ]] || return 0
	fi
	say "upgrading the system's packages"
	apt-get update -qq >/dev/null || die "apt-get update failed"
	DEBIAN_FRONTEND=noninteractive apt-get -y -qq -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold upgrade >/dev/null ||
		die "apt-get upgrade failed"
}

# packages: what this host lacks, installed with apt when it has it.
packages() {
	local need=() c
	declare -A pkg=([cryptsetup]=cryptsetup [mkfs.ext4]=e2fsprogs [e2fsck]=e2fsprogs [dmsetup]=dmsetup
		[openssl]=openssl [findmnt]=util-linux [fallocate]=util-linux [base64]=coreutils [tar]=tar
		[systemctl]=systemd [sysctl]=procps [usermod]=passwd)
	for c in "${!pkg[@]}"; do command -v "$c" >/dev/null || need+=("${pkg[$c]}"); done
	if [ "$1" = tpm2 ] && ! command -v systemd-cryptenroll >/dev/null; then need+=(systemd-cryptsetup); fi
	if ! command -v docker >/dev/null; then
		need+=(docker.io docker-compose-v2)
	elif ! compose_ok; then
		need+=(docker-compose-v2)
	fi
	[ "${#need[@]}" -gt 0 ] || return 0
	mapfile -t need < <(printf '%s\n' "${need[@]}" | sort -u)
	command -v apt-get >/dev/null || die "missing: ${need[*]}: install them, then run setup.sh again"
	if interactive; then
		local a
		read -r -p "Install ${need[*]} with apt-get? [y/N] " a
		[[ $a =~ ^[Yy] ]] || die "missing: ${need[*]}"
	fi
	say "installing ${need[*]}"
	apt-get update -qq >/dev/null || die "apt-get update failed"
	DEBIAN_FRONTEND=noninteractive apt-get install -y -qq "${need[@]}" >/dev/null || die "apt-get could not install ${need[*]}"
	compose_ok || die "docker compose does not run after the install: install Docker Engine with its compose plugin (https://docs.docker.com/engine/install/)"
}

UNLOCK=$(opt unlock)
UNLOCK=${UNLOCK:-auto}
case $UNLOCK in
auto) if has_tpm; then UNLOCK=tpm2; else UNLOCK=keyfile; fi ;;
tpm2) has_tpm || [ -n "$RENDER" ] || die "--unlock tpm2: this host has no TPM" ;;
keyfile) ;;
*) die "--unlock: auto, tpm2 or keyfile" ;;
esac
if [ -z "$RENDER" ]; then
	upgrade
	if [ -f "$VOLUME_CONF" ]; then
		# Set up before: open the volume, where the earlier answers are.
		packages "$(kv "$VOLUME_CONF" UNLOCK)"
		install -m 0755 "$HERE/volume.sh" "$VOLUME_BIN"
		"$VOLUME_BIN" open
	else
		packages "$UNLOCK"
	fi
fi
# Now that a server set up before has its volume open, and before anything of
# its secrets is read.
lock
seen=$(keys_now)

# ---- a follower's bundle: the leader's answers and secrets

BUNDLE_DIR=""
if [ -n "$(opt join-bundle-file)" ]; then
	is_file "$(opt join-bundle-file)" || die "--join-bundle-file: $(opt join-bundle-file) $(is_file_why)"
	# In memory where there is a tmpfs: it holds every secret.
	if [ -d /dev/shm ] && [ -w /dev/shm ]; then BUNDLE_DIR=$(mktemp -d -p /dev/shm); else BUNDLE_DIR=$(mktemp -d); fi
	trap 'rm -rf "$BUNDLE_DIR"' EXIT
	base64 -d <"$(opt join-bundle-file)" | tar -xz -C "$BUNDLE_DIR" ||
		die "--join-bundle-file: not a bundle from ctl.sh follower-bundle"
	[ -f "$BUNDLE_DIR/setup.env" ] && [ -f "$BUNDLE_DIR/secrets.env" ] && [ -f "$BUNDLE_DIR/server.crt" ] ||
		die "--join-bundle-file: the bundle lacks setup.env, secrets.env or server.crt"
fi
# from_bundle KEY: the leader's answer, which a follower keeps.
from_bundle() { [ -z "$BUNDLE_DIR" ] || kv "$BUNDLE_DIR/setup.env" "$1"; }

# ---- the answers

# own KEY FALLBACK: this host's last answer, else FALLBACK.
own() {
	local v
	v=$(saved "$1")
	printf '%s' "${v:-$2}"
}
# def KEY FALLBACK: this host's last answer, else the leader's (what the
# whole deployment shares), else FALLBACK. What is this host's own (the
# database's role, its addresses, its binding) never comes from the bundle.
def() {
	local v
	v=$(saved "$1")
	[ -n "$v" ] || v=$(from_bundle "$1")
	printf '%s' "${v:-$2}"
}

ask DB "Database here (leader, follower, external)" "$(own DB "$([ -n "$BUNDLE_DIR" ] && echo follower || echo leader)")" is_db
ask DOMAIN "Domain (clients use app.<domain> and mcp.<domain>)" "$(def DOMAIN "")" is_domain
ask REGION "Region label (empty for none)" "$(def REGION "")" optional
[ -z "$REGION" ] || is_label "$REGION" || die "--region: $REGION $(is_label_why)"
REGION_HOME=no
[ -z "$REGION" ] || ask REGION_HOME "Is $REGION the home region (yes, no)" "$(def REGION_HOME yes)" is_yesno
ask IMAGE "agentrq-rp-pro image" "$(def IMAGE "$DEFAULT_IMAGE")"
ask PUBLIC_BIND "Address to publish 80 and 443 on" "$(own PUBLIC_BIND 0.0.0.0)" is_ip
ask NOFILE "Open files per container (many open connections, with headroom)" "$(own NOFILE 262144)" is_nofile
ask TUNING "Tune the kernel and the container for many connections (yes, no)" "$(own TUNING yes)" is_yesno
OLD_OPERATOR=$(saved OPERATOR)
ask OPERATOR "A user to run docker without sudo, in the docker group, which is as good as root (- for none)" "$(own OPERATOR "")" optional
[ "$OPERATOR" != - ] || OPERATOR=""
if [ -n "$OPERATOR" ]; then
	is_user "$OPERATOR" || die "--operator: $OPERATOR $(is_user_why)"
	[ -n "$RENDER" ] || getent passwd "$OPERATOR" >/dev/null || die "--operator: there is no user $OPERATOR here"
fi
ask FIREWALL "Turn on the firewall (ufw): only SSH, 80 and 443 come in (yes, no)" "$(own FIREWALL yes)" is_yesno
if [ "$FIREWALL" = yes ] && [ -z "$RENDER" ] && ! command -v ufw >/dev/null && ! command -v apt-get >/dev/null; then
	die "--firewall yes needs ufw: install it, or give --no-firewall"
fi
# Without the tuning, a limit over what one process may have would stop
# every container from starting.
if [ "$TUNING" = no ] && [ "$NOFILE" -gt "$(cat /proc/sys/fs/nr_open 2>/dev/null || echo 1048576)" ]; then
	die "--nofile $NOFILE is over this kernel's fs.nr_open ($(cat /proc/sys/fs/nr_open)): lower it, or keep the tuning, which raises fs.nr_open"
fi
ask S3_ENDPOINT "S3 endpoint (https://s3.<region>.amazonaws.com, or your S3's)" "$(def S3_ENDPOINT "")" is_url
ask S3_REGION "S3 region" "$(def S3_REGION us-east-1)"
ask S3_BUCKET "S3 bucket" "$(def S3_BUCKET "")"
ask S3_PATH_STYLE "S3 path-style addressing (on, off)" "$(def S3_PATH_STYLE off)" is_onoff
ask S3_PUBLIC_URL "S3 public URL for clients (empty for the endpoint)" "$(def S3_PUBLIC_URL "")" optional
[ -z "$S3_PUBLIC_URL" ] || is_url "$S3_PUBLIC_URL" || die "--s3-public-url: $S3_PUBLIC_URL $(is_url_why)"
ask ADMIN_EMAIL "The CA account's email" "$(def ADMIN_EMAIL "admin@$DOMAIN")"
ask ACME_DIRECTORY "ACME directory" "$(def ACME_DIRECTORY "$LETS_ENCRYPT")" is_url
ask PRO_LICENCE_EDITION "agentrq-pro licence edition (empty for none)" "$(def PRO_LICENCE_EDITION "")" optional

ADDR="" FOLLOWER_ADDR="" LEADER=""
PG_HOST=db PG_PORT=5432 PG_USER=agentrq PG_DB=agentrq PG_TLS=off
case $DB in
leader)
	ask FOLLOWER_ADDR "A follower's private address (empty for none)" "$(saved FOLLOWER_ADDR)" optional
	if [ -n "$FOLLOWER_ADDR" ]; then
		is_ip "$FOLLOWER_ADDR" || die "--follower-addr: $FOLLOWER_ADDR $(is_ip_why)"
		ask ADDR "This host's private address, which the follower reaches" "$(saved ADDR)" is_ip
	fi
	;;
follower)
	[ -n "$BUNDLE_DIR" ] || [ -f "$DIR/pg/leader.crt" ] ||
		die "a follower needs --join-bundle-file: run \`ctl.sh follower-bundle >FILE\` on the leader, set up with --follower-addr"
	ask LEADER "The leader's private address" "$(def LEADER "$(from_bundle ADDR)")" is_ip
	ask ADDR "This host's private address" "$(saved ADDR)" is_ip
	if [ -n "$BUNDLE_DIR" ] && [ "$(from_bundle FOLLOWER_ADDR)" != "$ADDR" ]; then
		die "the leader admits a follower at $(from_bundle FOLLOWER_ADDR), not $ADDR: run setup.sh there with --follower-addr $ADDR, then make a new bundle"
	fi
	;;
external)
	ask PG_HOST "Database host" "$(saved PG_HOST)" is_host postgres-host
	ask PG_PORT "Database port" "$(own PG_PORT 5432)" is_port postgres-port
	ask PG_USER "Database user" "$(own PG_USER agentrq)" is_name postgres-user
	ask PG_DB "Database name" "$(own PG_DB agentrq)" is_name postgres-db
	ask PG_TLS "TLS to the database (off, require, verify-full)" "$(own PG_TLS off)" is_tls postgres-tls
	;;
esac

# ---- the secrets: made once, kept; a follower takes the leader's

# The key agentrq's stored settings are encrypted with is
# AGENTRQ_SECRETS_ENCRYPTION_KEY, the only name written here. A file from an
# earlier kit has it under another, WORKSPACE_TOKEN_KEY, or
# AGENTRQ_AUTH_WORKSPACE_TOKEN_KEY in pro.env: both are read, as a server without
# its key cannot read what it stored.
#
# as_compose VALUE: VALUE as compose hands it to agentrq, without a comment
# after it, or quotes or spaces around it.
as_compose() {
	printf '%s' "$1" |
		sed "s/[[:space:]]#.*\$//; s/^[[:space:]]*//; s/[[:space:]]*\$//; s/^\"\(.*\)\"\$/\1/; s/^'\(.*\)'\$/\1/; s/^[[:space:]]*//; s/[[:space:]]*\$//"
}
# first VALUE, second VALUE: the key the server writes with, and while the key
# changes the other one, only read with: 65 bytes with a comma after the 32nd
# are two. A comma can be part of a key.
first() {
	local LC_ALL=C
	if [ -n "$(second "$1")" ]; then printf '%s' "${1:0:32}"; else printf '%s' "$1"; fi
}
second() {
	local LC_ALL=C
	[ "${#1}" -ne 65 ] || [ "${1:32:1}" != , ] || printf '%s' "${1:33}"
}
# key_in FILE WHAT: FILE's key, or both keys of a change, under any of its
# names; two values stop. So does a line of its own for a second key, as an
# earlier kit has during a change: without it, a part could not be read.
key_in() {
	[ -f "$1" ] || return 0
	local line name v key="" first=""
	while IFS= read -r line || [ -n "$line" ]; do
		name=${line%%=*}
		case $line in AGENTRQ_SECRETS_ENCRYPTION_KEY=*) ;; AGENTRQ_SECRETS_ENCRYPTION_*=?*)
			die "$2 has a second encryption key, of a change an earlier kit began. Finish that first, where it was begun: sudo agentrq-rp-pro rekey. Then run this again. If the server there does not start any more, its image is newer than that kit and reads both keys from one line: in secrets.env and in pro.env, put the second key after the first, with only a comma between them, and remove its own line. Then run this again, and sudo agentrq-rp-pro rekey. Nothing was changed"
			;;
		esac
		case $line in AGENTRQ_SECRETS_ENCRYPTION_KEY=* | WORKSPACE_TOKEN_KEY=* | AGENTRQ_AUTH_WORKSPACE_TOKEN_KEY=*) ;; *) continue ;; esac
		v=$(as_compose "${line#*=}")
		[ -n "$v" ] || continue
		[ -z "$key" ] || [ "$v" = "$key" ] ||
			die "$2 holds two different keys, under $first and $name. The stored settings can be read with one of them only: keep that one, and remove the other line"
		key=$v first=${first:-$name}
	done <"$1"
	printf '%s' "$key"
}

declare -A SEC=()
LEADERS_KEY=""
[ -z "$BUNDLE_DIR" ] || LEADERS_KEY=$(key_in "$BUNDLE_DIR/secrets.env" "the leader's secrets.env, in the bundle,")
# A standby's database is a copy of the leader's: with the leader's key, what
# the file here holds does not matter.
if [ -n "$LEADERS_KEY" ] && [ "$DB" = follower ] && [ "$(saved PROMOTED)" != yes ]; then
	SEC[AGENTRQ_SECRETS_ENCRYPTION_KEY]=$LEADERS_KEY
else
	SEC[AGENTRQ_SECRETS_ENCRYPTION_KEY]=$(key_in "$SECRETS" "$SECRETS")
	[ -n "${SEC[AGENTRQ_SECRETS_ENCRYPTION_KEY]}" ] || SEC[AGENTRQ_SECRETS_ENCRYPTION_KEY]=$LEADERS_KEY
fi
for k in JWT_SECRET ROOT_ACCESS_TOKEN CLUSTER_SECRET PROMETHEUS_TOKEN POSTGRES_PASSWORD REPLICATION_PASSWORD S3_ACCESS_KEY S3_SECRET_KEY PRO_LICENCE_KEY EXTERNAL_PG_PASSWORD; do
	SEC[$k]=$(secret "$k")
	if [ -z "${SEC[$k]}" ] && [ -n "$BUNDLE_DIR" ]; then
		SEC[$k]=$(kv "$BUNDLE_DIR/secrets.env" "$k")
	fi
done
# random N: N characters of [A-Za-z0-9] from the kernel's generator.
random() {
	local s=""
	while [ "${#s}" -lt "$1" ]; do
		s+=$(head -c 64 /dev/urandom | base64 | tr -d '/+=\n')
	done
	printf '%s' "${s:0:$1}"
}
# as_read VALUE: the same, in lower case.
as_read() { as_compose "$1" | tr '[:upper:]' '[:lower:]'; }
# published_root TOKEN: agentrq refuses TOKEN as the root access token, as its
# repository has shown it: publishedRootTokens in its security/root_token.go.
published_root() {
	case $(as_read "$1") in
	"" | agentrq | agentrq-qa | agentrq-verify | change-me | change-me-root-token | qa-root-token | ... | '<a long random string: it opens the admin pages>') ;;
	*) return 1 ;;
	esac
}
# published_jwt SECRET: the same for the JWT secret: publishedJWTSecrets in its
# security/jwt_secret.go, and what it refuses as a root token.
published_jwt() {
	! published_root "$1" || return 0
	case $(as_read "$1") in
	agentrq-secret-change-me | agentrq-qa-jwt-secret | agentrq-verify-jwt-secret | change-me-to-a-long-random-secret | change-me-to-a-long-random-secret-32-chars-min | change-me-to-a-random-secret-at-least-32-chars | use-a-cryptographically-random-string-here) ;;
	*) return 1 ;;
	esac
}
# refused KEY VALUE: VALUE is one agentrq refuses for KEY.
refused() {
	case $1 in
	ROOT_ACCESS_TOKEN) published_root "$2" ;;
	JWT_SECRET) published_jwt "$2" ;;
	*) return 1 ;;
	esac
}
if [ -n "$(opt import-secrets)" ]; then
	f=$(opt import-secrets)
	is_file "$f" || die "--import-secrets: $f $(is_file_why)"
	v=$(key_in "$f" "--import-secrets: $f")
	[ -n "$(kv "$f" JWT_SECRET)" ] && [ -n "$v" ] ||
		die "--import-secrets: $f must hold JWT_SECRET and AGENTRQ_SECRETS_ENCRYPTION_KEY"
	SEC[AGENTRQ_SECRETS_ENCRYPTION_KEY]=$v
	for k in JWT_SECRET ROOT_ACCESS_TOKEN PROMETHEUS_TOKEN; do
		v=$(kv "$f" "$k")
		# One that is refused does not take the place of one made before.
		! refused "$k" "$v" || [ -z "${SEC[$k]}" ] || v=
		[ -z "$v" ] || SEC[$k]=$v
	done
	v=${SEC[JWT_SECRET]}
	[ "${#v}" -ge 32 ] || refused JWT_SECRET "$v" ||
		say "JWT_SECRET is short (${#v} characters). Once the server runs, give both JWT secrets a new value on /admin/config, under Auth, and restart: people sign in once more, MCP clients connect again, and each agent is started again by hand"
fi
# A standby has the leader's, whatever it had before, and never one of its own:
# after promote, people open the admin pages with the token they know.
STANDBY=no
if [ "$DB" = follower ] && [ "$(saved PROMOTED)" != yes ]; then
	STANDBY=yes
	# The key too, over an imported one.
	[ -z "$LEADERS_KEY" ] || SEC[AGENTRQ_SECRETS_ENCRYPTION_KEY]=$LEADERS_KEY
	old=
	for k in ROOT_ACCESS_TOKEN JWT_SECRET; do
		if [ -n "$BUNDLE_DIR" ]; then
			v=$(kv "$BUNDLE_DIR/secrets.env" "$k")
			[ -z "$v" ] || refused "$k" "$v" || SEC[$k]=$v
		fi
		! refused "$k" "${SEC[$k]}" || old+=${old:+ and }$k
	done
	[ -z "$old" ] ||
		say "$old: a default or an example, which agentrq refuses. A standby takes the leader's: run this setup.sh on the leader, make a new bundle there (agentrq-rp-pro follower-bundle), and run setup.sh here with --join-bundle-file"
fi
# Whether imported now, or by an earlier run.
if [ "$STANDBY" = no ] && [ -n "${SEC[ROOT_ACCESS_TOKEN]}" ] && refused ROOT_ACCESS_TOKEN "${SEC[ROOT_ACCESS_TOKEN]}"; then
	SEC[ROOT_ACCESS_TOKEN]=
	say "ROOT_ACCESS_TOKEN was a default or an example, which agentrq refuses. A random one is made in its place: sign in at /admin/login with the one in $SECRETS"
fi
# agentrq reads this one only for a new database, and keeps its own in there:
# from v0.29.0 it replaces one that is an example by itself.
if [ "$STANDBY" = no ] && [ -n "${SEC[JWT_SECRET]}" ] && refused JWT_SECRET "${SEC[JWT_SECRET]}"; then
	SEC[JWT_SECRET]=
	say "JWT_SECRET was an example, which agentrq refuses. A random one is made in its place. If the server's database has the example too, the server makes new secrets there by itself, at its next start on agentrq v0.29.0 or later (agentrq-pro v0.5.0): people sign in once more, MCP clients connect again, and each agent is started again by hand"
fi
# bytes VALUE: its length as agentrq counts it, in bytes.
bytes() {
	local LC_ALL=C
	printf '%s' "${#1}"
}
# While the key changes (ctl.sh rekey), a second one is after it, which the
# server only reads with: it is kept, so that the server still reads what the
# change has not reached. A standby takes the one in the leader's bundle.
key=$(first "${SEC[AGENTRQ_SECRETS_ENCRYPTION_KEY]}")
other=$(second "${SEC[AGENTRQ_SECRETS_ENCRYPTION_KEY]}")
if [ "$STANDBY" = no ] || [ -z "$BUNDLE_DIR" ]; then
	for f in "$SECRETS" "$DIR/pro.env"; do
		v=$(key_in "$f" "$f")
		[ -n "$other" ] || [ "$(first "$v")" != "$key" ] || other=$(second "$v")
	done
fi
SEC[AGENTRQ_SECRETS_ENCRYPTION_KEY]=$key${other:+,$other}
if [ -n "$key" ]; then
	[ "$(bytes "$key")" -eq 32 ] ||
		die "AGENTRQ_SECRETS_ENCRYPTION_KEY must be 32 bytes (agentrq encrypts its settings with it), not $(bytes "$key")"
	# Compose would hand agentrq something else, and so another key.
	! [[ $key,$other =~ \$[A-Za-z_{$] || $key =~ ^[\"\'] ]] ||
		die "AGENTRQ_SECRETS_ENCRYPTION_KEY starts with a quote, or has a \$ before a letter, _, { or another \$: compose would change it on its way to agentrq, which could then not read its settings. This kit cannot run a server with that key"
fi

# A server that exists never gets another key: what it stored cannot be read
# with one. pro.env has the key it runs with. Only a standby's may change, to the
# leader's in a new bundle, as its database is the leader's.
had=""
if [ -z "$LEADERS_KEY" ] || [ "$(saved DB)" != follower ] || [ "$(saved PROMOTED)" = yes ]; then
	# In two steps: what stops key_in would be lost inside another $(...).
	had=$(key_in "$DIR/pro.env" "$DIR/pro.env")
	had=$(first "$had")
fi
# database_here: a folder that cannot be read counts, as ls then says so.
database_here() { [ -d "$DATA/postgres" ] && [ -n "$(ls -A "$DATA/postgres" 2>&1)" ]; }
# set_up_here: files or a database of an earlier setup.
set_up_here() { [ -e "$SAVED" ] || [ -e "$SECRETS" ] || [ -e "$DIR/pro.env" ] || database_here; }
from_leader="run this setup.sh on the leader, make a new bundle there (agentrq-rp-pro follower-bundle), and run setup.sh here with --join-bundle-file"
if [ -n "$key" ]; then
	# Which of the two is the leader's, only the leader can say.
	# A change of key stopped between its two files leaves pro.env with the
	# second one. Only secrets.env can say so, never an imported file.
	[ "$had" != "$other" ] || [ -n "$(opt import-secrets)" ] || had=$key
	[ -z "$had" ] || [ "$had" = "$key" ] || [ "$STANDBY" = no ] || [ -n "$LEADERS_KEY" ] ||
		die "this standby has two encryption keys, one given or in $SECRETS and one in $DIR/pro.env. It needs the leader's: $from_leader"
	[ -z "$had" ] || [ "$had" = "$key" ] ||
		die "the encryption key given is not the one this server runs with, which is in $DIR/pro.env. What it stored can be read with its own key only, so nothing is changed. To keep the server, put that key in $SECRETS too, and leave --import-secrets out. Only if its database has been replaced by one with the key given: delete every line with the server's key from $DIR/pro.env, and run this again. To change this server's key, use agentrq-rp-pro rekey instead"
elif [ "$STANDBY" = yes ]; then
	die "a standby takes the leader's encryption key, and there is none here or in a bundle: $from_leader"
elif set_up_here; then
	die "a server was set up here before, and $SECRETS does not have its encryption key. A new key could not read what is stored, so none is made. Put your copy of that file back. With no copy, put its lines back: AGENTRQ_SECRETS_ENCRYPTION_KEY and ROOT_ACCESS_TOKEN (pro.env beside it has them, the second as AGENTRQ_AUTH_ROOT_ACCESS_TOKEN), POSTGRES_PASSWORD (postgres.env), PROMETHEUS_TOKEN (rp.env, as AGENTRQ_PROMETHEUS_TOKEN), and with a standby REPLICATION_PASSWORD (secrets.env there)"
elif [ "$DB" = external ]; then
	v=$(opt postgres-empty)
	if [ -z "$v" ] && interactive; then
		read -r -p "Is the database $PG_DB on $PG_HOST new, with nothing of AgentRQ's in it (yes, no): " v
	fi
	[[ $v =~ ^[Yy]([Ee][Ss])?$ ]] ||
		die "a new encryption key is made only for a new database: say --postgres-empty yes if nothing of AgentRQ's is in $PG_DB on $PG_HOST. If there is, give its secrets with --import-secrets: another key cannot read what is stored there"
fi
# Postgres takes its password when the database is made: another one later only
# locks agentrq out. A standby's two are the leader's.
if [ "$STANDBY" = yes ]; then
	[ -n "${SEC[POSTGRES_PASSWORD]}" ] && [ -n "${SEC[REPLICATION_PASSWORD]}" ] ||
		die "a standby takes the leader's POSTGRES_PASSWORD and REPLICATION_PASSWORD, and $SECRETS lacks one: $from_leader"
elif [ "$DB" != external ] && [ -z "${SEC[POSTGRES_PASSWORD]}" ] && database_here; then
	die "there is a database in $DATA/postgres, and $SECRETS does not have its POSTGRES_PASSWORD. Put your copy of that file back, or that line: a running server has it in $DIR/postgres.env"
fi
# A standby signs in with the one it was given: with another here it would stop
# copying, and nobody would notice before promote. One named for the first time
# now has none yet; without setup.env, nothing says which it is.
if [ "$DB" = leader ] && [ -n "$FOLLOWER_ADDR" ] && [ -z "${SEC[REPLICATION_PASSWORD]}" ] && set_up_here &&
	{ [ -n "$(saved FOLLOWER_ADDR)" ] || [ ! -e "$SAVED" ]; }; then
	die "$SECRETS does not have REPLICATION_PASSWORD, which the standby at $FOLLOWER_ADDR signs in with. Put your copy of that file back, or that line: the standby has it in its own secrets.env. If there is no standby, or it is gone, put a new one there, REPLICATION_PASSWORD=<what openssl rand -hex 20 prints>, and set the standby up from a new bundle"
fi
# The proxy takes a Prometheus token of exactly 32 characters.
[ -z "${SEC[PROMETHEUS_TOKEN]}" ] || [ "${#SEC[PROMETHEUS_TOKEN]}" -eq 32 ] ||
	die "PROMETHEUS_TOKEN must be 32 characters (the proxy refuses another length), not ${#SEC[PROMETHEUS_TOKEN]}"
made=
for kl in JWT_SECRET:48 AGENTRQ_SECRETS_ENCRYPTION_KEY:32 ROOT_ACCESS_TOKEN:40 CLUSTER_SECRET:48 PROMETHEUS_TOKEN:32 POSTGRES_PASSWORD:40 REPLICATION_PASSWORD:40; do
	k=${kl%%:*}
	[ -z "${SEC[$k]}" ] || continue
	# A standby's come from the leader, also when they are missing here.
	case $STANDBY:$k in yes:JWT_SECRET | yes:ROOT_ACCESS_TOKEN) continue ;; esac
	SEC[$k]=$(random "${kl#*:}")
	[ -n "$(secret "$k")" ] || made+=${made:+, }$k
done
if [ -n "$made" ] && set_up_here; then
	say "$SECRETS had no $made: made new. Whatever used an old one needs the new one"
fi
# secret_file KEY FLAG PROMPT: a secret read from a file flag, else the kept
# one, else asked, unechoed.
secret_file() {
	local f
	f=$(opt "$2")
	if [ -n "$f" ]; then
		is_file "$f" || die "--$2: $f $(is_file_why)"
		SEC[$1]=$(first_line "$f")
	fi
	if [ -z "${SEC[$1]}" ] && interactive; then
		read -r -s -p "$3: " "SEC[$1]"
		echo >&2
	fi
}
secret_file S3_ACCESS_KEY s3-access-key-file "S3 access key"
secret_file S3_SECRET_KEY s3-secret-key-file "S3 secret key"
[ -n "${SEC[S3_ACCESS_KEY]}" ] && [ -n "${SEC[S3_SECRET_KEY]}" ] ||
	die "the S3 keys are needed: --s3-access-key-file and --s3-secret-key-file"
if [ -n "$(opt pro-licence-key-file)" ]; then
	secret_file PRO_LICENCE_KEY pro-licence-key-file "agentrq-pro licence key"
fi
[ -z "${SEC[PRO_LICENCE_KEY]}" ] || [ -n "$PRO_LICENCE_EDITION" ] ||
	die "--pro-licence-edition is needed with agentrq-pro's licence key"
if [ "$DB" = external ]; then
	secret_file EXTERNAL_PG_PASSWORD postgres-password-file "Database password"
	[ -n "${SEC[EXTERNAL_PG_PASSWORD]}" ] || die "--postgres-password-file is needed with --db external"
fi
for k in "${!SEC[@]}"; do
	case ${SEC[$k]} in *$'\n'* | *$'\r'*) die "$k holds a line break" ;; esac
done

# The proxy's licence key: a file of its own, which the containers read.
LICENCE_SRC=$(opt licence-key-file)
[ -n "$LICENCE_SRC" ] || [ -z "$BUNDLE_DIR" ] || [ ! -s "$BUNDLE_DIR/licence.key" ] || LICENCE_SRC=$BUNDLE_DIR/licence.key
if [ -z "$LICENCE_SRC" ] && [ ! -s "$DIR/licence.key" ]; then
	ask LICENCE_SRC "The agentrq-rp licence key file" "" is_file licence-key-file
fi
[ -z "$LICENCE_SRC" ] || is_file "$LICENCE_SRC" || die "--licence-key-file: $LICENCE_SRC $(is_file_why)"

ACME_CA_SRC=$(opt acme-ca-certs)
[ -n "$ACME_CA_SRC" ] || [ -z "$BUNDLE_DIR" ] || [ ! -s "$BUNDLE_DIR/acme-ca.pem" ] || ACME_CA_SRC=$BUNDLE_DIR/acme-ca.pem
[ -z "$ACME_CA_SRC" ] || is_file "$ACME_CA_SRC" || die "--acme-ca-certs: $ACME_CA_SRC $(is_file_why)"
PG_CA_SRC=$(opt postgres-ca-file)
# The CA a kit before this one kept for PgBouncer is agentrq-pro's now.
[ -n "$PG_CA_SRC" ] || [ -s "$DIR/db-ca.pem" ] || [ ! -s "$DIR/pgbouncer/ca.crt" ] || PG_CA_SRC=$DIR/pgbouncer/ca.crt
if [ "$DB" = external ] && [ "$PG_TLS" = verify-full ] && [ -z "$PG_CA_SRC" ] && [ ! -s "$DIR/db-ca.pem" ]; then
	die "--postgres-ca-file is needed with --postgres-tls verify-full"
fi
[ -z "$PG_CA_SRC" ] || is_file "$PG_CA_SRC" || die "--postgres-ca-file: $PG_CA_SRC $(is_file_why)"

# ---- the new sign-in
#
# AGENTRQ_AUTHN_ENABLED=true turns agentrq-pro's sign-in add-on on at every
# start; without it the admin page decides. A new server gets it. The first
# start with it moves every account, which is to be backed up first, and
# without a license key only root can sign in: so a server set up before never
# gets it without a yes.

# The server's database as it is, to be kept before the accounts move.
backup_first() {
	local db=postgres
	case $DB in
	external)
		say "  a snapshot, or pg_dump, of the database $PG_DB on $PG_HOST"
		return
		;;
	follower)
		if [ "$(saved PROMOTED)" != yes ]; then
			say "  on the leader, whose database this is (docs/SIGN-IN-UPGRADE.md)"
			return
		fi
		# Promoted, it is the leader, under its own service's name.
		db=postgres-follower
		;;
	esac
	# Compose looks for COMPOSE_FILE's files in the current folder: go there.
	# A dump that fails part way keeps the .part name: it is no backup.
	say "  sudo sh -c 'umask 077; cd \"$DIR\" && f=\"$MOUNT/before-sign-in-\$(date +%F-%H%M).dump\" && docker compose exec -T $db pg_dump -U agentrq -Fc agentrq >\"\$f.part\" && mv \"\$f.part\" \"\$f\" && ls -l \"\$f\"'"
	say "  It ends by listing the file. After an error there is no backup: delete the .part file."
}

# Set up before: anything of an earlier setup here, a leader's bundle, or the
# secrets of a database that exists.
SET_UP_BEFORE=no
if set_up_here || [ -n "$BUNDLE_DIR" ] || [ -n "$(opt import-secrets)" ]; then SET_UP_BEFORE=yes; fi
HAD_SIGN_IN=no
# A line put in by hand may be quoted, or have a comment after it, which compose
# takes off.
line=$(kv "$DIR/pro.env" AGENTRQ_AUTHN_ENABLED)
line=${line%%[[:space:]]#*}
case ${line//[$' \t\r\'"']/} in
1 | t | T | true | TRUE | True) HAD_SIGN_IN=yes ;;
esac

# The flag; else the leader's answer, yes or no, as there is one database; else
# the last answer; else the line someone put in pro.env.
SIGN_IN=$(opt sign-in)
[ -n "$SIGN_IN" ] || SIGN_IN=$(from_bundle SIGN_IN)
[ -n "$SIGN_IN" ] || SIGN_IN=$(saved SIGN_IN)
if [ -z "$SIGN_IN" ] && [ "$HAD_SIGN_IN" = yes ]; then SIGN_IN=yes; fi
[ -n "$SIGN_IN" ] || [ "$SET_UP_BEFORE" = yes ] || SIGN_IN=yes
if [ -z "$SIGN_IN" ]; then
	say "sign-in: this server was set up without the new sign-in (AGENTRQ_AUTHN_ENABLED)."
	say "Its first start with it moves every account, so back up the database first:"
	backup_first
	say "It needs a license key: without one, only root can sign in. See /admin, License,"
	say "and set it there. Read docs/SIGN-IN-UPGRADE.md before you say yes."
	say "From the release built on agentrq v0.31.0, only root can sign in while it is off:"
	say "turn it on before you update to that release, or with it."
	if interactive; then
		read -r -p "Is the database backed up, and the new sign-in to be turned on (yes, no; Enter: not now): " SIGN_IN
		case $SIGN_IN in
		[Yy] | [Yy][Ee][Ss]) SIGN_IN=yes ;;
		[Nn] | [Nn][Oo]) SIGN_IN=no ;;
		esac
	fi
	[ -n "$SIGN_IN" ] || say "sign-in: left as it is. To turn it on later: setup.sh --sign-in yes"
fi
[ -z "$SIGN_IN" ] || is_yesno "$SIGN_IN" || die "--sign-in: $SIGN_IN $(is_yesno_why)"

# ---- the encrypted volume, the first time

# libdevmapper makes the /dev/mapper nodes itself when no udev can: none
# runs, or this is a container, whose udev hears no kernel events.
no_udev() {
	if systemd-detect-virt -c -q 2>/dev/null || ! pgrep -x systemd-udevd >/dev/null; then
		export DM_DISABLE_UDEV=1
	fi
}
# passphrase: 8 groups of 5 from 32 unambiguous letters and digits (200 bits).
passphrase() {
	local s="" out="" i
	while [ "${#s}" -lt 40 ]; do
		s+=$(head -c 256 /dev/urandom | LC_ALL=C tr -dc 'A-HJ-NP-Z2-9')
	done
	for i in 0 5 10 15 20 25 30 35; do out+=${s:i:5}-; done
	printf '%s' "${out%-}"
}
# size_g S: a size such as 40G, 512M or 1T, in whole GiB.
size_g() {
	local n=${1%[GgMmTt]} u=${1: -1}
	[[ $n =~ ^[0-9]+$ ]] || return 1
	case $u in
	[Gg]) echo "$n" ;;
	[Tt]) echo $((n * 1024)) ;;
	[Mm]) echo $((n / 1024)) ;;
	*) return 1 ;;
	esac
}
# format_volume SOURCE PASSPHRASE MAPPER KEYFILE: LUKS2 with the boot unlock,
# ext4, mounted. Each step says when it fails: set -e does not hold in a
# function called as a condition.
format_volume() {
	local src=$1 pass=$2 mapper=$3 keyfile=$4
	printf '%s' "$pass" | cryptsetup luksFormat --type luks2 --batch-mode --label agentrq-rp-pro --key-file=- "$src" || return 1
	case $UNLOCK in
	keyfile)
		install -d -m 0700 "$(dirname "$keyfile")" || return 1
		head -c 4096 /dev/urandom >"$keyfile" || return 1
		chmod 0400 "$keyfile" || return 1
		printf '%s' "$pass" | cryptsetup luksAddKey --batch-mode --key-file=- "$src" "$keyfile" || return 1
		;;
	tpm2)
		# PCR 7, the Secure Boot state: a kernel update keeps it; a firmware
		# or Secure Boot change needs the passphrase once.
		PASSWORD=$pass systemd-cryptenroll --tpm2-device=auto --tpm2-pcrs=7 "$src" || return 1
		;;
	esac
	printf '%s' "$pass" | cryptsetup open --type luks2 --key-file=- "$src" "$mapper" || return 1
	[ -e "/dev/mapper/$mapper" ] || dmsetup mknodes "$mapper" || return 1
	mkfs.ext4 -q -L agentrq-rp-pro "/dev/mapper/$mapper" || return 1
	install -d -m 0755 "$MOUNT" || return 1
	mount -o noatime "/dev/mapper/$mapper" "$MOUNT" || return 1
	chmod 0755 "$MOUNT" || return 1
	install -d -m 0700 "$MOUNT/guard"
}
create_volume() {
	local src made=no pass mapper keyfile=$CONF_DIR/keys/volume.key free size
	mapper=$(opt volume-name)
	mapper=${mapper:-agentrq-rp-pro}
	[[ $mapper =~ ^[a-z][a-z0-9-]{0,40}$ ]] || die "--volume-name: $mapper is not a short lowercase name"
	! dmsetup info "$mapper" >/dev/null 2>&1 || die "--volume-name: /dev/mapper/$mapper exists already"
	no_udev
	if [ -n "$(opt volume-device)" ]; then
		src=$(opt volume-device)
		[ -b "$src" ] || die "--volume-device: $src is not a block device"
		! findmnt -rn -S "$src" >/dev/null || die "--volume-device: $src is mounted"
		if interactive; then
			local a
			read -r -p "Everything on $src will be erased. Type $src to go on: " a
			[ "$a" = "$src" ] || die "not confirmed"
		elif [ "$YES" = no ]; then
			die "--volume-device erases $src: give --yes too"
		fi
		wipefs -a "$src" >/dev/null
	else
		src=$VOLUME_FILE
		[ ! -e "$src" ] || die "$src exists, and no setup names it: move it away, or give another --volume-file"
		[ -d "$(dirname "$src")" ] || install -d -m 0700 "$(dirname "$src")"
		free=$(df -P -BG "$(dirname "$src")" | awk 'NR == 2 { sub("G", "", $4); print $4 }')
		size=$(size_g "$VOLUME_SIZE") || die "--volume-size: $VOLUME_SIZE is not a size such as 40G"
		[ "$size" -ge 1 ] || die "--volume-size: at least 1G"
		[ $((free - size)) -ge 2 ] || die "a ${size}G volume would leave less than 2G free in $(dirname "$src") (${free}G free): give a smaller --volume-size"
		say "creating $src (${size}G)"
		fallocate -l "${size}G" "$src" 2>/dev/null || truncate -s "${size}G" "$src"
		chmod 0600 "$src"
		made=yes
	fi
	install -d -m 0755 "$CONF_DIR"
	pass=$(passphrase)
	if ! format_volume "$src" "$pass" "$mapper" "$keyfile"; then
		umount "$MOUNT" 2>/dev/null || true
		cryptsetup close "$mapper" 2>/dev/null || true
		[ "$made" = no ] || rm -f "$src"
		[ "$UNLOCK" != keyfile ] || rm -f "$keyfile"
		die "could not make the encrypted volume (above); nothing of it is left: fix that, and run setup.sh again"
	fi
	{
		echo "# Written by setup.sh: where the encrypted volume is, and how it unlocks."
		echo "# No secret here."
		echo "SOURCE=$src"
		echo "MAPPER=$mapper"
		echo "MOUNT=$MOUNT"
		echo "UNLOCK=$UNLOCK"
		echo "KEYFILE=$keyfile"
		echo "STATE_DIRS=docker containerd"
	} >"$VOLUME_CONF.new"
	chmod 0644 "$VOLUME_CONF.new"
	mv -f "$VOLUME_CONF.new" "$VOLUME_CONF"
	install -m 0755 "$HERE/volume.sh" "$VOLUME_BIN"
	cat >&2 <<EOF

  ==========================================================================
  The encrypted volume's recovery passphrase, shown this once and stored
  nowhere. Write it down and keep it offline: without it, a lost keyfile or
  a TPM that refuses means the data is gone.

      $pass

  It opens the volume by hand: cryptsetup open $src $mapper
  ==========================================================================

EOF
	pass=""
	if interactive; then
		read -r -p "Press Enter once it is written down. " _
	fi
}

# ---- the tuning

# host_tuning: key|target|why, for what only the host can set: the limits no
# container can raise, and Docker's connection tracking.
host_tuning() {
	echo "fs.nr_open|$NOFILE|the most open files one process may ask for: at least the containers' limit"
	echo "fs.file-max|$((NOFILE * 4))|open files on the whole host: room for every container at its limit"
	if [ -r /proc/sys/net/netfilter/nf_conntrack_max ]; then
		echo "net.netfilter.nf_conntrack_max|524288|Docker's NAT tracks every connection to a published port: room for 250,000 at once"
	fi
}
# container_tuning: key|value|why, for the agentrq-rp-pro container's own
# network namespace. It is on a bridge, so that agentrq-pro's ports stay
# unpublished, and the host's TCP settings never reach it.
container_tuning() {
	cat <<'TUNING'
net.core.somaxconn|8192|the accept queue: after a restart every client reconnects at once (default 4096)
net.ipv4.tcp_max_syn_backlog|8192|the half-open connections such a burst queues (default 128 to 4096, by memory)
net.ipv4.ip_local_port_range|10240 65535|the proxy dials agentrq-pro on loopback for each stream: 55,000 source ports, not 28,000; every port the container listens on is under 10240
net.ipv4.tcp_tw_reuse|1|reuse TIME-WAIT ports for new outgoing connections, to agentrq-pro and Postgres
net.ipv4.tcp_fin_timeout|15|free a closed stream's FIN-WAIT-2 socket after 15 s, not 60
net.ipv4.tcp_keepalive_time|120|the first keepalive probe after 120 s idle, under the proxy's 150 s idle limit (default 7200)
net.ipv4.tcp_keepalive_intvl|15|then one every 15 s (default 75)
net.ipv4.tcp_keepalive_probes|4|and a dead client dropped after 4 unanswered (default 9)
net.ipv4.tcp_rmem|4096 131072 6291456|receive buffers: the most autotuning may grow a busy stream to
TUNING
}
sysctl_now() {
	local v
	v=$(cat "/proc/sys/${1//.//}" 2>/dev/null) || return 0
	printf '%s' "${v//$'\t'/ }"
}
# host_rows: key|now|value|kept|why. A limit is only ever raised: kept when
# the host had at least the target before the first tuning (recorded in
# TUNING_PREVIOUS), and then left as it is.
host_rows() {
	local k t why now before
	while IFS='|' read -r k t why; do
		now=$(sysctl_now "$k")
		before=$(kv "$TUNING_PREVIOUS" "$k")
		[ -n "$before" ] || before=$now
		if [ -n "$before" ] && [ "$before" -ge "$t" ] 2>/dev/null; then
			printf '%s|%s|%s|yes|%s\n' "$k" "$now" "$before" "$why"
		else
			printf '%s|%s|%s|no|%s\n' "$k" "$now" "$t" "$why"
		fi
	done < <(host_tuning)
}
show_tuning() {
	local k now v kept why
	printf '  %-34s %-22s %s\n' "on the host" now "will be" >&2
	while IFS='|' read -r k now v kept why; do
		printf '  %-34s %-22s %s\n' "$k" "${now:--}" "$([ "$kept" = yes ] && echo "kept: the host has as much" || echo "$v")" >&2
	done < <(host_rows)
	printf '  %s\n' "in the agentrq-rp-pro container" >&2
	while IFS='|' read -r k v why; do
		printf '  %-34s %-22s %s\n' "$k" "(kernel default)" "$v" >&2
	done < <(container_tuning)
	echo >&2
}
# apply_host_tuning: the drop-in, with the host's values before the first
# tuning recorded once, so that --no-tuning can put them back.
apply_host_tuning() {
	local k now v kept why failed
	mkdir -p "$(dirname "$SYSCTL_FILE")" "$(dirname "$TUNING_PREVIOUS")"
	if [ ! -f "$TUNING_PREVIOUS" ]; then
		{
			echo "# Written by setup.sh: the host's values before its first tuning."
			while IFS='|' read -r k now v kept why; do
				[ -z "$now" ] || printf '%s=%s\n' "$k" "$now"
			done < <(host_rows)
		} | writef "$TUNING_PREVIOUS" 0644
	fi
	{
		echo "# Written by setup.sh for agentrq-rp-pro: many open connections. A limit is"
		echo "# only ever raised. setup.sh --no-tuning removes this file and puts back"
		echo "# what the host had ($TUNING_PREVIOUS). The container's own TCP"
		echo "# settings are in tuning.yaml, beside compose.yaml."
		while IFS='|' read -r k now v kept why; do
			if [ "$kept" = yes ]; then
				printf '\n# kept as the host has it (%s): %s\n' "$now" "$k"
			else
				printf '\n# %s\n%s = %s\n' "$why" "$k" "$v"
			fi
		done < <(host_rows)
	} | writef "$SYSCTL_FILE" 0644
	[ -z "$RENDER" ] || return 0
	failed=$(sysctl -q -p "$SYSCTL_FILE" 2>&1 >/dev/null || true)
	[ -z "$failed" ] || say "tuning: not all applied here (a container cannot set host-wide values): $failed"
}
undo_host_tuning() {
	[ -f "$SYSCTL_FILE" ] || [ -f "$TUNING_PREVIOUS" ] || return 0
	local line
	if [ -z "$RENDER" ] && [ -f "$TUNING_PREVIOUS" ]; then
		while IFS= read -r line; do
			case $line in '#'* | '') continue ;; esac
			sysctl -q -w "$line" >/dev/null 2>&1 || say "tuning: could not put back $line"
		done <"$TUNING_PREVIOUS"
	fi
	rm -f "$SYSCTL_FILE" "$TUNING_PREVIOUS"
	say "tuning: undone, the host's earlier values put back"
}

# ---- the firewall

# ssh_session_port: the port this SSH session came in on, from the nearest
# process above with SSH_CONNECTION (sudo drops it from its own
# environment); nothing when it is not over SSH.
ssh_session_port() {
	local pid=$$ n=0 c
	while [ "$pid" -gt 1 ] 2>/dev/null && [ "$n" -lt 40 ]; do
		c=$(tr '\0' '\n' <"/proc/$pid/environ" 2>/dev/null | sed -n 's/^SSH_CONNECTION=//p' | head -n 1)
		if [ -n "$c" ]; then
			awk '{ print $4 }' <<<"$c"
			return 0
		fi
		pid=$(awk '$1 == "PPid:" { print $2 }' "/proc/$pid/status" 2>/dev/null)
		n=$((n + 1))
	done
}
# ssh_ports: every port SSH may come in on, one a line: what sshd and its
# socket listen on, and this session's; 22 when nothing says.
ssh_ports() {
	{
		sshd -T 2>/dev/null | awk '$1 == "port" { print $2 }'
		systemctl show -p Listen --value ssh.socket 2>/dev/null | grep -oE '[0-9]+ \(Stream\)' | cut -d' ' -f1
		ssh_session_port
	} | grep -E '^[0-9]+$' | sort -un | grep . || echo 22
}
# firewall_rules: port/proto|why, for every way in. The why is ufw's rule
# comment, which refuses a quote.
firewall_rules() {
	local p
	for p in $(ssh_ports); do echo "$p/tcp|SSH"; done
	echo "80/tcp|HTTP-01 challenges, and the redirect to https"
	echo "443/tcp|https"
}
# firewall: ufw on, with SSH, 80 and 443 in. An active ufw keeps its rules;
# these are added. Docker publishes 80 and 443 (and a leader's 5432, on its
# private address, for its follower) through its own rules, ahead of ufw's:
# agentrq-pro's ports are never published, so nothing else gets in.
firewall() {
	[ "$FIREWALL" = yes ] || return 0
	local rule why
	if [ -n "$RENDER" ]; then
		install -d -m 0755 "$RENDER/host"
		firewall_rules | writef "$RENDER/host/firewall.rules" 0644
		return 0
	fi
	if ! command -v ufw >/dev/null; then
		say "installing ufw"
		DEBIAN_FRONTEND=noninteractive apt-get install -y -qq ufw >/dev/null || die "apt-get could not install ufw"
	fi
	if grep -q '^Status: active' <<<"$(ufw status 2>/dev/null)"; then
		say "firewall: ufw is already on; adding SSH, 80 and 443 to its rules"
	else
		ufw default deny incoming >/dev/null
		ufw default allow outgoing >/dev/null
	fi
	while IFS='|' read -r rule why; do
		ufw allow "$rule" comment "agentrq-rp-pro: $why" >/dev/null
	done < <(firewall_rules)
	ufw --force enable >/dev/null
	say "firewall: on, in: $(firewall_rules | cut -d'|' -f1 | paste -sd' ' -)"
}

# ---- what will happen, and the go-ahead

VOLUME_FILE="" VOLUME_SIZE=""
if [ -z "$RENDER" ] && [ ! -f "$VOLUME_CONF" ] && [ -z "$(opt volume-device)" ]; then
	ask VOLUME_FILE "The encrypted volume's file" /agentrq-rp-pro.img is_abs
	[ ! -e "$VOLUME_FILE" ] || die "$VOLUME_FILE exists, and no setup names it: move it away, or give another --volume-file"
	d=$(dirname "$VOLUME_FILE")
	while [ ! -d "$d" ]; do d=$(dirname "$d"); done
	free=$(df -P -BG "$d" | awk 'NR == 2 { sub("G", "", $4); print $4 }')
	size=$((free * 40 / 100))
	[ "$size" -ge 10 ] || size=10
	[ "$size" -le 200 ] || size=200
	ask VOLUME_SIZE "Its size (${free}G free in $d)" "${size}G" is_size
fi
if interactive; then
	{
		echo
		echo "  This host:      database $DB${LEADER:+, following $LEADER}${FOLLOWER_ADDR:+, followed by $FOLLOWER_ADDR}"
		echo "  Serves:         https://${REGION:+$REGION.}app.$DOMAIN, with a certificate from $ACME_DIRECTORY"
		echo "  Image:          $IMAGE"
		echo "  Mounted on:     $MOUNT"
		if [ -n "$RENDER" ]; then
			echo "  Volume:         none (--render)"
		elif [ -f "$VOLUME_CONF" ]; then
			echo "  Volume:         the one set up before ($(kv "$VOLUME_CONF" SOURCE))"
		elif [ -n "$(opt volume-device)" ]; then
			echo "  Volume:         $(opt volume-device), ERASED, unlocked by $UNLOCK"
		else
			echo "  Volume:         $VOLUME_FILE, $VOLUME_SIZE, unlocked by $UNLOCK"
		fi
		echo "  Open files:     $NOFILE per container"
		echo "  Docker group:   ${OPERATOR:-nobody added}"
		if [ "$SIGN_IN" = yes ]; then
			echo "  Sign-in:        the new one, on at every start"
		else
			echo "  Sign-in:        as the admin page has it"
		fi
		echo "  Tuning:         $TUNING"
		if [ "$FIREWALL" = yes ]; then
			echo "  Firewall:       ufw on; in: $(firewall_rules | cut -d'|' -f1 | paste -sd' ' -)"
		else
			echo "  Firewall:       ufw left as it is"
		fi
		echo
	} >&2
	[ "$TUNING" = no ] || show_tuning
	read -r -p "Go on? [y/N] " a
	[[ $a =~ ^[Yy] ]] || die "stopped; nothing else changed"
fi

if [ -z "$RENDER" ] && [ ! -f "$VOLUME_CONF" ]; then
	create_volume
fi

# image_reads_key DONE: stops, saying DONE, when the image is one that would
# start without its key: agentrq-pro before v0.4.5 knows no line written here.
# One that cannot be looked into stops only a run that would start it.
image_reads_key() {
	local rc=0
	"$HERE/ctl.sh" reads-key "$IMAGE" || rc=$?
	case $rc in
	0) ;;
	3) die "run setup.sh again with a newer image than that (--image). $1" ;;
	*)
		[ "$START" = no ] || [ "$STANDBY" = yes ] ||
			die "docker could not look into the image $IMAGE (above): check its name, and that it can be pulled. $1"
		say "docker could not look into the image $IMAGE (above). It has to be agentrq-pro v0.4.5 or later"
		;;
	esac
}
# Before a file is written: the server here goes on with those it has. Where
# Docker does not run yet, only before the start.
looked=
if [ -z "$RENDER" ] && [ -e "$DIR/pro.env" ] && docker info >/dev/null 2>&1; then
	image_reads_key "Nothing was changed"
	looked=yes
fi

# ---- writing

# writef FILE MODE [OWNER]: stdin into FILE, atomically. Owners are set
# only as root, outside --render.
writef() {
	local f=$1 mode=$2 owner=${3:-} tmp
	tmp=$(mktemp "$f.XXXXXX")
	cat >"$tmp"
	chmod "$mode" "$tmp"
	[ -z "$owner" ] || [ -n "$RENDER" ] || chown "$owner" "$tmp"
	mv -f "$tmp" "$f"
}
envline() { printf '%s=%s\n' "$1" "$2"; }

# Readable folders, so the containers' users reach the files in them; each
# file says who reads it.
mkdir -p "$DIR" "$DIR/pg"
chmod 0755 "$DIR" "$DIR/pg"
lock

# Another look, for what holds no lock: an older kit's scripts, or an editor.
[ "$(keys_now)" = "$seen" ] ||
	die "$SECRETS or $DIR/pro.env changed while this ran, by another run or by hand. Neither was written: run setup.sh again"
# Until the image was looked into, the unit does not start it at boot either.
if [ -z "$RENDER" ] && [ -z "$looked" ]; then
	systemctl disable agentrq-rp-pro.service >/dev/null 2>&1 || true
fi

# keys_of FILE: every key in it, under any name, one a line.
keys_of() {
	local line v
	while IFS= read -r line || [ -n "$line" ]; do
		case $line in AGENTRQ_SECRETS_ENCRYPTION_*=* | WORKSPACE_TOKEN_KEY=* | AGENTRQ_AUTH_WORKSPACE_TOKEN_KEY=*) ;; *) continue ;; esac
		v=$(as_compose "${line#*=}")
		printf '%s\n%s\n' "$(first "$v")" "$(second "$v")"
	done <"$1"
}
# A key that is no longer wanted here, as on a standby given another bundle, is
# kept in old-keys.env: its database may still need it.
keep_dropped() {
	local f v text="" added="" old=$DIR/old-keys.env
	[ ! -e "$old" ] || text=$(<"$old")$'\n'
	for f in "$SECRETS" "$DIR/pro.env"; do
		[ -f "$f" ] || continue
		while IFS= read -r v; do
			[ -n "$v" ] && [ "$v" != "$key" ] && [ "$v" != "$other" ] || continue
			[[ $'\n'$text != *$'\n'"AGENTRQ_SECRETS_ENCRYPTION_KEY=$v"$'\n'* ]] || continue
			text+="# a key setup.sh took off this server on $(date -u +%F):"$'\n'
			text+="AGENTRQ_SECRETS_ENCRYPTION_KEY=$v"$'\n'
			added=yes
		done < <(keys_of "$f")
	done
	[ -n "$added" ] || return 0
	printf '%s' "$text" | writef "$old" 0600
	say "an encryption key this server had is no longer on it: it is kept in $old"
}
keep_dropped

# The secrets first: a run cut short after them finds its key again.
{
	echo "# Written by setup.sh: the deployment's secrets. Keep a copy somewhere safe:"
	echo "# AGENTRQ_SECRETS_ENCRYPTION_KEY encrypts agentrq's settings in the database."
	echo "# Change it with \`agentrq-rp-pro rekey\` (deploy/README.md), never by editing it"
	echo "# here."
	for k in "${!SEC[@]}"; do
		[ -z "${SEC[$k]}" ] || envline "$k" "${SEC[$k]}"
	done | sort
} | writef "$SECRETS" 0600
{
	echo "# Written by setup.sh: what it was told. Secrets are in secrets.env."
	for k in DB DOMAIN REGION REGION_HOME IMAGE PUBLIC_BIND NOFILE TUNING OPERATOR FIREWALL S3_ENDPOINT S3_REGION S3_BUCKET S3_PATH_STYLE S3_PUBLIC_URL ADMIN_EMAIL ACME_DIRECTORY PRO_LICENCE_EDITION SIGN_IN ADDR FOLLOWER_ADDR LEADER PG_HOST PG_PORT PG_USER PG_DB PG_TLS; do
		envline "$k" "${!k}"
	done
	[ "$(saved PROMOTED)" != yes ] || envline PROMOTED yes
} | writef "$SAVED" 0600

if [ -n "$LICENCE_SRC" ]; then
	first_line "$LICENCE_SRC" | writef "$DIR/licence.key" 0640 "0:$APP_UID"
fi
if [ -n "$ACME_CA_SRC" ]; then
	writef "$DIR/acme-ca.pem" 0644 <"$ACME_CA_SRC"
elif [ ! -f "$DIR/acme-ca.pem" ]; then
	: | writef "$DIR/acme-ca.pem" 0644
fi
# The CA agentrq-pro checks an external database's certificate against;
# empty, and unread, when there is none.
if [ -n "$PG_CA_SRC" ]; then
	writef "$DIR/db-ca.pem" 0644 <"$PG_CA_SRC"
elif [ ! -f "$DIR/db-ca.pem" ]; then
	: | writef "$DIR/db-ca.pem" 0644
fi

# What runs here, and the files compose reads.
case $DB in
leader) profiles=leader,app ;;
follower)
	# agentrq-rp-pro only once promoted: ctl.sh promote adds it.
	if [ "$(saved PROMOTED)" = yes ]; then profiles=follower,app; else profiles=follower; fi
	;;
external) profiles=app ;;
esac
compose_files=compose.yaml
[ -z "$FOLLOWER_ADDR" ] || compose_files=$compose_files:db-publish.yaml
[ "$TUNING" = no ] || compose_files=$compose_files:tuning.yaml
{
	echo "# Written by setup.sh: what compose reads; no secret."
	envline COMPOSE_PROJECT_NAME agentrq
	envline COMPOSE_PROFILES "$profiles"
	envline COMPOSE_FILE "$compose_files"
	envline RP_PRO_IMAGE "$IMAGE"
	envline POSTGRES_IMAGE "$POSTGRES_IMAGE"
	envline DATA_DIR "$DATA"
	envline PUBLIC_BIND "$PUBLIC_BIND"
	envline NOFILE "$NOFILE"
} | writef "$DIR/.env" 0644
install -m 0644 "$HERE/compose.yaml" "$DIR/compose.yaml"
install -m 0755 "$HERE/ctl.sh" "$DIR/ctl.sh"
if [ -n "$FOLLOWER_ADDR" ]; then
	{
		echo "# Written by setup.sh: the follower at $FOLLOWER_ADDR replicates from here."
		echo "services:"
		echo "  postgres:"
		echo "    ports:"
		echo "      - \"$ADDR:5432:5432\""
	} | writef "$DIR/db-publish.yaml" 0644
else
	rm -f "$DIR/db-publish.yaml"
fi
if [ "$TUNING" = yes ]; then
	{
		echo "# Written by setup.sh: the agentrq-rp-pro container's own TCP settings, for"
		echo "# many open connections (deploy/README.md, \"Tuning\"). setup.sh --no-tuning"
		echo "# removes it."
		echo "services:"
		echo "  app:"
		echo "    sysctls:"
		while IFS='|' read -r k v why; do
			printf '      # %s\n      %s: "%s"\n' "$why" "$k" "$v"
		done < <(container_tuning)
	} | writef "$DIR/tuning.yaml" 0644
	apply_host_tuning
else
	rm -f "$DIR/tuning.yaml"
	undo_host_tuning
fi

# The proxy's environment. The proxy keeps every AGENTRQ_RP_ variable to
# itself; the rest reach agentrq-pro too, as AGENTRQ_CLUSTER_SECRET and
# AGENTRQ_PROMETHEUS_TOKEN must.
path_style=true
[ "$S3_PATH_STYLE" = on ] || path_style=false
{
	envline AGENTRQ_RP_DOMAIN "$DOMAIN"
	if [ -n "$REGION" ]; then
		envline AGENTRQ_RP_REGION "$REGION"
		envline AGENTRQ_RP_REGION_HOME "$([ "$REGION_HOME" = yes ] && echo true || echo false)"
	fi
	envline AGENTRQ_RP_PUBLIC_ADDR :443
	envline AGENTRQ_RP_HTTP_ADDR :80
	envline AGENTRQ_RP_LICENSE_KEY_FILE /run/agentrq/licence.key
	envline AGENTRQ_RP_CERT_SOURCE "s3://$S3_BUCKET"
	envline AGENTRQ_RP_S3_ENDPOINT "$S3_ENDPOINT"
	envline AGENTRQ_RP_S3_REGION "$S3_REGION"
	envline AGENTRQ_RP_S3_PATH_STYLE "$path_style"
	envline AGENTRQ_RP_S3_ACCESS_KEY_ID "${SEC[S3_ACCESS_KEY]}"
	envline AGENTRQ_RP_S3_SECRET_ACCESS_KEY "${SEC[S3_SECRET_KEY]}"
	envline AGENTRQ_CLUSTER_SECRET "${SEC[CLUSTER_SECRET]}"
	envline AGENTRQ_PROMETHEUS_TOKEN "${SEC[PROMETHEUS_TOKEN]}"
} | writef "$DIR/rp.env" 0600
{
	envline AGENTRQ_RP_ACME_EMAIL "$ADMIN_EMAIL"
	envline AGENTRQ_RP_ACME_DIRECTORY "$ACME_DIRECTORY"
	[ ! -s "$DIR/acme-ca.pem" ] || envline AGENTRQ_RP_ACME_CA_CERTS /run/agentrq/acme-ca.pem
} | writef "$DIR/cert.env" 0600

# agentrq-pro's environment. The proxy sets PORT, cluster mode, its
# addresses, SSL off, the trusted proxy and the domain, and refuses
# another value for any of them: none is here.
pg_password=${SEC[POSTGRES_PASSWORD]}
[ "$DB" != external ] || pg_password=${SEC[EXTERNAL_PG_PASSWORD]}
pg_host=db pg_port=5432
[ "$DB" != external ] || pg_host=$PG_HOST pg_port=$PG_PORT
{
	envline ENV production
	[ -n "$REGION" ] || envline AGENTRQ_BASE_URL "https://app.$DOMAIN"
	envline AGENTRQ_COOKIE_SECURE true
	envline AGENTRQ_STORAGE_DIR /_storage
	envline AGENTRQ_AUTH_JWT_SECRET "${SEC[JWT_SECRET]}"
	envline AGENTRQ_SECRETS_ENCRYPTION_KEY "${SEC[AGENTRQ_SECRETS_ENCRYPTION_KEY]}"
	envline AGENTRQ_AUTH_ROOT_ACCESS_TOKEN "${SEC[ROOT_ACCESS_TOKEN]}"
	envline AGENTRQ_AUTH_ROOT_LOGIN_ENABLED true
	[ "$SIGN_IN" != yes ] || envline AGENTRQ_AUTHN_ENABLED true
	envline AGENTRQ_PROMETHEUS_ENABLED true
	envline AGENTRQ_SQLITE_ENABLED false
	envline AGENTRQ_POSTGRES_ENABLED true
	envline AGENTRQ_POSTGRES_HOST "$pg_host"
	envline AGENTRQ_POSTGRES_PORT "$pg_port"
	envline AGENTRQ_POSTGRES_USER "$PG_USER"
	envline AGENTRQ_POSTGRES_PASSWORD "$pg_password"
	envline AGENTRQ_POSTGRES_DBNAME "$PG_DB"
	# TLS to an external database: agentrq-pro's own, checked against
	# db-ca.pem when there is one (with require, that makes it verify-ca).
	if [ "$DB" = external ] && [ "$PG_TLS" != off ]; then
		envline AGENTRQ_POSTGRES_SSL_MODE "$PG_TLS"
		[ ! -s "$DIR/db-ca.pem" ] || envline AGENTRQ_POSTGRES_SSL_ROOT_CERT /run/agentrq/db-ca.pem
	fi
	envline AGENTRQ_S3_ENDPOINT "$S3_ENDPOINT"
	envline AGENTRQ_S3_REGION "$S3_REGION"
	envline AGENTRQ_S3_BUCKET "$S3_BUCKET"
	envline AGENTRQ_S3_ACCESS_KEY "${SEC[S3_ACCESS_KEY]}"
	envline AGENTRQ_S3_SECRET_ACCESS_KEY "${SEC[S3_SECRET_KEY]}"
	[ -z "$S3_PUBLIC_URL" ] || envline AGENTRQ_S3_PUBLIC_URL "$S3_PUBLIC_URL"
	for s in SKILLS ARTIFACTS PANO HOOKS; do envline "AGENTRQ_${s}_STORAGE" s3; done
	if [ -n "${SEC[PRO_LICENCE_KEY]}" ]; then
		envline AGENTRQ_LICENSE_EDITION "$PRO_LICENCE_EDITION"
		envline AGENTRQ_LICENSE_KEY "${SEC[PRO_LICENCE_KEY]}"
	fi
} | writef "$DIR/pro.env" 0600

# The database here.
if [ "$DB" = leader ] || [ "$DB" = follower ]; then
	{
		envline POSTGRES_USER agentrq
		envline POSTGRES_PASSWORD "${SEC[POSTGRES_PASSWORD]}"
		envline POSTGRES_DB agentrq
		if [ "$DB" = follower ]; then
			envline LEADER "$LEADER"
			envline REPLICATION_PASSWORD "${SEC[REPLICATION_PASSWORD]}"
		fi
	} | writef "$DIR/postgres.env" 0600
	{
		echo "# Written by setup.sh."
		echo "# TYPE   DATABASE     USER        ADDRESS            METHOD"
		echo "local    all          all                            trust"
		echo "host     all          all         127.0.0.1/32       scram-sha-256"
		echo "host     all          agentrq     samenet            scram-sha-256"
		[ -z "$FOLLOWER_ADDR" ] || echo "hostssl  replication  replicator  $FOLLOWER_ADDR/32 scram-sha-256"
	} | writef "$DIR/pg/pg_hba.conf" 0644
	# The server's TLS certificate, made once: a follower checks the
	# leader's against the copy in its bundle.
	if [ ! -s "$DIR/pg/server.crt" ] || [ ! -s "$DIR/pg/server.key" ]; then
		command -v openssl >/dev/null || die "openssl is needed, for the database's certificate"
		openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 3650 \
			-subj "/CN=${ADDR:-agentrq-db}" -keyout "$DIR/pg/server.key.new" -out "$DIR/pg/server.crt.new" 2>/dev/null ||
			die "openssl could not make the database's certificate"
		chmod 0600 "$DIR/pg/server.key.new"
		chmod 0644 "$DIR/pg/server.crt.new"
		[ -n "$RENDER" ] || chown "$PG_UID:$PG_UID" "$DIR/pg/server.key.new"
		mv -f "$DIR/pg/server.key.new" "$DIR/pg/server.key"
		mv -f "$DIR/pg/server.crt.new" "$DIR/pg/server.crt"
	fi
	if [ "$DB" = follower ]; then
		[ -z "$BUNDLE_DIR" ] || install -m 0644 "$BUNDLE_DIR/server.crt" "$DIR/pg/leader.crt"
		install -m 0644 "$HERE/follower-entrypoint.sh" "$DIR/pg/follower-entrypoint.sh"
	fi
	mkdir -p "$DATA/postgres"
	chmod 0700 "$DATA" "$DATA/postgres"
	[ -n "$RENDER" ] || chown "$PG_UID:$PG_UID" "$DATA/postgres"
else
	rm -f "$DIR/postgres.env"
fi

# PgBouncer, which kits before this one ran for TLS to an external database,
# with that database's password: agentrq-pro does TLS itself now.
rm -rf "$DIR/pgbouncer"

say "wrote $DIR (database: $DB, profiles: $profiles)"
# standby_code: on a standby that now has both keys of a change on the leader,
# what \`ctl.sh rekey\` there waits for. It tells nothing about the key.
standby_code() {
	[ "$STANDBY" = yes ] && [ -n "$other" ] || return 0
	if [ -z "$RENDER" ] && ! "$DIR/ctl.sh" can-rekey; then
		say "this standby has both keys, but its image ($IMAGE) could not be shown to read two (see above). Put that right, with --image if it is an older one, run this again, and take the code it then ends with to the leader"
		return 0
	fi
	local sum
	sum=$(printf '%s' "$key" | sha256sum)
	say "this standby has both keys of a change on the leader. There: sudo agentrq-rp-pro rekey --standby-ready ${sum:0:8}"
}
if [ "$SET_UP_BEFORE" = yes ] && [ -n "$(opt pro-licence-key-file)" ]; then
	say "license: a server that has started before keeps the license it has, and does not read this one: set it on /admin, License, then restart"
fi
if [ "$SIGN_IN" = yes ] && [ "$HAD_SIGN_IN" = no ]; then
	if [ "$SET_UP_BEFORE" = yes ]; then
		say "sign-in: turned on (AGENTRQ_AUTHN_ENABLED=true). The first start of a version that has it moves every account: the database is to be backed up before it"
	fi
	if [ "$SET_UP_BEFORE" = yes ] || [ -z "${SEC[PRO_LICENCE_KEY]}" ]; then
		say "sign-in: it needs a license key: until /admin, License, has one, set there and followed by a restart, only root can sign in"
	fi
elif [ "$SIGN_IN" = no ] && [ "$HAD_SIGN_IN" = yes ]; then
	say "sign-in: AGENTRQ_AUTHN_ENABLED is gone, so the admin page decides. Once the accounts have moved, and always from the release built on agentrq v0.31.0, only root can sign in while the add-on is off"
elif [ "$SIGN_IN" = no ]; then
	say "sign-in: left to the admin page. From the release built on agentrq v0.31.0, only root can sign in while the add-on is off"
fi
if [ -n "$RENDER" ]; then
	rm -f "$RENDER/host/firewall.rules"
	firewall
	standby_code
	exit 0
fi

# ---- the host: boot order, and Docker's state on the volume

units() {
	local src_dir
	src_dir=$(dirname "$(kv "$VOLUME_CONF" SOURCE)")
	writef "$UNIT_DIR/agentrq-rp-pro-volume.service" 0644 <<EOF
# Written by setup.sh: unlocks and mounts agentrq-rp-pro's encrypted volume
# (TPM2 or the keyfile, never a prompt), and binds Docker's state onto it.
# Docker and agentrq-rp-pro start only after it.
[Unit]
Description=agentrq-rp-pro encrypted volume
RequiresMountsFor=$src_dir $CONF_DIR
After=local-fs.target
Before=docker.service containerd.service agentrq-rp-pro.service
# No start limit: while it cannot open (no keyfile, a TPM that refuses),
# docker.socket asks for it on every connection, and a limit reached then
# would refuse the start that follows the fix.
StartLimitIntervalSec=0

[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=$VOLUME_BIN open
ExecStop=$VOLUME_BIN close
TimeoutStartSec=5min

[Install]
WantedBy=multi-user.target
EOF
	writef "$UNIT_DIR/agentrq-rp-pro.service" 0644 <<EOF
# Written by setup.sh: the containers up once the volume is open and Docker
# runs; stopped before either goes.
[Unit]
Description=agentrq-rp-pro
Requires=agentrq-rp-pro-volume.service docker.service
After=agentrq-rp-pro-volume.service docker.service network-online.target
Wants=network-online.target

[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=$DIR/ctl.sh up
ExecStop=$DIR/ctl.sh stop
TimeoutStartSec=15min
TimeoutStopSec=3min

[Install]
WantedBy=multi-user.target
EOF
	local svc
	for svc in docker containerd; do
		install -d -m 0755 "$UNIT_DIR/$svc.service.d"
		writef "$UNIT_DIR/$svc.service.d/10-agentrq-rp-pro.conf" 0644 <<EOF
# Written by setup.sh: $svc keeps its state on agentrq-rp-pro's encrypted
# volume, so it never starts before it, nor on the bare disk.
[Unit]
Requires=agentrq-rp-pro-volume.service
After=agentrq-rp-pro-volume.service

[Service]
ExecStartPre=$VOLUME_BIN check-bind $svc
LimitNOFILE=$NOFILE
EOF
	done
	writef "$UNIT_DIR/containerd.service.d/20-agentrq-memory.conf" 0644 <<EOF
# Written by setup.sh: for each health check, containerd's shim writes the
# container's environment, with every secret in it, to a file in the folder for
# temporary files, and deletes it. In memory, not in /tmp, which is on the disk
# that is not encrypted. Kept over a restart of containerd, which its shims
# outlive.
[Service]
RuntimeDirectory=${CONTAINERD_TMP#/run/}
RuntimeDirectoryMode=0700
RuntimeDirectoryPreserve=yes
Environment=TMPDIR=$CONTAINERD_TMP
EOF
	ln -sfn "$DIR/ctl.sh" /usr/local/sbin/agentrq-rp-pro
	systemctl daemon-reload
	systemctl enable agentrq-rp-pro-volume.service >/dev/null 2>&1
}

# tmp_in_memory: containerd and its shims, those that run, have their folder for
# temporary files in memory. Each keeps the one it started with.
tmp_in_memory() {
	local pid
	for pid in $(pgrep --ns $$ --nslist pid -x 'containerd(-shim)?'); do
		grep -qzx "TMPDIR=$CONTAINERD_TMP" "/proc/$pid/environ" 2>/dev/null || [ ! -e "/proc/$pid" ] || return 1
	done
}

# Docker's state onto the volume, once: a container's environment, secrets
# included, is written there. The copies on the host's disk are left, unused.
docker_state() {
	local d move=no
	for d in docker containerd; do [ -d "$MOUNT/$d" ] || move=yes; done
	if [ "$move" = yes ]; then
		say "moving Docker's state onto the encrypted volume (Docker stops for it)"
		systemctl stop docker.socket docker.service containerd.service 2>/dev/null || true
		for d in docker containerd; do
			[ ! -d "$MOUNT/$d" ] || continue
			rm -rf "$MOUNT/$d.part"
			install -d -m 0710 "$MOUNT/$d.part"
			[ ! -d "/var/lib/$d" ] || cp -a "/var/lib/$d/." "$MOUNT/$d.part/"
			mv "$MOUNT/$d.part" "$MOUNT/$d"
		done
	fi
	if ! "$VOLUME_BIN" check-bind docker 2>/dev/null || ! "$VOLUME_BIN" check-bind containerd 2>/dev/null; then
		systemctl stop docker.socket docker.service containerd.service 2>/dev/null || true
	fi
	# A new open-files limit reaches Docker only when it starts again.
	local pid
	pid=$(systemctl show -p MainPID --value docker.service 2>/dev/null || true)
	if [ "${pid:-0}" != 0 ] && [ "$(awk '$1 == "Max" && $2 == "open" { print $4 }' "/proc/$pid/limits" 2>/dev/null)" != "$NOFILE" ]; then
		say "Docker restarts, for its open-files limit of $NOFILE"
		systemctl stop docker.socket docker.service containerd.service 2>/dev/null || true
	fi
	if ! tmp_in_memory; then
		say "Docker restarts, to keep the health checks' temporary files in memory"
		systemctl stop docker.socket docker.service containerd.service 2>/dev/null || true
	fi
	systemctl start agentrq-rp-pro-volume.service
	"$VOLUME_BIN" open
	systemctl start containerd.service 2>/dev/null || true
	systemctl start docker.socket docker.service
	compose_ok || die "Docker did not start on the volume: systemctl status docker"
}

# operator: the docker group, which is as good as root, for one user.
operator() {
	if [ -n "$OLD_OPERATOR" ] && [ "$OLD_OPERATOR" != "$OPERATOR" ] && grep -qw docker <<<"$(id -nG "$OLD_OPERATOR" 2>/dev/null)"; then
		gpasswd -d "$OLD_OPERATOR" docker >/dev/null && say "operator: $OLD_OPERATOR is out of the docker group"
	fi
	[ -n "$OPERATOR" ] || return 0
	usermod -aG docker "$OPERATOR" && say "operator: $OPERATOR is in the docker group (from their next login)"
}

units
docker_state
operator
firewall
image_reads_key "Nothing was started"
systemctl enable agentrq-rp-pro.service >/dev/null 2>&1
if [ "$START" = no ]; then
	say "not started (--no-start): agentrq-rp-pro up starts it"
	standby_code
	exit 0
fi
"$DIR/ctl.sh" up
case $DB in
follower) say "following $LEADER. agentrq-rp-pro starts here with \`agentrq-rp-pro promote\`, once the leader is gone for good" ;;
*) say "started: https://app.$DOMAIN once the certificate is issued (agentrq-rp-pro status)" ;;
esac
standby_code
