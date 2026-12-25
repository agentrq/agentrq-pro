#!/usr/bin/env bash
# Copyright 2026 Contextual, Inc. https://agentrq.com
# This notice may not be modified or removed.
# SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
#
# setup.sh end to end, on two hosts booted as a server boots (systemd, in
# privileged containers): a leader with a follower, both on encrypted
# volumes, behind the agentrq-rp-pro image. A MinIO bucket stands in for S3
# and Pebble, Let's Encrypt's test CA, for Let's Encrypt (it validates every
# challenge without asking): neither is ever part of a deployment.
#
# It checks the certificate issued and served, agentrq-pro reached only
# through the proxy, the volume and Docker's state on it, the boot order (a
# reboot; and no keyfile, no Docker), streaming replication, and a failover
# to the follower by `agentrq-rp-pro promote`.
#
#   E2E_IMAGE=<agentrq-rp-pro image> E2E_LICENCE_FILE=<its licence key for
#   E2E_DOMAIN> deploy/test/e2e.sh [run|keep|down]
#
# The image must accept the key: a release with a purchased key, or a QA
# build with a QA key (agentrq-rp's qa/rp-pro/e2e.sh builds one, and
# `make qa-licence HOST=<domain>` there signs one). Needs Docker with
# privileged containers, and reaches the network for Ubuntu's packages.

# Single-quoted commands run in the hosts, which expand them.
# shellcheck disable=SC2016

set -euo pipefail

HERE=$(cd "$(dirname "$0")/.." && pwd)
P=${E2E_PROJECT:-rpprokit}
PFX=${E2E_NET:-10.231.90}
NET=$P-net
MINIO=$PFX.5 PEBBLE=$PFX.6 LEADER=$PFX.11 FOLLOWER=$PFX.12 CLIENT=$PFX.20
DOMAIN=${E2E_DOMAIN:-rppro.test}
BUCKET=agentrq-e2e
HOST_IMAGE=$P/host:26.04
MINIO_IMAGE=pgsty/minio:RELEASE.2026-08-04T00-00-00Z@sha256:b6bfe7239bfc83fb90d31612d9704d86039dd714f7904b3f1ad68f211e602372
PEBBLE_IMAGE=ghcr.io/letsencrypt/pebble:2.10.3@sha256:0c81f05db371f436c97fb894bd6d2ab8fc9c8e2ce40f8bef8a8e15941bcd75ef
OUT=${E2E_OUT:-$(mktemp -d)}

fails=0
say() { printf '== %s\n' "$*"; }
pass() { printf 'PASS %s\n' "$*"; }
fail() {
	printf 'FAIL %s\n' "$*"
	fails=$((fails + 1))
}
die() {
	printf 'e2e: %s\n' "$*" >&2
	exit 1
}
on() { # on HOST COMMAND: in the host, as root
	local h=$1
	shift
	docker exec -i "$P-$h" bash -c "$*"
}
check() { # check NAME COMMAND...
	local name=$1
	shift
	if "$@" >/dev/null 2>&1; then pass "$name"; else fail "$name"; fi
}
wait_for() { # wait_for NAME SECONDS COMMAND...: polls until it holds; counted, never fatal
	local name=$1 secs=$2 end
	shift 2
	end=$((SECONDS + secs))
	while ! "$@" >/dev/null 2>&1; do
		if [ "$SECONDS" -ge "$end" ]; then
			fail "$name (not within ${secs}s)"
			return 0
		fi
		sleep 3
	done
	pass "$name"
}
client() { docker exec "$P-client" "$@"; }
healthy() { on "$1" "[ \"\$(docker inspect -f '{{.State.Health.Status}}' agentrq-app-1 2>/dev/null)\" = healthy ]"; }
sql() { # sql HOST SERVICE: the SQL on stdin, in that host's Postgres; its values out
	docker exec -i "$P-$1" docker exec -i "agentrq-$2-1" psql -tA -q -v ON_ERROR_STOP=1 -U agentrq -d agentrq
}
standby() { [ "$(sql follower postgres-follower <<<'SELECT pg_is_in_recovery()' 2>/dev/null)" = "$1" ]; }
rows() { [ "$(sql "$1" "$2" <<<'SELECT v FROM e2e ORDER BY v' 2>/dev/null | paste -sd,)" = "$3" ]; }
# appsys HOST KEY: a sysctl, as the app container's network namespace has it.
appsys() { on "$1" "nsenter -n -t \$(docker inspect -f '{{.State.Pid}}' agentrq-app-1) cat /proc/sys/${2//.//}" | tr '\t' ' '; }
# nofile HOST PIDCMD: the open-files limit (soft) of the process PIDCMD names.
nofile() { on "$1" "awk '\$1 == \"Max\" && \$2 == \"open\" { print \$4 }' /proc/\$($2)/limits"; }
app_pid="docker inspect -f '{{.State.Pid}}' agentrq-app-1"
tuned() { # tuned HOST SOMAXCONN: the app's TCP settings are the kit's, or the kernel's
	[ "$(appsys "$1" net.core.somaxconn)" = "$2" ] || return 1
	[ "$2" = 4096 ] && return 0
	[ "$(appsys "$1" net.ipv4.ip_local_port_range)" = "10240 65535" ] &&
		[ "$(appsys "$1" net.ipv4.tcp_keepalive_time)" = 120 ] && [ "$(appsys "$1" net.ipv4.tcp_fin_timeout)" = 15 ]
}
# moments HOST FOLDER...: the folders where a secret of the deployment is in a
# file within 25 s, be it for a moment: a shim's file for a health check is gone
# in milliseconds, so one search would miss it. Fails when it could not look.
moments() {
	local h=$1
	shift
	on "$h" "cat >/run/e2e-moments.py && python3 /run/e2e-moments.py $*" <<'EOF'
import os, sys, time
with open("/srv/agentrq-rp-pro/deploy/secrets.env") as f:
    pairs = [l.rstrip("\n").split("=", 1) for l in f if "=" in l and l[0] != "#"]
secrets = [v.encode() for _, v in pairs if len(v) >= 16]
if not secrets:
    sys.exit("no secret to look for")
hits, end = set(), time.time() + 25
while time.time() < end:
    for folder in sys.argv[1:]:
        for name in os.listdir(folder) if os.path.isdir(folder) else []:
            try:
                with open(os.path.join(folder, name), "rb") as f:
                    text = f.read()
            except OSError:
                continue
            if any(s in text for s in secrets):
                hits.add(folder)
print(" ".join(sorted(hits)))
EOF
}
# in_memory HOST: the health checks' files are seen in memory (so the watch
# works), and not in the folders on the disk.
in_memory() { [ "$(moments "$1" /tmp /var/tmp /run/agentrq-containerd)" = /run/agentrq-containerd ]; }
# unlisted HOST: a port the firewall does not list is closed from outside,
# and open on the host itself (the control).
unlisted() {
	# shellcheck disable=SC2016 # perl's, in the host
	on "$1" 'systemctl is-active -q e2e-listen || systemd-run -q --unit e2e-listen perl -MIO::Socket::INET -e '"'"'my $s = IO::Socket::INET->new(LocalPort => 8081, Listen => 5, ReuseAddr => 1) or die; while (my $c = $s->accept) { print $c "open\n"; close $c }'"'"'' >/dev/null 2>&1
	local i=0
	until [ "$(on "$1" 'curl -sS -m 3 telnet://127.0.0.1:8081 </dev/null' 2>/dev/null)" = open ]; do
		i=$((i + 1))
		[ "$i" -lt 20 ] || return 1
		sleep 0.5
	done
	! client curl -sS -m 3 "telnet://$2:8081" </dev/null >/dev/null 2>&1
}

down() {
	for h in leader follower; do
		docker exec "$P-$h" bash -c "systemctl stop agentrq-rp-pro-volume.service; cryptsetup close $P-$h" >/dev/null 2>&1 || true
		docker rm -f "$P-$h" >/dev/null 2>&1 || true
		for v in work docker containerd; do docker volume rm "$P-$h-$v" >/dev/null 2>&1 || true; done
	done
	docker rm -f "$P-client" "$P-minio" "$P-pebble" >/dev/null 2>&1 || true
	# The kernel's mappings, which a host's end can leave behind a while.
	if docker image inspect "$HOST_IMAGE" >/dev/null 2>&1; then
		docker run --rm --privileged -e P="$P" "$HOST_IMAGE" bash -c '
			for _ in $(seq 20); do
				left=$(dmsetup ls 2>/dev/null | awk -v p="$P-" "index(\$1, p) == 1 {print \$1}")
				[ -z "$left" ] && exit 0
				for d in $left; do dmsetup remove --retry "$d" 2>/dev/null || true; done
				sleep 1
			done
			exit 1' >/dev/null 2>&1 || echo "e2e: a mapping of $P-* is still open (dmsetup ls)" >&2
	fi
	docker network rm "$NET" >/dev/null 2>&1 || true
}
case ${1:-run} in
down)
	down
	exit 0
	;;
keep) ;;
run) trap down EXIT ;;
*) die "usage: deploy/test/e2e.sh [run|keep|down]" ;;
esac

IMAGE=${E2E_IMAGE:?the agentrq-rp-pro image to test}
LICENCE=${E2E_LICENCE_FILE:?its licence key, for $DOMAIN}
[ -s "$LICENCE" ] || die "$LICENCE is empty"
docker image inspect "$IMAGE" >/dev/null 2>&1 || die "no image $IMAGE here"

# ---- the machines

down
say "output in $OUT"
docker build -q -t "$HOST_IMAGE" -f "$HERE/test/host.Dockerfile" "$HERE/test" >/dev/null
docker network create --subnet "$PFX.0/24" "$NET" >/dev/null
gen() { head -c 96 /dev/urandom | base64 | tr -d '/+=\n' | cut -c "1-$1"; }
AK=e2e$(gen 12) SK=$(gen 32)

docker run -d --name "$P-client" --network "$NET" --ip "$CLIENT" --entrypoint sleep "$HOST_IMAGE" infinity >/dev/null
docker run -d --name "$P-minio" --network "$NET" --ip "$MINIO" -e MINIO_ROOT_USER="$AK" -e MINIO_ROOT_PASSWORD="$SK" \
	"$MINIO_IMAGE" server /data >/dev/null
wait_for "the bucket's stand-in answers" 60 client curl -fsS "http://$MINIO:9000/minio/health/live"
client curl -fsS --aws-sigv4 aws:amz:us-east-1:s3 --user "$AK:$SK" -X PUT "http://$MINIO:9000/$BUCKET" >/dev/null ||
	die "the stand-in's bucket was not made"

# Pebble, with a TLS certificate for its address, which setup.sh is given.
mkdir -p "$OUT/pebble"
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 7 -subj "/CN=e2e pebble TLS" \
	-keyout "$OUT/pebble-ca.key" -out "$OUT/pebble-tls.pem" 2>/dev/null
openssl req -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -subj "/CN=$PEBBLE" \
	-keyout "$OUT/pebble/key.pem" -out "$OUT/pebble.csr" 2>/dev/null
printf 'subjectAltName=IP:%s\n' "$PEBBLE" >"$OUT/pebble.ext"
openssl x509 -req -in "$OUT/pebble.csr" -CA "$OUT/pebble-tls.pem" -CAkey "$OUT/pebble-ca.key" -CAcreateserial -days 7 \
	-extfile "$OUT/pebble.ext" -out "$OUT/pebble/cert.pem" 2>/dev/null
chmod 0644 "$OUT/pebble/key.pem"
cat >"$OUT/pebble/pebble.json" <<EOF
{"pebble": {"listenAddress": "0.0.0.0:14000", "managementListenAddress": "0.0.0.0:15000",
 "certificate": "/e2e/cert.pem", "privateKey": "/e2e/key.pem", "httpPort": 80, "tlsPort": 443,
 "ocspResponderURL": "", "externalAccountBindingRequired": false}}
EOF
docker create --name "$P-pebble" --network "$NET" --ip "$PEBBLE" -e PEBBLE_VA_ALWAYS_VALID=1 -e PEBBLE_VA_NOSLEEP=1 \
	"$PEBBLE_IMAGE" -config /e2e/pebble.json >/dev/null
docker cp "$OUT/pebble" "$P-pebble:/e2e" >/dev/null
docker start "$P-pebble" >/dev/null
docker cp "$OUT/pebble-tls.pem" "$P-client:/root/pebble-tls.pem"
wait_for "the test CA answers" 60 client curl -fsS --cacert /root/pebble-tls.pem "https://$PEBBLE:14000/dir"

mkhost() { # mkhost NAME ADDR: Docker's state on a disk of its own, as on a server
	for v in work docker containerd; do docker volume create "$P-$1-$v" >/dev/null; done
	docker run -d --name "$P-$1" --hostname "$1" --network "$NET" --ip "$2" --privileged --cgroupns=private \
		--tmpfs /run --tmpfs /run/lock --security-opt label=disable \
		-v "$P-$1-work:/work" -v "$P-$1-docker:/var/lib/docker" -v "$P-$1-containerd:/var/lib/containerd" \
		"$HOST_IMAGE" >/dev/null
}
mkhost leader "$LEADER"
mkhost follower "$FOLLOWER"
for h in leader follower; do
	wait_for "$h boots" 60 on "$h" 'systemctl is-system-running --wait | grep -qE "running|degraded"'
	tar -C "$HERE" -c setup.sh ctl.sh volume.sh follower-entrypoint.sh compose.yaml |
		on "$h" 'install -d -m 0700 /root/kit /root/in && tar -x --no-same-owner -C /root/kit'
done
# The image under test, from this machine; the others compose pulls, by
# digest, as on a server.
load() { # load HOST IMAGE...: from this machine into the host's Docker
	local h=$1 i
	shift
	for i in "$@"; do docker save "$i" | on "$h" 'docker load -q' >/dev/null; done
}

# ---- the leader

say "the leader: setup.sh"
on leader 'umask 077 && cat >/root/in/licence.key' <"$LICENCE"
printf '%s\n' "$AK" | on leader 'umask 077 && cat >/root/in/s3-ak'
printf '%s\n' "$SK" | on leader 'umask 077 && cat >/root/in/s3-sk'
on leader 'cat >/root/in/pebble-tls.pem' <"$OUT/pebble-tls.pem"
on leader 'useradd -m ops'
host_limits() { on leader 'cat /proc/sys/fs/nr_open /proc/sys/fs/file-max' | paste -sd' '; }
limits_before=$(host_limits)
if on leader "/root/kit/setup.sh --yes --operator ops --no-start --volume-file /work/volume.img --volume-size 6G --volume-name $P-leader \
	--domain $DOMAIN --licence-key-file /root/in/licence.key --image $IMAGE \
	--s3-endpoint http://$MINIO:9000 --s3-region us-east-1 --s3-bucket $BUCKET --s3-path-style on \
	--s3-access-key-file /root/in/s3-ak --s3-secret-key-file /root/in/s3-sk \
	--acme-directory https://$PEBBLE:14000/dir --acme-ca-certs /root/in/pebble-tls.pem \
	--follower-addr $FOLLOWER --addr $LEADER" >"$OUT/leader-setup.log" 2>&1; then
	pass "leader: setup.sh"
else
	fail "leader: setup.sh ($OUT/leader-setup.log)"
	tail -20 "$OUT/leader-setup.log"
	exit 1
fi
check "leader: the recovery passphrase shown once" grep -qE '^ +[A-HJ-NP-Z2-9]{5}(-[A-HJ-NP-Z2-9]{5}){7}$' "$OUT/leader-setup.log"
check "leader: the volume is LUKS2" on leader "cryptsetup luksDump /work/volume.img | grep -qE '^Version:[[:space:]]+2$'"
check "leader: mounted from the mapping" on leader "[ \"\$(findmnt -n -o SOURCE /srv/agentrq-rp-pro)\" = /dev/mapper/$P-leader ]"
check "leader: Docker's state on the volume" on leader '[ "$(stat -c %d:%i /var/lib/docker)" = "$(stat -c %d:%i /srv/agentrq-rp-pro/docker)" ]'
check "leader: containerd's state on the volume" on leader '[ "$(stat -c %d:%i /var/lib/containerd)" = "$(stat -c %d:%i /srv/agentrq-rp-pro/containerd)" ]'
check "leader: off the volume, only how to open it, and the host's values before the tuning" \
	on leader '[ "$(ls /etc/agentrq-rp-pro | tr "\n" " ")" = "keys tuning.previous volume.conf " ]'
check "leader: the keyfile root's alone" on leader '[ "$(stat -c %a:%U /etc/agentrq-rp-pro/keys/volume.key)" = 400:root ]'
check "leader: units enabled" on leader 'systemctl is-enabled -q agentrq-rp-pro-volume.service agentrq-rp-pro.service'
check "leader: the system's packages upgraded first" grep -q "upgrading the system's packages" "$OUT/leader-setup.log"
check "leader: the kernel tuning's drop-in, for the boot" on leader 'grep -q "^net.netfilter.nf_conntrack_max = 524288$" /etc/sysctl.d/90-agentrq-rp-pro.conf'
check "leader: a limit the host has is kept, never lowered" on leader 'grep -q "^# kept as the host has it ([0-9]*): fs.nr_open$" /etc/sysctl.d/90-agentrq-rp-pro.conf'
check "leader: Docker and containerd may open 262144 files" \
	on leader '[ "$(systemctl show -p LimitNOFILE --value docker.service) $(systemctl show -p LimitNOFILE --value containerd.service)" = "262144 262144" ]'
check "leader: the running dockerd has that limit" [ "$(nofile leader 'pidof dockerd')" = 262144 ]
check "leader: ops runs docker without sudo" on leader 'runuser -l ops -c "docker ps -q" >/dev/null'
check "leader: the firewall on, denying what comes in" on leader 'ufw status verbose | grep -q "^Status: active" && ufw status verbose | grep -q "^Default: deny (incoming)"'
check "leader: and letting in SSH, 80 and 443" on leader '[ "$(ufw status | grep -cE "^(22|80|443)/tcp +ALLOW( IN)? +Anywhere ")" = 3 ]'
load leader "$IMAGE"
say "the leader: up"
on leader 'agentrq-rp-pro up' >"$OUT/leader-up.log" 2>&1 || fail "leader: up ($OUT/leader-up.log)"
check "leader: the follower's role ensured" grep -q "replication role is ready" "$OUT/leader-up.log"
wait_for "leader: healthy, with a certificate from the CA" 300 healthy leader
client sh -c "curl -fsS -k https://$PEBBLE:15000/roots/0 >/root/pebble-root.pem" || fail "the CA's root"
cert_ok() { client curl -fsS -o /dev/null --resolve "app.$DOMAIN:443:$1" --cacert /root/pebble-root.pem "https://app.$DOMAIN/"; }
check "leader: https://app.$DOMAIN serves, its certificate the CA's" cert_ok "$LEADER"
check "leader: mcp.$DOMAIN is on the certificate, and asks for a token" \
	client sh -c "[ \"\$(curl -sS -o /dev/null -w '%{http_code}' --resolve mcp.$DOMAIN:443:$LEADER --cacert /root/pebble-root.pem -X POST https://mcp.$DOMAIN/mcp)\" = 401 ]"
check "leader: port 80 sends to https" \
	client sh -c "curl -sS -o /dev/null -w '%{redirect_url}' --resolve app.$DOMAIN:80:$LEADER http://app.$DOMAIN/x | grep -q '^https://app.$DOMAIN/x'"
check "leader: agentrq-pro's app port is not reachable" bash -c "! docker exec $P-client curl -sS -m 3 -o /dev/null http://$LEADER:3000/"
check "leader: agentrq-pro's internal port is not reachable" bash -c "! docker exec $P-client curl -sS -m 3 -o /dev/null http://$LEADER:9191/"
check "leader: a port the firewall does not list is closed, though open on the host" unlisted leader "$LEADER"
check "leader: the app's TCP settings, in its own namespace" tuned leader 8192
check "leader: agentrq-rp and agentrq-pro may open 262144 files" [ "$(nofile leader "$app_pid")" = 262144 ]
schema() { [ "$(sql "$1" "$2" <<<"SELECT count(*) > 5 FROM information_schema.tables WHERE table_schema = 'public'")" = t ]; }
check "leader: agentrq-pro's schema in Postgres" schema leader postgres
secret=$(on leader "sed -n 's/^CLUSTER_SECRET=//p' /srv/agentrq-rp-pro/deploy/secrets.env")
s3secret=$SK
on leader 'docker logs agentrq-app-1 2>&1; docker logs agentrq-cert-1 2>&1' >"$OUT/leader-app.log" 2>&1
check "leader: no secret in the logs" bash -c "! grep -qF -e '$secret' -e '$s3secret' -e '$(head -c 40 "$LICENCE")' '$OUT/leader-app.log'"
check "leader: no secret on the host's disk" on leader "! grep -rqsF -e '$secret' /etc /root /var/log /usr/local"
check "leader: the health checks' files, with every secret, in memory only" in_memory leader
sql leader postgres <<<"CREATE TABLE e2e (v text); INSERT INTO e2e VALUES ('before')" >/dev/null

say "the leader: as a kit before the memory drop-in left it"
on leader 'rm /etc/systemd/system/containerd.service.d/20-agentrq-memory.conf && systemctl daemon-reload &&
	systemctl stop docker.socket docker.service containerd.service && systemctl start agentrq-rp-pro.service' >/dev/null 2>&1 ||
	fail "leader: the stack did not start without the drop-in"
wait_for "leader: healthy without it" 120 healthy leader
check "leader: without it, the secrets are in /tmp (the control)" [ "$(moments leader /tmp /var/tmp)" = /tmp ]

say "the leader: setup.sh again, --no-tuning, then the tuning back with more open files"
on leader '/root/kit/setup.sh --yes --no-upgrade --no-tuning' >"$OUT/leader-untune.log" 2>&1 || fail "leader: --no-tuning ($OUT/leader-untune.log)"
wait_for "leader: healthy again" 120 healthy leader
check "leader: setup.sh again restarted Docker for the drop-in" grep -q "Docker restarts, to keep the health checks' temporary files in memory" "$OUT/leader-untune.log"
check "leader: and the health checks' files are in memory only" in_memory leader
check "leader --no-tuning: the app back on the kernel's TCP settings" tuned leader 4096
check "leader --no-tuning: the drop-in and the record gone" on leader '[ ! -e /etc/sysctl.d/90-agentrq-rp-pro.conf ] && [ ! -e /etc/agentrq-rp-pro/tuning.previous ]'
check "leader --no-tuning: the host's earlier values back" [ "$(host_limits)" = "$limits_before" ]
on leader '/root/kit/setup.sh --yes --no-upgrade --tuning yes --nofile 524288' >"$OUT/leader-retune.log" 2>&1 || fail "leader: the tuning back ($OUT/leader-retune.log)"
wait_for "leader: healthy again" 120 healthy leader
check "leader: the tuning back" tuned leader 8192
check "leader: Docker restarted for its new limit" grep -q "Docker restarts, for its open-files limit of 524288" "$OUT/leader-retune.log"
both_nofile() { [ "$(nofile leader 'pidof dockerd') $(nofile leader "$app_pid")" = "$1 $1" ]; }
check "leader: dockerd and the app have it" both_nofile 524288
check "leader: no restart for the drop-in it has" bash -c "! grep -q 'temporary files in memory' '$OUT/leader-retune.log'"
check "leader: the rows kept through it" rows leader postgres before

# ---- the follower

say "the follower: setup.sh, from the leader's bundle"
on leader 'agentrq-rp-pro follower-bundle >/dev/shm/bundle' 2>/dev/null
docker exec "$P-leader" cat /dev/shm/bundle | on follower 'umask 077 && cat >/dev/shm/bundle'
on leader 'rm -f /dev/shm/bundle'
if on follower "/root/kit/setup.sh --yes --no-upgrade --no-start --volume-file /work/volume.img --volume-size 6G --volume-name $P-follower \
	--mount /srv/rppro --join-bundle-file /dev/shm/bundle --addr $FOLLOWER" >"$OUT/follower-setup.log" 2>&1; then
	pass "follower: setup.sh"
else
	fail "follower: setup.sh ($OUT/follower-setup.log)"
	tail -20 "$OUT/follower-setup.log"
	exit 1
fi
on follower 'rm -f /dev/shm/bundle'
check "follower: its volume where it was told" on follower "[ \"\$(findmnt -n -o SOURCE /srv/rppro)\" = /dev/mapper/$P-follower ] && [ ! -e /srv/agentrq-rp-pro ]"
check "follower: the command finds it there" on follower '[ "$(readlink -f /usr/local/sbin/agentrq-rp-pro)" = /srv/rppro/deploy/ctl.sh ]'
check "follower: its own answers, not the leader's" on follower "! id ops >/dev/null 2>&1 && grep -qx NOFILE=262144 /srv/rppro/deploy/.env"
load follower "$IMAGE"
on follower 'agentrq-rp-pro up' >"$OUT/follower-up.log" 2>&1 || fail "follower: up ($OUT/follower-up.log)"
wait_for "follower: copied the leader over TLS, and follows it" 180 standby t
check "follower: the leader's rows" rows follower postgres-follower before
sql leader postgres <<<"INSERT INTO e2e VALUES ('streamed')" >/dev/null
wait_for "follower: a new row streams over" 30 rows follower postgres-follower before,streamed
check "follower: agentrq-rp-pro waits, not started" bash -c "! docker exec $P-follower docker inspect agentrq-app-1"
tls_repl() { [ "$(sql leader postgres <<<'SELECT bool_and(ssl) FROM pg_stat_ssl JOIN pg_stat_replication USING (pid)')" = t ]; }
check "follower: the replication over TLS" tls_repl

# ---- the boot order, on the leader

say "the leader: a reboot"
docker restart -t 120 "$P-leader" >/dev/null
wait_for "leader: up again after a reboot, unlocked by its keyfile" 300 healthy leader
check "leader: the volume unit opened it" on leader 'systemctl is-active -q agentrq-rp-pro-volume.service'
check "leader: still serving after the reboot" cert_ok "$LEADER"
check "leader: the firewall still on" on leader 'ufw status | grep -q "^Status: active"'
check "leader: the app's TCP settings after the reboot" tuned leader 8192
check "leader: dockerd and the app keep 524288 open files" both_nofile 524288
check "leader: the health checks' files in memory only, after the reboot" in_memory leader

say "the leader: no keyfile, no Docker"
on leader 'systemctl stop agentrq-rp-pro-volume.service' >/dev/null 2>&1
check "leader: closing the volume stopped Docker first" on leader '! systemctl is-active -q docker.service && ! findmnt -n /srv/agentrq-rp-pro'
on leader 'mv /etc/agentrq-rp-pro/keys/volume.key /root/volume.key.away'
check "leader: Docker refuses to start without the volume" on leader '! systemctl start docker.service'
check "leader: and nothing runs" bash -c "! docker exec $P-leader docker ps"
on leader 'mv /root/volume.key.away /etc/agentrq-rp-pro/keys/volume.key && systemctl start agentrq-rp-pro.service' >/dev/null 2>&1 ||
	fail "leader: the stack did not start with the keyfile back"
wait_for "leader: the keyfile back, it serves again" 300 healthy leader

# ---- a failover

say "a failover: the leader is gone, the follower is promoted"
docker stop -t 120 "$P-leader" >/dev/null
on follower 'agentrq-rp-pro promote' >"$OUT/promote.log" 2>&1 || fail "follower: promote ($OUT/promote.log)"
wait_for "follower: healthy as the leader" 300 healthy follower
check "follower: no longer a standby" standby f
check "follower: every row the leader had" rows follower postgres-follower before,streamed
check "follower: agentrq-pro's schema, from the leader" schema follower postgres-follower
write_after() { sql follower postgres-follower <<<"INSERT INTO e2e VALUES ('after')"; }
check "follower: takes writes" write_after
check "follower: https://app.$DOMAIN serves, with the same certificate" cert_ok "$FOLLOWER"
check "follower: promote again changes nothing" on follower 'agentrq-rp-pro promote'

echo
if [ "$fails" -gt 0 ]; then
	echo "e2e: $fails failed (output in $OUT)"
	exit 1
fi
echo "e2e: all passed"
