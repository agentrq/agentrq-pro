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
# The new sign-in: both can turn it on, and neither assumes an answer, so an
# existing deployment is never turned on unasked.
if ! grep -q '{ Name: AGENTRQ_AUTHN_ENABLED, Value: "true" }' "$cfn" ||
	! grep -q '{ name = "AGENTRQ_AUTHN_ENABLED", value = "true" }' "$tf"; then
	echo 'parity: both must be able to set AGENTRQ_AUTHN_ENABLED to "true"' >&2
	failed=1
fi
awk '/^  SignInEnabled:/ { f = 1; print; next } f && /^  [^ ]/ { exit } f' "$cfn" >"$work/cfn-signin"
awk '/^variable "sign_in_enabled"/ { f = 1 } f { print } f && /^}/ { exit }' terraform/variables.tf >"$work/tf-signin"
if [ ! -s "$work/cfn-signin" ] || [ ! -s "$work/tf-signin" ] ||
	grep -qE '^ *(Default:|default *=)' "$work/cfn-signin" "$work/tf-signin"; then
	echo "parity: SignInEnabled and sign_in_enabled must both be there, with no default" >&2
	failed=1
fi
# The encryption key, under its name and its old one, from the one secret:
# an image before the rename reads the old name alone.
for n in AGENTRQ_SECRETS_ENCRYPTION_KEY AGENTRQ_AUTH_WORKSPACE_TOKEN_KEY; do
	if ! grep -q "{ Name: $n, ValueFrom: !Ref WorkspaceTokenKeySecret }" "$cfn"; then
		echo "parity: $cfn must give the task $n from WorkspaceTokenKeySecret" >&2
		failed=1
	fi
done
if ! grep -q '^ *workspace-token-key = .* env = "AGENTRQ_SECRETS_ENCRYPTION_KEY" }$' "$tf" ||
	! grep -qF '{ name = "AGENTRQ_AUTH_WORKSPACE_TOKEN_KEY", valueFrom = aws_secretsmanager_secret.this["workspace-token-key"].arn }' "$tf"; then
	echo "parity: $tf must give the task both names of the key from workspace-token-key" >&2
	failed=1
fi
# And that secret as every stack out there has it: another name, generator or
# version makes a new key, which cannot read the database.
if [ "$(grep -A5 '^  WorkspaceTokenKeySecret:$' "$cfn")" != "  WorkspaceTokenKeySecret:
    Type: AWS::SecretsManager::Secret
    Properties:
      Description: agentrq-pro's workspace token key.
      KmsKeyId: !Ref Key
      GenerateSecretString: { PasswordLength: 32, ExcludePunctuation: true }" ]; then
	echo "parity: WorkspaceTokenKeySecret in $cfn has changed: an update could replace the key of a stack that exists" >&2
	failed=1
fi
# shellcheck disable=SC2016
if [ "$(grep -A4 '^resource "aws_secretsmanager_secret_version" "workspace_token_key" {$' "$tf")" != 'resource "aws_secretsmanager_secret_version" "workspace_token_key" {
  secret_id                = aws_secretsmanager_secret.this["workspace-token-key"].id
  secret_string_wo         = ephemeral.random_password.workspace_token_key.result
  secret_string_wo_version = 1
}' ] || ! grep -qF 'name_prefix = "${var.name}/${each.key}-"' "$tf"; then
	echo "parity: the workspace-token-key secret in $tf has changed: an apply could replace the key of a deployment that exists" >&2
	failed=1
fi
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
