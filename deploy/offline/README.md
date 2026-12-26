<!--
Copyright 2026 Contextual, Inc. https://agentrq.com
This notice may not be modified or removed.
SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

# agentrq-rp-pro, offline

The **agentrq-rp-pro** image as one file, for a host with no internet access:
check it, and load it into Podman or Docker, with nothing fetched. One bundle
per architecture:

```
agentrq-rp-pro-offline-<version>-<amd64|arm64>.tar.gz
```

The image only. Postgres, which the deploy kit runs beside it when the
server keeps its own database, is not in it: bring it in as you bring in any
upstream image.

## What is in it

| File | |
|---|---|
| `image/` | The image as an OCI layout. Every blob, each layer, the config and the manifest, is named by its SHA256, the same digest it has on Docker Hub. The config lists each layer's uncompressed SHA256 too |
| `SHA256SUMS` | The SHA256 of every file here but the signatures and the keys |
| `SHA256SUMS.asc` | Its GPG signature |
| `SHA256SUMS.cosign.bundle` | Its cosign signature |
| `agentrq-release.asc`, `cosign.pub` | agentrq's public keys, for convenience. Trust them only through the fingerprint and key you have from agentrq, never as they come in the bundle |
| `install.sh` | Checks it all, then loads the image |
| `bundle.env` | The version, the architecture and where it was built from |

## Installing

Copy the `.tar.gz` to the host, unpack it, and run `install.sh` with the key
you trust: agentrq's GPG fingerprint, in full, or agentrq's `cosign.pub`.

```sh
tar -xzf agentrq-rp-pro-offline-<version>-amd64.tar.gz
cd agentrq-rp-pro-offline-<version>-amd64
./install.sh --gpg-fingerprint '<agentrq release key fingerprint>'
#   or: ./install.sh --cosign-key /path/to/cosign.pub
```

In this order, and it stops at the first that fails, loading nothing:

1. the signature of `SHA256SUMS`, made by the key you named;
2. every file against `SHA256SUMS`: each layer, the config, the manifest,
   `install.sh` itself;
3. the bundle is for this host's architecture;
4. it loads the image into Podman (or Docker 25 or later, `--engine docker`)
   as `docker.io/agentrq/agentrq-rp-pro:<version>`; `--latest` also tags it
   `:latest`.

Then give the deploy kit that image: `setup.sh --image
docker.io/agentrq/agentrq-rp-pro:<version>`.

**Upgrading a server to the new sign-in:** back up the database, load the new
bundle, then `setup.sh --sign-in yes --image
docker.io/agentrq/agentrq-rp-pro:<version>`. A server set up before keeps its
settings until it is told `--sign-in yes`; a new one has it on. From the release
built on agentrq v0.31.0, only root can sign in without it. Read the
[upgrade guide](../../docs/SIGN-IN-UPGRADE.md) first.

`--check-only` does 1 and 2 and loads nothing: for checking a bundle where it
is received, before it is carried across. To read `install.sh` before running
it, check the signature and `SHA256SUMS` by hand first:

```sh
gpg --verify SHA256SUMS.asc SHA256SUMS   # with agentrq's key imported
sha256sum --check --strict SHA256SUMS
```

## Getting a bundle

They are kept in AWS ECR, `agentrq/agentrq-rp-pro-offline`, one tag per
version holding both architectures. With pull access granted to your AWS
account, `fetch.sh` downloads one with the aws CLI and curl:

```sh
./fetch.sh --version <version> --arch amd64
```

## Building one (agentrq)

`build.sh` makes a bundle from an image by digest, after checking its
signature with the same key it signs with:

```sh
./build.sh --from docker://docker.io/agentrq/agentrq-rp-pro@sha256:... \
  --arch amd64 --version 0.3.36-rp0.6.3 --out dist \
  --cosign-key awskms:///alias/agentrq-cosign --gpg-key <fingerprint>
```

The cosign signature has no transparency-log entry or timestamp: a host with
no network could check neither, so the bundle carries only what it can, the
signature against the key. `deploy/test/offline-test.sh` tests both scripts.
