#!/usr/bin/env bash
# Copyright 2026 Contextual, Inc. https://agentrq.com
# This notice may not be modified or removed.
# SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
#
# The offline bundle (deploy/offline): build.sh on a small image made here,
# then install.sh on the result, as it is and tampered with in every way it
# must refuse; and fetch.sh against a stand-in aws CLI. Needs skopeo, jq and
# gpg; the cosign cases need cosign, and the load needs podman or docker
# (OFFLINE_TEST_ENGINE): each is skipped, and says so, when it is missing.
# No network.
#
#   deploy/test/offline-test.sh

set -euo pipefail

HERE=$(cd "$(dirname "$0")/.." && pwd)
BUILD=$HERE/offline/build.sh
T=$(mktemp -d)
export GNUPGHOME=$T/gnupg
cleanup() {
	[ -z "${LOADED:-}" ] || "$ENGINE" rmi -f "$LOADED" >/dev/null 2>&1 || true
	rm -rf "$T"
}
trap cleanup EXIT

fails=0
pass() { printf 'PASS %s\n' "$*"; }
fail() {
	printf 'FAIL %s\n' "$*"
	fails=$((fails + 1))
}
skip() { printf 'SKIP %s\n' "$*"; }
check() { # check NAME COMMAND...
	local name=$1 out
	shift
	if out=$("$@" 2>&1); then pass "$name"; else fail "$name: $out"; fi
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

case $(uname -m) in x86_64 | amd64) ARCH=amd64 OTHER=arm64 ;; *) ARCH=arm64 OTHER=amd64 ;; esac
VERSION=1.2.3-rp4.5.6

# A one-layer image, as an OCI layout, made by hand: no registry, no network.
mkimage() { # mkimage DIR ARCH [LABEL]: LABEL, its version label
	local d=$1 arch=$2 label=${3:-} labels="" cfg man ldig udig cdig mdig
	mkdir -p "$d/blobs/sha256" "$T/root"
	printf 'agentrq-rp-pro offline test\n' >"$T/root/hello.txt"
	tar -C "$T/root" --sort=name --owner=0 --group=0 --numeric-owner --mtime=@0 -cf "$T/layer.tar" hello.txt
	udig=$(sha256sum <"$T/layer.tar" | cut -d' ' -f1)
	gzip -n -c "$T/layer.tar" >"$T/layer.tar.gz"
	ldig=$(sha256sum <"$T/layer.tar.gz" | cut -d' ' -f1)
	cp "$T/layer.tar.gz" "$d/blobs/sha256/$ldig"
	[ -z "$label" ] || labels=',"Labels":{"org.opencontainers.image.version":"'$label'"}'
	cfg='{"architecture":"'$arch'","os":"linux","config":{"Cmd":["/hello.txt"]'$labels'},"rootfs":{"type":"layers","diff_ids":["sha256:'$udig'"]}}'
	printf '%s' "$cfg" >"$T/cfg"
	cdig=$(sha256sum <"$T/cfg" | cut -d' ' -f1)
	cp "$T/cfg" "$d/blobs/sha256/$cdig"
	man='{"schemaVersion":2,"mediaType":"application/vnd.oci.image.manifest.v1+json","config":{"mediaType":"application/vnd.oci.image.config.v1+json","digest":"sha256:'$cdig'","size":'$(wc -c <"$T/cfg")'},"layers":[{"mediaType":"application/vnd.oci.image.layer.v1.tar+gzip","digest":"sha256:'$ldig'","size":'$(wc -c <"$T/layer.tar.gz")'}]}'
	printf '%s' "$man" >"$T/man"
	mdig=$(sha256sum <"$T/man" | cut -d' ' -f1)
	cp "$T/man" "$d/blobs/sha256/$mdig"
	printf '{"imageLayoutVersion":"1.0.0"}' >"$d/oci-layout"
	printf '{"schemaVersion":2,"manifests":[{"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":"sha256:%s","size":%s,"annotations":{"org.opencontainers.image.ref.name":"src"}}]}' \
		"$mdig" "$(wc -c <"$T/man")" >"$d/index.json"
	printf '%s' "$cdig"
}

for t in skopeo jq gpg sha256sum curl; do
	command -v "$t" >/dev/null || {
		echo "offline-test: $t is required" >&2
		exit 1
	}
done

mkimage "$T/src" "$ARCH" "$VERSION" >/dev/null
mkimage "$T/nolabel" "$ARCH" >/dev/null
mkdir -m 0700 "$GNUPGHOME"
gpg --batch --quiet --passphrase '' --quick-gen-key 'AgentRQ Release Test <release-test@agentrq.invalid>' ed25519 sign never 2>/dev/null
FPR=$(gpg --batch --with-colons --list-secret-keys 2>/dev/null | awk -F: '$1 == "fpr" { print $10; exit }')
gpg --batch --quiet --passphrase '' --quick-gen-key 'Someone Else <else@agentrq.invalid>' ed25519 sign never 2>/dev/null
OTHER_FPR=$(gpg --batch --with-colons --list-secret-keys 'Someone Else' 2>/dev/null | awk -F: '$1 == "fpr" { print $10; exit }')

# build.sh: what it refuses.
refuses "build: an image by tag, not digest" "by digest" "$BUILD" --from docker://docker.io/agentrq/agentrq-rp-pro:latest --arch "$ARCH" --version "$VERSION" --out "$T/o" --gpg-key "$FPR"
refuses "build: no signing key" "unsigned bundle proves nothing" "$BUILD" --from "oci:$T/src:src" --arch "$ARCH" --version "$VERSION" --out "$T/o"
refuses "build: an unknown arch" "amd64 or arm64" "$BUILD" --from "oci:$T/src:src" --arch s390x --version "$VERSION" --out "$T/o" --gpg-key "$FPR"
refuses "build: a version that is not the image's" "is version $VERSION, not 9.9.9" "$BUILD" --from "oci:$T/src:src" --arch "$ARCH" --version 9.9.9 --out "$T/o" --gpg-key "$FPR"
refuses "build: a version with a slash, for an image with no label" "must be a version" "$BUILD" --from "oci:$T/nolabel:src" --arch "$ARCH" --version ../x --out "$T/o" --gpg-key "$FPR"

# A bundle signed with GPG, unpacked; its version is the image's label.
NAME=agentrq-rp-pro-offline-$VERSION-$ARCH
check "build: a GPG-signed bundle" "$BUILD" --from "oci:$T/src:src" --arch "$ARCH" --out "$T/out" --gpg-key "$FPR"
check "build: the bundle's own checksum" sh -c "cd '$T/out' && sha256sum -c --quiet $NAME.tar.gz.sha256"
fresh() { # fresh: the bundle, unpacked anew; prints its folder
	rm -rf "$T/b" && mkdir "$T/b" && tar -C "$T/b" -xzf "$T/out/$NAME.tar.gz" && printf '%s' "$T/b/$NAME"
}
B=$(fresh)
check "bundle: every layer, the config and the manifest are in SHA256SUMS" sh -c "for f in '$B'/image/blobs/sha256/*; do grep -q \"  image/blobs/sha256/\${f##*/}\$\" '$B/SHA256SUMS' || exit 1; done"
check "bundle: each layer keeps its digest as its name" sh -c "cd '$B/image/blobs/sha256' && for f in *; do [ \"\$(sha256sum <\$f | cut -d' ' -f1)\" = \"\$f\" ] || exit 1; done"
check "install: a good bundle, checked" "$B/install.sh" --gpg-fingerprint "$FPR" --check-only
check "install: the fingerprint with spaces, lower case and 0x" "$B/install.sh" --gpg-fingerprint "0x$(printf '%s' "$FPR" | tr '[:upper:]' '[:lower:]' | sed 's/..../& /g')" --check-only
refuses "install: no key named" "name the key to trust" "$B/install.sh" --check-only
refuses "install: a short key id" "full fingerprint" "$B/install.sh" --gpg-fingerprint "0x${FPR: -8}" --check-only
refuses "install: another key's fingerprint" "not by $OTHER_FPR" "$B/install.sh" --gpg-fingerprint "$OTHER_FPR" --check-only

# Tampering: each must be refused, and nothing loaded.
layer=$(sed -n 's/.*"layers":\[{[^}]*"digest":"sha256:\([0-9a-f]*\)".*/\1/p' "$B/image/blobs/sha256/$(sed -n 's/.*"digest":"sha256:\([0-9a-f]*\)".*/\1/p' "$B/image/index.json")")
B=$(fresh) && printf 'x' >>"$B/image/blobs/sha256/$layer"
refuses "install: a changed layer" "does not match SHA256SUMS" "$B/install.sh" --gpg-fingerprint "$FPR" --check-only
B=$(fresh) && printf 'x' >>"$B/image/blobs/sha256/$layer" &&
	sed -i "s/^[0-9a-f]*  image\/blobs\/sha256\/$layer\$/$(sha256sum <"$B/image/blobs/sha256/$layer" | cut -d' ' -f1)  image\/blobs\/sha256\/$layer/" "$B/SHA256SUMS"
refuses "install: a changed layer with SHA256SUMS changed to match" "not valid" "$B/install.sh" --gpg-fingerprint "$FPR" --check-only
B=$(fresh) && printf '#\n' >>"$B/install.sh"
refuses "install: a changed install.sh" "does not match SHA256SUMS" bash "$B/install.sh" --gpg-fingerprint "$FPR" --check-only
B=$(fresh) && rm "$B/SHA256SUMS.asc"
refuses "install: no signature" "no GPG signature" "$B/install.sh" --gpg-fingerprint "$FPR" --check-only
B=$(fresh) && gpg --batch --yes --local-user "$OTHER_FPR" --armor --detach-sign --output "$B/SHA256SUMS.asc" "$B/SHA256SUMS" &&
	gpg --batch --armor --export "$OTHER_FPR" >"$B/agentrq-release.asc"
refuses "install: re-signed with another key, its key swapped in" "not by $FPR" "$B/install.sh" --gpg-fingerprint "$FPR" --check-only
B=$(fresh) && rm "$B/image/blobs/sha256/$layer"
refuses "install: a missing layer" "does not match SHA256SUMS" "$B/install.sh" --gpg-fingerprint "$FPR" --check-only

# cosign: a key file stands in for the KMS key.
if command -v cosign >/dev/null; then
	(cd "$T" && COSIGN_PASSWORD='' cosign generate-key-pair >/dev/null 2>&1 && mkdir other && cd other && COSIGN_PASSWORD='' cosign generate-key-pair >/dev/null 2>&1)
	export COSIGN_PASSWORD=''
	refuses "install: a cosign key on a GPG-only bundle" "no cosign signature" "$(fresh)/install.sh" --cosign-key "$T/cosign.pub" --check-only
	check "build: a cosign-signed bundle" "$BUILD" --from "oci:$T/src:src" --arch "$ARCH" --version "$VERSION" --out "$T/out" --cosign-key "$T/cosign.key"
	B=$(fresh)
	check "install: a good bundle, cosign key" "$B/install.sh" --cosign-key "$T/cosign.pub" --check-only
	refuses "install: a GPG fingerprint on a cosign-only bundle" "no GPG signature" "$B/install.sh" --gpg-fingerprint "$FPR" --check-only
	refuses "install: another cosign key" "not valid for" "$B/install.sh" --cosign-key "$T/other/cosign.pub" --check-only
	B=$(fresh) && printf 'x' >>"$B/image/blobs/sha256/$layer" &&
		sed -i "s/^[0-9a-f]*  image\/blobs\/sha256\/$layer\$/$(sha256sum <"$B/image/blobs/sha256/$layer" | cut -d' ' -f1)  image\/blobs\/sha256\/$layer/" "$B/SHA256SUMS"
	refuses "install: SHA256SUMS changed, cosign" "not valid for" "$B/install.sh" --cosign-key "$T/cosign.pub" --check-only
	unset COSIGN_PASSWORD
else
	skip "cosign cases: no cosign"
fi

# The other architecture's bundle is refused on this host, after its checks.
check "build: the $OTHER bundle" "$BUILD" --from "oci:$T/src:src" --arch "$OTHER" --version "$VERSION" --out "$T/out" --gpg-key "$FPR"
rm -rf "$T/b" && mkdir "$T/b" && tar -C "$T/b" -xzf "$T/out/agentrq-rp-pro-offline-$VERSION-$OTHER.tar.gz"
refuses "install: the other architecture's bundle" "use the $ARCH bundle" "$T/b/agentrq-rp-pro-offline-$VERSION-$OTHER/install.sh" --gpg-fingerprint "$FPR" --engine docker

# fetch.sh, with an aws CLI that answers as ECR does, and a file:// link.
FETCH=$HERE/offline/fetch.sh
"$BUILD" --from "oci:$T/src:src" --arch "$ARCH" --out "$T/out" --gpg-key "$FPR" 2>/dev/null
bundle=$T/out/$NAME.tar.gz
bdig=$(sha256sum <"$bundle" | cut -d' ' -f1)
zero=$(printf '0%.0s' $(seq 64))
mkdir -p "$T/fakebin"
{
	echo '#!/usr/bin/env bash'
	echo "echo \"\$*\" >>'$T/aws.log'"
	echo 'case "$*" in'
	echo "*eu-west-1*) echo 'An error occurred (AccessDeniedException)' >&2; exit 254 ;;"
	printf '%s\n' "*imageTag=$VERSION*) echo '{\"schemaVersion\":2,\"mediaType\":\"application/vnd.oci.image.manifest.v1+json\",\"artifactType\":\"application/vnd.agentrq.offline-bundle.v1\",\"config\":{\"mediaType\":\"application/vnd.oci.empty.v1+json\",\"digest\":\"sha256:44136fa355b3678a1146ad16f7e8649e94fb4fc21fe77e8310c060f61caaff8a\",\"size\":2,\"data\":\"e30=\"},\"layers\":[{\"mediaType\":\"application/gzip\",\"digest\":\"sha256:$zero\",\"size\":1,\"annotations\":{\"org.opencontainers.image.title\":\"agentrq-rp-pro-offline-$VERSION-$ARCH.tar.gz.sha256\"}},{\"mediaType\":\"application/gzip\",\"digest\":\"sha256:$bdig\",\"size\":1,\"annotations\":{\"org.opencontainers.image.title\":\"$NAME.tar.gz\"}}]}' ;;"
	echo '*batch-get-image*) echo None ;;'
	echo "*get-download-url-for-layer*sha256:$bdig*) echo \"file://\${FAKE_URL_FILE:-$bundle}\" ;;"
	echo '*) exit 254 ;;'
	echo 'esac'
} >"$T/fakebin/aws"
chmod +x "$T/fakebin/aws"
check "fetch: downloads the bundle" env PATH="$T/fakebin:$PATH" "$FETCH" --version "$VERSION" --arch "$ARCH" --out "$T/fetched"
check "fetch: it is the bundle" cmp "$bundle" "$T/fetched/$NAME.tar.gz"
check "fetch: asks agentrq's registry by default" grep -q -- "--region us-west-2 --registry-id 964191655075 --repository-name agentrq/agentrq-rp-pro-offline" "$T/aws.log"
check "fetch: --url prints the link" sh -c "PATH='$T/fakebin:$PATH' '$FETCH' --version '$VERSION' --arch '$ARCH' --url | grep -qx 'file://$bundle'"
refuses "fetch: a version with no bundle" "no bundle for 0.0.1" env PATH="$T/fakebin:$PATH" "$FETCH" --version 0.0.1 --arch "$ARCH" --out "$T/fetched"
refuses "fetch: an arch with no bundle" "has no $OTHER bundle" env PATH="$T/fakebin:$PATH" "$FETCH" --version "$VERSION" --arch "$OTHER" --out "$T/fetched"
refuses "fetch: ECR refuses" "is pull access granted" env PATH="$T/fakebin:$PATH" AGENTRQ_OFFLINE_REGION=eu-west-1 "$FETCH" --version "$VERSION" --arch "$ARCH" --out "$T/fetched"
printf 'not the bundle' >"$T/damaged"
refuses "fetch: a damaged download" "arrived damaged" env PATH="$T/fakebin:$PATH" FAKE_URL_FILE="$T/damaged" "$FETCH" --version "$VERSION" --arch "$ARCH" --out "$T/fetched2"
check "fetch: and keeps none of it" sh -c "[ -z \"\$(ls -A '$T/fetched2')\" ]"

# The load itself.
ENGINE=${OFFLINE_TEST_ENGINE:-}
if [ -z "$ENGINE" ]; then
	if command -v podman >/dev/null; then ENGINE=podman; elif command -v docker >/dev/null && docker info >/dev/null 2>&1; then ENGINE=docker; fi
fi
if [ -n "$ENGINE" ] && "$ENGINE" image inspect "docker.io/agentrq/agentrq-rp-pro:$VERSION" >/dev/null 2>&1; then
	skip "load: $ENGINE already has an agentrq-rp-pro:$VERSION, left as it is"
elif [ -n "$ENGINE" ]; then
	"$BUILD" --from "oci:$T/src:src" --arch "$ARCH" --version "$VERSION" --out "$T/out" --gpg-key "$FPR" 2>/dev/null
	B=$(fresh)
	# --latest only where no real :latest would be replaced.
	latest=""
	"$ENGINE" image inspect docker.io/agentrq/agentrq-rp-pro:latest >/dev/null 2>&1 || latest=1
	LOADED=docker.io/agentrq/agentrq-rp-pro:$VERSION
	check "install: load into $ENGINE" "$B/install.sh" --gpg-fingerprint "$FPR" --engine "$ENGINE" ${latest:+--latest}
	check "$ENGINE: the image is named $LOADED" "$ENGINE" image inspect "$LOADED"
	check "$ENGINE: its layer is the one built" sh -c "$ENGINE image inspect -f '{{json .RootFS.Layers}}' '$LOADED' | grep -q \"\$(sha256sum <'$T/layer.tar' | cut -d' ' -f1)\""
	if [ -n "$latest" ]; then
		check "$ENGINE: and :latest is the same image" sh -c "a=\$($ENGINE image inspect -f '{{.Id}}' '$LOADED') && [ -n \"\$a\" ] && [ \"\$a\" = \"\$($ENGINE image inspect -f '{{.Id}}' docker.io/agentrq/agentrq-rp-pro:latest)\" ]"
		"$ENGINE" rmi docker.io/agentrq/agentrq-rp-pro:latest >/dev/null 2>&1 || true
	else
		skip "--latest: $ENGINE already has an agentrq-rp-pro:latest, left as it is"
	fi
else
	skip "load: no podman or docker"
fi

if [ "$fails" -gt 0 ]; then
	echo "$fails failed"
	exit 1
fi
echo "all passed"
