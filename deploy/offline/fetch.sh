#!/usr/bin/env bash
# Copyright 2026 Contextual, Inc. https://agentrq.com
# This notice may not be modified or removed.
# SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
#
# Downloads an offline bundle of agentrq-rp-pro from agentrq's ECR, with the
# aws CLI and curl only (README.md). Your AWS account must have been granted
# pull access; the aws CLI's usual credentials are used.
#
#   fetch.sh --version V --arch amd64|arm64 [--out DIR] [--url]
#
#   --url   print a download link instead, valid for a short time, to hand
#           to someone with no AWS access
#
# AGENTRQ_OFFLINE_REGISTRY_ID, AGENTRQ_OFFLINE_REGION and
# AGENTRQ_OFFLINE_REPOSITORY name another registry.

set -euo pipefail

die() {
	printf 'fetch: %s\n' "$*" >&2
	exit 1
}
say() { printf 'fetch: %s\n' "$*" >&2; }

REGISTRY_ID=${AGENTRQ_OFFLINE_REGISTRY_ID:-964191655075}
REGION=${AGENTRQ_OFFLINE_REGION:-us-west-2}
REPOSITORY=${AGENTRQ_OFFLINE_REPOSITORY:-agentrq/agentrq-rp-pro-offline}
VERSION="" ARCH="" OUT=. URL_ONLY=""
while [ $# -gt 0 ]; do
	case $1 in
	--version) VERSION=${2:-} && shift ;;
	--arch) ARCH=${2:-} && shift ;;
	--out) OUT=${2:-} && shift ;;
	--url) URL_ONLY=1 ;;
	*) die "unknown argument $1" ;;
	esac
	shift
done
[[ $VERSION =~ ^[0-9A-Za-z][0-9A-Za-z._-]*$ ]] || die "--version must be a version, such as 0.3.36-rp0.6.3"
case $ARCH in amd64 | arm64) ;; *) die "--arch must be amd64 or arm64" ;; esac
command -v aws >/dev/null || die "the aws CLI is required"
[ -n "$URL_ONLY" ] || command -v curl >/dev/null || die "curl is required"

NAME=agentrq-rp-pro-offline-$VERSION-$ARCH.tar.gz
ecr() { aws ecr "$@" --region "$REGION" --registry-id "$REGISTRY_ID" --repository-name "$REPOSITORY" --output text; }

# The version's manifest lists each bundle as a layer named by its title.
manifest=$(ecr batch-get-image --image-ids "imageTag=$VERSION" \
	--accepted-media-types application/vnd.oci.image.manifest.v1+json \
	--query 'images[0].imageManifest') || die "cannot read $REPOSITORY: is pull access granted to this AWS account?"
if [ -z "$manifest" ] || [ "$manifest" = None ]; then die "no bundle for $VERSION in $REPOSITORY"; fi
digest=$(grep -o '{[^{}]*"annotations":{[^{}]*}}' <<<"$manifest" |
	grep -F "\"org.opencontainers.image.title\":\"$NAME\"" |
	grep -o '"digest":"sha256:[0-9a-f]\{64\}"' | head -n 1 | cut -d'"' -f4) || true
[ -n "$digest" ] || die "$VERSION has no $ARCH bundle"

url=$(ecr get-download-url-for-layer --layer-digest "$digest" --query downloadUrl)
if [ -z "$url" ] || [ "$url" = None ]; then die "ECR gave no download link for $NAME"; fi
if [ -n "$URL_ONLY" ]; then
	printf '%s\n' "$url"
	exit 0
fi

mkdir -p "$OUT"
say "downloading $NAME"
curl -fsSL --retry 3 -o "$OUT/$NAME.part" "$url" || die "the download failed"
# The layer's digest is the file's SHA256: what arrived is what was pushed.
[ "sha256:$(sha256sum <"$OUT/$NAME.part" | cut -d' ' -f1)" = "$digest" ] || {
	rm -f "$OUT/$NAME.part"
	die "$NAME arrived damaged: its SHA256 is not $digest"
}
mv "$OUT/$NAME.part" "$OUT/$NAME"
say "wrote $OUT/$NAME: unpack it and run its install.sh"
