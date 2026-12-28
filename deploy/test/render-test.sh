#!/usr/bin/env bash
# Copyright 2026 Contextual, Inc. https://agentrq.com
# This notice may not be modified or removed.
# SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
#
# setup.sh --render in every mode, as any user, with no Docker daemon: the
# files it writes, what it refuses, and that compose reads the result
# (docker compose config, when the compose plugin is here).
#
#   deploy/test/render-test.sh

set -euo pipefail

HERE=$(cd "$(dirname "$0")/.." && pwd)
SETUP=$HERE/setup.sh
T=$(mktemp -d)
trap 'rm -rf "$T"' EXIT

fails=0
pass() { printf 'PASS %s\n' "$*"; }
fail() {
	printf 'FAIL %s\n' "$*"
	fails=$((fails + 1))
}
check() { # check NAME COMMAND...
	local name=$1
	shift
	if "$@" >/dev/null 2>&1; then pass "$name"; else fail "$name"; fi
}
refuses() { # refuses NAME PATTERN COMMAND...: it fails, saying PATTERN
	local name=$1 pat=$2 out
	shift 2
	if out=$("$@" 2>&1); then
		fail "$name: it did not refuse"
	elif grep -q -- "$pat" <<<"$out"; then
		pass "$name"
	else
		fail "$name: said $out"
	fi
}
kv() { grep -m1 "^$2=" "$1" | cut -d= -f2-; }
has() { grep -q -- "$2" "$1"; }
hasnt() { ! grep -q -- "$2" "$1"; }
mode() { [ "$(stat -c %a "$1")" = "$2" ]; }
compose_ok() {
	docker compose version >/dev/null 2>&1 || return 0
	(cd "$1" && docker compose config -q)
}
# sign_in_on DIR, sign_in_off DIR: what agentrq-pro's container is given.
app_config() { (cd "$1" && docker compose --profile app config app); }
sign_in_on() {
	grep -qx 'AGENTRQ_AUTHN_ENABLED=true' "$1/pro.env" || return 1
	docker compose version >/dev/null 2>&1 || return 0
	local c
	c=$(app_config "$1") && grep -q '^ *AGENTRQ_AUTHN_ENABLED: "true"$' <<<"$c"
}
sign_in_off() {
	! grep -q AGENTRQ_AUTHN "$1/pro.env" || return 1
	docker compose version >/dev/null 2>&1 || return 0
	local c
	c=$(app_config "$1") && ! grep -q AGENTRQ_AUTHN <<<"$c"
}
line_of() { grep -n -m1 -- "$1" <<<"$2" | cut -d: -f1; }
# before FIRST SECOND TEXT: TEXT says FIRST on an earlier line than SECOND.
before() {
	local a b
	a=$(line_of "$1" "$3") && b=$(line_of "$2" "$3") && [ "$a" -lt "$b" ]
}
# printed_backup LOG DUMPS: the backup command LOG prints, run from another
# folder, leaves a dump in DUMPS for its owner alone, and one that fails leaves
# no .dump. sudo and docker are stubs; the docker one has the real compose load
# the project the command names, with the service it asks for.
printed_backup() {
	docker compose version >/dev/null 2>&1 || return 0
	local cmd real dumps=$2
	real=$(command -v docker)
	cmd=$(sed -n 's/.*\(sudo sh -c .*pg_dump.*\)/\1/p' "$1")
	[ -n "$cmd" ] || return 1
	mkdir -p "$T/stubs" "$T/elsewhere"
	printf '#!/bin/sh\nexec "$@"\n' >"$T/stubs/sudo"
	cat >"$T/stubs/docker" <<-'STUB'
		#!/usr/bin/env bash
		args=()
		while [ $# -gt 0 ] && [ "$1" != exec ]; do args+=("$1"); shift; done
		"$REAL_DOCKER" "${args[@]}" config --services | grep -qx -- "${3:-}" || exit 1
		echo dump
		[ -z "${DUMP_FAILS:-}" ]
	STUB
	chmod +x "$T/stubs/sudo" "$T/stubs/docker"
	rm -f "$dumps"/before-sign-in-*
	(cd "$T/elsewhere" && REAL_DOCKER=$real PATH=$T/stubs:$PATH bash -c "$cmd") || return 1
	set -- "$dumps"/before-sign-in-*
	[ $# = 1 ] && [[ $1 == *.dump ]] && [ -s "$1" ] && mode "$1" 600 || return 1
	rm -f "$1"
	! (cd "$T/elsewhere" && DUMP_FAILS=1 REAL_DOCKER=$real PATH=$T/stubs:$PATH bash -c "$cmd") || return 1
	! compgen -G "$dumps/before-sign-in-*.dump"
}
# as_current_release DIR: the files as a kit before the new sign-in wrote them.
as_current_release() {
	sed -i '/^SIGN_IN=/d' "$1/setup.env"
	sed -i '/^AGENTRQ_AUTHN_ENABLED=/d' "$1/pro.env"
}

# has_key DIR KEY: secrets.env and pro.env hold KEY, byte for byte, under the
# encryption key's name alone.
has_key() {
	[ "$(kv "$1/secrets.env" AGENTRQ_SECRETS_ENCRYPTION_KEY)" = "$2" ] &&
		[ "$(kv "$1/pro.env" AGENTRQ_SECRETS_ENCRYPTION_KEY)" = "$2" ] &&
		! grep -q WORKSPACE_TOKEN_KEY "$1/secrets.env" "$1/pro.env"
}
# app_keys DIR KEY: compose hands agentrq-pro's container KEY, and under no
# other name.
app_keys() {
	docker compose version >/dev/null 2>&1 || return 0
	local c
	c=$(app_config "$1") &&
		grep -qxF "      AGENTRQ_SECRETS_ENCRYPTION_KEY: $2" <<<"$c" &&
		! grep -q WORKSPACE_TOKEN_KEY <<<"$c"
}
other=fedcba9876543210fedcba9876543210
# other_key FILE: FILE with another key, under each name it has.
other_key() { sed -i "s/^\([A-Z_]*\(SECRETS_ENCRYPTION\|WORKSPACE_TOKEN\)_KEY\)=.*/\1=$other/" "$1"; }
# no_key FILE: FILE without the key, under any name.
no_key() { sed -i '/^[A-Z_]*\(SECRETS_ENCRYPTION\|WORKSPACE_TOKEN\)_KEY=/d' "$1"; }
# as_older_kit DIR: the files as a kit wrote them that knew the old name alone.
as_older_kit() {
	sed -i 's/^AGENTRQ_SECRETS_ENCRYPTION_KEY=/WORKSPACE_TOKEN_KEY=/' "$1/secrets.env"
	sed -i 's/^AGENTRQ_SECRETS_ENCRYPTION_KEY=/AGENTRQ_AUTH_WORKSPACE_TOKEN_KEY=/' "$1/pro.env"
}
# as_two_names_kit DIR: as one after it did, under both names.
as_two_names_kit() {
	sed -i 's/^AGENTRQ_SECRETS_ENCRYPTION_KEY=\(.*\)/&\nWORKSPACE_TOKEN_KEY=\1/' "$1/secrets.env"
	sed -i 's/^AGENTRQ_SECRETS_ENCRYPTION_KEY=\(.*\)/&\nAGENTRQ_AUTH_WORKSPACE_TOKEN_KEY=\1/' "$1/pro.env"
}

printf 'licence-key-for-tests\n' >"$T/licence.key"
printf 'AKIATEST\n' >"$T/s3-ak"
printf 'secret/with+chars=\n' >"$T/s3-sk"
printf 'extern pass "quoted"\n' >"$T/pg-pw"
printf -- '-----BEGIN CERTIFICATE-----\nMIIB\n-----END CERTIFICATE-----\n' >"$T/ca.crt"
common=(--yes --domain example.test --licence-key-file "$T/licence.key"
	--s3-endpoint https://s3.eu-west-1.amazonaws.com --s3-region eu-west-1 --s3-bucket agentrq-test
	--s3-access-key-file "$T/s3-ak" --s3-secret-key-file "$T/s3-sk")

# ---- a leader alone
R=$T/leader
"$SETUP" --render "$R" "${common[@]}" </dev/null >/dev/null 2>"$T/leader.log" || fail "leader: setup.sh failed"
D=$R/deploy
check "leader: a new server has the new sign-in on" sign_in_on "$D"
check "leader: remembered" test "$(kv "$D/setup.env" SIGN_IN)" = yes
check "leader: told it needs a license key" has "$T/leader.log" 'sign-in: it needs a license key'
check "leader: nothing to back up on a new server" hasnt "$T/leader.log" 'back.* up'
check "leader: the renewer is not given it" hasnt "$D/cert.env" AGENTRQ_AUTHN
check "leader: profiles leader,app" test "$(kv "$D/.env" COMPOSE_PROFILES)" = leader,app
check "leader: compose.yaml with the container's tuning" test "$(kv "$D/.env" COMPOSE_FILE)" = compose.yaml:tuning.yaml
check "leader: no db-publish.yaml" test ! -e "$D/db-publish.yaml"
check "leader: the database on the volume" test "$(kv "$D/.env" DATA_DIR)" = "$R/data"
check "leader: the default image" test "$(kv "$D/.env" RP_PRO_IMAGE)" = docker.io/agentrq/agentrq-rp-pro:latest
check "leader: rp.env names the licence file, never the key" bash -c "grep -qx 'AGENTRQ_RP_LICENSE_KEY_FILE=/run/agentrq/licence.key' '$D/rp.env' && ! grep -rq licence-key-for-tests '$D/rp.env' '$D/pro.env' '$D/cert.env' '$D/.env'"
check "leader: the licence key in its file" test "$(cat "$D/licence.key")" = licence-key-for-tests
check "leader: the certificate in the bucket" has "$D/rp.env" '^AGENTRQ_RP_CERT_SOURCE=s3://agentrq-test$'
check "leader: AWS S3 is virtual-hosted" has "$D/rp.env" '^AGENTRQ_RP_S3_PATH_STYLE=false$'
check "leader: the S3 secret as given" test "$(kv "$D/pro.env" AGENTRQ_S3_SECRET_ACCESS_KEY)" = 'secret/with+chars='
check "leader: rp.env has no seeds or upstream" bash -c "! grep -q 'SEEDS\|UPSTREAM\|SIDECAR' '$D/rp.env'"
check "leader: pro.env has no proxy variable" hasnt "$D/pro.env" '^AGENTRQ_RP_'
for v in PORT AGENTRQ_CLUSTER_ENABLED AGENTRQ_SSL_ENABLED AGENTRQ_TRUSTED_PROXIES AGENTRQ_DOMAIN AGENTRQ_INTERNAL_ADDR; do
	check "leader: pro.env leaves $v to the proxy" hasnt "$D/pro.env" "^$v="
done
check "leader: pro.env reaches db" test "$(kv "$D/pro.env" AGENTRQ_POSTGRES_HOST)" = db
check "leader: the base URL" test "$(kv "$D/pro.env" AGENTRQ_BASE_URL)" = https://app.example.test
check "leader: every store in S3" bash -c "[ \$(grep -c '_STORAGE=s3\$' '$D/pro.env') = 4 ]"
key1=$(kv "$D/secrets.env" AGENTRQ_SECRETS_ENCRYPTION_KEY || true)
check "leader: the encryption key is 32 bytes" test "${#key1}" = 32
check "leader: the Prometheus token is 32 characters, as the proxy takes" test "$(kv "$D/secrets.env" PROMETHEUS_TOKEN | tr -d '\n' | wc -c)" = 32
check "leader: one Prometheus token for both" test "$(kv "$D/rp.env" AGENTRQ_PROMETHEUS_TOKEN)" = "$(kv "$D/secrets.env" PROMETHEUS_TOKEN)"
check "leader: the encryption key under its name" has_key "$D" "$key1"
check "leader: and compose gives the app the same" app_keys "$D" "$key1"
check "leader: the database password matches" test "$(kv "$D/pro.env" AGENTRQ_POSTGRES_PASSWORD)" = "$(kv "$D/postgres.env" POSTGRES_PASSWORD)"
check "leader: no pro licence by default" hasnt "$D/pro.env" '^AGENTRQ_LICENSE_'
check "leader: Let's Encrypt by default" has "$D/cert.env" '^AGENTRQ_RP_ACME_DIRECTORY=https://acme-v02.api.letsencrypt.org/directory$'
check "leader: admin@ the domain" has "$D/cert.env" '^AGENTRQ_RP_ACME_EMAIL=admin@example.test$'
check "leader: no test CA" hasnt "$D/cert.env" ACME_CA_CERTS
for f in secrets.env setup.env rp.env pro.env cert.env postgres.env; do
	check "leader: $f is 0600" mode "$D/$f" 600
done
check "leader: licence.key is 0640" mode "$D/licence.key" 640
check "leader: Postgres reaches its folder" mode "$D/pg" 755
check "leader: its certificate readable, its key not" bash -c "[ \$(stat -c %a '$D/pg/server.crt') = 644 ] && [ \$(stat -c %a '$D/pg/pg_hba.conf') = 644 ]"
check "leader: no replication in pg_hba" hasnt "$D/pg/pg_hba.conf" replication
check "leader: agentrq on the bridge only" has "$D/pg/pg_hba.conf" '^host *all *agentrq *samenet *scram-sha-256$'
check "leader: the server's key and certificate" bash -c "openssl x509 -noout -in '$D/pg/server.crt' && [ \$(stat -c %a '$D/pg/server.key') = 600 ]"
check "leader: compose reads it" compose_ok "$D"
check "leader: 262144 open files by default" test "$(kv "$D/.env" NOFILE)" = 262144
check "leader: the container's nine TCP settings" bash -c "[ \$(grep -c '^      net\.' '$D/tuning.yaml') = 9 ]"
check "leader: a port range above every port it listens on" has "$D/tuning.yaml" '^      net.ipv4.ip_local_port_range: "10240 65535"$'
check "leader: keepalives under the proxy's idle limit" has "$D/tuning.yaml" '^      net.ipv4.tcp_keepalive_time: "120"$'
merged() {
	local c
	cd "$D" && { docker compose version >/dev/null 2>&1 || return 0; } && c=$(docker compose config) &&
		grep -q 'net.core.somaxconn: "8192"' <<<"$c" && grep -q 'net.ipv4.ip_unprivileged_port_start: "0"' <<<"$c"
}
check "leader: compose merges them with the image's own" merged
check "leader: the host's drop-in" test -s "$R/host/90-agentrq-rp-pro.conf"
check "leader: fs.nr_open at least the containers' limit" bash -c "grep -qE '^fs.nr_open = 262144\$|^# kept as the host has it \(([0-9]+)\): fs.nr_open\$' '$R/host/90-agentrq-rp-pro.conf'"
check "leader: a limit the host has is kept, never lowered" bash -c "now=\$(cat /proc/sys/fs/file-max); [ \$now -lt 1048576 ] || grep -q '^# kept as the host has it (' '$R/host/90-agentrq-rp-pro.conf'"
check "leader: the host's earlier values recorded" bash -c "grep -q '^fs.file-max=' '$R/host/tuning.previous'"
check "leader: the firewall lets in 80 and 443" bash -c "grep -q '^80/tcp|' '$R/host/firewall.rules' && grep -q '^443/tcp|' '$R/host/firewall.rules'"
check "leader: and SSH" has "$R/host/firewall.rules" '^[0-9]+/tcp\|SSH$'
check "leader: and nothing else" test "$(grep -c . "$R/host/firewall.rules")" = "$(($(grep -c '|SSH$' "$R/host/firewall.rules") + 2))"
secrets1=$(cat "$D/secrets.env")
crt1=$(cat "$D/pg/server.crt")
# Again, with no answer: the last ones, and the same secrets.
"$SETUP" --render "$R" --yes </dev/null >/dev/null 2>&1 || fail "leader: a second run failed"
check "leader again: the secrets kept" test "$(cat "$D/secrets.env")" = "$secrets1"
check "leader again: the certificate kept" test "$(cat "$D/pg/server.crt")" = "$crt1"
check "leader again: the answers kept" test "$(kv "$D/setup.env" DOMAIN)" = example.test
check "leader again: the new sign-in kept" sign_in_on "$D"
check "leader again: the tuning kept" test -s "$D/tuning.yaml"
prev1=$(cat "$R/host/tuning.previous")
"$SETUP" --render "$R" --yes </dev/null >/dev/null 2>&1 || fail "leader: a third run failed"
check "leader again: the earlier values recorded once" test "$(cat "$R/host/tuning.previous")" = "$prev1"
"$SETUP" --render "$R" --yes --no-tuning </dev/null >/dev/null 2>&1 || fail "leader: --no-tuning failed"
check "leader --no-tuning: the container's settings gone" bash -c "[ ! -e '$D/tuning.yaml' ] && [ \"\$(grep '^COMPOSE_FILE=' '$D/.env')\" = COMPOSE_FILE=compose.yaml ]"
check "leader --no-tuning: the host's drop-in and record gone" bash -c "[ ! -e '$R/host/90-agentrq-rp-pro.conf' ] && [ ! -e '$R/host/tuning.previous' ]"
check "leader --no-tuning: remembered" test "$(kv "$D/setup.env" TUNING)" = no
check "leader --no-tuning: compose reads it" compose_ok "$D"
"$SETUP" --render "$R" --yes --no-firewall --operator ops </dev/null >/dev/null 2>&1 || fail "leader: --no-firewall failed"
check "leader --no-firewall: no rules, remembered" bash -c "[ ! -e '$R/host/firewall.rules' ] && grep -qx 'FIREWALL=no' '$D/setup.env'"
check "leader: an operator remembered" test "$(kv "$D/setup.env" OPERATOR)" = ops
"$SETUP" --render "$R" --yes --operator - </dev/null >/dev/null 2>&1 || fail "leader: --operator - failed"
check "leader: --operator - forgets it" test -z "$(kv "$D/setup.env" OPERATOR)"
check "leader: the firewall stays off" test "$(kv "$D/setup.env" FIREWALL)" = no

# ---- a leader with a follower
R=$T/leader2
"$SETUP" --render "$R" "${common[@]}" --follower-addr 10.0.0.12 --addr 10.0.0.11 --nofile 524288 \
	--acme-directory https://pebble.test/dir --acme-ca-certs "$T/ca.crt" --s3-path-style on \
	--pro-licence-key-file "$T/s3-ak" --pro-licence-edition business </dev/null >/dev/null 2>"$T/leader2.log" || fail "leader2: setup.sh failed"
D=$R/deploy
check "leader2: the new sign-in on" sign_in_on "$D"
check "leader2: with a license key, none is asked for" hasnt "$T/leader2.log" 'it needs a license key\|license: a server'
check "leader2: db-publish.yaml added" test "$(kv "$D/.env" COMPOSE_FILE)" = compose.yaml:db-publish.yaml:tuning.yaml
check "leader2: its open files" test "$(kv "$D/.env" NOFILE)" = 524288
check "leader2: compose gives the container that limit" bash -c "cd '$D' && docker compose version >/dev/null 2>&1 || exit 0; docker compose config | grep -A2 'nofile:' | grep -q 'soft: 524288'"
check "leader2: published on the private address only" has "$D/db-publish.yaml" '"10.0.0.11:5432:5432"'
check "leader2: the follower alone may replicate, over TLS" has "$D/pg/pg_hba.conf" '^hostssl *replication *replicator *10.0.0.12/32 *scram-sha-256$'
check "leader2: the test CA" bash -c "grep -q '^AGENTRQ_RP_ACME_CA_CERTS=/run/agentrq/acme-ca.pem$' '$D/cert.env' && cmp -s '$D/acme-ca.pem' '$T/ca.crt'"
check "leader2: path-style on" has "$D/rp.env" '^AGENTRQ_RP_S3_PATH_STYLE=true$'
check "leader2: agentrq-pro's licence" bash -c "grep -q '^AGENTRQ_LICENSE_EDITION=business$' '$D/pro.env' && grep -q '^AGENTRQ_LICENSE_KEY=AKIATEST$' '$D/pro.env'"
check "leader2: compose reads it" compose_ok "$D"
refuses "follower-bundle refuses a terminal" "write it to a file" script -qec "$D/ctl.sh follower-bundle" /dev/null
"$D/ctl.sh" follower-bundle >"$T/bundle" 2>/dev/null || fail "leader2: follower-bundle failed"
refuses "a leader without a follower makes no bundle" "follower-addr first" "$T/leader/deploy/ctl.sh" follower-bundle

# ---- the follower, from the bundle
R=$T/follower
refuses "follower: the address the leader admits" "admits a follower at 10.0.0.12" \
	"$SETUP" --render "$R" --yes --join-bundle-file "$T/bundle" --addr 10.0.0.13
"$SETUP" --render "$R" --yes --join-bundle-file "$T/bundle" --addr 10.0.0.12 </dev/null >/dev/null 2>&1 || fail "follower: setup.sh failed"
D=$R/deploy
check "follower: the database alone, until promoted" test "$(kv "$D/.env" COMPOSE_PROFILES)" = follower
check "follower: the leader's secrets" test "$(cat "$D/secrets.env")" = "$(cat "$T/leader2/deploy/secrets.env")"
check "follower: the leader's answers" bash -c "[ \"\$(grep '^DOMAIN=' '$D/setup.env')\" = 'DOMAIN=example.test' ] && grep -q '^ACME_DIRECTORY=https://pebble.test/dir$' '$D/setup.env'"
check "follower: the leader's licence" cmp -s "$D/licence.key" "$T/leader2/deploy/licence.key"
check "follower: the leader's certificate to check" cmp -s "$D/pg/leader.crt" "$T/leader2/deploy/pg/server.crt"
check "follower: a certificate of its own" bash -c "! cmp -s '$D/pg/server.crt' '$T/leader2/deploy/pg/server.crt'"
check "follower: the leader from the bundle" test "$(kv "$D/postgres.env" LEADER)" = 10.0.0.11
check "follower: the replication password" test "$(kv "$D/postgres.env" REPLICATION_PASSWORD)" = "$(kv "$T/leader2/deploy/secrets.env" REPLICATION_PASSWORD)"
check "follower: its entrypoint" test -s "$D/pg/follower-entrypoint.sh"
check "follower: never published" test ! -e "$D/db-publish.yaml"
check "follower: its own open files, not the leader's" test "$(kv "$D/.env" NOFILE)" = 262144
check "follower: compose reads it" compose_ok "$D"
check "follower: the leader's new sign-in" sign_in_on "$D"
refuses "follower: promote is not the leader's" "promote is a follower's" "$T/leader/deploy/ctl.sh" promote

# A standby never makes a root token or a JWT secret of its own in place of a
# refused one, with the bundle of its leader or without.
as_example() {
	sed -i 's/^ROOT_ACCESS_TOKEN=.*/ROOT_ACCESS_TOKEN=change-me/; s/^JWT_SECRET=.*/JWT_SECRET=agentrq-secret-change-me/' "$1/deploy/secrets.env"
}
two() { printf '%s %s' "$(kv "$1/deploy/secrets.env" ROOT_ACCESS_TOKEN)" "$(kv "$1/deploy/secrets.env" JWT_SECRET)"; }
L=$T/example-leader
R=$T/example-follower
"$SETUP" --render "$L" "${common[@]}" --follower-addr 10.0.0.12 --addr 10.0.0.11 </dev/null >/dev/null 2>&1 || fail "example-leader: setup.sh failed"
as_example "$L"
"$L/deploy/ctl.sh" follower-bundle >"$T/example-bundle" 2>/dev/null || fail "example-leader: follower-bundle failed"
"$SETUP" --render "$R" --yes --join-bundle-file "$T/example-bundle" --addr 10.0.0.12 </dev/null >/dev/null 2>"$T/standby.log" || fail "example-follower: setup.sh failed"
check "standby: none of its own for a leader's example" test "$(two "$R")" = 'change-me agentrq-secret-change-me'
check "standby: told to begin on the leader" has "$T/standby.log" 'ROOT_ACCESS_TOKEN and JWT_SECRET: a default or an example.*run this setup.sh on the leader'
"$SETUP" --render "$L" --yes </dev/null >/dev/null 2>&1 || fail "example-leader: a second run failed"
"$L/deploy/ctl.sh" follower-bundle >"$T/example-bundle2" 2>/dev/null || fail "example-leader: a second follower-bundle failed"
"$SETUP" --render "$R" --yes </dev/null >/dev/null 2>"$T/standby.log" || fail "example-follower: a run without a bundle failed"
check "standby: none of its own without a bundle" test "$(two "$R")" = 'change-me agentrq-secret-change-me'
"$SETUP" --render "$R" --yes --join-bundle-file "$T/example-bundle2" </dev/null >/dev/null 2>"$T/standby.log" || fail "example-follower: the new bundle failed"
check "standby: the leader's new ones" test "$(two "$R")" = "$(two "$L")" -a "$(kv "$R/deploy/pro.env" AGENTRQ_AUTH_ROOT_ACCESS_TOKEN)" = "$(kv "$L/deploy/secrets.env" ROOT_ACCESS_TOKEN)"
check "standby: nothing more to say" hasnt "$T/standby.log" 'a default or an example'
sed -i 's/^ROOT_ACCESS_TOKEN=.*/ROOT_ACCESS_TOKEN=one-the-leader-does-not-have/' "$R/deploy/secrets.env"
"$SETUP" --render "$R" --yes --join-bundle-file "$T/example-bundle" </dev/null >/dev/null 2>&1 || fail "example-follower: the old bundle failed"
check "standby: an old bundle's example does not replace a good one" test "$(kv "$R/deploy/secrets.env" ROOT_ACCESS_TOKEN)" = one-the-leader-does-not-have
"$SETUP" --render "$R" --yes --join-bundle-file "$T/example-bundle2" </dev/null >/dev/null 2>&1 || fail "example-follower: the new bundle again failed"
check "standby: one that differs becomes the leader's" test "$(two "$R")" = "$(two "$L")"
# Promoted, it is the one that serves, so it makes them.
as_example "$R"
echo PROMOTED=yes >>"$R/deploy/setup.env"
"$SETUP" --render "$R" --yes </dev/null >/dev/null 2>&1 || fail "example-follower: a run after promote failed"
check "promoted: random ones" bash -c "! grep -qi change-me '$R/deploy/secrets.env' '$R/deploy/pro.env'"

# ---- an external database
R=$T/external
"$SETUP" --render "$R" "${common[@]}" --db external --postgres-empty yes --postgres-host pg.internal.test --postgres-port 6432 \
	--postgres-user app_user --postgres-db app_db --postgres-password-file "$T/pg-pw" </dev/null >/dev/null 2>&1 ||
	fail "external: setup.sh failed"
D=$R/deploy
check "external: the image alone" test "$(kv "$D/.env" COMPOSE_PROFILES)" = app
check "external: straight to it" bash -c "grep -q '^AGENTRQ_POSTGRES_HOST=pg.internal.test$' '$D/pro.env' && grep -q '^AGENTRQ_POSTGRES_PORT=6432$' '$D/pro.env'"
check "external: its user, database and password" bash -c "grep -q '^AGENTRQ_POSTGRES_USER=app_user$' '$D/pro.env' && grep -q '^AGENTRQ_POSTGRES_DBNAME=app_db$' '$D/pro.env' && grep -q '^AGENTRQ_POSTGRES_PASSWORD=extern pass \"quoted\"$' '$D/pro.env'"
check "external: no Postgres here" test ! -e "$D/postgres.env"
check "external: no TLS settings" hasnt "$D/pro.env" AGENTRQ_POSTGRES_SSL_MODE
check "external: compose reads it" compose_ok "$D"

# ---- an external database over TLS
R=$T/external-tls
"$SETUP" --render "$R" "${common[@]}" --db external --postgres-empty yes --postgres-host pg.internal.test \
	--postgres-password-file "$T/pg-pw" --postgres-tls verify-full --postgres-ca-file "$T/ca.crt" </dev/null >/dev/null 2>&1 ||
	fail "external-tls: setup.sh failed"
D=$R/deploy
check "external-tls: no pooler, agentrq-pro alone" test "$(kv "$D/.env" COMPOSE_PROFILES)" = app
check "external-tls: no PgBouncer image" hasnt "$D/.env" PGBOUNCER_IMAGE
check "external-tls: straight to the database" bash -c "grep -q '^AGENTRQ_POSTGRES_HOST=pg.internal.test$' '$D/pro.env' && grep -q '^AGENTRQ_POSTGRES_PORT=5432$' '$D/pro.env'"
check "external-tls: agentrq-pro checks its certificate" bash -c "grep -q '^AGENTRQ_POSTGRES_SSL_MODE=verify-full$' '$D/pro.env' && grep -q '^AGENTRQ_POSTGRES_SSL_ROOT_CERT=/run/agentrq/db-ca.pem$' '$D/pro.env'"
check "external-tls: against the CA given" cmp -s "$D/db-ca.pem" "$T/ca.crt"
check "external-tls: db-ca.pem is readable" mode "$D/db-ca.pem" 644
check "external-tls: compose mounts it" has "$D/compose.yaml" 'target: /run/agentrq/db-ca.pem'
check "external-tls: compose reads it" compose_ok "$D"

# ---- the same server, from a kit that ran PgBouncer: its CA carries over,
# and the pooler's files, its password among them, are gone.
R=$T/external-tls-old
mkdir -p "$R/deploy/pgbouncer"
cp "$T/ca.crt" "$R/deploy/pgbouncer/ca.crt"
printf '"agentrq" "old pass"\n' >"$R/deploy/pgbouncer/userlist.txt"
"$SETUP" --render "$R" "${common[@]}" --db external --postgres-empty yes --postgres-host pg.internal.test \
	--postgres-password-file "$T/pg-pw" --postgres-tls verify-full </dev/null >/dev/null 2>&1 ||
	fail "external-tls-old: setup.sh failed"
D=$R/deploy
check "external-tls-old: PgBouncer's CA is agentrq-pro's" cmp -s "$D/db-ca.pem" "$T/ca.crt"
check "external-tls-old: and named" has "$D/pro.env" '^AGENTRQ_POSTGRES_SSL_ROOT_CERT=/run/agentrq/db-ca.pem$'
check "external-tls-old: pgbouncer/ is gone" test ! -e "$D/pgbouncer"

# ---- require, with no CA: TLS, and no certificate named
R=$T/external-require
"$SETUP" --render "$R" "${common[@]}" --db external --postgres-empty yes --postgres-host pg.internal.test \
	--postgres-password-file "$T/pg-pw" --postgres-tls require </dev/null >/dev/null 2>&1 ||
	fail "external-require: setup.sh failed"
D=$R/deploy
check "external-require: TLS" has "$D/pro.env" '^AGENTRQ_POSTGRES_SSL_MODE=require$'
check "external-require: no CA named" hasnt "$D/pro.env" AGENTRQ_POSTGRES_SSL_ROOT_CERT
check "external-require: db-ca.pem still there, empty, for compose" test -f "$D/db-ca.pem" -a ! -s "$D/db-ca.pem"
check "external-require: compose reads it" compose_ok "$D"

# ---- secrets from an existing deployment, and a region
printf 'JWT_SECRET=jwt-from-before\nAGENTRQ_SECRETS_ENCRYPTION_KEY=0123456789abcdef0123456789abcdef\nROOT_ACCESS_TOKEN=root-from-before\n' >"$T/import.env"
R=$T/import
"$SETUP" --render "$R" "${common[@]}" --import-secrets "$T/import.env" --region eu --region-home no </dev/null >/dev/null 2>&1 || fail "import: setup.sh failed"
D=$R/deploy
check "import: the JWT secret kept" test "$(kv "$D/pro.env" AGENTRQ_AUTH_JWT_SECRET)" = jwt-from-before
check "import: the encryption key kept" test "$(kv "$D/pro.env" AGENTRQ_SECRETS_ENCRYPTION_KEY)" = 0123456789abcdef0123456789abcdef
check "import: the region" bash -c "grep -q '^AGENTRQ_RP_REGION=eu$' '$D/rp.env' && grep -q '^AGENTRQ_RP_REGION_HOME=false$' '$D/rp.env'"
check "import: no base URL with a region" hasnt "$D/pro.env" AGENTRQ_BASE_URL
check "import: a root token of one's own kept" test "$(kv "$D/pro.env" AGENTRQ_AUTH_ROOT_ACCESS_TOKEN)" = root-from-before

# A root token and a JWT secret agentrq refuses are replaced, once, and it says
# so without printing them.
printf 'JWT_SECRET=AgentRQ-Secret-Change-Me\nAGENTRQ_SECRETS_ENCRYPTION_KEY=0123456789abcdef0123456789abcdef\nROOT_ACCESS_TOKEN= Change-Me \n' >"$T/example.env"
R=$T/import-example
D=$R/deploy
"$SETUP" --render "$R" "${common[@]}" --import-secrets "$T/example.env" </dev/null >/dev/null 2>"$T/example.log" || fail "import-example: setup.sh failed"
root1=$(kv "$D/secrets.env" ROOT_ACCESS_TOKEN)
jwt1=$(kv "$D/secrets.env" JWT_SECRET)
check "import-example: a random root token" test "${#root1}" = 40 -a "$(kv "$D/pro.env" AGENTRQ_AUTH_ROOT_ACCESS_TOKEN)" = "$root1"
check "import-example: a random JWT secret" test "${#jwt1}" = 48 -a "$(kv "$D/pro.env" AGENTRQ_AUTH_JWT_SECRET)" = "$jwt1"
check "import-example: says so of the root token" has "$T/example.log" 'ROOT_ACCESS_TOKEN was a default or an example'
check "import-example: and of the JWT secret" has "$T/example.log" 'JWT_SECRET was an example'
check "import-example: what the server does, and from which version" has "$T/example.log" 'by itself, at its next start on agentrq v0.29.0 or later'
check "import-example: what people do then" has "$T/example.log" 'people sign in once more, MCP clients connect again, and each agent is started again by hand'
check "import-example: none printed" bash -c "! grep -qi -e change-me -e '$root1' -e '$jwt1' '$T/example.log'"
check "import-example: no file keeps the examples" bash -c "! grep -rqi -e change-me '$R'"
"$SETUP" --render "$R" --yes </dev/null >/dev/null 2>"$T/example.log" || fail "import-example: a second run failed"
check "import-example: not made again" test "$(kv "$D/pro.env" AGENTRQ_AUTH_ROOT_ACCESS_TOKEN) $(kv "$D/pro.env" AGENTRQ_AUTH_JWT_SECRET)" = "$root1 $jwt1"
check "import-example: nor said again" hasnt "$T/example.log" 'in its place'
"$SETUP" --render "$R" --yes --import-secrets "$T/example.env" </dev/null >/dev/null 2>"$T/example.log" || fail "import-example: the same import again failed"
check "import-example: nor by the same import again" test "$(kv "$D/pro.env" AGENTRQ_AUTH_ROOT_ACCESS_TOKEN) $(kv "$D/pro.env" AGENTRQ_AUTH_JWT_SECRET)" = "$root1 $jwt1"
# Written as compose takes them, they are examples too; a longer one is not.
n=0
for v in '"agentrq"' "'change-me'" 'agentrq # ours' '"Change-Me" # ours' '   '; do
	n=$((n + 1))
	printf 'JWT_SECRET=%s\nAGENTRQ_SECRETS_ENCRYPTION_KEY=0123456789abcdef0123456789abcdef\nROOT_ACCESS_TOKEN=%s\n' "$v" "$v" >"$T/quoted.env"
	"$SETUP" --render "$T/quoted$n" "${common[@]}" --import-secrets "$T/quoted.env" </dev/null >/dev/null 2>&1 || fail "import-example: <$v>: setup.sh failed"
	root2=$(kv "$T/quoted$n/deploy/pro.env" AGENTRQ_AUTH_ROOT_ACCESS_TOKEN)
	jwt2=$(kv "$T/quoted$n/deploy/pro.env" AGENTRQ_AUTH_JWT_SECRET)
	check "import-example: <$v> replaced" test "${#root2} ${#jwt2}" = "40 48"
done
printf 'JWT_SECRET=agentrq-of-my-own\nAGENTRQ_SECRETS_ENCRYPTION_KEY=0123456789abcdef0123456789abcdef\nROOT_ACCESS_TOKEN="change-me-not"\n' >"$T/own.env"
"$SETUP" --render "$T/own" "${common[@]}" --import-secrets "$T/own.env" </dev/null >/dev/null 2>"$T/own.log" || fail "import-own: setup.sh failed"
check "import-own: a short JWT secret: said how to change it" has "$T/own.log" 'JWT_SECRET is short (17 characters)'
check "import-own: a long one is no matter" hasnt "$T/example.log" 'is short'
check "import-own: both kept" test "$(kv "$T/own/deploy/pro.env" AGENTRQ_AUTH_JWT_SECRET) $(kv "$T/own/deploy/pro.env" AGENTRQ_AUTH_ROOT_ACCESS_TOKEN)" = 'agentrq-of-my-own "change-me-not"'
# A license for a server that has started before goes on its admin page.
"$SETUP" --render "$T/own" --yes --sign-in yes --pro-licence-key-file "$T/s3-ak" --pro-licence-edition commercial </dev/null >/dev/null 2>"$T/own.log" || fail "import-own: a license failed"
check "a license for a server set up before: said where it goes" has "$T/own.log" 'license: a server that has started before'
"$SETUP" --render "$T/import-licence" "${common[@]}" --import-secrets "$T/own.env" --sign-in yes --pro-licence-key-file "$T/s3-ak" --pro-licence-edition commercial </dev/null >/dev/null 2>"$T/own.log" || fail "import-licence: setup.sh failed"
check "import with a license: said where it goes" has "$T/own.log" 'license: a server that has started before'
check "import with a license: and that the sign-in needs it there" has "$T/own.log" 'until /admin, License, has one'
# One an older kit imported goes at the next run.
sed -i 's/^JWT_SECRET=.*/JWT_SECRET=agentrq-secret-change-me/; s/^ROOT_ACCESS_TOKEN=.*/ROOT_ACCESS_TOKEN=agentrq/' "$D/secrets.env"
"$SETUP" --render "$R" --yes </dev/null >/dev/null 2>&1 || fail "import-example: a run on an older import failed"
check "import-example: an older import's root token replaced" test "$(kv "$D/secrets.env" ROOT_ACCESS_TOKEN)" != agentrq -a "$(kv "$D/pro.env" AGENTRQ_AUTH_ROOT_ACCESS_TOKEN)" != agentrq
check "import-example: and its JWT secret" bash -c "! grep -rqi change-me '$R'"
printf 'JWT_SECRET=x\nAGENTRQ_SECRETS_ENCRYPTION_KEY=short\n' >"$T/bad-import.env"
printf 'JWT_SECRET=x\nAGENTRQ_SECRETS_ENCRYPTION_KEY=0123456789abcdef0123456789abcdef\nPROMETHEUS_TOKEN=tooshort\n' >"$T/bad-token.env"

# ---- a server set up by the current release, run again: it is told to back
# up and keeps its settings until it says yes.
R=$T/old
D=$R/deploy
"$SETUP" --render "$R" "${common[@]}" </dev/null >/dev/null 2>&1 || fail "old: setup.sh failed"
as_current_release "$D"
pro_env1=$(cat "$D/pro.env")
"$SETUP" --render "$R" --yes </dev/null >/dev/null 2>"$T/old.log" || fail "old: a second run failed"
check "old: the new sign-in not added without a yes" sign_in_off "$D"
check "old: every other setting as it was" test "$(cat "$D/pro.env")" = "$pro_env1"
check "old: told to back up the database first" has "$T/old.log" 'back up the database first'
check "old: and how, on the volume, for its owner alone" has "$T/old.log" "umask 077; cd \"$D\" \&\& f=\"$R/before-sign-in-\$(date +%F-%H%M).dump\" \&\& docker compose exec -T postgres pg_dump"
check "old: the printed backup works from any folder" printed_backup "$T/old.log" "$R"
check "old: told about the license key" has "$T/old.log" 'without one, only root can sign in'
check "old: told that only root signs in without it" has "$T/old.log" 'only root can sign in while it is off'
check "old: and how to turn it on" has "$T/old.log" 'setup.sh --sign-in yes'
check "old: nothing remembered, so it is told again" test -z "$(kv "$D/setup.env" SIGN_IN)"
"$SETUP" --render "$R" --yes </dev/null >/dev/null 2>"$T/old.log" || fail "old: a third run failed"
check "old: told again" has "$T/old.log" 'back up the database first'
"$SETUP" --render "$R" --yes --sign-in yes </dev/null >/dev/null 2>"$T/old.log" || fail "old: --sign-in yes failed"
check "old --sign-in yes: on" sign_in_on "$D"
check "old --sign-in yes: said, with the backup" has "$T/old.log" 'turned on (AGENTRQ_AUTHN_ENABLED=true).*backed up before'
check "old --sign-in yes: the license key" has "$T/old.log" 'sign-in: it needs a license key'
"$SETUP" --render "$R" --yes </dev/null >/dev/null 2>"$T/old.log" || fail "old: a run after --sign-in yes failed"
check "old, then again: on, and nothing more to say" bash -c "! grep -q 'sign-in:' '$T/old.log'"
check "old, then again: still on" sign_in_on "$D"
"$SETUP" --render "$R" --yes --sign-in no </dev/null >/dev/null 2>"$T/old.log" || fail "old: --sign-in no failed"
check "old --sign-in no: the line gone" sign_in_off "$D"
check "old --sign-in no: warned" has "$T/old.log" 'only root can sign in while the add-on is off'
"$SETUP" --render "$R" --yes </dev/null >/dev/null 2>"$T/old.log" || fail "old: a run after --sign-in no failed"
check "old, after no: remembered" test "$(kv "$D/setup.env" SIGN_IN)" = no
check "old, after no: told who signs in without it, and not to back up again" bash -c "grep -q 'sign-in: left to the admin page.*only root can sign in' '$T/old.log' && ! grep -q 'back up the database' '$T/old.log'"
# An update is what brings the release that signs in only root without it.
mkdir -p "$T/no-docker"
printf '#!/bin/sh\n' >"$T/no-docker/docker"
chmod +x "$T/no-docker/docker"
PATH="$T/no-docker:$PATH" "$D/ctl.sh" update 2>"$T/update.log" || fail "old: update failed"
check "old, after no: an update says so too, and to back up" has "$T/update.log" 'back up the database first'
echo 'AGENTRQ_AUTHN_ENABLED=false # off for now' >>"$D/pro.env"
PATH="$T/no-docker:$PATH" "$D/ctl.sh" update 2>"$T/update.log" || fail "old, false by hand: update failed"
check "old, false by hand: an update says so" has "$T/update.log" 'only root can sign in unless the sign-in add-on is on'
sed -i 's/^AGENTRQ_AUTHN_ENABLED=.*/AGENTRQ_AUTHN_ENABLED="true" # on/' "$D/pro.env"
PATH="$T/no-docker:$PATH" "$D/ctl.sh" update 2>"$T/update.log" || fail "old, on by hand: update failed"
check "old, on by hand: an update has nothing to say" hasnt "$T/update.log" 'sign-in:'

# The line, put into pro.env by hand, stays.
R=$T/old-by-hand
D=$R/deploy
"$SETUP" --render "$R" "${common[@]}" </dev/null >/dev/null 2>&1 || fail "old-by-hand: setup.sh failed"
as_current_release "$D"
echo 'AGENTRQ_AUTHN_ENABLED="true" # turned on by hand' >>"$D/pro.env"
echo AGENTRQ_AUTHN_RESTORE_ACCOUNTS=true >>"$D/pro.env"
"$SETUP" --render "$R" --yes </dev/null >/dev/null 2>"$T/old.log" || fail "old-by-hand: a second run failed"
check "old, the line added by hand: kept" sign_in_on "$D"
check "old, the line added by hand: not told to add it" bash -c "! grep -q 'sign-in:' '$T/old.log'"
check "a restore line left in pro.env is removed" hasnt "$D/pro.env" AGENTRQ_AUTHN_RESTORE_ACCOUNTS

# At a terminal: asked after it is told to back up. Enter leaves it as it is.
R=$T/old-asked
D=$R/deploy
"$SETUP" --render "$R" "${common[@]}" </dev/null >/dev/null 2>&1 || fail "old-asked: setup.sh failed"
as_current_release "$D"
# Every answer with a default is a flag; Enter for the five that may be empty,
# then the sign-in question, then "Go on?".
asked="$SETUP --render $R --db leader --domain example.test --image img --public-bind 0.0.0.0 --nofile 262144 --tuning yes --firewall yes --s3-endpoint https://s3.test --s3-region r --s3-bucket b --s3-path-style off --admin-email a@example.test --acme-directory https://ca.test/dir"
out=$(printf '\n\n\n\n\n\ny\n' | script -qec "$asked" /dev/null) || true
check "old, asked, Enter: not turned on" sign_in_off "$D"
check "old, asked, Enter: not remembered" test -z "$(kv "$D/setup.env" SIGN_IN)"
check "old, asked: told to back up before the question" before "back up the database first" "Is the database backed up" "$out"
out=$(printf '\n\n\n\n\ny\ny\n' | script -qec "$asked" /dev/null) || true
check "old, asked, y: turned on" sign_in_on "$D"
as_current_release "$D"
out=$(printf '\n\n\n\n\nNo\ny\n' | script -qec "$asked" /dev/null) || true
check "old, asked, No: remembered" test "$(kv "$D/setup.env" SIGN_IN)" = no

# A follower of a leader without it gets none; with the leader's yes it does,
# whatever it answered before.
R=$T/old-leader
"$SETUP" --render "$R" "${common[@]}" --follower-addr 10.0.0.22 --addr 10.0.0.21 </dev/null >/dev/null 2>&1 || fail "old-leader: setup.sh failed"
as_current_release "$R/deploy"
"$R/deploy/ctl.sh" follower-bundle >"$T/old-bundle" 2>/dev/null || fail "old-leader: follower-bundle failed"
R=$T/old-follower
D=$R/deploy
"$SETUP" --render "$R" --yes --join-bundle-file "$T/old-bundle" --addr 10.0.0.22 </dev/null >/dev/null 2>"$T/old.log" || fail "old-follower: setup.sh failed"
check "follower of a leader without it: not added" sign_in_off "$D"
check "follower of a leader without it: told where to back up" has "$T/old.log" 'on the leader, whose database this is'
"$SETUP" --render "$R" --yes --sign-in no </dev/null >/dev/null 2>&1 || fail "old-follower: --sign-in no failed"
"$SETUP" --render "$T/old-leader" --yes --sign-in yes </dev/null >/dev/null 2>&1 || fail "old-leader: --sign-in yes failed"
"$T/old-leader/deploy/ctl.sh" follower-bundle >"$T/new-bundle" 2>/dev/null || fail "old-leader: a second follower-bundle failed"
"$SETUP" --render "$R" --yes --join-bundle-file "$T/new-bundle" </dev/null >/dev/null 2>&1 || fail "old-follower: the new bundle failed"
check "follower: the leader's yes wins" sign_in_on "$D"
"$SETUP" --render "$T/old-leader" --yes --sign-in no </dev/null >/dev/null 2>&1 || fail "old-leader: --sign-in no failed"
"$T/old-leader/deploy/ctl.sh" follower-bundle >"$T/no-bundle" 2>/dev/null || fail "old-leader: a third follower-bundle failed"
"$SETUP" --render "$R" --yes --join-bundle-file "$T/no-bundle" </dev/null >/dev/null 2>&1 || fail "old-follower: the bundle with a no failed"
check "follower: the leader's no wins" sign_in_off "$D"
# Promoted, it is told how to back up its own database.
as_current_release "$D"
echo PROMOTED=yes >>"$D/setup.env"
"$SETUP" --render "$R" --yes </dev/null >/dev/null 2>"$T/old.log" || fail "old-follower: a run after promote failed"
check "promoted follower: told to back up its own database" has "$T/old.log" 'exec -T postgres-follower pg_dump'
check "promoted follower: the printed backup works" printed_backup "$T/old.log" "$R"
check "promoted follower: not sent to the old leader" hasnt "$T/old.log" 'on the leader, whose database this is'

# An external database, and a database that exists under a new server.
R=$T/old-external
D=$R/deploy
"$SETUP" --render "$R" "${common[@]}" --db external --postgres-empty yes --postgres-host pg.internal.test --postgres-password-file "$T/pg-pw" </dev/null >/dev/null 2>&1 || fail "old-external: setup.sh failed"
as_current_release "$D"
"$SETUP" --render "$R" --yes </dev/null >/dev/null 2>"$T/old.log" || fail "old-external: a second run failed"
check "old external: not added" sign_in_off "$D"
check "old external: told to back up that database" has "$T/old.log" 'of the database agentrq on pg.internal.test'
R=$T/imported
D=$R/deploy
"$SETUP" --render "$R" "${common[@]}" --import-secrets "$T/import.env" </dev/null >/dev/null 2>"$T/old.log" || fail "imported: setup.sh failed"
check "an existing database's secrets: not added without a yes" sign_in_off "$D"
check "an existing database's secrets: told to back up" has "$T/old.log" 'back up the database first'

# ---- the encryption key's name
# A server an older kit set up: the next run keeps the key, byte for byte, under
# its name, and takes the old one out.
key='Ab+/=-_.:,;@%^&*()[]{}<>?!~|0123'
printf 'JWT_SECRET=jwt-from-before\nWORKSPACE_TOKEN_KEY=%s\n' "$key" >"$T/key.env"
R=$T/key
D=$R/deploy
"$SETUP" --render "$R" "${common[@]}" --import-secrets "$T/key.env" </dev/null >/dev/null 2>&1 || fail "key: setup.sh failed"
check "import: an older kit's file" has_key "$D" "$key"
cp "$D/secrets.env" "$T/key.secrets"
cp "$D/pro.env" "$T/key.pro"
for kit in as_older_kit as_two_names_kit; do
	"$kit" "$D"
	check "$kit: the old name is there" bash -c "grep -q '^WORKSPACE_TOKEN_KEY=' '$D/secrets.env' && grep -q '^AGENTRQ_AUTH_WORKSPACE_TOKEN_KEY=' '$D/pro.env'"
	"$SETUP" --render "$R" --yes </dev/null >/dev/null 2>"$T/key.log" || fail "key: a run on the files of $kit failed"
	check "$kit: the key kept, under its name alone" has_key "$D" "$key"
	check "$kit: compose gives the app the same key" app_keys "$D" "$key"
	check "$kit: nothing else changed" bash -c "cmp '$D/secrets.env' '$T/key.secrets' && cmp '$D/pro.env' '$T/key.pro'"
	check "$kit: no word about it, and no key kept as dropped" bash -c "! grep -qi 'token_key\|old name\|no longer on it' '$T/key.log' && [ ! -e '$D/old-keys.env' ]"
done
# One of the two files from an older kit, as a copy put back is.
for f in secrets.env pro.env; do
	as_older_kit "$D"
	cp "$T/key.${f%%.*}" "$D/$f"
	"$SETUP" --render "$R" --yes </dev/null >/dev/null 2>&1 || fail "key: a run with $f alone under the name failed"
	check "$f alone under the name: the key kept" has_key "$D" "$key"
done
# Two keys: it stops, and changes nothing.
echo WORKSPACE_TOKEN_KEY=$other >>"$D/secrets.env"
cp "$D/secrets.env" "$T/key.secrets"
refuses "two keys in secrets.env" "secrets.env holds two different keys" "$SETUP" --render "$R" --yes
check "two keys in secrets.env: nothing changed" bash -c "cmp '$D/secrets.env' '$T/key.secrets' && cmp '$D/pro.env' '$T/key.pro'"
# An import takes either name, and the server's old env var name.
n=0
for names in AGENTRQ_SECRETS_ENCRYPTION_KEY AGENTRQ_AUTH_WORKSPACE_TOKEN_KEY 'AGENTRQ_SECRETS_ENCRYPTION_KEY WORKSPACE_TOKEN_KEY'; do
	n=$((n + 1))
	{
		echo JWT_SECRET=jwt-from-before
		for name in $names; do printf '%s=%s\n' "$name" "$key"; done
	} >"$T/key.env"
	"$SETUP" --render "$T/key$n" "${common[@]}" --import-secrets "$T/key.env" </dev/null >/dev/null 2>&1 || fail "import: <$names>: setup.sh failed"
	check "import: <$names>" has_key "$T/key$n/deploy" "$key"
done
printf 'JWT_SECRET=x\nAGENTRQ_SECRETS_ENCRYPTION_KEY=%s\nWORKSPACE_TOKEN_KEY=fedcba9876543210fedcba9876543210\n' "$key" >"$T/two-keys.env"
refuses "two keys in an import" "two-keys.env holds two different keys" "$SETUP" --render "$T/x16" "${common[@]}" --import-secrets "$T/two-keys.env"
check "two keys in an import: nothing written" test ! -e "$T/x16/deploy/secrets.env"
printf 'JWT_SECRET=x\nWORKSPACE_TOKEN_KEY=%s\nAGENTRQ_AUTH_WORKSPACE_TOKEN_KEY=fedcba9876543210fedcba9876543210\n' "$key" >"$T/two-old.env"
refuses "two keys under the old names: it names them" "under WORKSPACE_TOKEN_KEY and AGENTRQ_AUTH_WORKSPACE_TOKEN_KEY" "$SETUP" --render "$T/x19" "${common[@]}" --import-secrets "$T/two-old.env"
printf 'JWT_SECRET=x\n' >"$T/no-key.env"
refuses "an import with no key" "must hold JWT_SECRET and AGENTRQ_SECRETS_ENCRYPTION_KEY" "$SETUP" --render "$T/x17" "${common[@]}" --import-secrets "$T/no-key.env"

# A standby and a leader on kits of two ages: the follower gets the leader's key.
R=$T/key-leader
"$SETUP" --render "$R" "${common[@]}" --follower-addr 10.0.0.32 --addr 10.0.0.31 </dev/null >/dev/null 2>&1 || fail "key-leader: setup.sh failed"
key=$(kv "$R/deploy/secrets.env" AGENTRQ_SECRETS_ENCRYPTION_KEY || true)
bundle() { "$R/deploy/ctl.sh" follower-bundle 2>/dev/null >"$1" || fail "key-leader: follower-bundle failed"; }
join() { "$SETUP" --render "$1" --yes --join-bundle-file "$2" --addr 10.0.0.32; }
bundle "$T/new-name-bundle"
check "a bundle: the key under its name alone" test "$(base64 -d <"$T/new-name-bundle" | tar -xzO ./secrets.env | grep -c "_KEY=$key\$")" = 1
join "$T/key-follower2" "$T/new-name-bundle" </dev/null >/dev/null 2>&1 || fail "key-follower2: setup.sh failed"
check "a bundle: the follower has the key" has_key "$T/key-follower2/deploy" "$key"
cp "$R/deploy/secrets.env" "$T/key.secrets"
sed -i 's/^AGENTRQ_SECRETS_ENCRYPTION_KEY=/WORKSPACE_TOKEN_KEY=/' "$R/deploy/secrets.env"
bundle "$T/older-kit-bundle"
join "$T/key-follower" "$T/older-kit-bundle" </dev/null >/dev/null 2>&1 || fail "key-follower: setup.sh failed"
check "an older kit's leader: the follower has its key" has_key "$T/key-follower/deploy" "$key"
cp "$T/key.secrets" "$R/deploy/secrets.env"
echo WORKSPACE_TOKEN_KEY=fedcba9876543210fedcba9876543210 >>"$R/deploy/secrets.env"
bundle "$T/two-keys-bundle"
refuses "two keys in a bundle" "in the bundle, holds two different keys" join "$T/x18" "$T/two-keys-bundle"

# A standby's database is a copy of the leader's: it takes the leader's key over
# one of its own.
F=$T/key-follower
other_key "$F/deploy/secrets.env"
other_key "$F/deploy/pro.env"
"$SETUP" --render "$F" --yes </dev/null >/dev/null 2>&1 || fail "key-follower: a run without a bundle failed"
check "standby: without a bundle, the key it has" has_key "$F/deploy" fedcba9876543210fedcba9876543210
join "$F" "$T/older-kit-bundle" </dev/null >/dev/null 2>&1 || fail "key-follower: the bundle again failed"
check "standby: the leader's key over its own" has_key "$F/deploy" "$key"
# Two keys of its own do not stop it either, with the leader's in a bundle.
echo WORKSPACE_TOKEN_KEY=$other >>"$F/deploy/secrets.env"
refuses "standby with two keys, no bundle" "holds two different keys" "$SETUP" --render "$F" --yes
join "$F" "$T/older-kit-bundle" </dev/null >/dev/null 2>&1 || fail "key-follower: two keys of its own and a bundle failed"
check "standby with two keys: the leader's" has_key "$F/deploy" "$key"
# Promoted, its own database is what it reads: its key stays.
other_key "$F/deploy/secrets.env"
other_key "$F/deploy/pro.env"
echo PROMOTED=yes >>"$F/deploy/setup.env"
join "$F" "$T/older-kit-bundle" </dev/null >/dev/null 2>&1 || fail "key-follower: a run after promote failed"
check "promoted: the key it has" has_key "$F/deploy" fedcba9876543210fedcba9876543210

# ---- a server that exists never gets another key
# stops NAME PATTERN DIR ARGS...: setup.sh on DIR refuses, saying PATTERN, and
# leaves its files as they were.
stops() {
	local name=$1 pat=$2 dir=$3
	shift 3
	rm -rf "$T/before"
	cp -a "$dir" "$T/before"
	refuses "$name" "$pat" "$SETUP" --render "$dir" --yes "$@"
	check "$name: nothing changed" diff -r -x rekey.lock "$T/before" "$dir"
}
K=0123456789abcdef0123456789abcdef
printf 'JWT_SECRET=a-jwt-secret-of-more-than-32-characters\nAGENTRQ_SECRETS_ENCRYPTION_KEY=%s\n' "$K" >"$T/k.env"
"$SETUP" --render "$T/kept" "${common[@]}" --import-secrets "$T/k.env" </dev/null >/dev/null 2>&1 || fail "kept: setup.sh failed"
mkdir "$T/kept/data/postgres/19"
again() { # again NAME: a copy of that server, to damage
	R=$T/kept-$1 D=$T/kept-$1/deploy
	cp -a "$T/kept" "$R"
}
none="does not have its encryption key"
again both
no_key "$D/secrets.env"
stops "secrets.env without its key" "$none.*AGENTRQ_SECRETS_ENCRYPTION_KEY and ROOT_ACCESS_TOKEN (pro.env" "$R"
no_key "$D/pro.env"
stops "no key in secrets.env nor pro.env" "$none" "$R"
echo "WORKSPACE_TOKEN_KEY=$K" >>"$D/secrets.env"
"$SETUP" --render "$R" --yes </dev/null >/dev/null 2>&1 || fail "kept: the key put back: setup.sh failed"
check "the key's line put back, as it says" has_key "$D" "$K"
again gone
rm "$D/secrets.env"
stops "secrets.env gone" "$none" "$R"
again emptied
: >"$D/secrets.env"
stops "secrets.env empty" "$none" "$R"
again no-folder
rm -r "$D"
stops "the deploy folder gone, the database there" "$none" "$R" "${common[@]}"
# With no copy of secrets.env, what the message names is enough; the key alone is
# not, as Postgres keeps the password it was made with.
again rebuilt
as_current_release "$D"
pw=$(kv "$D/postgres.env" POSTGRES_PASSWORD)
echo "AGENTRQ_SECRETS_ENCRYPTION_KEY=$K" >"$D/secrets.env"
s3=(--s3-access-key-file "$T/s3-ak" --s3-secret-key-file "$T/s3-sk")
stops "secrets.env with the key alone" "does not have its POSTGRES_PASSWORD" "$R" "${s3[@]}"
rm "$D/secrets.env"
stops "an import without the database's password" "does not have its POSTGRES_PASSWORD" "$R" "${s3[@]}" --import-secrets "$T/k.env"
printf 'AGENTRQ_SECRETS_ENCRYPTION_KEY=%s\nPOSTGRES_PASSWORD=%s\n' "$K" "$pw" >"$D/secrets.env"
rm "$D/setup.env"
"$SETUP" --render "$R" "${common[@]}" </dev/null >/dev/null 2>"$T/rebuilt.log" || fail "rebuilt: setup.sh failed"
check "secrets.env made again as it says: the key" has_key "$D" "$K"
check "secrets.env made again as it says: the password" test "$(kv "$D/postgres.env" POSTGRES_PASSWORD) $(kv "$D/pro.env" AGENTRQ_POSTGRES_PASSWORD)" = "$pw $pw"
check "secrets.env made again: said which secrets are new" has "$T/rebuilt.log" 'had no JWT_SECRET, ROOT_ACCESS_TOKEN, CLUSTER_SECRET, PROMETHEUS_TOKEN, REPLICATION_PASSWORD: made new'
"$SETUP" --render "$R" --yes </dev/null >/dev/null 2>"$T/rebuilt.log" || fail "rebuilt: a second run failed"
check "secrets.env made again, then again: nothing new" hasnt "$T/rebuilt.log" 'made new'
check "a new server: not told of new secrets" hasnt "$T/leader.log" 'made new'
check "without setup.env: the new sign-in not added without a yes" sign_in_off "$D"
check "without setup.env: told to back up" has "$T/rebuilt.log" 'back up the database first'
again edited
other_key "$D/secrets.env"
stops "secrets.env with another key than the server's" "not the one this server runs with" "$R"
printf 'JWT_SECRET=a-jwt-secret-of-more-than-32-characters\nAGENTRQ_SECRETS_ENCRYPTION_KEY=%s\n' "$other" >"$T/other.env"
again import
stops "an import of another key over a server" "not the one this server runs with" "$R" --import-secrets "$T/other.env"
"$SETUP" --render "$R" --yes --import-secrets "$T/k.env" </dev/null >/dev/null 2>&1 || fail "kept: its own key imported: setup.sh failed"
check "an import of the server's own key" has_key "$D" "$K"
no_key "$D/pro.env"
"$SETUP" --render "$R" --yes --import-secrets "$T/other.env" </dev/null >/dev/null 2>&1 || fail "kept: a database put in its place: setup.sh failed"
check "an import, with the lines gone from pro.env as it says" has_key "$D" "$other"

# As compose reads a value: quotes and a comment are not part of the key.
n=0
for v in "\"$K\"" "'$K'" "$K # ours" "'$K' # ours" " $K "; do
	n=$((n + 1))
	again "written$n"
	for f in secrets.env pro.env; do
		no_key "$D/$f"
		printf '%s=%s\n' WORKSPACE_TOKEN_KEY "$v" >>"$D/$f"
	done
	"$SETUP" --render "$R" --yes </dev/null >/dev/null 2>&1 || fail "written <$v>: setup.sh failed"
	check "a server's key written <$v>: kept" has_key "$D" "$K"
	printf 'JWT_SECRET=a-jwt-secret-of-more-than-32-characters\nAGENTRQ_SECRETS_ENCRYPTION_KEY=%s\n' "$v" >"$T/v.env"
	"$SETUP" --render "$T/v$n" "${common[@]}" --import-secrets "$T/v.env" </dev/null >/dev/null 2>&1 || fail "import <$v>: setup.sh failed"
	check "import: the key written <$v>" has_key "$T/v$n/deploy" "$K"
done
printf 'WORKSPACE_TOKEN_KEY="%s"\nWORKSPACE_TOKEN_KEY=%s\nJWT_SECRET=x\n' "$K" "$other" >"$T/v.env"
refuses "two lines of one name, two keys" "two different keys" "$SETUP" --render "$T/x20" "${common[@]}" --import-secrets "$T/v.env"
# What compose would change on the way to the server. A lone $ it leaves.
# shellcheck disable=SC2016
for v in '0123456789$abcdef0123456789abcde' '0123456789$$bcdef0123456789abcde' '0123456789${bcdef0123456789abcde' '"0123456789abcdef0123456789abcde'; do
	printf 'JWT_SECRET=x\nWORKSPACE_TOKEN_KEY=%s\n' "$v" >"$T/v.env"
	refuses "a key compose changes <$v>" "compose would change it" "$SETUP" --render "$T/x21" "${common[@]}" --import-secrets "$T/v.env"
done
printf 'JWT_SECRET=x\nWORKSPACE_TOKEN_KEY=0123456789abcdef #123456789abcde\n' >"$T/v.env"
refuses "a key with a space and #" "must be 32 bytes.*not 16" "$SETUP" --render "$T/x22" "${common[@]}" --import-secrets "$T/v.env"
v='0123456789$-abcdef0123456789abc$'
printf 'JWT_SECRET=x\nWORKSPACE_TOKEN_KEY=%s\n' "$v" >"$T/v.env"
"$SETUP" --render "$T/dollar" "${common[@]}" --import-secrets "$T/v.env" </dev/null >/dev/null 2>&1 || fail "dollar: setup.sh failed"
check "a key with a \$ compose leaves" has_key "$T/dollar/deploy" "$v"
# compose config writes a $ as $$.
check "a key with a \$ compose leaves: the app gets it" app_keys "$T/dollar/deploy" "${v//\$/\$\$}"
printf 'JWT_SECRET=x\nWORKSPACE_TOKEN_KEY=0123456789abcdef0123456789abcd\303\251\n' >"$T/v.env"
"$SETUP" --render "$T/bytes" "${common[@]}" --import-secrets "$T/v.env" </dev/null >/dev/null 2>&1 || fail "bytes: setup.sh failed"
check "a key of 32 bytes in 31 characters" test -s "$T/bytes/deploy/pro.env"

# An external database: a new key only when it is said to be new.
ext=("${common[@]}" --db external --postgres-host pg.internal.test --postgres-password-file "$T/pg-pw")
refuses "external: not said to be new" "postgres-empty yes.*import-secrets" "$SETUP" --render "$T/ext" "${ext[@]}"
refuses "external: said to have data" "postgres-empty yes.*import-secrets" "$SETUP" --render "$T/ext" "${ext[@]}" --postgres-empty no
check "external: nothing written" test ! -e "$T/ext/deploy"
"$SETUP" --render "$T/ext-import" "${ext[@]}" --import-secrets "$T/k.env" </dev/null >/dev/null 2>&1 || fail "ext-import: setup.sh failed"
check "external, with its secrets: its key" has_key "$T/ext-import/deploy" "$K"
"$SETUP" --render "$T/ext-import" --yes </dev/null >/dev/null 2>&1 || fail "ext-import: a second run failed"
check "external, run again: not asked" has_key "$T/ext-import/deploy" "$K"
no_key "$T/ext-import/deploy/secrets.env"
stops "external: secrets.env without its key" "$none" "$T/ext-import" --postgres-empty yes
# At a terminal it is asked, after Enter for the four that may be empty.
asked="$SETUP --render $T/ext-asked --db external --postgres-host h --postgres-port 5432 --postgres-user u --postgres-db d --postgres-tls off --postgres-password-file $T/pg-pw --domain example.test --image img --public-bind 0.0.0.0 --nofile 262144 --tuning yes --firewall yes --s3-endpoint https://s3.test --s3-region r --s3-bucket b --s3-path-style off --s3-access-key-file $T/s3-ak --s3-secret-key-file $T/s3-sk --licence-key-file $T/licence.key --admin-email a@example.test --acme-directory https://ca.test/dir"
out=$(printf '\n\n\n\n\n' | script -qec "$asked" /dev/null) || true
check "external, asked, Enter: stopped" test ! -e "$T/ext-asked/deploy" -a -n "$(line_of 'Is the database d on h new' "$out")"
out=$(printf '\n\n\n\ny\ny\n' | script -qec "$asked" /dev/null) || true
check "external, asked, y: made" test -s "$T/ext-asked/deploy/secrets.env"

# A standby makes no key of its own, whatever is missing.
L=$T/key-leader/deploy
cp "$T/key.secrets" "$L/secrets.env"
key=$(kv "$L/secrets.env" AGENTRQ_SECRETS_ENCRYPTION_KEY)
no_key "$L/secrets.env"
R=$T/key-leader bundle "$T/no-key-bundle"
cp "$T/key.secrets" "$L/secrets.env"
R=$T/key-leader bundle "$T/good-bundle"
# The leader's own replication password lost: its standby has the old one.
cp -a "$T/key-leader" "$T/leader-lost"
sed -i '/^REPLICATION_PASSWORD=/d' "$T/leader-lost/deploy/secrets.env"
stops "a leader without its standby's password" "REPLICATION_PASSWORD, which the standby at 10.0.0.32" "$T/leader-lost"
mv "$T/leader-lost/deploy/setup.env" "$T/lost.setup"
stops "a leader without that password or setup.env" "REPLICATION_PASSWORD, which the standby at 10.0.0.32" "$T/leader-lost" "${common[@]}" --follower-addr 10.0.0.32 --addr 10.0.0.31
mv "$T/lost.setup" "$T/leader-lost/deploy/setup.env"
echo REPLICATION_PASSWORD=0a1b2c3d4e5f60718293a4b5c6d7e8f901234567 >>"$T/leader-lost/deploy/secrets.env"
"$SETUP" --render "$T/leader-lost" --yes </dev/null >/dev/null 2>&1 || fail "leader-lost: a new password failed"
check "a leader whose standby is gone: the new password kept" has "$T/leader-lost/deploy/secrets.env" '^REPLICATION_PASSWORD=0a1b2c3d4e5f60718293a4b5c6d7e8f901234567$'
# Without a standby so far, its first one gets a new password.
again first-standby
sed -i '/^REPLICATION_PASSWORD=/d' "$D/secrets.env"
"$SETUP" --render "$R" --yes --follower-addr 10.0.0.32 --addr 10.0.0.31 </dev/null >/dev/null 2>&1 || fail "first-standby: setup.sh failed"
check "a first standby: a password made for it" test -n "$(kv "$D/secrets.env" REPLICATION_PASSWORD || true)"
own="takes the leader's encryption key"
refuses "a new standby, a bundle with no key" "$own" join "$T/x23" "$T/no-key-bundle"
S=$T/key-standby
join "$S" "$T/good-bundle" </dev/null >/dev/null 2>&1 || fail "key-standby: setup.sh failed"
stops "a standby, an import of another key" "two encryption keys.*new bundle" "$S" --import-secrets "$T/other.env"
# The key put right in secrets.env, pro.env still with a wrong one: only the
# leader knows which it is.
other_key "$S/deploy/pro.env"
stops "a standby with another key in pro.env" "two encryption keys.*new bundle" "$S"
for k in POSTGRES_PASSWORD REPLICATION_PASSWORD; do
	cp "$S/deploy/secrets.env" "$T/standby.secrets"
	sed -i "s/^$k=.*/$k=/" "$S/deploy/secrets.env"
	cp "$S/deploy/secrets.env" "$S/deploy/pro.env"
	stops "a standby without $k" "$k.*lacks one.*new bundle" "$S"
	cp "$T/standby.secrets" "$S/deploy/secrets.env"
done
no_key "$S/deploy/secrets.env"
stops "a standby without a key" "$own" "$S"
join "$S" "$T/good-bundle" </dev/null >/dev/null 2>&1 || fail "key-standby: the bundle again failed"
check "a standby without a key, with a bundle: the leader's" has_key "$S/deploy" "$key"
# Another server, with data of its own, made a standby.
again to-standby
stops "a server of its own as a standby of another" "not the one this server runs with" "$R" --db follower --join-bundle-file "$T/good-bundle" --addr 10.0.0.32

# A blank root token or JWT secret on a standby is the leader's to give.
sed -i 's/^\(ROOT_ACCESS_TOKEN\|JWT_SECRET\)=.*/\1=/' "$S/deploy/secrets.env"
"$SETUP" --render "$S" --yes </dev/null >/dev/null 2>"$T/blank.log" || fail "key-standby: blank secrets: setup.sh failed"
check "standby, blank secrets: told they are the leader's" has "$T/blank.log" 'A standby takes the leader'
check "standby, blank secrets: none of its own made" test -z "$(kv "$S/deploy/secrets.env" ROOT_ACCESS_TOKEN || true)$(kv "$S/deploy/secrets.env" JWT_SECRET || true)$(kv "$S/deploy/pro.env" AGENTRQ_AUTH_ROOT_ACCESS_TOKEN)$(kv "$S/deploy/pro.env" AGENTRQ_AUTH_JWT_SECRET)"
join "$S" "$T/good-bundle" </dev/null >/dev/null 2>&1 || fail "key-standby: blank secrets and a bundle: setup.sh failed"
check "standby, blank secrets, a bundle: the leader's" test "$(kv "$S/deploy/pro.env" AGENTRQ_AUTH_ROOT_ACCESS_TOKEN) $(kv "$S/deploy/pro.env" AGENTRQ_AUTH_JWT_SECRET)" = "$(kv "$L/pro.env" AGENTRQ_AUTH_ROOT_ACCESS_TOKEN) $(kv "$L/pro.env" AGENTRQ_AUTH_JWT_SECRET)"
sed -i 's/^ROOT_ACCESS_TOKEN=.*/ROOT_ACCESS_TOKEN=/' "$S/deploy/secrets.env"
echo PROMOTED=yes >>"$S/deploy/setup.env"
"$SETUP" --render "$S" --yes </dev/null >/dev/null 2>&1 || fail "key-standby: blank secrets, promoted: setup.sh failed"
root2=$(kv "$S/deploy/pro.env" AGENTRQ_AUTH_ROOT_ACCESS_TOKEN)
check "promoted, a blank root token: one made" test "${#root2}" = 40

# ---- the encryption key changed (ctl.sh rekey)
#
# With a docker that stands in for the server: its database is a file holding
# the key that everything in it is under, and its container gets pro.env at
# "up". The same stand-in counts the commands that change something, to kill
# ctl.sh before any of them (KILL_AT) or give it a full disk (FULL_AT).
F=$T/fake
mkdir -p "$F/bin"
cat >"$F/bin/stand-in" <<'STUB'
#!/usr/bin/env bash
name=${0##*/}
if [ -n "${KILL_AT:-}" ]; then
	n=$(($(cat "$FAKE/steps" 2>/dev/null || echo 0) + 1))
	echo "$n" >"$FAKE/steps"
	[ "$n" != "$KILL_AT" ] || kill -9 0
fi
if [ "$name" = mktemp ] && [ -n "${FULL_AT:-}" ] && [ "$1" != -d ]; then
	n=$(($(cat "$FAKE/temps" 2>/dev/null || echo 0) + 1))
	echo "$n" >"$FAKE/temps"
	if [ "$n" = "$FULL_AT" ]; then
		full=${1/XXXXXX/nospce}
		ln -s /dev/full "$full" && echo "$full"
		exit
	fi
fi
if [ "$name" != docker ]; then
	PATH=${PATH#*:}
	exec "$name" "$@"
fi
echo "$*" >>"$FAKE/argv"
current() { sed -n "s/^$1=//p" "$FAKE/env" | tail -n1; }
# The two keys of a value: agentrq tells them by the length alone.
one() { if [ "${#1}" = 65 ]; then echo "${1:0:32}"; else echo "$1"; fi; }
two() { [ "${#1}" != 65 ] || echo "${1:33}"; }
# The server as its container was made: it starts if it reads its database.
starts() {
	[ -e "$FAKE/env" ] && [ ! -e "$FAKE/broken" ] || return 1
	local a b db both
	a=$(current AGENTRQ_SECRETS_ENCRYPTION_KEY) b=$(current AGENTRQ_AUTH_WORKSPACE_TOKEN_KEY)
	[ -z "$a" ] || [ -z "$b" ] || [ "$a" = "$b" ] || return 1
	for db in "$(cat "$FAKE/db")" "$(cat "$FAKE/settings2" 2>/dev/null || true)"; do
		both=${a:-$b}
		[ -z "$db" ] || [ "$db" = "$(one "$both")" ] || [ "$db" = "$(two "$both")" ] || return 1
	done
}
# counts KEY OTHER: what rekey --check says of the database with these two.
# Its settings are under one key, in the file db; settings2 and hooks, when
# there, hold the key of 3 more settings and of 100 hook values, as a backup
# made while a change was unfinished has.
counts() {
	local db cur=0 oth=0 none=5 bad k hcur=0 hoth=0
	db=$(cat "$FAKE/db") bad=$(cat "$FAKE/unreadable" 2>/dev/null || echo 0)
	if [ "$db" = "$1" ]; then
		cur=5 none=0
	elif [ "$db" = "$2" ]; then
		oth=5 none=0
	fi
	if [ -e "$FAKE/settings2" ]; then
		k=$(cat "$FAKE/settings2")
		if [ "$k" = "$1" ]; then cur=$((cur + 3)); elif [ "$k" = "$2" ]; then oth=$((oth + 3)); else none=$((none + 3)); fi
	fi
	if [ -e "$FAKE/hooks" ]; then
		k=$(cat "$FAKE/hooks")
		if [ "$k" = "$1" ]; then hcur=100; elif [ "$k" = "$2" ]; then hoth=100; else bad=$((bad + 100)); fi
	fi
	printf 'Table                Current key  Other key  Neither key\n'
	printf '_app_configurations  %s            %s          %s\n' "$cur" "$oth" "$none"
	printf 'hook_registrations   %s            %s          %s\n' "$hcur" "$hoth" "$bad"
	printf 'Nothing is left under the other key.\n'
}
case $1 in
create)
	[ ! -e "$FAKE/no-image" ] || exit 1
	# Its name is taken until it is removed.
	[ ! -e "$FAKE/probe" ] || exit 1
	: >"$FAKE/probe"
	if [ -e "$FAKE/old-image" ]; then
		echo older
	elif [ -e "$FAKE/one-key-image" ]; then
		echo one-key
	else
		echo newer
	fi
	;;
cp)
	case $2 in
	older:*) echo 'an older agentrq' ;;
	one-key:*) echo 'AGENTRQ_SECRETS_ENCRYPTION_KEY rekey takes --check and --skip-unreadable alone' ;;
	*) echo 'AGENTRQ_SECRETS_ENCRYPTION_KEY must be one key of exactly 32 bytes, or, while the key changes, two such keys with only a comma between them' ;;
	esac
	;;
rm) /bin/rm -f "$FAKE/probe" ;;
inspect) case $3 in *.Image*) echo sha256:running ;; *) cat "$FAKE/env" ;; esac ;;
image) if [ -e "$FAKE/newer-pulled" ]; then echo sha256:newer; else echo sha256:running; fi ;;
compose)
	dir=$3
	shift 3
	case $1 in
	up)
		cp "$dir/pro.env" "$FAKE/env"
		# Every service, not the app alone.
		[ "${3:-}" != --remove-orphans ] || : >"$FAKE/all-up"
		[ ! -e "$FAKE/break-next" ] || touch "$FAKE/broken"
		;;
	ps) [ "${2:-}" != -q ] || [ ! -e "$FAKE/env" ] || echo fake-app ;;
	run)
		# A container of its own, made from pro.env as it is now.
		[ "$*" = 'run --rm -T -e AGENTRQ_SECRETS_ENCRYPTION_KEY -e AGENTRQ_AUTH_WORKSPACE_TOKEN_KEY= --entrypoint /agentrq app rekey --check' ] || exit 9
		counts "$(one "$AGENTRQ_SECRETS_ENCRYPTION_KEY")" "$(two "$AGENTRQ_SECRETS_ENCRYPTION_KEY")"
		;;
	exec)
		shift 3
		# A follower's database, for promote.
		case "$*" in pg_isready*) exit 0 ;; psql*) echo t && exit 0 ;; esac
		starts || exit 1
		[ "$1" != /agentrq-rp ] || exit 0
		[ "$2" = rekey ] || exit 9
		a=$(current AGENTRQ_SECRETS_ENCRYPTION_KEY) b=$(current AGENTRQ_AUTH_WORKSPACE_TOKEN_KEY)
		key=$(one "${a:-$b}") other=$(two "${a:-$b}") bad=$(cat "$FAKE/unreadable" 2>/dev/null || echo 0)
		if [ "${3:-}" = --check ]; then
			counts "$key" "$other"
		else
			[ -n "$other" ] && [ ! -e "$FAKE/rekey-fails" ] || exit 1
			[ "$bad" = 0 ] || [ "${3:-}" = --skip-unreadable ] || exit 1
			if [ -e "$FAKE/hooks" ]; then
				h=$(cat "$FAKE/hooks")
				if [ "$h" = "$key" ] || [ "$h" = "$other" ]; then
					printf '%s\n' "$key" >"$FAKE/hooks"
				else
					[ "${3:-}" = --skip-unreadable ] || exit 1
				fi
			fi
			[ ! -e "$FAKE/settings2" ] || printf '%s\n' "$key" >"$FAKE/settings2"
			printf '%s\n' "$key" >"$FAKE/db"
			# An editor's hand on secrets.env, while this runs.
			[ ! -e "$FAKE/edit-during" ] || sed -i "s/^AGENTRQ_SECRETS_ENCRYPTION_KEY=.*/AGENTRQ_SECRETS_ENCRYPTION_KEY=$(cat "$FAKE/edit-during")/" "$dir/secrets.env"
		fi
		;;
	esac
	;;
esac
STUB
chmod +x "$F/bin/stand-in"
for c in docker mv rm sync mktemp; do ln -s stand-in "$F/bin/$c"; done

# fresh NAME [FROM]: a copy of server FROM ($T/kept) as $R, running, its
# database under its key.
fresh() {
	R=$T/rekey-$1 D=$T/rekey-$1/deploy FAKE=$T/rekey-$1/fake
	cp -a "${2:-$T/kept}" "$R"
	mkdir -p "$FAKE"
	cp "$D/pro.env" "$FAKE/env"
	printf '%s\n' "$(file_key "$D/secrets.env")" >"$FAKE/db"
}
# ctl ARGS: $D's ctl.sh with the stand-ins, in a session of its own for the
# kill to end. Its output is added to $FAKE/log.
ctl() {
	rm -f "$FAKE/steps" "$FAKE/temps"
	# The braces take bash's own word about a killed command.
	{ FAKE=$FAKE REKEY_WAIT=2 PATH=$F/bin:$PATH setsid -w "$D/ctl.sh" "$@" >>"$FAKE/log" 2>&1; } 2>/dev/null
}
# envfile FILE: its key, under any name, and the one after the comma.
file_keys() { sed -n 's/^\(AGENTRQ_SECRETS_ENCRYPTION_KEY\|AGENTRQ_AUTH_WORKSPACE_TOKEN_KEY\|WORKSPACE_TOKEN_KEY\)=//p' "$1" | sort -u; }
file_key() { file_keys "$1" | sed 's/^\(.\{32\}\),.\{32\}$/\1/'; }
file_other() { file_keys "$1" | sed -n 's/^.\{32\},\(.\{32\}\)$/\1/p'; }
# add_other FILE KEY: KEY after the comma, beside the one FILE has.
add_other() { sed -i "s/^AGENTRQ_SECRETS_ENCRYPTION_KEY=.*/&,$2/" "$1"; }
# readable: a server made from pro.env now, or from secrets.env by setup.sh,
# has one key and reads the database.
readable() {
	local db f
	db=$(cat "$FAKE/db")
	for f in "$D/pro.env" "$D/secrets.env"; do
		[ "$(file_key "$f" | grep -c .)" = 1 ] || return 1
		[ "$db" = "$(file_key "$f")" ] || [ "$db" = "$(file_other "$f")" ] || return 1
	done
}
# changed FIRST: the change of the key FIRST is finished, and FIRST is kept.
changed() {
	local new
	new=$(cat "$FAKE/db")
	[ "$new" != "$1" ] && [ "${#new}" = 32 ] &&
		[ "$(file_key "$D/pro.env")" = "$new" ] && [ "$(file_key "$D/secrets.env")" = "$new" ] &&
		has_key "$D" "$new" &&
		[ -z "$(file_other "$D/pro.env")$(file_other "$D/secrets.env")" ] &&
		[ ! -e "$D/rekey.state" ] && ! compgen -G "$D/*.tmp.*" >/dev/null &&
		[ "$(file_key "$D/old-keys.env")" = "$1" ] && mode "$D/old-keys.env" 600 &&
		mode "$D/secrets.env" 600 && mode "$D/pro.env" 600 &&
		[ "$(file_key "$FAKE/env")" = "$new" ] && [ -z "$(file_other "$FAKE/env")" ] &&
		[ ! -e "$FAKE/probe" ]
}
# silent: neither what ctl.sh said nor what it ran has a key in it.
silent() {
	local k
	for k in "$1" "$(cat "$FAKE/db")"; do
		! grep -qF -- "$k" "$FAKE/log" "$FAKE/argv" || return 1
	done
}
first=$(kv "$T/kept/deploy/secrets.env" AGENTRQ_SECRETS_ENCRYPTION_KEY)

fresh plain
ctl rekey || fail "rekey: it failed: $(cat "$FAKE/log")"
check "rekey: the key is changed, the old one kept" changed "$first"
check "rekey: no key in its output or a command line" silent "$first"
check "rekey: says where the old key is" has "$FAKE/log" "opens only with the key before, kept in $D/old-keys.env"
check "rekey: compose gives the app the new one" app_keys "$D" "$(cat "$FAKE/db")"
check "rekey: compose reads it" compose_ok "$D"
second=$(cat "$FAKE/db")
ctl rekey || fail "rekey: a second change failed: $(cat "$FAKE/log")"
check "rekey: a second change keeps both earlier keys" test "$(file_key "$D/old-keys.env" | grep -c .)" = 2
check "rekey: the second key is another" test "$(cat "$FAKE/db")" != "$second"

# Killed before each command that changes something, and with the disk full at
# each file written: nothing is unreadable, and running it again finishes it.
# interrupted HOW N: everything after stopping it at place N. 2: it has no
# such place; 3: it stops by itself, so there is no more to try.
interrupted() {
	local at=steps
	fresh "$1-$2"
	if [ "$1" = killed ]; then
		! KILL_AT=$2 ctl rekey || return 2
	else
		at=temps
		! FULL_AT=$2 ctl rekey || return 2
	fi
	[ "$(cat "$FAKE/$at" 2>/dev/null || echo 0)" -ge "$2" ] || { echo "it stopped by itself: $(tail -n3 "$FAKE/log")"; return 3; }
	readable || { echo "unreadable after the stop"; return 1; }
	# setup.sh run there keeps it readable: once for each way the two files
	# can stand.
	local here=$R sig f
	sig=$(for f in "$D/pro.env" "$D/secrets.env"; do file_keys "$f"; done | sed "s/$first/old/g; s/[A-Za-z0-9]\{32\}/new/g" | tr '\n' ' ')
	if ! grep -qxF "$sig" "$T/rekey-setups" 2>/dev/null; then
		cp -a "$R" "$R.setup"
		D=$here.setup/deploy
		"$SETUP" --render "$here.setup" --yes </dev/null >"$here.setup/setup.log" 2>&1 || { cat "$here.setup/setup.log"; return 1; }
		readable || { echo "unreadable after setup.sh"; return 1; }
		echo "$sig" >>"$T/rekey-setups"
	fi
	D=$here/deploy
	ctl rekey || { cat "$FAKE/log"; return 1; }
	changed "$first" || { echo "not finished"; return 1; }
	silent "$first" || { echo "a key shown"; return 1; }
}
for how in killed full; do
	n=1 bad=""
	while :; do
		rc=0
		why=$(interrupted "$how" "$n" 2>&1) || rc=$?
		[ "$rc" != 2 ] || break
		[ "$rc" = 0 ] || bad+=" $n ($why)"
		[ "$rc" != 3 ] || break
		rm -rf "$T/rekey-$how-$n" "$T/rekey-$how-$n.setup"
		n=$((n + 1))
	done
	check "rekey, $how at each of $((n - 1)) places: read by all and finished by a second run$bad" test -z "$bad" -a "$n" -gt 5
done

# A key put in pro.env by another hand while a change is unfinished stays.
for at in rekey-fails break-next; do
	fresh "other-$at"
	touch "$FAKE/$at"
	ctl rekey || true
	rm -f "$FAKE/broken" "$FAKE/break-next" "$FAKE/rekey-fails"
	sed -i "s/^AGENTRQ_SECRETS_ENCRYPTION_KEY=.*/AGENTRQ_SECRETS_ENCRYPTION_KEY=$other/" "$D/pro.env"
	if ctl rekey; then fail "rekey, another key in pro.env ($at): it did not refuse"; fi
	check "rekey, another key in pro.env ($at): refused, and left" bash -c "grep -q 'neither the old nor the new one' '$FAKE/log' && grep -qx 'AGENTRQ_SECRETS_ENCRYPTION_KEY=$other' '$D/pro.env'"
done

# A server that does not start with its new keys, and a rekey that fails:
# both keys stay, and a second run finishes.
for why in break-next rekey-fails; do
	fresh "$why"
	touch "$FAKE/$why"
	if ctl rekey; then fail "rekey, $why: it did not stop"; fi
	check "rekey, $why: everything still read" readable
	rm -f "$FAKE/broken" "$FAKE/break-next" "$FAKE/rekey-fails"
	ctl rekey || fail "rekey, $why: a second run failed: $(cat "$FAKE/log")"
	check "rekey, $why: finished by a second run" changed "$first"
done

# What it refuses before changing anything.
untouched() { cmp "$D/pro.env" "$T/kept/deploy/pro.env" && cmp "$D/secrets.env" "$T/kept/deploy/secrets.env" && [ ! -e "$D/rekey.state" ] && ! grep -q '/agentrq rekey$\|up -d' "$FAKE/argv"; }
not_begun() { # not_begun NAME PATTERN [ARGS]
	local name=$1 pat=$2
	shift 2
	if ctl rekey "$@"; then fail "rekey, $name: it did not refuse"; return; fi
	check "rekey, $name: refused" has "$FAKE/log" "$pat"
	check "rekey, $name: nothing changed" untouched
}
fresh old-image
touch "$FAKE/old-image"
not_begun "an image without it" "cannot change a key: it is older than this kit"
check "rekey, an image without it: never asked to run it" hasnt "$FAKE/argv" 'exec'
# Another image pulled, the server still on the one before: whatever it can do,
# rekey asks nothing of it and moves it to no other.
fresh newer-pulled
touch "$FAKE/newer-pulled"
not_begun "a server not on the image in .env" "restart it on that one"
check "rekey, a server not on the image in .env: never asked to run it" hasnt "$FAKE/argv" '/agentrq rekey'
# What setup.sh asks on a standby before it gives a code.
fresh can
check "can-rekey: the image in .env" ctl can-rekey
touch "$FAKE/old-image"
if ctl can-rekey; then fail "can-rekey: yes for an older image"; else pass "can-rekey: no for an older image"; fi
fresh down
touch "$FAKE/broken"
not_begun "a server that does not answer" "does not answer now"
fresh stale
sed -i "s/^\(AGENTRQ_[A-Z_]*_KEY\)=.*/\1=$other/" "$FAKE/env"
printf '%s\n' "$other" >"$FAKE/db"
not_begun "a server with another key than pro.env" "does not have the key that is in pro.env"
fresh unreadable
echo 2 >"$FAKE/unreadable"
not_begun "values no key opens" "2 stored values cannot be read"
ctl rekey --skip-unreadable || fail "rekey --skip-unreadable failed: $(cat "$FAKE/log")"
check "rekey --skip-unreadable: the rest changed" changed "$first"
# A change stopped before it reached the server is not finished by way of an
# upgrade either.
fresh resumed-upgrade "$T/kept"
touch "$FAKE/rekey-fails"
ctl rekey || true
rm "$FAKE/rekey-fails"
touch "$FAKE/newer-pulled"
if ctl rekey; then fail "rekey resumed, a server not on the image in .env: it did not refuse"; fi
check "rekey resumed, a server not on the image in .env: refused" has "$FAKE/log" "restart it on that one"
rm "$FAKE/newer-pulled"
ctl rekey || fail "rekey resumed on its image failed: $(cat "$FAKE/log")"
check "rekey resumed on its image: finished" changed "$first"
# The helper in the AWS guide fails when its task did, or when there was none:
# the old key comes off the server on its word.
sed -n '/^rekey_task() {$/,/^}$/p' "$HERE/aws/README.md" >"$T/rekey_task.sh"
# No comment on a line of it: zsh, pasted into, takes one for more arguments.
check "AWS guide: the helper pastes into zsh too" hasnt "$T/rekey_task.sh" '[[:space:]]#'
# aws_task CODE FAILS: one call that goes well, then one whose task ends with
# CODE, or whose aws subcommand FAILS.
aws_task() {
	# shellcheck disable=SC2016
	bash -c 'aws() { case $2 in run-task) echo arn:task/abc ;; describe-tasks) [ "$2" = "$fails_at" ] || echo "$code_is" ;; esac; [ "$2" != "$fails_at" ]; }
		. "$0"; code_is=0 fails_at=; rekey_task x >/dev/null || exit 9
		code_is=$1 fails_at=$2; rekey_task x >/dev/null; [ $? = 0 ]' "$T/rekey_task.sh" "$1" "$2"
}
check "AWS guide: a task that ended well" aws_task 0 ""
for at in "1 " "0 run-task" "0 wait" "0 describe-tasks"; do
	rc=0
	aws_task "${at% *}" "${at#* }" || rc=$?
	check "AWS guide: exit code ${at% *}, ${at#* }: the helper fails" test "$rc" = 1
done
# A task still running after the waiter gave up: its log is shown.
# shellcheck disable=SC2016 # expanded by the bash it is given to
check "AWS guide: the log is shown when the wait gives up" bash -c 'aws() { case $1-$2 in ecs-run-task) echo arn:task/abc ;; ecs-wait) return 255 ;; logs-tail) echo THE-LOG ;; esac; }
	. "$0"; out=$(rekey_task x); [ $? = 1 ] && grep -q THE-LOG <<<"$out"' "$T/rekey_task.sh"
# So does the other one when ECS went back to the tasks before: the next key
# must not be set then.
for f in primary redeploy; do sed -n "/^$f() {/,/}\$/p" "$HERE/aws/README.md"; done >"$T/redeploy.sh"
# aws_redeploy NOW [FAILS]: the service runs deployment NOW after the wait.
aws_redeploy() {
	bash -c 'aws() { [ "$2" != "$fails" ] || return 1; case $2 in update-service) echo ecs-svc/2 ;; describe-services) echo "$now" ;; esac; }
		. "$0"; now=$1 fails=${2:-none}; redeploy' "$T/redeploy.sh" "$@"
}
check "AWS guide: a deployment that ended well" test "$(aws_redeploy ecs-svc/2)" = deployed
for at in "ecs-svc/1" "ecs-svc/2 update-service" "ecs-svc/2 wait" "ecs-svc/2 describe-services"; do
	rc=0
	# shellcheck disable=SC2086
	aws_redeploy $at >/dev/null || rc=$?
	check "AWS guide: $at: not deployed" test "$rc" != 0
done
# --skip-unreadable stays with a change that stopped.
fresh skip-kept
echo 2 >"$FAKE/unreadable"
touch "$FAKE/rekey-fails"
ctl rekey --skip-unreadable || true
rm "$FAKE/rekey-fails"
ctl rekey || fail "rekey resumed without --skip-unreadable failed: $(cat "$FAKE/log")"
check "rekey --skip-unreadable, resumed without it: finished" changed "$first"
# And one given only on the second run too.
fresh skip-later
touch "$FAKE/rekey-fails"
ctl rekey || true
rm "$FAKE/rekey-fails"
echo 2 >"$FAKE/unreadable"
ctl rekey --skip-unreadable || fail "rekey resumed with --skip-unreadable failed: $(cat "$FAKE/log")"
check "rekey resumed with --skip-unreadable: finished" changed "$first"
fresh disagree
other_key "$D/secrets.env"
if ctl rekey; then fail "rekey, two files with two keys: it did not refuse"; fi
check "rekey, two files with two keys: refused" has "$FAKE/log" "do not have the same encryption key"
fresh locked
one_at_a_time() (
	flock -n 9 || exit 1
	echo 'agentrq-rp-pro rekey (process 1)' >"$D/rekey.lock"
	! ctl rekey && has "$FAKE/log" "rekey (process 1) is working on this server's files"
) 9>>"$D/rekey.lock"
check "rekey: one at a time" one_at_a_time
# The lock goes with its process, whatever the file still says.
ctl rekey || fail "rekey after a lock left behind failed: $(cat "$FAKE/log")"
check "rekey: a lock left behind does not block" changed "$first"
# An image that does not know the key's name is never started: ctl.sh says which
# it is, and setup.sh stops, but for one it cannot look into and will not start.
fresh image
# stopped_by START STANDBY: what setup.sh says of the image, and its status.
stopped_by() {
	FAKE=$FAKE PATH=$F/bin:$PATH HERE=$D IMAGE=img START=$1 STANDBY=$2 bash -c "
		die() { echo \"die: \$*\"; exit 1; }
		say() { echo \"say: \$*\"; }
		$(sed -n '/^image_reads_key() {$/,/^}$/p' "$SETUP")
		image_reads_key 'Nothing was changed'" 2>&1
}
check "an image that reads the key: nothing said" test -z "$(stopped_by yes no)"
touch "$FAKE/old-image"
for how in "yes no" "no no" "yes yes"; do
	# shellcheck disable=SC2086 # two words
	out=$(stopped_by $how) && fail "an image too old for the key ($how): it did not stop"
	check "an image too old for the key ($how): says so" test -n "$(line_of "die: run setup.sh again with a newer image.*Nothing was changed" "$out")"
done
check "an image too old for the key: never run, and none left" bash -c "! grep -qw 'run\|exec' '$FAKE/argv' && [ ! -e '$FAKE/probe' ]"
touch "$FAKE/no-image"
out=$(stopped_by yes no) && fail "no such image, to be started: it did not stop"
check "no such image, to be started: says so" test -n "$(line_of 'die: docker could not look into the image img.*Nothing was changed' "$out")"
for how in "no no" "yes yes"; do
	# shellcheck disable=SC2086 # two words
	out=$(stopped_by $how) || fail "no such image, not started ($how): it stopped"
	check "no such image, not started ($how): says what it has to be" test -n "$(line_of 'say: docker could not look into the image img' "$out")"
done
fresh one-key-image
touch "$FAKE/one-key-image"
not_begun "an image that reads one key alone" "cannot change a key: it is older than this kit"
# Commas in a key are part of it, before the change and during it.
commas=,b,defghijklmnopqrstuvwxyz01234,
fresh commas
sed -i "s/^\(AGENTRQ_SECRETS_ENCRYPTION_KEY\)=.*/\1=$commas/" "$D/secrets.env" "$D/pro.env"
cp "$D/pro.env" "$FAKE/env"
echo "$commas" >"$FAKE/db"
touch "$FAKE/rekey-fails"
ctl rekey || true
rm "$FAKE/rekey-fails"
next=$(sed -n 's/^NEW=//p' "$D/rekey.state")
check "rekey, a key with commas: both keys, the new one first" bash -c "grep -qx 'AGENTRQ_SECRETS_ENCRYPTION_KEY=$next,$commas' '$D/pro.env' && grep -qx 'AGENTRQ_SECRETS_ENCRYPTION_KEY=$next,$commas' '$D/secrets.env'"
"$SETUP" --render "$R" --yes </dev/null >"$R/setup.log" 2>&1 || fail "rekey, a key with commas: setup.sh failed: $(cat "$R/setup.log")"
check "setup.sh during a change: both keys stay" bash -c "grep -qx 'AGENTRQ_SECRETS_ENCRYPTION_KEY=$next,$commas' '$D/pro.env' && grep -qx 'AGENTRQ_SECRETS_ENCRYPTION_KEY=$next,$commas' '$D/secrets.env'"
check "setup.sh during a change: compose gives the app both" app_keys "$D" "$next,$commas"
ctl rekey || fail "rekey, a key with commas: $(cat "$FAKE/log")"
check "rekey, a key with commas: changed" changed "$commas"
# A key in quotes is put after the comma without them.
fresh quoted
sed -i "s/^\(AGENTRQ_SECRETS_ENCRYPTION_KEY\)=.*/\1=\"$first\"/" "$D/secrets.env" "$D/pro.env"
touch "$FAKE/rekey-fails"
ctl rekey || true
rm "$FAKE/rekey-fails"
check "rekey, a key in quotes: read during the change" readable
ctl rekey || fail "rekey, a key in quotes: $(cat "$FAKE/log")"
check "rekey, a key in quotes: changed" changed "$first"
# An earlier kit's change under way: its second key has a line of its own.
for f in secrets.env pro.env; do
	fresh "earlier-change-$f"
	echo "AGENTRQ_SECRETS_ENCRYPTION_SECOND=$other" >>"$D/$f"
	stops "a change begun by an earlier kit, in $f" "has a second encryption key.*Finish that first.*Nothing was changed" "$R"
done
# And its rekey on this image, which reads no such line: the server is down, and
# the way out that setup.sh names ends the change.
fresh earlier-change-new-image
next=$other
for f in secrets.env pro.env; do
	sed -i "s/^\(AGENTRQ_SECRETS_ENCRYPTION_KEY\)=.*/\1=$next/" "$D/$f"
	echo "AGENTRQ_SECRETS_ENCRYPTION_SECOND=$first" >>"$D/$f"
done
printf 'OLD=%s\nNEW=%s\nSTAGE=made\nSTANDBY=\nSKIP=\n' "$first" "$next" >"$D/rekey.state"
printf 'AGENTRQ_SECRETS_ENCRYPTION_KEY=%s\n' "$first" >"$D/old-keys.env"
chmod 0600 "$D/old-keys.env"
stops "an earlier kit's rekey on this image" "does not start any more.*with only a comma between them" "$R"
for f in secrets.env pro.env; do
	sed -i "/^AGENTRQ_SECRETS_ENCRYPTION_SECOND=/d" "$D/$f"
	add_other "$D/$f" "$first"
done
"$SETUP" --render "$R" --yes </dev/null >"$R/setup.log" 2>&1 || fail "an earlier kit's rekey on this image: setup.sh failed: $(cat "$R/setup.log")"
check "an earlier kit's rekey on this image: both keys after setup.sh" readable
ctl rekey || fail "an earlier kit's rekey on this image: rekey failed: $(cat "$FAKE/log")"
check "an earlier kit's rekey on this image: finished" changed "$first"
# The unit starts the server at boot. setup.sh's own order, with stand-ins for
# all it does to the host: boot DOCKER [BREAKS] runs it from the first
# look at the image to the last, with Docker up from the start or not, and the
# unit as the file enabled says.
boot() {
	local parts
	# shellcheck disable=SC2016
	parts=$(sed -n '/^image_reads_key() {$/,/^# ---- writing$/p; /^if .*"\$looked" \]; then$/,/^fi$/p; /^units() {$/,/^}$/p; /^units$/,/^if \[ "\$START" = no \]; then$/p' "$SETUP" | sed '$d')
	env FAKE="$FAKE" DIR="$D" IMAGE=img UP="$1" BREAKS="${2:-}" PATH="$F/bin:$PATH" bash -ec "
		HERE=$D RENDER= START=yes STANDBY=no UNIT_DIR=$FAKE VOLUME_CONF=$FAKE/v CONF_DIR=$FAKE NOFILE=1 VOLUME_BIN=$FAKE/v CONTAINERD_TMP=/run/x
		die() { echo \"die: \$*\"; exit 1; }
		say() { echo \"say: \$*\"; }
		kv() { echo /x/y; }
		writef() { cat >/dev/null; }
		install() { :; }
		ln() { :; }
		operator() { :; }
		firewall() { :; }
		docker() { [ \"\$1\" != info ] || [ \$UP = up ]; }
		docker_state() { [ -z \"\$BREAKS\" ] || die 'Docker did not start'; }
		systemctl() {
			case \"\$*\" in
			enable*agentrq-rp-pro.service*) touch '$FAKE/enabled' ;;
			disable*agentrq-rp-pro.service*) echo disabled >>'$FAKE/boots'; rm -f '$FAKE/enabled' ;;
			esac
		}
		$parts" >"$FAKE/boot.log" 2>&1
}
for docker in up down; do
	fresh "boot-$docker"
	boot "$docker" || fail "boot, Docker $docker: it failed: $(cat "$FAKE/boot.log")"
	check "boot, Docker $docker: an image that was looked into starts at boot" test -e "$FAKE/enabled"
	# A server that was there, and one that was not.
	for was in enabled new; do
		touch "$FAKE/enabled" "$FAKE/old-image"
		[ "$was" = enabled ] || rm "$FAKE/enabled" "$D/pro.env"
		if boot "$docker"; then fail "boot, Docker $docker, $was, an image too old: it did not stop"; fi
		check "boot, Docker $docker, $was: says the image is too old" has "$FAKE/boot.log" "v0.4.5 or later"
		# Refused before a file was written, that server goes on as it is.
		if [ "$docker-$was" = up-enabled ]; then
			check "boot, Docker $docker, $was: nothing changed" bash -c "grep -q 'Nothing was changed' '$FAKE/boot.log' && [ -e '$FAKE/enabled' ] && [ ! -e '$FAKE/boots' ]"
		else
			check "boot, Docker $docker, $was: the image refused does not start at boot" test ! -e "$FAKE/enabled"
		fi
		rm -f "$FAKE/old-image" "$FAKE/boots"
	done
done
fresh boot-breaks
touch "$FAKE/enabled"
if boot down yes; then fail "boot, Docker does not start: it did not stop"; fi
check "boot, Docker does not start: an image nobody looked into does not start at boot" test ! -e "$FAKE/enabled"
fresh bad-option
not_begun "an unknown option" "rekey takes --skip-unreadable" --force

# A server from before the key's new name, its files as that kit wrote them.
fresh older-names
as_older_kit "$D"
cp "$D/pro.env" "$FAKE/env"
ctl rekey || fail "rekey on an older kit's files failed: $(cat "$FAKE/log")"
check "rekey on an older kit's files: changed, under its name alone" changed "$first"

# Unfinished, status says so.
fresh reminder
touch "$FAKE/rekey-fails"
ctl rekey || true
ctl status || true
check "status: an unfinished change" has "$FAKE/log" "change of the encryption key is not finished"
for cmd in up update; do
	: >"$FAKE/log"
	ctl "$cmd" || fail "$cmd during a change failed: $(cat "$FAKE/log")"
	check "$cmd: an unfinished change" has "$FAKE/log" "change of the encryption key is not finished"
done
# Resumed on an image that cannot change a key, it says what to get.
touch "$FAKE/old-image"
if ctl rekey; then fail "rekey resumed on an older image: it did not refuse"; fi
check "rekey resumed on an older image: refused" has "$FAKE/log" "cannot change a key: it is older than this kit"
rm "$FAKE/old-image"
echo garbage >"$D/rekey.state"
if ctl rekey; then fail "rekey, a damaged state file: it did not refuse"; fi
check "rekey, a damaged state file: says where the keys are" has "$FAKE/log" "is damaged. The keys are in secrets.env"
# As root every folder can be written.
if [ "$(id -u)" != 0 ]; then
	fresh not-root
	chmod a-w "$D"
	if ctl rekey; then fail "rekey without the right to write: it did not refuse"; fi
	check "rekey without the right to write: says to use sudo" has "$FAKE/log" "run it as root"
	chmod u+w "$D"
fi

# ---- setup.sh and rekey take turns: the one to write last would otherwise put
# back the key the other replaced, and leave the new one nowhere.
# setup_here: setup.sh again on $R.
setup_here() { "$SETUP" --render "$R" --yes </dev/null >"$R/setup.log" 2>&1; }
same_files() { cmp "$D/pro.env" "$T/kept/deploy/pro.env" && cmp "$D/secrets.env" "$T/kept/deploy/secrets.env"; }
fresh setup-waits
setup_waits() (
	flock -n 9 || exit 1
	echo 'agentrq-rp-pro rekey (process 1)' >"$D/rekey.lock"
	! setup_here && has "$R/setup.log" "rekey (process 1) is working on this server's files" && same_files
) 9>>"$D/rekey.lock"
check "setup.sh: waits for a rekey, and changes nothing" setup_waits
check "setup.sh: runs once the rekey has ended" setup_here
# A server whose volume is closed has no file to see until setup.sh opens it,
# which --render never does: seen before that, every key would be "new".
# shellcheck disable=SC2016 # awk's, on setup.sh's text
check "setup.sh: looks at the keys only once the volume is open" \
	awk '/"\$VOLUME_BIN" open/ && !opened {opened = NR} /^seen=\$\(keys_now\)$/ {seen = NR} END {exit !(opened && seen > opened)}' "$SETUP"
# mkdir_does NAME SCRIPT: setup.sh on a copy, with SCRIPT run just before it
# writes the first file, after all it read and asked.
mkdir_does() {
	fresh "$1"
	mkdir -p "$R/bin"
	# shellcheck disable=SC2016 # the stub's, expanded there
	printf '#!/bin/sh\nD=%s R=%s\ncase "$*" in *"-p $D $D/pg"*)\n%s\n;; esac\nPATH=${PATH#*:} exec mkdir "$@"\n' "$D" "$R" "$2" >"$R/bin/mkdir"
	chmod +x "$R/bin/mkdir"
	PATH=$R/bin:$PATH setup_here
}
# shellcheck disable=SC2016 # the stub's, expanded there
mkdir_does setup-holds 'flock -n "$D/rekey.lock" true || touch "$R/held"' || fail "setup-holds: setup.sh failed: $(cat "$R/setup.log")"
check "setup.sh: holds the lock while it runs" test -e "$R/held"
# Without a lock, as an older kit's rekey or an editor has none.
if mkdir_does setup-changed "sed -i 's/^\(AGENTRQ_SECRETS_ENCRYPTION_KEY\)=.*/\\1=$other/' \"\$D/secrets.env\""; then
	fail "setup.sh: it wrote over a secrets.env changed while it ran"
fi
check "setup.sh: secrets.env changed while it ran, refused" has "$R/setup.log" "changed while this ran"
check "setup.sh: and left as it was changed" bash -c "[ \"\$(sed -n 's/^AGENTRQ_SECRETS_ENCRYPTION_KEY=//p' '$D/secrets.env')\" = '$other' ] && cmp '$D/pro.env' '$T/kept/deploy/pro.env'"
# A change stopped between its two files, and an imported key that is neither
# of its two: only secrets.env says which pro.env may give up.
fresh half-import
other_key "$D/secrets.env"
add_other "$D/secrets.env" "$first"
printf 'JWT_SECRET=%s\nAGENTRQ_SECRETS_ENCRYPTION_KEY=%s\n' "$(kv "$D/secrets.env" JWT_SECRET)" abcdefabcdefabcdefabcdefabcdefab >"$R/import.env"
if "$SETUP" --render "$R" --yes --import-secrets "$R/import.env" </dev/null >"$R/setup.log" 2>&1; then
	fail "setup.sh: it took an imported key during a change"
fi
check "setup.sh: an imported key during a change, refused" has "$R/setup.log" "is not the one this server runs with"
check "setup.sh: and pro.env left" cmp "$D/pro.env" "$T/kept/deploy/pro.env"
# A key put in secrets.env by hand, between two runs or during one, stays.
fresh hand-between
touch "$FAKE/rekey-fails"
ctl rekey || true
rm "$FAKE/rekey-fails"
sed -i "s/^AGENTRQ_SECRETS_ENCRYPTION_KEY=.*/AGENTRQ_SECRETS_ENCRYPTION_KEY=$other/" "$D/secrets.env"
if ctl rekey; then fail "rekey, another key in secrets.env: it did not refuse"; fi
check "rekey, another key in secrets.env: refused" has "$FAKE/log" "secrets.env has a key that is neither the old nor the new one"
check "rekey, another key in secrets.env: left there" grep -qx "AGENTRQ_SECRETS_ENCRYPTION_KEY=$other" "$D/secrets.env"
fresh hand-during
echo "$other" >"$FAKE/edit-during"
if ctl rekey; then fail "rekey, secrets.env edited while it ran: it did not stop"; fi
check "rekey, secrets.env edited while it ran: stopped" has "$FAKE/log" "secrets.env has a key that is neither the old nor the new one"
check "rekey, secrets.env edited while it ran: left there" grep -qx "AGENTRQ_SECRETS_ENCRYPTION_KEY=$other" "$D/secrets.env"
check "rekey: says to run no other release's setup.sh meanwhile" has "$FAKE/log" "run no other release's setup.sh"
fresh full-says
FULL_AT=2 ctl rekey || true
check "rekey, a full disk: says to run it again" has "$FAKE/log" "Put that right, and run the command again"

# ---- the key changed on a leader with a standby
lead=$T/rekey-lead
"$SETUP" --render "$lead" "${common[@]}" --follower-addr 10.0.0.32 --addr 10.0.0.31 </dev/null >/dev/null 2>&1 || fail "rekey-lead: setup.sh failed"
fresh leader "$lead"
ld=$D lf=$FAKE
first=$(kv "$D/secrets.env" AGENTRQ_SECRETS_ENCRYPTION_KEY)
# bundle_to STANDBY: a bundle of the leader's, joined there.
bundle_to() {
	FAKE=$lf PATH=$F/bin:$PATH "$ld/ctl.sh" follower-bundle 2>/dev/null >"$T/rekey.bundle" &&
		"$SETUP" --render "$1" --yes --join-bundle-file "$T/rekey.bundle" --addr 10.0.0.32 </dev/null >"$1.log" 2>&1
}
sb=$T/rekey-standby
bundle_to "$sb" || fail "rekey-standby: setup.sh failed"
cp -a "$sb" "$T/standby-before"
cp "$T/rekey.bundle" "$T/bundle.before"
stopped=0
ctl rekey || stopped=$?
check "rekey with a standby: stops first" test "$stopped" = 3
check "rekey with a standby: says what to do there" has "$FAKE/log" 'join-bundle-file /dev/shm/bundle'
check "rekey with a standby: the server unchanged" bash -c "cmp '$D/pro.env' '$lead/deploy/pro.env' && cmp '$D/secrets.env' '$lead/deploy/secrets.env'"
ctl rekey || true
check "rekey with a standby: not finished without it" test "$(cat "$FAKE/db")" = "$first"
bundle_to "$sb" || fail "rekey-standby: the change's bundle failed"
next=$(sed -n 's/^NEW=//p' "$ld/rekey.state")
check "rekey, the standby: the new key, and the old one beside it" bash -c "[ '$(file_key "$sb/deploy/pro.env")' = '$next' ] && [ '$(file_other "$sb/deploy/pro.env")' = '$first' ] && [ '$(file_key "$sb/deploy/secrets.env")' = '$next' ]"
code=$(sed -n 's/.*--standby-ready \([0-9a-f]\{8\}\)$/\1/p' "$sb.log")
check "rekey, the standby: a code to take back" test "${#code}" = 8
check "rekey, the standby: no key printed" bash -c "! grep -qF -e '$next' -e '$first' '$sb.log'"
if ctl rekey --standby-ready 00000000; then fail "rekey: a wrong code taken"; fi
check "rekey: a wrong code refused" has "$FAKE/log" 'is not the code of this change'
ctl rekey --standby-ready "$code" || fail "rekey --standby-ready failed: $(cat "$FAKE/log")"
check "rekey with a standby: changed" changed "$first"
# The same line from the shell's history, once the change is done.
if ctl rekey --standby-ready "$code"; then fail "rekey --standby-ready with no change under way: it did not refuse"; fi
check "rekey --standby-ready again: refused" has "$FAKE/log" "no change of the key is under way"
check "rekey --standby-ready again: no other change begun" changed "$first"
# A standby given a bundle from before the change keeps the newer key on disk:
# its database may be under it already.
stale=$T/rekey-oldbundle
cp -a "$sb" "$stale"
FAKE=$T/rekey-leader/fake
"$SETUP" --render "$stale" --yes --join-bundle-file "$T/bundle.before" --addr 10.0.0.32 </dev/null >"$stale.log" 2>&1 || fail "a bundle from before the change: setup.sh failed: $(cat "$stale.log")"
check "a standby given an older bundle: the newer key is kept" bash -c "grep -qx 'AGENTRQ_SECRETS_ENCRYPTION_KEY=$next' '$stale/deploy/old-keys.env' && grep -q 'kept in' '$stale.log'"
check "a standby given an older bundle: for its owner alone" mode "$stale/deploy/old-keys.env" 600
# With unreadable values, the flag of the first run holds after the standby's
# code.
fresh skip-standby "$lead"
echo 2 >"$FAKE/unreadable"
ctl rekey --skip-unreadable || true
code=$(printf '%s' "$(sed -n 's/^NEW=//p' "$D/rekey.state")" | sha256sum | cut -c1-8)
ctl rekey --standby-ready "$code" || fail "rekey --standby-ready after --skip-unreadable failed: $(cat "$FAKE/log")"
check "rekey --skip-unreadable with a standby: finished" changed "$(kv "$lead/deploy/secrets.env" AGENTRQ_SECRETS_ENCRYPTION_KEY)"
# promote and follower-bundle take their turn too.
fresh promote-waits "$sb"
promote_waits() (
	flock -n 9 || exit 1
	echo 'setup.sh (process 1)' >"$D/rekey.lock"
	! ctl promote && has "$FAKE/log" "setup.sh (process 1) is working" && ! grep -q PROMOTED=yes "$D/setup.env"
) 9>>"$D/rekey.lock"
check "promote: waits for setup.sh, and changes nothing" promote_waits
fresh bundle-waits "$lead"
bundle_waits() (
	flock -n 9 || exit 1
	echo 'setup.sh (process 1)' >"$D/rekey.lock"
	! ctl follower-bundle && has "$FAKE/log" "setup.sh (process 1) is working"
) 9>>"$D/rekey.lock"
check "follower-bundle: waits for setup.sh" bundle_waits
# The standby as it is now promoted: its database a copy, and the change there
# to be finished.
fresh promoted "$sb"
printf '%s\n' "$first" >"$FAKE/db"
ctl promote || fail "promote during a change failed: $(cat "$FAKE/log")"
check "promote during a change: made the leader" bash -c "grep -qx PROMOTED=yes '$D/setup.env' && grep -qx COMPOSE_PROFILES=follower,app '$D/.env'"
check "promote during a change: says to finish it" has "$FAKE/log" 'agentrq-rp-pro rekey finishes it'
check "a standby promoted during a change: reads its database" readable
ctl rekey --no-standby || fail "rekey on a promoted standby failed: $(cat "$FAKE/log")"
check "a standby promoted during a change: rekey finishes it" bash -c "[ \"\$(cat '$FAKE/db')\" = '$next' ] && ! grep -q '_KEY=.*,' '$D/pro.env' '$D/secrets.env'"
# A standby an older kit set up, promoted and then changed: the key is the same
# all the way.
for kit in as_older_kit as_two_names_kit; do
	fresh "promoted-$kit" "$T/standby-before"
	"$kit" "$D"
	was=$(file_key "$D/pro.env")
	: >"$FAKE/env"
	ctl promote || fail "promote on the files of $kit failed: $(cat "$FAKE/log")"
	check "promote, $kit: the server has the key and reads its database" test "$(file_key "$FAKE/env")" = "$was" -a "$(cat "$FAKE/db")" = "$was"
	"$SETUP" --render "$R" --yes </dev/null >"$R/setup.log" 2>&1 || fail "promoted, $kit: setup.sh failed: $(cat "$R/setup.log")"
	check "promote, $kit, then setup.sh: the same key, under its name" has_key "$D" "$was"
	ctl rekey || fail "rekey on a promoted standby of $kit failed: $(cat "$FAKE/log")"
	check "promote, $kit, then rekey: changed" changed "$was"
done
# A bundle after the change takes the old key off the standby.
D=$ld FAKE=$lf
bundle_to "$sb" || fail "rekey-standby: a bundle after the change failed"
check "a bundle after the change: the old key gone from the standby" bash -c "! grep -q '_KEY=.*,' '$sb/deploy/pro.env' '$sb/deploy/secrets.env'"
# A leader made a standby of another one still stops at a second key in its
# pro.env: the database there needs it.
fresh former-leader
echo "AGENTRQ_SECRETS_ENCRYPTION_SECOND=$other" >>"$D/pro.env"
stops "a leader with an earlier kit's change, made a standby" "pro.env has a second encryption key" "$R" --db follower --addr 10.0.0.32 --join-bundle-file "$T/rekey.bundle"
# A standby is changed from its leader.
fresh on-standby "$T/standby-before"
if ctl rekey; then fail "rekey on a standby: it did not refuse"; fi
check "rekey on a standby: says to run it on the leader" has "$FAKE/log" "changed from the leader"
fresh no-standby "$lead"
ctl rekey --no-standby || fail "rekey --no-standby failed: $(cat "$FAKE/log")"
check "rekey --no-standby: changed" changed "$first"
check "rekey --no-standby: says what that standby needs" has "$FAKE/log" "set it up again from a new follower bundle"

# ---- a database from before a change put back (ctl.sh rekey --restored)
first=$(kv "$T/kept/deploy/secrets.env" AGENTRQ_SECRETS_ENCRYPTION_KEY)
# restore KEY: the database is now one under KEY. What ctl.sh says and runs is
# counted from here.
restore() {
	printf '%s\n' "$1" >"$FAKE/db"
	: >"$FAKE/log"
	: >"$FAKE/argv"
	rm -f "$FAKE/all-up"
}
# recovered PRESENT BACKUPS: everything is under PRESENT, which the server had
# and keeps, and BACKUPS, the restored database's key, is still kept.
recovered() {
	[ "$(cat "$FAKE/db")" = "$1" ] &&
		[ "$(file_key "$D/pro.env")" = "$1" ] && [ "$(file_key "$D/secrets.env")" = "$1" ] &&
		has_key "$D" "$1" &&
		[ -z "$(file_other "$D/pro.env")$(file_other "$D/secrets.env")" ] &&
		[ ! -e "$D/rekey.state" ] && ! compgen -G "$D/*.tmp.*" >/dev/null &&
		grep -qx "AGENTRQ_SECRETS_ENCRYPTION_KEY=$2" "$D/old-keys.env" && mode "$D/old-keys.env" 600 &&
		! grep -qx "AGENTRQ_SECRETS_ENCRYPTION_KEY=$1" "$D/old-keys.env" &&
		[ "$(file_key "$FAKE/env")" = "$1" ] && [ -z "$(file_other "$FAKE/env")" ] &&
		[ ! -e "$FAKE/probe" ] && [ -e "$FAKE/all-up" ]
}
# changed_once NAME: a copy of $T/kept, its key changed once: $second.
changed_once() {
	fresh "$1"
	ctl rekey || fail "$1: the change failed: $(cat "$FAKE/log")"
	second=$(cat "$FAKE/db")
}

changed_once restored
restore "$first"
# The restore stops the server.
rm "$FAKE/env"
ctl rekey --restored || fail "rekey --restored failed: $(cat "$FAKE/log")"
check "rekey --restored: under the key the server had, the backup's still kept" recovered "$second" "$first"
check "rekey --restored: no key in its output or a command line" bash -c "! grep -qF -e '$first' -e '$second' '$FAKE/log' '$FAKE/argv'"
check "rekey --restored: says the key did not change" has "$FAKE/log" "which did not change"
check "rekey --restored: and nothing of a new one" hasnt "$FAKE/log" "with a new encryption key"

# From before two changes: the key of then, not the one before the last.
changed_once restored-twice
ctl rekey || fail "restored-twice: the second change failed"
third=$(cat "$FAKE/db")
restore "$first"
ctl rekey --restored || fail "rekey --restored of an older backup failed: $(cat "$FAKE/log")"
check "rekey --restored, from before two changes: recovered" recovered "$third" "$first"

changed_once restored-needless
cp "$D/pro.env" "$R/pro.before"
restore "$second"
ctl rekey --restored || fail "rekey --restored with nothing to do failed: $(cat "$FAKE/log")"
check "rekey --restored, the server's key opens it: says so" has "$FAKE/log" "nothing to encrypt again"
check "rekey --restored, the server's key opens it: nothing encrypted or written" bash -c "cmp '$D/pro.env' '$R/pro.before' && [ ! -e '$D/rekey.state' ] && ! grep -q '/agentrq rekey$' '$FAKE/argv'"
check "rekey --restored, the server's key opens it: everything started" test -e "$FAKE/all-up"
echo 2 >"$FAKE/unreadable"
: >"$FAKE/log"
ctl rekey --restored --skip-unreadable || fail "rekey --restored --skip-unreadable with nothing to move failed: $(cat "$FAKE/log")"
check "rekey --restored, nothing to move and damaged values: says they are left" has "$FAKE/log" "2 stored values open with no key kept here"

fresh restored-no-key
restore "$other"
if ctl rekey --restored; then fail "rekey --restored with no key that opens it: it did not refuse"; fi
check "rekey --restored, no key that opens it: refused" has "$FAKE/log" "opens the server's settings"
check "rekey --restored, no key that opens it: nothing changed" untouched
if ctl rekey --restored --skip-unreadable; then fail "rekey --restored --skip-unreadable without the settings' key: it did not refuse"; fi
check "rekey --restored --skip-unreadable without the settings' key: nothing changed" untouched

changed_once restored-damaged
restore "$first"
echo 2 >"$FAKE/unreadable"
if ctl rekey --restored; then fail "rekey --restored with damaged values: it did not refuse"; fi
check "rekey --restored, damaged values: refused" has "$FAKE/log" "2 stored values open with neither"
ctl rekey --restored --skip-unreadable || fail "rekey --restored --skip-unreadable failed: $(cat "$FAKE/log")"
check "rekey --restored --skip-unreadable: the rest recovered" recovered "$second" "$first"

# Stopped after it encrypted, and run again without the flag it had.
changed_once restored-skip-again
printf 'OLD=%s\nNEW=%s\nSTAGE=made\nSTANDBY=restored\nSKIP=--skip-unreadable\n' "$first" "$second" >"$D/rekey.state"
restore "$second"
echo 2 >"$FAKE/unreadable"
ctl rekey --restored || fail "rekey --restored run again without --skip-unreadable failed: $(cat "$FAKE/log")"
check "rekey --restored run again without --skip-unreadable: finished" recovered "$second" "$first"
check "rekey --restored run again without --skip-unreadable: says it still leaves them" has "$FAKE/log" "as the run that was stopped here was told to"

# A backup made while a change was unfinished: the settings under one key, many
# more other values under an earlier one. The settings' key goes first, and a
# second run takes the other.
changed_once restored-two-keys
ctl rekey || fail "restored-two-keys: the second change failed"
third=$(cat "$FAKE/db")
restore "$second"
echo "$first" >"$FAKE/hooks"
if ctl rekey --restored; then fail "rekey --restored, values under two keys: it did not refuse"; fi
check "rekey --restored, values under two keys: says to run it twice" has "$FAKE/log" "rekey --restored --skip-unreadable, and when it has ended"
check "rekey --restored, values under two keys: nothing changed" test "$(file_key "$D/secrets.env")" = "$third" -a "$(cat "$FAKE/db")" = "$second" -a ! -e "$D/rekey.state"
ctl rekey --restored --skip-unreadable || fail "rekey --restored --skip-unreadable, values under two keys, failed: $(cat "$FAKE/log")"
check "rekey --restored, values under two keys: the one that opens the settings is taken" test "$(cat "$FAKE/db")" = "$third" -a "$(cat "$FAKE/hooks")" = "$first"
check "rekey --restored, values under two keys: says to run it once more" has "$FAKE/log" "Run agentrq-rp-pro rekey --restored once more"
ctl rekey --restored || fail "rekey --restored, the second run for two keys, failed: $(cat "$FAKE/log")"
check "rekey --restored, values under two keys: the second run recovers the rest" test "$(cat "$FAKE/hooks")" = "$third"
check "rekey --restored, values under two keys: and the server's key stays" recovered "$third" "$first"
# The settings themselves under two keys: no run of this can open them.
changed_once restored-split-settings
ctl rekey || fail "restored-split-settings: the second change failed"
third=$(cat "$FAKE/db")
restore "$second"
echo "$first" >"$FAKE/settings2"
if ctl rekey --restored --skip-unreadable; then fail "rekey --restored, settings under two keys: it did not refuse"; fi
check "rekey --restored, settings under two keys: says so" has "$FAKE/log" "are under more than one key"
check "rekey --restored, settings under two keys: nothing changed" test "$(file_key "$D/secrets.env")" = "$third" -a "$(cat "$FAKE/db")" = "$second" -a ! -e "$D/rekey.state"

# A key that is only beside the server's in its files is tried, and kept.
fresh restored-second-line
add_other "$D/secrets.env" "$other"
restore "$other"
ctl rekey --restored || fail "rekey --restored with the key as the second one failed: $(cat "$FAKE/log")"
check "rekey --restored, the key beside the server's: recovered" recovered "$first" "$other"

# A change whose last restart failed: rekey would take the old key off again,
# and the restored database needs it.
changed_once restored-after-changed
printf 'OLD=%s\nNEW=%s\nSTAGE=changed\nSTANDBY=\nSKIP=\n' "$first" "$second" >"$D/rekey.state"
restore "$first"
if ctl rekey; then fail "rekey after a restore, a change half ended: it did not stop"; fi
check "rekey after a restore, a change half ended: says what to run" has "$FAKE/log" "rekey --restored"
ctl rekey --restored || fail "rekey --restored over a change half ended failed: $(cat "$FAKE/log")"
check "rekey --restored over a change half ended: recovered" recovered "$second" "$first"

# A change that failed, and then a backup from before the one before it.
changed_once restored-mid-change
touch "$FAKE/rekey-fails"
ctl rekey || true
rm "$FAKE/rekey-fails"
third=$(sed -n 's/^NEW=//p' "$D/rekey.state")
restore "$first"
ctl rekey --restored || fail "rekey --restored in the middle of a change failed: $(cat "$FAKE/log")"
check "rekey --restored in the middle of a change: recovered, under its new key" recovered "$third" "$first"
check "rekey --restored in the middle of a change: that change's old key kept too" grep -qx "AGENTRQ_SECRETS_ENCRYPTION_KEY=$second" "$D/old-keys.env"

# Stopped before each command that changes something, and with the disk full:
# the server's key stays, the backup's is kept, and running it again finishes.
restore_stopped() {
	local at=steps
	changed_once "restored-$1-$2"
	restore "$first"
	if [ "$1" = killed ]; then
		! KILL_AT=$2 ctl rekey --restored || return 2
	else
		at=temps
		! FULL_AT=$2 ctl rekey --restored || return 2
	fi
	[ "$(cat "$FAKE/$at" 2>/dev/null || echo 0)" -ge "$2" ] || { echo "it stopped by itself: $(tail -n3 "$FAKE/log")"; return 3; }
	[ "$(file_key "$D/secrets.env")" = "$second" ] || { echo "secrets.env lost the server's key"; return 1; }
	grep -qx "AGENTRQ_SECRETS_ENCRYPTION_KEY=$first" "$D/old-keys.env" || { echo "the backup's key is not kept"; return 1; }
	ctl rekey --restored || { cat "$FAKE/log"; return 1; }
	recovered "$second" "$first" || { echo "not finished"; return 1; }
}
for how in killed full; do
	n=1 bad=""
	while :; do
		rc=0
		why=$(restore_stopped "$how" "$n" 2>&1) || rc=$?
		[ "$rc" != 2 ] || break
		[ "$rc" = 0 ] || bad+=" $n ($why)"
		[ "$rc" != 3 ] || break
		rm -rf "$T/rekey-restored-$how-$n"
		n=$((n + 1))
	done
	check "rekey --restored, $how at each of $((n - 1)) places: nothing lost, finished by a second run$bad" test -z "$bad" -a "$n" -gt 5
done

# A third key left beside the server's by an earlier change: stopped anywhere
# before the server is restarted, the plain rekey that status names is never
# stuck on it.
leftover_stopped() {
	changed_once "leftover-$1"
	add_other "$D/pro.env" "$other"
	add_other "$D/secrets.env" "$other"
	restore "$first"
	! KILL_AT=$1 ctl rekey --restored || return 2
	[ "$(cat "$FAKE/steps" 2>/dev/null || echo 0)" -ge "$1" ] || { echo "it stopped by itself: $(tail -n3 "$FAKE/log")"; return 3; }
	# From the restart on, the files have this change's two keys alone.
	! grep -q 'up -d app$' "$FAKE/argv" || return 2
	if [ -e "$D/rekey.state" ]; then
		ctl rekey || true
		hasnt "$FAKE/log" "neither the old nor the new one" || { echo "a plain rekey is stuck"; return 1; }
	fi
	ctl rekey --restored || { cat "$FAKE/log"; return 1; }
	recovered "$second" "$first" || { echo "not finished"; return 1; }
}
n=1 bad=""
while :; do
	rc=0
	why=$(leftover_stopped "$n" 2>&1) || rc=$?
	[ "$rc" != 2 ] || break
	[ "$rc" = 0 ] || bad+=" $n ($why)"
	[ "$rc" != 3 ] || break
	rm -rf "$T/rekey-leftover-$n"
	n=$((n + 1))
done
check "rekey --restored with a third key, killed at each of $((n - 1)) places: a plain rekey is never stuck$bad" test -z "$bad" -a "$n" -gt 5

fresh restored-leader "$lead"
leads=$(kv "$D/secrets.env" AGENTRQ_SECRETS_ENCRYPTION_KEY)
ctl rekey --no-standby || fail "restored-leader: the change failed: $(cat "$FAKE/log")"
second=$(cat "$FAKE/db")
restore "$leads"
ctl rekey --restored || fail "rekey --restored on a leader with a standby failed: $(cat "$FAKE/log")"
check "rekey --restored with a standby: recovered without waiting for it" recovered "$second" "$leads"
check "rekey --restored with a standby: says what one with an older key needs" has "$FAKE/log" "set it up again from a new follower bundle"
# A change waiting for its standby: the server's key opens the restored
# database, so the server starts, and the change goes on waiting.
fresh restored-waiting "$lead"
ctl rekey || true
restore "$leads"
waited=0
ctl rekey --restored || waited=$?
check "rekey --restored, a change waiting and nothing to move: still waits" test "$waited" = 3 -a -e "$D/rekey.state"
check "rekey --restored, a change waiting and nothing to move: everything started" test -e "$FAKE/all-up"
# The same with a backup from before an earlier change: the waiting one has
# not reached the server, and is dropped, in words.
fresh restored-dropped "$lead"
ctl rekey --no-standby || fail "restored-dropped: the change failed: $(cat "$FAKE/log")"
second=$(cat "$FAKE/db")
ctl rekey || true
restore "$leads"
ctl rekey --restored || fail "rekey --restored over a waiting change failed: $(cat "$FAKE/log")"
# Its key was saved as one kept when that change began, so it is in that file.
check "rekey --restored over a waiting change: under the server's key" test "$(cat "$FAKE/db")" = "$second" -a "$(file_key "$D/secrets.env")" = "$second" -a ! -e "$D/rekey.state"
check "rekey --restored over a waiting change: the backup's key kept" grep -qx "AGENTRQ_SECRETS_ENCRYPTION_KEY=$leads" "$D/old-keys.env"
check "rekey --restored over a waiting change: says it is dropped" has "$FAKE/log" "is dropped"

# The server's files, and the restored copy, from an older kit.
for kit in as_older_kit as_two_names_kit; do
	changed_once "restored-$kit"
	"$kit" "$D"
	restore "$first"
	ctl rekey --restored || fail "rekey --restored on the files of $kit failed: $(cat "$FAKE/log")"
	check "rekey --restored, $kit: recovered, under its name alone" recovered "$second" "$first"
done

fresh restored-two-files
other_key "$D/secrets.env"
if ctl rekey --restored; then fail "rekey --restored, two files with two keys: it did not refuse"; fi
check "rekey --restored, two files with two keys: refused" has "$FAKE/log" "one and the same encryption key"
fresh restored-older-image
touch "$FAKE/old-image"
if ctl rekey --restored; then fail "rekey --restored on an older image: it did not refuse"; fi
check "rekey --restored on an older image: refused" has "$FAKE/log" "it is older than this kit"
check "rekey --restored on an older image: never asked to run it" hasnt "$FAKE/argv" 'rekey --check'

# ---- what it refuses
refuses "sign-in neither yes nor no" "is not yes or no" "$SETUP" --render "$T/x15" "${common[@]}" --sign-in maybe
refuses "no domain with --yes" "--domain is needed" "$SETUP" --render "$T/x1" --yes
refuses "an unknown option" "unknown option --colour" "$SETUP" --render "$T/x2" --colour red
refuses "an encryption key of another length" "must be 32 bytes" "$SETUP" --render "$T/x3" "${common[@]}" --import-secrets "$T/bad-import.env"
refuses "a Prometheus token of another length" "PROMETHEUS_TOKEN must be 32" "$SETUP" --render "$T/x11" "${common[@]}" --import-secrets "$T/bad-token.env"
refuses "verify-full without a CA" "postgres-ca-file is needed" "$SETUP" --render "$T/x4" "${common[@]}" --db external --postgres-empty yes --postgres-host h --postgres-password-file "$T/pg-pw" --postgres-tls verify-full
refuses "no licence key" "licence-key-file is needed" "$SETUP" --render "$T/x5" --yes --domain example.test --s3-endpoint https://s3.test --s3-bucket b --s3-access-key-file "$T/s3-ak" --s3-secret-key-file "$T/s3-sk"
refuses "no S3 keys" "S3 keys are needed" "$SETUP" --render "$T/x6" --yes --domain example.test --s3-endpoint https://s3.test --s3-bucket b --licence-key-file "$T/licence.key"
refuses "a follower without a bundle" "needs --join-bundle-file" "$SETUP" --render "$T/x7" "${common[@]}" --db follower --leader 10.0.0.1 --addr 10.0.0.2
refuses "a pro licence without its edition" "pro-licence-edition is needed" "$SETUP" --render "$T/x8" "${common[@]}" --pro-licence-key-file "$T/s3-ak"
refuses "a domain in capitals" "lowercase DNS name" "$SETUP" --render "$T/x9" "${common[@]}" --domain Example.test
refuses "not a bundle" "not a bundle" "$SETUP" --render "$T/x10" --yes --join-bundle-file "$T/ca.crt"
refuses "too few open files" "65536 to 16777216" "$SETUP" --render "$T/x12" "${common[@]}" --nofile 1024
refuses "a user name that is not one" "is not a user name" "$SETUP" --render "$T/x13" "${common[@]}" --operator 'Bad User'
refuses "tuning neither yes nor no" "is not yes or no" "$SETUP" --render "$T/x14" "${common[@]}" --tuning maybe
refuses "not as root, without --render" "run it as root" env -u SUDO_USER "$SETUP" --yes

echo
# sudo can read the lines pasted after it, and they are then never run: a block
# in the upgrade guide holds one sudo line, or one command with them all inside.
awk '/^### Or restore the backup/{f=1;next} /^##/{f=0} f' "$HERE/../docs/SIGN-IN-UPGRADE.md" >"$T/restore-section"
check "upgrade guide: restoring names the server's message after a change of the key" has "$T/restore-section" "cannot decrypt it with auth.secretsEncryptionKey"
check "upgrade guide: restoring names the command for it" has "$T/restore-section" "^sudo agentrq-rp-pro rekey --restored$"
check "upgrade guide: no block of two sudo lines" awk '/^```/{n = 0} /^sudo /{if (++n > 1) bad = 1} END{exit bad}' "$HERE/../docs/SIGN-IN-UPGRADE.md"

if [ "$fails" -gt 0 ]; then
	echo "render-test: $fails failed"
	exit 1
fi
echo "render-test: all passed"
