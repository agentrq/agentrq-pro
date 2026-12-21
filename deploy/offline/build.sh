#!/usr/bin/env bash
# Copyright 2026 Contextual, Inc. https://agentrq.com
# This notice may not be modified or removed.
# SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
#
# Builds the offline bundle of one agentrq-rp-pro image for one architecture
# (deploy/offline/README.md): the image as an OCI layout, SHA256SUMS of every
# file in it, and that file's signatures.
#
#   build.sh --from REF --arch amd64|arm64 --out DIR [--version V]
#            [--cosign-key KEY] [--gpg-key FINGERPRINT] [--unsigned]
#
# REF is a skopeo source: docker://IMAGE@sha256:... (only by digest), or, for
# tests, oci:DIR:TAG. --cosign-key (awskms:///alias/..., or a key file) first
# verifies REF's signature with that key, then signs SHA256SUMS with it;
# --gpg-key signs it with that key from the default keyring. One of them is
# required: --unsigned is for tests only. The version is the image's
# org.opencontainers.image.version label; --version names it for an image
# with none, and must match one that has it.

set -euo pipefail

die() {
	printf 'build: %s\n' "$*" >&2
	exit 1
}
say() { printf 'build: %s\n' "$*" >&2; }

HERE=$(cd "$(dirname "$0")" && pwd)
FROM="" ARCH="" VERSION="" OUT="" COSIGN_KEY="" GPG_KEY="" UNSIGNED=""
while [ $# -gt 0 ]; do
	case $1 in
	--from) FROM=${2:-} && shift ;;
	--arch) ARCH=${2:-} && shift ;;
	--version) VERSION=${2:-} && shift ;;
	--out) OUT=${2:-} && shift ;;
	--cosign-key) COSIGN_KEY=${2:-} && shift ;;
	--gpg-key) GPG_KEY=${2:-} && shift ;;
	--unsigned) UNSIGNED=1 ;;
	*) die "unknown argument $1" ;;
	esac
	shift
done

case $ARCH in amd64 | arm64) ;; *) die "--arch must be amd64 or arm64" ;; esac
[ -n "$OUT" ] || die "--out is required"
case $FROM in
docker://*@sha256:*) ;;
docker://*) die "--from must name the image by digest (IMAGE@sha256:...), so the bundle is what was signed" ;;
oci:*) ;;
*) die "--from must be docker://IMAGE@sha256:... or oci:DIR:TAG" ;;
esac
[ -n "$COSIGN_KEY$GPG_KEY$UNSIGNED" ] || die "give --cosign-key or --gpg-key: an unsigned bundle proves nothing"
for t in skopeo jq sha256sum tar; do command -v "$t" >/dev/null || die "$t is required"; done
[ -z "$COSIGN_KEY" ] || command -v cosign >/dev/null || die "cosign is required with --cosign-key"
[ -z "$GPG_KEY" ] || command -v gpg >/dev/null || die "gpg is required with --gpg-key"

# The version is the image's own label; --version is for an image with none.
label=$(skopeo inspect --override-os linux --override-arch "$ARCH" "$FROM" |
	jq -r '.Labels["org.opencontainers.image.version"] // empty') || die "cannot read $FROM"
if [ -z "$VERSION" ]; then
	VERSION=$label
elif [ -n "$label" ] && [ "$label" != "$VERSION" ]; then
	die "$FROM is version $label, not $VERSION"
fi
[[ $VERSION =~ ^[0-9A-Za-z][0-9A-Za-z._-]*$ ]] || die "--version must be a version, such as 0.3.36-rp0.6.3"

NAME=agentrq-rp-pro-offline-$VERSION-$ARCH
WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT
B=$WORK/$NAME
mkdir -p "$B" "$OUT"

# Only what was signed goes in: the image is checked with the key it will
# be vouched for by, before a byte of it is copied.
if [ -n "$COSIGN_KEY" ] && [[ $FROM == docker://* ]]; then
	say "verifying ${FROM#docker://}"
	cosign verify --key "$COSIGN_KEY" "${FROM#docker://}" >/dev/null
fi

# An OCI layout keeps every blob as the registry serves it, so each layer's
# SHA256 is its digest there; docker save would rewrite them uncompressed.
say "copying $ARCH from $FROM"
skopeo copy --quiet --preserve-digests --override-os linux --override-arch "$ARCH" \
	"$FROM" "oci:$B/image:docker.io/agentrq/agentrq-rp-pro:$VERSION"

# Docker reads manifest.json, Podman and containerd the OCI index: both, as
# docker save writes them, so either loads the same blobs.
index=$(<"$B/image/index.json")
mdig=$(jq -r '.manifests[0].digest' <<<"$index")
jq -c --arg tag "docker.io/agentrq/agentrq-rp-pro:$VERSION" \
	'[{Config: ("blobs/sha256/" + (.config.digest | ltrimstr("sha256:"))), RepoTags: [$tag], Layers: [.layers[].digest | "blobs/sha256/" + ltrimstr("sha256:")]}]' \
	"$B/image/blobs/sha256/${mdig#sha256:}" >"$B/image/manifest.json"

cp "$HERE/install.sh" "$HERE/README.md" "$B/"
chmod 0755 "$B/install.sh"
printf 'VERSION=%s\nARCH=%s\nIMAGE=docker.io/agentrq/agentrq-rp-pro\nSOURCE=%s\n' \
	"$VERSION" "$ARCH" "$FROM" >"$B/bundle.env"

# Every file but the signatures and the keys, which a customer checks
# another way (README.md).
(
	cd "$B"
	find . -type f ! -name 'SHA256SUMS*' ! -name cosign.pub ! -name agentrq-release.asc -printf '%P\n' |
		LC_ALL=C sort | while IFS= read -r f; do sha256sum -- "$f"; done
) >"$B/SHA256SUMS"

if [ -n "$COSIGN_KEY" ]; then
	# No transparency log and no timestamp authority: an air-gapped host
	# reaches neither, so the bundle carries only what it can check, the
	# signature against the key.
	printf '%s' '{"mediaType":"application/vnd.dev.sigstore.signingconfig.v0.2+json","caUrls":[],"oidcUrls":[],"rekorTlogUrls":[],"tsaUrls":[],"rekorTlogConfig":{"selector":"ANY"},"tsaConfig":{"selector":"ANY"}}' >"$WORK/signing-config.json"
	cosign sign-blob --yes --key "$COSIGN_KEY" --signing-config "$WORK/signing-config.json" \
		--bundle "$B/SHA256SUMS.cosign.bundle" "$B/SHA256SUMS" >/dev/null
	cosign public-key --key "$COSIGN_KEY" >"$B/cosign.pub"
fi
if [ -n "$GPG_KEY" ]; then
	# A key with a passphrase takes it from BUILD_GPG_PASSPHRASE.
	gpg --batch --yes ${BUILD_GPG_PASSPHRASE:+--pinentry-mode loopback --passphrase-fd 3} \
		--local-user "$GPG_KEY" --armor --detach-sign --output "$B/SHA256SUMS.asc" "$B/SHA256SUMS" 3<<<"${BUILD_GPG_PASSPHRASE:-}"
	gpg --batch --armor --export "$GPG_KEY" >"$B/agentrq-release.asc"
fi

tar -C "$WORK" --sort=name --owner=0 --group=0 --numeric-owner --mtime=@0 -czf "$OUT/$NAME.tar.gz" "$NAME"
(cd "$OUT" && sha256sum "$NAME.tar.gz" >"$NAME.tar.gz.sha256")
say "wrote $OUT/$NAME.tar.gz"
