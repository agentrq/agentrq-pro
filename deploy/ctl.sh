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
#   ctl.sh rekey                   change the encryption key (README.md,
#                                  "Change the encryption key"). Stopped at any
#                                  point, run it again.
#     --restored                   a database from before a change of the key
#                                  was restored: encrypt it with the key this
#                                  server has (README.md, "Restore a backup
#                                  from before a change of the key")
#     --skip-unreadable            leave the values no key opens as they are
#     --standby-ready CODE         the standby has the new bundle: the code its
#                                  setup.sh printed
#     --no-standby                 the standby is gone, or will be set up anew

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
# write FILE TEXT: FILE is TEXT, at once, or stays as it was: a full disk or
# a kill leaves no half of it. Its mode and owner are kept.
write() {
	local tmp
	tmp=$(mktemp "$1.tmp.XXXXXX")
	{ printf '%s' "$2" >"$tmp" && [ "$(cat "$tmp" && echo .)" = "$2." ]; } ||
		die "could not write $1, which is as it was: is the disk full? Put that right, and run the command again"
	if [ -e "$1" ]; then
		chmod --reference="$1" "$tmp"
		chown --reference="$1" "$tmp"
	fi
	sync "$tmp"
	mv -f "$tmp" "$1"
	sync "$(dirname "$1")"
}
# edit FILE NAME[=VALUE]...: FILE without any line of each NAME, then with each
# NAME=VALUE given. A VALUE may be a key: it never leaves the shell.
edit() {
	local file=$1 line arg out=""
	shift
	[ -r "$file" ] || die "$file cannot be read"
	while IFS= read -r line || [ -n "$line" ]; do
		for arg in "$@"; do
			[[ $line != "${arg%%=*}="* ]] || continue 2
		done
		out+=$line$'\n'
	done <"$file"
	for arg in "$@"; do [[ $arg != *=* ]] || out+=$arg$'\n'; done
	write "$file" "$out"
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

# lock WHO: the one lock on the deployment's files, which setup.sh takes too:
# of two that write them at once, the last would undo the other. It goes with
# the process, however that ends.
lock() {
	local who
	exec 9>>"$DIR/rekey.lock"
	if ! flock -n 9; then
		who=$(cat "$DIR/rekey.lock" 2>/dev/null || true)
		die "${who:-another run} is working on this server's files: wait until it has ended, or end it, then run this again. Nothing was changed"
	fi
	printf '%s (process %s)\n' "$1" $$ >"$DIR/rekey.lock"
}

# ---- a change of the encryption key
#
# While it changes, AGENTRQ_SECRETS_ENCRYPTION_KEY holds two, a comma between:
# the server writes with the first and only reads with the second. It then
# reads everything it stored, whichever of the two wrote it, so a change
# stopped there loses nothing. The new key is in rekey.state before anything
# uses it, the old one in old-keys.env for the backups, and no key is ever on a
# command line.
# What an earlier kit's files call the key. Read, and taken out by the next
# write.
FORMER=(WORKSPACE_TOKEN_KEY AGENTRQ_AUTH_WORKSPACE_TOKEN_KEY)
STATE=$DIR/rekey.state
OLD_KEYS=$DIR/old-keys.env

# value TEXT NAME: NAME's value in TEXT's KEY=VALUE lines, the last one, as
# compose reads it. TEXT holds secrets, so it comes through a pipe: before bash
# 5.1 a here-string is a file in /tmp, which is not on the encrypted volume.
value() {
	local line v=""
	while IFS= read -r line || [ -n "$line" ]; do
		case $line in "$2="*) v=${line#*=} ;; esac
	done < <(printf '%s\n' "$1")
	printf '%s' "$v"
}
# as_compose VALUE: VALUE as compose hands it to agentrq (as setup.sh has it).
as_compose() {
	printf '%s' "$1" |
		sed "s/[[:space:]]#.*\$//; s/^[[:space:]]*//; s/[[:space:]]*\$//; s/^\"\(.*\)\"\$/\1/; s/^'\(.*\)'\$/\1/; s/^[[:space:]]*//; s/[[:space:]]*\$//"
}
same() { [ "$(as_compose "$1")" = "$(as_compose "$2")" ]; }
# first VALUE, second VALUE: the key the server writes with, and while the key
# changes the other one, only read with: 65 bytes with a comma after the 32nd
# are two (as setup.sh has it).
first() {
	local LC_ALL=C
	if [ -n "$(second "$1")" ]; then printf '%s' "${1:0:32}"; else printf '%s' "$1"; fi
}
second() {
	local LC_ALL=C
	[ "${#1}" -ne 65 ] || [ "${1:32:1}" != , ] || printf '%s' "${1:33}"
}
# key_of TEXT: the encryption key in TEXT, or both, under any of its names; two
# different values fail.
key_of() {
	local line key=""
	while IFS= read -r line || [ -n "$line" ]; do
		case $line in AGENTRQ_SECRETS_ENCRYPTION_KEY=* | WORKSPACE_TOKEN_KEY=* | AGENTRQ_AUTH_WORKSPACE_TOKEN_KEY=*) ;; *) continue ;; esac
		[ -n "$(as_compose "${line#*=}")" ] || continue
		[ -z "$key" ] || same "$key" "${line#*=}" || return 1
		key=$(as_compose "${line#*=}")
	done < <(printf '%s\n' "$1")
	printf '%s' "$key"
}
# random N: N characters of [A-Za-z0-9] from the kernel's generator.
random() {
	local s=""
	while [ "${#s}" -lt "$1" ]; do
		s+=$(head -c 64 /dev/urandom | base64 | tr -d '/+=\n')
	done
	printf '%s' "${s:0:$1}"
}
# code_of KEY: what setup.sh prints on a standby that has KEY. It tells nothing
# about the key.
code_of() {
	local sum
	sum=$(printf '%s' "$(as_compose "$1")" | sha256sum)
	printf '%s' "${sum:0:8}"
}

unfinished() {
	[ ! -e "$STATE" ] || say "a change of the encryption key is not finished: agentrq-rp-pro rekey"
}

healthy() { dc exec -T app /agentrq-rp health </dev/null >/dev/null 2>&1; }

# server_keys KEY OTHER: the server's container has these two, OTHER empty for
# none.
server_keys() {
	local id env key
	id=$(dc ps -q app </dev/null) && [ -n "$id" ] || return 1
	env=$(docker inspect -f '{{range .Config.Env}}{{println .}}{{end}}' "$id") || return 1
	key=$(key_of "$env") || return 1
	same "$(first "$key")" "$1" && same "$(second "$key")" "$2"
}

# restart KEY OTHER HINT: the server again, with these two keys, and answering.
restart() {
	local i
	dc up -d app </dev/null >&2 || die "compose did not start the server. $3"
	for ((i = 0; i < ${REKEY_WAIT:-300}; i += 2)); do
		if healthy; then
			server_keys "$1" "$2" || die "the server answers, but not with the keys pro.env has. $3"
			return 0
		fi
		sleep 2
	done
	die "the server does not answer (agentrq-rp-pro logs app). $3. If a database from before a change of the key was put back, run agentrq-rp-pro rekey --restored instead"
}

check_exec() { dc exec -T app /agentrq rekey --check </dev/null; }
# check_run KEYS: the same with KEYS, in a container of its own, so that the
# server need not run. An earlier kit's name for the key would contradict them.
check_run() {
	AGENTRQ_SECRETS_ENCRYPTION_KEY=$1 dc run --rm -T -e AGENTRQ_SECRETS_ENCRYPTION_KEY -e AGENTRQ_AUTH_WORKSPACE_TOKEN_KEY= --entrypoint /agentrq app rekey --check </dev/null
}

# count_keys [CHECK...]: how many stored values are not under the current key, from
# rekey --check: OTHER_N under the other one, BAD_N that neither opens.
count_keys() {
	local out name cur oth bad rest seen=no
	[ $# -gt 0 ] || set -- check_exec
	out=$("$@") || {
		printf '%s\n' "$out" >&2
		return 1
	}
	OTHER_N=0 BAD_N=0 SETTINGS_BAD=0
	while read -r name cur oth bad rest; do
		[[ $cur =~ ^[0-9]+$ && $oth =~ ^[0-9]+$ && $bad =~ ^[0-9]+$ && -z $rest ]] || continue
		# Its settings are there, or this is not the server's database.
		[ "$name" != _app_configurations ] || [ $((cur + oth + bad)) -eq 0 ] || seen=yes
		[ "$name" != _app_configurations ] || SETTINGS_BAD=$bad
		OTHER_N=$((OTHER_N + oth)) BAD_N=$((BAD_N + bad))
	done <<<"$out"
	[ "$seen" = yes ] || {
		printf '%s\nctl: rekey --check counted no settings of this server\n' "$out" >&2
		return 1
	}
}

newer="it is older than this kit, so get a newer one (agentrq-rp-pro update, or setup.sh --image)"
# image: the one compose makes containers of.
image() { kv "$DIR/.env" RP_PRO_IMAGE; }
# in_image IMAGE TEXT: TEXT is in IMAGE's agentrq. That is read, never run: an
# older one takes any argument as none, and starts a second server.
in_image() {
	local id rc=0 probe=${COMPOSE_PROJECT_NAME:-agentrq}-rekey-probe
	# One that a run stopped here left behind: never started, only read.
	docker rm "$probe" >/dev/null 2>&1 || true
	id=$(docker create --name "$probe" "$1" </dev/null) || die "docker cannot make a container of $1"
	docker cp "$id:/agentrq" - | grep -ac -- "$2" >/dev/null || rc=$?
	docker rm "$id" >/dev/null
	return "$rc"
}
# has_rekey IMAGE: it can change a key, given both in the one variable. The text
# is from what agentrq says of a value it cannot use.
has_rekey() { in_image "$1" "two such keys with only a comma"; }

# on_image: the running server is on the image that a restart would take, so
# that a change of key is never an upgrade as well.
on_image() {
	local running
	running=$(docker inspect -f '{{.Image}}' "$(dc ps -q app </dev/null)") || die "docker cannot read the running server. Nothing was changed"
	[ "$running" = "$(docker image inspect -f '{{.Id}}' "$(image)")" ] ||
		die "the running server is not on the image in $DIR/.env: restart it on that one (agentrq-rp-pro up), then run rekey again. Nothing was changed"
}

# keep_old KEY: KEY in old-keys.env, once.
keep_old() {
	local text
	if [ -e "$OLD_KEYS" ]; then
		text=$(<"$OLD_KEYS")$'\n'
	else
		text="# Written by ctl.sh rekey: the encryption keys this server had before."$'\n'
		text+="# A backup of the database made before a change opens only with the key of"$'\n'
		text+="# that time: keep this file for as long as you keep such a backup."$'\n'
	fi
	[[ $text != *$'\n'"AGENTRQ_SECRETS_ENCRYPTION_KEY=$1"$'\n'* ]] || return 0
	text+="# the key until the change begun on $(date -u +%F):"$'\n'
	text+="AGENTRQ_SECRETS_ENCRYPTION_KEY=$1"$'\n'
	write "$OLD_KEYS" "$text"
}

# The change under way, shared by the functions below: the two keys, how far it
# is (made: the new key is saved; changed: every value is under it), and what
# is known of a standby.
old="" new="" stage="" standby="" skip=""
# Set by restored() when another kept key has to be run for after this one.
more_keys=""

# save STAGE: what a run that stops after this is finished from.
save() {
	stage=$1
	write "$STATE" "OLD=$old"$'\n'"NEW=$new"$'\n'"STAGE=$stage"$'\n'"STANDBY=$standby"$'\n'"SKIP=$skip"$'\n'
}

# known: every key in pro.env and secrets.env is one of the two of this change.
# Another one, put there since by hand or by a restore, is not for this to
# take away.
known() {
	local f line v k
	for f in "$DIR/pro.env" "$DIR/secrets.env"; do
		while IFS= read -r line || [ -n "$line" ]; do
			case $line in AGENTRQ_SECRETS_ENCRYPTION_KEY=* | WORKSPACE_TOKEN_KEY=* | AGENTRQ_AUTH_WORKSPACE_TOKEN_KEY=*) ;; *) continue ;; esac
			v=$(as_compose "${line#*=}")
			for k in "$(first "$v")" "$(second "$v")"; do
				[ -z "$k" ] || same "$k" "$old" || same "$k" "$new" ||
					die "$f has a key that is neither the old nor the new one of this change (both are in $STATE): put one of them back. If the server's key was changed another way since, remove $STATE and run rekey again. Neither file was written"
			done
		done <"$f"
	done
}

# begin: what is checked before a change, then its new key saved.
begin() {
	local pro secrets key other
	pro=$(key_of "$(<"$DIR/pro.env")") || pro=""
	[ -n "$pro" ] || die "pro.env has no single encryption key: run setup.sh"
	secrets=$(key_of "$(<"$DIR/secrets.env")") || secrets=""
	key=$(first "$pro")
	same "$key" "$(first "$secrets")" ||
		die "secrets.env and pro.env do not have the same encryption key: run setup.sh first, which says which is right"
	other=$(second "$pro") secrets=$(second "$secrets")
	[ -n "$other" ] || other=$secrets
	[ -z "$secrets" ] || same "$other" "$secrets" ||
		die "secrets.env and pro.env have two different keys after the comma: keep the one that opens the database"
	has_rekey "$(image)" || die "the image in $DIR/.env cannot change a key: $newer. Nothing was changed"
	if [ -n "$other" ] && ! same "$other" "$key"; then
		# A standby promoted during a change, or keys set by hand.
		! healthy || on_image
		say "there is a second key already: finishing the change to the first one"
		old=$other new=$key
	else
		healthy || die "the server does not answer now, so its key is not changed (agentrq-rp-pro logs app). After restoring a database from before a change of the key: agentrq-rp-pro rekey --restored. Nothing was changed"
		server_keys "$key" "$other" ||
			die "the running server does not have the key that is in pro.env: put the server's key back there and in secrets.env. Nothing was changed"
		# Before rekey --check, which runs in the running server.
		on_image
		count_keys || die "rekey --check failed (above). Nothing was changed"
		[ "$BAD_N" = 0 ] || [ -n "$skip" ] ||
			die "$BAD_N stored values cannot be read with the server's key now. agentrq-rp-pro rekey --skip-unreadable changes the rest and leaves them. Nothing was changed"
		old=$key
		new=$(random 32)
	fi
	keep_old "$old"
	save made
}

# restored: a database from before a change of the key was put back, and the
# server's own key opens only a part of it, or nothing. That key stays the one
# it writes with. Of the keys kept here, the one that opens the rest is made
# the second, and the change goes on as any other: from then on "old" is the
# backup's key and "new" the server's.
restored() {
	local pro secrets key k next keys=() best="" least="" moved=0 lost=0 openers=0
	# A run stopped part way is finished as it was begun.
	if [ -z "$skip" ] && [ "$(kv "$STATE" STANDBY)" = restored ]; then
		skip=$(kv "$STATE" SKIP)
		[ -z "$skip" ] || say "leaving the values no key opens, as the run that was stopped here was told to ($skip)"
	fi
	pro=$(key_of "$(<"$DIR/pro.env")") || pro=""
	secrets=$(key_of "$(<"$DIR/secrets.env")") || secrets=""
	key=$(first "$pro")
	if [ -z "$key" ] || ! same "$key" "$(first "$secrets")"; then
		die "pro.env and secrets.env do not have one and the same encryption key: run setup.sh first, which says which is right. Nothing was changed"
	fi
	has_rekey "$(image)" || die "the image in $DIR/.env cannot change a key: $newer. Nothing was changed"
	! healthy || on_image
	# Every other key in these files is kept, before any of them is written.
	for k in "$(second "$pro")" "$(second "$secrets")" "$(kv "$STATE" OLD)" "$(kv "$STATE" NEW)"; do
		[ -z "$(as_compose "$k")" ] || same "$k" "$key" || keep_old "$k"
	done
	# The last one kept first.
	if [ -e "$OLD_KEYS" ]; then
		while IFS= read -r k || [ -n "$k" ]; do
			case $k in AGENTRQ_SECRETS_ENCRYPTION_KEY=*) ;; *) continue ;; esac
			same "${k#*=}" "$key" || keys=("${k#*=}" "${keys[@]}")
		done <"$OLD_KEYS"
	fi
	say "looking for the key that opens the restored database"
	# With none kept, the server's key alone is checked.
	for k in "${keys[@]:-}"; do
		k=$(as_compose "$k")
		count_keys check_run "$key${k:+,$k}" || die "rekey --check failed (above). Nothing was changed"
		[ "$OTHER_N" = 0 ] || openers=$((openers + 1))
		# A key that opens more of the settings goes before one that opens
		# more values: without them the server does not start.
		[ -z "$least" ] || [ "$SETTINGS_BAD" -lt "$lost" ] ||
			{ [ "$SETTINGS_BAD" = "$lost" ] && [ "$BAD_N" -lt "$least" ]; } || continue
		best=$k least=$BAD_N moved=$OTHER_N lost=$SETTINGS_BAD
		[ "$BAD_N" != 0 ] || break
	done
	local more="Add the lines of the old-keys.env that goes with this backup to the end of $OLD_KEYS, and run this again. Nothing was changed"
	# Without them the server does not start, so they are never left.
	if [ "$lost" != 0 ]; then
		[ "$openers" -lt 2 ] ||
			more="If it has them all, the settings in this database are under more than one key, as in a backup made while a change of the key was unfinished, and this command cannot open it: restore one made before or after that change. $more"
		die "no key kept here opens the server's settings in this database. $more"
	fi
	# Each run reads with one kept key, and this database needs more.
	[ "$least" = 0 ] || [ "$openers" -lt 2 ] || more_keys=yes
	[ "$least" = 0 ] || [ -n "$skip" ] || [ -z "$more_keys" ] ||
		die "this database has values under more than one of the keys kept here, as a backup made while a change of the key was unfinished does, and one run takes one key's. Run agentrq-rp-pro rekey --restored --skip-unreadable, and when it has ended agentrq-rp-pro rekey --restored once more. Nothing was changed"
	[ "$least" = 0 ] || [ -n "$skip" ] ||
		die "$least stored values open with neither this server's key nor one kept here. If they could not be read before the backup either, rekey --restored --skip-unreadable leaves them. Else: $more"
	if [ "$moved" = 0 ]; then
		# The server reads it: start what the restore stopped.
		dc up -d --remove-orphans </dev/null >&2 || die "not everything started: agentrq-rp-pro up"
		# A change under way is finished as it is.
		[ ! -e "$STATE" ] || return 0
		[ "$least" = 0 ] || say "$least stored values open with no key kept here, and are left as they are"
		say "no key kept here opens more of the database than this server's own: nothing to encrypt again. Everything is started (if the server does not answer: agentrq-rp-pro logs app)"
		exit 0
	fi
	next=$(kv "$STATE" NEW)
	[ -z "$next" ] || same "$next" "$key" ||
		say "the change of key that had not reached this server is dropped: when this is done, begin it again with agentrq-rp-pro rekey"
	old=$best new=$key standby=restored
	# A second key left by an earlier change is kept, and no part of this one.
	# Off the files before this one is saved: a plain rekey would find a third
	# key there, and stop.
	edit "$DIR/pro.env" AGENTRQ_SECRETS_ENCRYPTION_KEY="$new" "${FORMER[@]}"
	edit "$DIR/secrets.env" AGENTRQ_SECRETS_ENCRYPTION_KEY="$new" "${FORMER[@]}"
	save made
}

# change: both keys on the server, everything encrypted again with the new one,
# and counted.
change() {
	local again="Both keys are set, so it reads everything it stored: fix that, and run agentrq-rp-pro rekey again"
	edit "$DIR/secrets.env" AGENTRQ_SECRETS_ENCRYPTION_KEY="$new,$old" "${FORMER[@]}"
	edit "$DIR/pro.env" AGENTRQ_SECRETS_ENCRYPTION_KEY="$new,$old" "${FORMER[@]}"
	say "restarting the server with both keys"
	restart "$new" "$old" "$again"
	say "encrypting what is stored with the new key"
	dc exec -T app /agentrq rekey ${skip:+"$skip"} </dev/null >&2 ||
		die "rekey did not finish (above): it changes every value or none. $again"
	count_keys || die "rekey --check failed (above). $again"
	[ "$OTHER_N" = 0 ] || die "$OTHER_N values are still under the old key. $again"
	[ "$BAD_N" = 0 ] || [ -n "$skip" ] ||
		die "neither key opens $BAD_N values: agentrq-rp-pro rekey --skip-unreadable leaves them. $again"
	save changed
}

# standby_steps: the standby gets the new key before this server uses it. Its
# database is a copy of this one: without the key it could not be promoted, and
# if this server were lost, the key would be lost with it.
standby_steps() {
	say "this server has a standby at $(kv "$DIR/setup.env" FOLLOWER_ADDR), which needs the new key before it is used here. This run has changed nothing on this server."
	cat >&2 <<EOF

  1. Here:   sudo sh -c 'umask 077; agentrq-rp-pro follower-bundle >/dev/shm/bundle'
  2. Copy /dev/shm/bundle into the standby's /dev/shm, and this deploy kit to the standby.
  3. There:  sudo ./setup.sh --yes --no-upgrade --join-bundle-file /dev/shm/bundle
     It ends with a code. Then delete the bundle on both servers.
  4. Here:   sudo agentrq-rp-pro rekey --standby-ready CODE

  If the standby is gone, or will be set up anew: sudo agentrq-rp-pro rekey --no-standby

EOF
}

rekey() {
	local code="" alone=no back=no text
	while [ $# -gt 0 ]; do
		case $1 in
		--skip-unreadable) skip=$1 ;;
		--restored) back=yes ;;
		--standby-ready)
			[ $# -ge 2 ] || die "--standby-ready needs the code setup.sh printed on the standby"
			code=$2
			shift
			;;
		--no-standby) alone=yes ;;
		*) die "rekey takes --skip-unreadable, --restored, --standby-ready CODE and --no-standby" ;;
		esac
		shift
	done
	[ -r "$DIR/secrets.env" ] && [ -r "$DIR/setup.env" ] && [ -w "$DIR" ] ||
		die "run it as root: sudo agentrq-rp-pro rekey"
	[ "$(role)" != follower ] || [ "$(kv "$DIR/setup.env" PROMOTED)" = yes ] ||
		die "a standby's key is changed from the leader: run agentrq-rp-pro rekey there, which says what to do here"
	lock "agentrq-rp-pro rekey"
	rm -f "$DIR"/{pro.env,secrets.env,rekey.state,old-keys.env}.tmp.??????

	# A code repeated from the shell's history must not begin another change.
	[ -z "$code" ] || [ -e "$STATE" ] ||
		die "no change of the key is under way, so there is none for --standby-ready to finish: nothing was changed. agentrq-rp-pro rekey begins one"

	[ "$back" = no ] || restored

	if [ -e "$STATE" ]; then
		text=$(<"$STATE")
		old=$(as_compose "$(value "$text" OLD)")
		new=$(as_compose "$(value "$text" NEW)")
		stage=$(value "$text" STAGE)
		standby=$(value "$text" STANDBY)
		[ -n "$skip" ] || skip=$(value "$text" SKIP)
		[ -n "$old" ] && [ -n "$new" ] && [[ $stage =~ ^(made|changed)$ ]] ||
			die "$STATE is damaged. The keys are in secrets.env and $OLD_KEYS; with it removed, rekey goes by what pro.env holds"
		[ "$back" = yes ] || say "finishing the change of key begun earlier"
		[ "$stage" = changed ] || has_rekey "$(image)" ||
			die "the image in $DIR/.env cannot change a key: $newer. Then run rekey again"
		# A server that is down gets the image in .env: that may be the repair.
		! healthy || on_image
		# --skip-unreadable given now, for the runs after this one too.
		save "$stage"
	else
		begin
	fi
	say "until the change has finished, run no other release's setup.sh here or on a standby: an older one cannot read two keys"

	if [ "$stage" = made ] && has_follower && [ -z "$standby" ]; then
		if [ "$alone" = yes ]; then
			standby=none
		elif [ -z "$code" ]; then
			standby_steps
			exit 3
		elif [ "$code" = "$(code_of "$new")" ]; then
			standby=ready
		else
			die "$code is not the code of this change: the standby has another bundle. Make a new one here"
		fi
		save made
	fi

	known
	[ "$stage" != made ] || change
	# Again: that took a while, and what comes next takes keys away.
	known

	# Every value is under the new key: the old one comes off the server.
	edit "$DIR/pro.env" AGENTRQ_SECRETS_ENCRYPTION_KEY="$new" "${FORMER[@]}"
	edit "$DIR/secrets.env" AGENTRQ_SECRETS_ENCRYPTION_KEY="$new" "${FORMER[@]}"
	say "restarting the server with the new key alone"
	restart "$new" "" "Everything it stored is encrypted with the new key, which it has: fix what the log says, and run agentrq-rp-pro rekey again"
	# A restore stopped the server, and its certificate's renewer with it. The
	# state stays until both are back, for a run stopped before that.
	if [ "$back" = yes ] || [ "$standby" = restored ]; then
		dc up -d --remove-orphans </dev/null >&2 || die "everything is encrypted with the server's key, but not everything started: agentrq-rp-pro up"
	fi
	rm -f "$STATE"
	if [ "$standby" = restored ]; then
		say "done: what was restored is encrypted with this server's key, which did not change. The key that opened it stays in $OLD_KEYS: that backup still needs it."
		[ -z "$more_keys" ] || say "Another key kept here opens more of what was restored. Run agentrq-rp-pro rekey --restored once more."
		! has_follower || say "A standby that has this server's key needs nothing for this. One set up before a change made with --no-standby has an older key: set it up again from a new follower bundle before you ever promote it."
		return
	fi
	say "done: the server runs with a new encryption key."
	say "Keep a new copy of $DIR/secrets.env. A backup of the database made before now opens only with the key before, kept in $OLD_KEYS."
	case $standby in
	ready) say "The standby has the new key already. A new follower bundle, when you like, takes the old one off it." ;;
	none) say "A standby set up before still has the old key only, and would not start: set it up again from a new follower bundle before you ever promote it." ;;
	esac
}

cmd=${1:-help}
[ $# -eq 0 ] || shift
case $cmd in
up)
	dc up -d --remove-orphans
	! has_follower || db_roles
	unfinished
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
	unfinished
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
	unfinished
	;;
health) dc exec -T app /agentrq-rp health ;;
rekey) rekey "$@" ;;
# For setup.sh on a standby: the image a promotion starts has to read two keys.
can-rekey)
	has_rekey "$(image)" || die "$(image) cannot change a key: it is older than this kit"
	;;
# For setup.sh, and before going back to an older IMAGE: it takes its key from
# the name setup.sh writes; 3 when not.
reads-key)
	[ $# = 1 ] || die "reads-key takes an image"
	in_image "$1" AGENTRQ_SECRETS_ENCRYPTION_KEY || {
		say "the image $1 does not have agentrq-pro v0.4.5 or later: it would start without this server's encryption key, and could not read what is stored"
		exit 3
	}
	;;
db-roles)
	[ "$(role)" = leader ] || die "db-roles is the leader's"
	db_roles
	;;
follower-bundle)
	[ "$(role)" = leader ] || die "follower-bundle is the leader's"
	[ -n "$(kv "$DIR/setup.env" FOLLOWER_ADDR)" ] || die "run setup.sh here with --follower-addr first"
	[ ! -t 1 ] || die "it holds the deployment's secrets: write it to a file (ctl.sh follower-bundle >bundle), and copy that to the follower only"
	# Not half before a change of key and half after it.
	lock "agentrq-rp-pro follower-bundle"
	# In memory where there is a tmpfs: it holds every secret.
	if [ -d /dev/shm ] && [ -w /dev/shm ]; then tmp=$(mktemp -d -p /dev/shm); else tmp=$(mktemp -d); fi
	trap 'rm -rf "$tmp"' EXIT
	cp "$DIR/setup.env" "$DIR/secrets.env" "$DIR/pg/server.crt" "$tmp/"
	# A change of key that has not reached the values yet: the standby gets
	# both keys, the new one as its own.
	if [ -e "$STATE" ] && [ "$(kv "$STATE" STAGE)" = made ]; then
		new=$(kv "$STATE" NEW)
		edit "$tmp/secrets.env" AGENTRQ_SECRETS_ENCRYPTION_KEY="$new,$(as_compose "$(kv "$STATE" OLD)")" "${FORMER[@]}"
	fi
	[ ! -s "$DIR/licence.key" ] || cp "$DIR/licence.key" "$tmp/"
	[ ! -s "$DIR/acme-ca.pem" ] || cp "$DIR/acme-ca.pem" "$tmp/"
	tar -cz -C "$tmp" . | base64 -w0
	echo
	say "bundle written: copy it to $(kv "$DIR/setup.env" FOLLOWER_ADDR) only, run setup.sh there with --db follower --join-bundle-file, then delete it"
	;;
promote)
	[ "$(role)" = follower ] || die "promote is a follower's"
	# setup.sh here would write setup.env and .env as they were before.
	lock "agentrq-rp-pro promote"
	if [ "$(kv "$DIR/setup.env" PROMOTED)" != yes ]; then
		wait_db postgres-follower
		if [ "$(dc exec -T postgres-follower psql -tA -U agentrq -d agentrq -c 'SELECT pg_is_in_recovery()')" = t ]; then
			got=$(dc exec -T postgres-follower psql -tA -U agentrq -d agentrq -c 'SELECT pg_promote(true, 60)')
			[ "$got" = t ] || die "Postgres did not promote: $got"
		fi
		edit "$DIR/setup.env" PROMOTED=yes
		edit "$DIR/.env" COMPOSE_PROFILES=follower,app
		say "this host's database is the leader now"
	fi
	dc up -d --remove-orphans
	say "agentrq-rp-pro is starting here: ctl.sh status. The old leader must never serve again: set it up anew as this host's follower"
	[ -z "$(second "$(key_of "$(<"$DIR/pro.env")")")" ] ||
		say "this host has two encryption keys, from a change of key on the old leader: agentrq-rp-pro rekey finishes it"
	;;
help | -h | --help) sed -n '5,/^$/p' "$0" | sed 's/^# \{0,1\}//' ;;
*) die "unknown command $cmd (ctl.sh help)" ;;
esac
