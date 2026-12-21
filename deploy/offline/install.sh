#!/usr/bin/env bash
# Copyright 2026 Contextual, Inc. https://agentrq.com
# This notice may not be modified or removed.
# SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
#
# Loads an offline bundle of agentrq-rp-pro into Podman or Docker, with no
# network access: it checks the signature of SHA256SUMS against the key you
# name, then every file against SHA256SUMS, and loads nothing unless both
# pass. Run it from the unpacked bundle (README.md):
#
#   ./install.sh --gpg-fingerprint FINGERPRINT [--gpg-key FILE] [options]
#   ./install.sh --cosign-key FILE [options]
#
#   --engine podman|docker   default: podman when present, else docker
#   --check-only             check, load nothing
#   --latest                 also tag it :latest
#
# --gpg-fingerprint is the full fingerprint you have from agentrq, not a short
# key id. --gpg-key is the public key file to check it with (default: the
# bundle's agentrq-release.asc, which the fingerprint pins). --cosign-key is
# agentrq's cosign.pub as you have it from agentrq, never the bundle's copy.

set -euo pipefail

die() {
	printf 'install: %s\n' "$*" >&2
	exit 1
}
say() { printf 'install: %s\n' "$*" >&2; }

B=$(cd "$(dirname "$0")" && pwd)
FPR="" GPG_KEY_FILE="" COSIGN_KEY="" ENGINE="" CHECK_ONLY="" LATEST=""
while [ $# -gt 0 ]; do
	case $1 in
	--gpg-fingerprint) FPR=${2:-} && shift ;;
	--gpg-key) GPG_KEY_FILE=${2:-} && shift ;;
	--cosign-key) COSIGN_KEY=${2:-} && shift ;;
	--engine) ENGINE=${2:-} && shift ;;
	--check-only) CHECK_ONLY=1 ;;
	--latest) LATEST=1 ;;
	-h | --help)
		sed -n '6,21p' "$0" | sed 's/^# \{0,1\}//'
		exit 0
		;;
	*) die "unknown argument $1" ;;
	esac
	shift
done

[ -n "$FPR$COSIGN_KEY" ] || die "name the key to trust: --gpg-fingerprint FINGERPRINT or --cosign-key FILE"
[ -n "$FPR" ] && [ -n "$COSIGN_KEY" ] && die "give --gpg-fingerprint or --cosign-key, not both"
[ -f "$B/SHA256SUMS" ] || die "no SHA256SUMS beside install.sh: run it from the unpacked bundle"
command -v sha256sum >/dev/null || die "sha256sum is required"

# 1. The signature, against the key the customer names.
if [ -n "$FPR" ]; then
	command -v gpg >/dev/null || die "gpg is required with --gpg-fingerprint"
	FPR=$(printf '%s' "$FPR" | tr -d ' ' | tr '[:lower:]' '[:upper:]')
	FPR=${FPR#0X}
	[[ $FPR =~ ^([0-9A-F]{40}|[0-9A-F]{64})$ ]] ||
		die "--gpg-fingerprint must be the full fingerprint (40 or 64 hex digits): a short key id can be forged"
	[ -f "$B/SHA256SUMS.asc" ] || die "this bundle has no GPG signature (SHA256SUMS.asc)"
	GPG_KEY_FILE=${GPG_KEY_FILE:-$B/agentrq-release.asc}
	[ -f "$GPG_KEY_FILE" ] || die "no GPG public key: $GPG_KEY_FILE"
	GNUPGHOME=$(mktemp -d)
	export GNUPGHOME
	trap 'rm -rf "$GNUPGHOME"' EXIT
	gpg --batch --quiet --import "$GPG_KEY_FILE" 2>/dev/null || die "cannot read the GPG key $GPG_KEY_FILE"
	status=$(gpg --batch --status-fd 1 --verify "$B/SHA256SUMS.asc" "$B/SHA256SUMS" 2>/dev/null) || die "the GPG signature of SHA256SUMS is not valid"
	# VALIDSIG names the signing key and, last, its primary key: either may
	# be the one pinned.
	signer=$(awk '$2 == "VALIDSIG" { print $3, $NF }' <<<"$status")
	[ -n "$signer" ] || die "the GPG signature of SHA256SUMS is not valid"
	grep -qw -- "$FPR" <<<"$signer" || die "SHA256SUMS is signed by $signer, not by $FPR"
	say "SHA256SUMS is signed by $FPR"
else
	command -v cosign >/dev/null || die "cosign is required with --cosign-key"
	[ -f "$COSIGN_KEY" ] || die "no such key: $COSIGN_KEY"
	[ -f "$B/SHA256SUMS.cosign.bundle" ] || die "this bundle has no cosign signature (SHA256SUMS.cosign.bundle)"
	# The bundle carries no transparency-log entry: an air-gapped host could
	# not check one. The key is what is checked.
	cosign verify-blob --key "$COSIGN_KEY" --bundle "$B/SHA256SUMS.cosign.bundle" \
		--insecure-ignore-tlog=true "$B/SHA256SUMS" >/dev/null 2>&1 ||
		die "the cosign signature of SHA256SUMS is not valid for $COSIGN_KEY"
	say "SHA256SUMS is signed by $COSIGN_KEY"
fi

# 2. Every file, against SHA256SUMS: each layer, the config, the manifest.
(cd "$B" && sha256sum --check --strict --quiet SHA256SUMS) || die "a file does not match SHA256SUMS: the bundle was changed or damaged"
say "every file matches SHA256SUMS"

# Read only now that it is checked, and never run.
VERSION=$(sed -n 's/^VERSION=//p' "$B/bundle.env")
ARCH=$(sed -n 's/^ARCH=//p' "$B/bundle.env")
IMAGE=$(sed -n 's/^IMAGE=//p' "$B/bundle.env")
if ! [[ $VERSION =~ ^[0-9A-Za-z][0-9A-Za-z._-]*$ && $ARCH =~ ^(amd64|arm64)$ && $IMAGE == docker.io/agentrq/agentrq-rp-pro ]]; then
	die "bundle.env is not one this script knows"
fi

# The image's id in Podman and in Docker: its config's digest.
manifest=$(sed -n 's/.*"digest": *"sha256:\([0-9a-f]\{64\}\)".*/\1/p' "$B/image/index.json" | head -n 1)
[ -f "$B/image/blobs/sha256/$manifest" ] || die "image/index.json names no manifest in the bundle"
ID=$(tr -d '\n' <"$B/image/blobs/sha256/$manifest" | sed -n 's/.*"config": *{[^}]*"digest": *"sha256:\([0-9a-f]\{64\}\)".*/\1/p')
[ -n "$ID" ] || die "the manifest names no config"
say "agentrq-rp-pro $VERSION for linux/$ARCH, image id sha256:${ID:0:12}"

[ -z "$CHECK_ONLY" ] || exit 0

case $(uname -m) in
x86_64 | amd64) host=amd64 ;;
aarch64 | arm64) host=arm64 ;;
*) host=$(uname -m) ;;
esac
[ "$host" = "$ARCH" ] || die "this bundle is for $ARCH and this host is $host: use the $host bundle"

if [ -z "$ENGINE" ]; then
	if command -v podman >/dev/null; then ENGINE=podman; else ENGINE=docker; fi
fi
case $ENGINE in podman | docker) ;; *) die "--engine must be podman or docker" ;; esac
command -v "$ENGINE" >/dev/null || die "$ENGINE is not installed"

# 3. Load, and name it as setup.sh --image expects.
say "loading into $ENGINE"
tar -C "$B/image" -cf - . | "$ENGINE" load --quiet >/dev/null || die "$ENGINE could not load the image"
# Named on load; by its id only where an engine keeps no name.
"$ENGINE" image inspect "$IMAGE:$VERSION" >/dev/null 2>&1 || "$ENGINE" tag "$ID" "$IMAGE:$VERSION"
[ -z "$LATEST" ] || "$ENGINE" tag "$IMAGE:$VERSION" "$IMAGE:latest"
say "loaded $IMAGE:$VERSION${LATEST:+ (and :latest)}: give setup.sh --image $IMAGE:$VERSION"
