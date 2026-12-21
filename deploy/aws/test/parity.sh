#!/bin/sh
# Copyright 2026 Contextual, Inc. https://agentrq.com
# This notice may not be modified or removed.
# SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

# The CloudFormation template and the Terraform module give the task the
# same variables, secrets and kernel settings, so a change to one that
# misses the other fails here.
set -eu
cd "$(dirname "$0")/.."
cfn=cloudformation/agentrq-rp-pro.yaml
tf=terraform/main.tf
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# Variable names, plain or secret: Name: X / name = "X" / env = "X".
grep -oE '\{ Name: [A-Z0-9_]+' "$cfn" | sed 's/.* //' | sort -u >"$work/cfn-env"
{
	grep -oE '\{ name = "[A-Z0-9_]+"' "$tf" | sed 's/.*"\(.*\)"/\1/'
	grep -oE 'env = "[A-Z0-9_]+"' "$tf" | sed 's/.*"\(.*\)"/\1/'
} | sort -u >"$work/tf-env"

# Kernel settings, with their values.
grep -oE 'Namespace: [a-z0-9_.]+, Value: "[^"]*"' "$cfn" | sed 's/Namespace: \(.*\), Value: "\(.*\)"/\1=\2/' | sort >"$work/cfn-sys"
grep -oE 'namespace = "[a-z0-9_.]+", value = "[^"]*"' "$tf" | sed 's/namespace = "\(.*\)", value = "\(.*\)"/\1=\2/' | sort >"$work/tf-sys"

failed=0
for k in env sys; do
	if [ ! -s "$work/cfn-$k" ]; then
		echo "parity: found no $k in $cfn" >&2
		failed=1
	elif ! diff -u "$work/cfn-$k" "$work/tf-$k" >&2; then
		echo "parity: the $k above differ (- CloudFormation, + Terraform)" >&2
		failed=1
	fi
done
[ "$failed" = 0 ] && echo "parity: $(wc -l <"$work/cfn-env") variables and $(wc -l <"$work/cfn-sys") kernel settings agree"
exit "$failed"
