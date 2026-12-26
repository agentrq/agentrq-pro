#!/usr/bin/env bash
# Copyright 2026 Contextual, Inc. https://agentrq.com
# This notice may not be modified or removed.
# SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
#
# Runs one host of an agentrq-rp-pro deployment, from the folder setup.sh
# wrote on the encrypted volume (deploy/README.md); setup.sh links it as
# agentrq-rp-pro:
#
#   ctl.sh up | stop | down | status | logs [service] | update | health
#   ctl.sh follower-bundle >FILE   on a leader set up with --follower-addr:
#                                  what the follower's setup.sh needs
#   ctl.sh promote                 on a follower: make it the leader, and
#                                  start agentrq-rp-pro here
#   ctl.sh db-roles                on a leader: the follower's replication
#                                  role (up ensures it)

set -euo pipefail
umask 077

DIR=$(cd "$(dirname "$(readlink -f "$0")")" && pwd)
cd "$DIR"

die() {
	printf 'ctl: %s\n' "$*" >&2
	exit 1
}
say() { printf 'ctl: %s\n' "$*" >&2; }
kv() {
	[ -f "$1" ] || return 0
	local line
	while IFS= read -r line || [ -n "$line" ]; do
		case $line in "$2="*) printf '%s' "${line#*=}" ;; esac
	done <"$1"
}
# setkv FILE KEY VALUE: KEY's line in FILE replaced, or added.
setkv() {
	local tmp
	tmp=$(mktemp "$1.XXXXXX")
	{ grep -v "^$2=" "$1" || true; } >"$tmp"
	printf '%s=%s\n' "$2" "$3" >>"$tmp"
	chmod --reference="$1" "$tmp"
	mv -f "$tmp" "$1"
}
dc() { docker compose --project-directory "$DIR" "$@"; }
role() { kv "$DIR/setup.env" DB; }

# wait_db SERVICE: until its Postgres answers, at most 2 minutes.
wait_db() {
	local _
	for _ in $(seq 120); do
		dc exec -T "$1" pg_isready -q -h 127.0.0.1 -U agentrq 2>/dev/null && return 0
		sleep 1
	done
	die "$1 did not answer in 2 minutes: ctl.sh logs $1"
}

# db_roles: on a leader with a follower, the role it replicates as, with
# the password from secrets.env, sent on stdin, never on a command line.
db_roles() {
	local pw
	pw=$(kv "$DIR/secrets.env" REPLICATION_PASSWORD)
	[[ $pw =~ ^[A-Za-z0-9]+$ ]] || die "secrets.env has no usable REPLICATION_PASSWORD: run setup.sh"
	wait_db postgres
	dc exec -T postgres psql -q -v ON_ERROR_STOP=1 -U agentrq -d agentrq >/dev/null <<SQL
DO \$\$
BEGIN
	IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'replicator') THEN
		CREATE ROLE replicator WITH REPLICATION LOGIN;
	END IF;
END
\$\$;
ALTER ROLE replicator WITH REPLICATION LOGIN PASSWORD '$pw';
SELECT pg_reload_conf();
SQL
	say "the follower's replication role is ready"
}
has_follower() { [ "$(role)" = leader ] && [ -n "$(kv "$DIR/setup.env" FOLLOWER_ADDR)" ]; }

cmd=${1:-help}
[ $# -eq 0 ] || shift
case $cmd in
up)
	dc up -d --remove-orphans
	! has_follower || db_roles
	;;
stop) dc stop ;;
down) dc down ;;
status)
	dc ps
	running=$(dc ps --services --status running 2>/dev/null || true)
	if grep -qx app <<<"$running"; then
		dc exec -T app /agentrq-rp health || true
	elif [ "$(role)" = follower ]; then
		say "a follower: agentrq-rp-pro starts here with ctl.sh promote"
	fi
	;;
logs) dc logs --tail 200 -f "$@" ;;
update)
	# On as setup.sh reads it.
	on=$(kv "$DIR/pro.env" AGENTRQ_AUTHN_ENABLED)
	on=${on%%[[:space:]]#*}
	case ${on//[$' \t\r\'"']/} in
	1 | t | T | true | TRUE | True) ;;
	*)
		say "sign-in: from the release built on agentrq v0.31.0, only root can sign in unless the sign-in add-on is on, with a license key."
		say "Turning it on moves every account: back up the database first, and read docs/SIGN-IN-UPGRADE.md"
		;;
	esac
	dc pull --quiet
	dc up -d --remove-orphans
	;;
health) dc exec -T app /agentrq-rp health ;;
db-roles)
	[ "$(role)" = leader ] || die "db-roles is the leader's"
	db_roles
	;;
follower-bundle)
	[ "$(role)" = leader ] || die "follower-bundle is the leader's"
	[ -n "$(kv "$DIR/setup.env" FOLLOWER_ADDR)" ] || die "run setup.sh here with --follower-addr first"
	[ ! -t 1 ] || die "it holds the deployment's secrets: write it to a file (ctl.sh follower-bundle >bundle), and copy that to the follower only"
	# In memory where there is a tmpfs: it holds every secret.
	if [ -d /dev/shm ] && [ -w /dev/shm ]; then tmp=$(mktemp -d -p /dev/shm); else tmp=$(mktemp -d); fi
	trap 'rm -rf "$tmp"' EXIT
	cp "$DIR/setup.env" "$DIR/secrets.env" "$DIR/pg/server.crt" "$tmp/"
	[ ! -s "$DIR/licence.key" ] || cp "$DIR/licence.key" "$tmp/"
	[ ! -s "$DIR/acme-ca.pem" ] || cp "$DIR/acme-ca.pem" "$tmp/"
	tar -cz -C "$tmp" . | base64 -w0
	echo
	say "bundle written: copy it to $(kv "$DIR/setup.env" FOLLOWER_ADDR) only, run setup.sh there with --db follower --join-bundle-file, then delete it"
	;;
promote)
	[ "$(role)" = follower ] || die "promote is a follower's"
	if [ "$(kv "$DIR/setup.env" PROMOTED)" != yes ]; then
		wait_db postgres-follower
		if [ "$(dc exec -T postgres-follower psql -tA -U agentrq -d agentrq -c 'SELECT pg_is_in_recovery()')" = t ]; then
			got=$(dc exec -T postgres-follower psql -tA -U agentrq -d agentrq -c 'SELECT pg_promote(true, 60)')
			[ "$got" = t ] || die "Postgres did not promote: $got"
		fi
		setkv "$DIR/setup.env" PROMOTED yes
		setkv "$DIR/.env" COMPOSE_PROFILES follower,app
		say "this host's database is the leader now"
	fi
	dc up -d --remove-orphans
	say "agentrq-rp-pro is starting here: ctl.sh status. The old leader must never serve again: set it up anew as this host's follower"
	;;
help | -h | --help) sed -n '5,/^$/p' "$0" | sed 's/^# \{0,1\}//' ;;
*) die "unknown command $cmd (ctl.sh help)" ;;
esac
