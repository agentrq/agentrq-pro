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
# The optional SES identity: a missing MX record must not stop mail.
if ! grep -q 'BehaviorOnMxFailure: USE_DEFAULT_VALUE' "$cfn" ||
	! grep -q 'behavior_on_mx_failure = "USE_DEFAULT_VALUE"' "$tf"; then
	echo "parity: both must make the mail identity with USE_DEFAULT_VALUE" >&2
	failed=1
fi
# The encryption key, from its one secret, for the server and the rekey task.
if [ "$(grep -cF -- '- { Name: AGENTRQ_SECRETS_ENCRYPTION_KEY, ValueFrom: !Ref EncryptionKeySecret }' "$cfn")" != 2 ]; then
	echo "parity: $cfn must give the server and the rekey task the key from EncryptionKeySecret" >&2
	failed=1
fi
if ! grep -q '^ *encryption-key *= .* env = "AGENTRQ_SECRETS_ENCRYPTION_KEY" }$' "$tf"; then
	echo "parity: $tf must give the task the key from encryption-key" >&2
	failed=1
fi
# And that secret's definition: another name, generator or version makes a new
# key, which cannot read the database.
if [ "$(grep -m1 -A5 '^  EncryptionKeySecret:$' "$cfn")" != "  EncryptionKeySecret:
    Type: AWS::SecretsManager::Secret
    Properties:
      Description: agentrq-pro's encryption key.
      KmsKeyId: !Ref Key
      GenerateSecretString: { PasswordLength: 32, ExcludePunctuation: true }" ]; then
	echo "parity: EncryptionKeySecret in $cfn has changed: an update could replace the key of a stack that exists" >&2
	failed=1
fi
# shellcheck disable=SC2016
if [ "$(grep -A4 '^resource "aws_secretsmanager_secret_version" "encryption_key" {$' "$tf")" != 'resource "aws_secretsmanager_secret_version" "encryption_key" {
  secret_id                = aws_secretsmanager_secret.this["encryption-key"].id
  secret_string_wo         = ephemeral.random_password.encryption_key.result
  secret_string_wo_version = 1
}' ] || ! grep -qF 'name_prefix = "${var.name}/${each.key}-"' "$tf" || ! grep -qF 'ignore_changes = [name_prefix]' "$tf" ||
	[ "$(grep -c '^moved {$' "$tf")" != 2 ]; then
	echo "parity: the encryption-key secret in $tf has changed: an apply could replace the key of a deployment that exists" >&2
	failed=1
fi
# The keys an earlier module kept are let go of, never deleted: old backups open
# only with them.
for r in aws_secretsmanager_secret aws_secretsmanager_secret_version; do
	if [ "$(grep -A5 "^  from = $r.earlier_key\$" "$tf" | tr -d ' \n')" != "from=$r.earlier_keylifecycle{destroy=false}}" ]; then
		echo "parity: $tf must let go of $r.earlier_key without deleting it" >&2
		failed=1
	fi
done
# ---- a change of the encryption key (../README.md): a rekey task to run by
# hand, which reaches the database as the server does and has its key.
awk '/^  RekeyTaskDefinition:/ { f = 1; print; next } f && /^  # ----/ { exit } f' "$cfn" >"$work/cfn-rekey"
awk '/^resource "aws_ecs_task_definition" "rekey"/ { f = 1 } f { print } f && /^}/ { exit }' "$tf" >"$work/tf-rekey"
# must FILE TEXT WHAT: FILE holds TEXT.
must() {
	if ! grep -qF -- "$2" "$1"; then
		echo "parity: $3: no '$2'" >&2
		failed=1
	fi
}
must "$work/cfn-rekey" 'EntryPoint: [/agentrq]' "CloudFormation's rekey task"
must "$work/cfn-rekey" 'Command: [rekey]' "CloudFormation's rekey task"
must "$work/tf-rekey" 'entryPoint  = ["/agentrq"]' "Terraform's rekey task"
must "$work/tf-rekey" 'command     = ["rekey"]' "Terraform's rekey task"
must "$tf" 'if contains(["AGENTRQ_SECRETS_ENCRYPTION_KEY", "AGENTRQ_POSTGRES_PASSWORD"], s.name)]' "Terraform's rekey task has the key"
{
	grep '^AGENTRQ_POSTGRES_' "$work/cfn-env"
	printf '%s\n' AGENTRQ_SECRETS_ENCRYPTION_KEY AGENTRQ_SQLITE_ENABLED ENV
} | sort >"$work/rekey-want"
{ grep -oE '\{ Name: [A-Z0-9_]+' "$work/cfn-rekey" || true; } | sed 's/.* //' | sort >"$work/rekey-has"
if ! diff -u "$work/rekey-want" "$work/rekey-has" >&2; then
	echo "parity: CloudFormation's rekey task has other variables than it needs (- needed, + has)" >&2
	failed=1
fi
# ---- several tasks. An update of a deployment from an earlier template must be
# asked how to replace its task, and stop-first must run one task with nothing
# beside it: an earlier image next to a new one takes the service down.
awk '/^  Rollout:/ { f = 1; print; next } f && /^  [^ ]/ { exit } f' "$cfn" >"$work/cfn-rollout"
awk '/^variable "rollout"/ { f = 1 } f { print } f && /^}/ { exit }' terraform/variables.tf >"$work/tf-rollout"
if [ ! -s "$work/cfn-rollout" ] || [ ! -s "$work/tf-rollout" ] ||
	grep -qE '^ *(Default:|default *=)' "$work/cfn-rollout" "$work/tf-rollout"; then
	echo "parity: Rollout and rollout must both be there, with no default" >&2
	failed=1
fi
# What an operator plans by: how long stop-first is down, and the connections a
# task holds outside its pool, the same in both.
awk '/^  DbConnectionsPerTask:/ { f = 1; print; next } f && /^  [^ ]/ { exit } f' "$cfn" >"$work/cfn-conns"
awk '/^variable "db_connections_per_task"/ { f = 1 } f { print } f && /^}/ { exit }' terraform/variables.tf >"$work/tf-conns"
for f in "$work/cfn-rollout" "$work/tf-rollout"; do
	must "$f" 'a few minutes without service' "how long stop-first is down"
done
for f in "$work/cfn-conns" "$work/tf-conns"; do
	must "$f" 'Each also holds 5 outside that pool.' "the connections outside the pool"
done

# Both refuse a pool too large for a small class. A CloudFormation rule cannot
# count, so it lists the TaskCounts: they must be the ones that fit Terraform's
# numbers, for every pool size that is allowed.
pools=$(sed -n 's/^ *AllowedValues: \[\(.*\)\]$/\1/p' "$work/cfn-conns" | tr -d ' ' | tr ',' ' ')
[ -n "$pools" ] || { echo "parity: DbConnectionsPerTask has no AllowedValues" >&2; failed=1; }
must "$tf" '(var.db_connections_per_task + 5) * var.task_count * 2 + 20 <= local.db_max_connections' "Terraform's pool check"
# Neither asks less of stop-first: its one task keeps its connections while the
# rolling update after it starts others beside it.
if sed -n '/^Rules:/,/^Conditions:/p' "$cfn" | grep -q '!Ref Rollout'; then
	echo "parity: the pool rules of $cfn must hold with stop-first as with rolling" >&2
	failed=1
fi
# A change of class is done before tasks count on it. CloudFormation does both
# by itself: it changes the database at once, and the tasks after it.
must "$tf" 'apply_immediately = true' "Terraform changes the class at once"
must "$tf" 'data.aws_db_instance.now.db_instance_class == var.db_instance_class' "Terraform reads the class the database runs"
if grep -q 'ApplyImmediately: false' "$cfn"; then
	echo "parity: $cfn must change the database at once" >&2
	failed=1
fi
for class in Micro:micro:80 Small:small:180 Medium:medium:400 Large:large:850; do
	name=Db${class%%:*}HoldsTheTasks limit=${class##*:} size=${class#*:}
	size=${size%:*}
	must "$tf" "$size = $limit" "Terraform's $size"
	must "$cfn" "!Contains [[db.t3.$size, db.t4g.$size], !Ref DbInstanceClass]" "CloudFormation's $size"
	for c in $pools; do
		n=$(((limit - 20) / ((c + 5) * 2)))
		[ "$n" -eq 0 ] || printf '%s "%s"\n' "$c" "$(seq -s '", "' 1 "$n")"
	done >"$work/rule-want"
	awk -v name="  $name:" '$0 == name { f = 1; next } f && /^ {0,2}[^ ]/ { exit } f' "$cfn" |
		sed -n -e 's/^ *- !Equals \[!Ref DbConnectionsPerTask, "\([0-9]*\)"\]$/\1/p' \
			-e 's/^ *- !Contains \[\[\(.*\)\], !Ref TaskCount\]$/\1/p' |
		paste -d ' ' - - >"$work/rule-has"
	if ! diff -u "$work/rule-want" "$work/rule-has" >&2; then
		echo "parity: $name lists other TaskCounts than fit (- needed, + has)" >&2
		failed=1
	fi
done
for line in 'DesiredCount: !If [StopsFirst, 1, !Ref TaskCount]' \
	'MinimumHealthyPercent: !If [StopsFirst, 0, 100]' \
	'MaximumPercent: !If [StopsFirst, 100, 200]' \
	'AvailabilityZoneRebalancing: !If [StopsFirst, DISABLED, ENABLED]' \
	'HealthCheckGracePeriodSeconds: !If [HasZone, !If [StopsFirst, 360, 180], 1800]' \
	'DeploymentCircuitBreaker: { Enable: true, Rollback: true }' \
	'StopTimeout: 70' \
	'HealthCheckPath: /readyz' \
	'HealthCheckPath: /healthz' \
	'FromPort: 9191'; do
	must "$cfn" "$line" "CloudFormation's several tasks"
done
# shellcheck disable=SC2016
for line in 'desired_count                      = local.stops_first ? 1 : var.task_count' \
	'deployment_minimum_healthy_percent = local.stops_first ? 0 : 100' \
	'deployment_maximum_percent         = local.stops_first ? 100 : 200' \
	'availability_zone_rebalancing = local.stops_first ? "DISABLED" : "ENABLED"' \
	'health_check_grace_period_seconds = var.hosted_zone_id == null ? 1800 : (local.stops_first ? 360 : 180)' \
	'stopTimeout = 70' \
	'path                = each.key == "https" ? "/readyz" : "/healthz"' \
	'from_port                    = 9191'; do
	must "$tf" "$line" "Terraform's several tasks"
done
# ---- the client's address. An update of a deployment from an earlier template
# must be asked, as with Rollout. The load balancer must send the header exactly
# where it hides the address, and the tasks believe it from its networks alone.
awk '/^  ClientAddress:/ { f = 1; print; next } f && /^  [^ ]/ { exit } f' "$cfn" >"$work/cfn-client"
awk '/^variable "client_address"/ { f = 1 } f { print } f && /^}/ { exit }' terraform/variables.tf >"$work/tf-client"
if [ ! -s "$work/cfn-client" ] || [ ! -s "$work/tf-client" ] ||
	grep -qE '^ *(Default:|default *=)' "$work/cfn-client" "$work/tf-client"; then
	echo "parity: ClientAddress and client_address must both be there, with no default" >&2
	failed=1
fi
must "$work/cfn-client" '[header, source, source-and-header, header-and-source]' "CloudFormation's ClientAddress"
must "$work/tf-client" '["header", "source", "source-and-header", "header-and-source"]' "Terraform's client_address"
for g in Https Http; do
	awk -v name="  ${g}ByHeader:" '$0 == name { f = 1; next } f && /^  [^ ]/ { exit } f' "$cfn" >"$work/cfn-group"
	must "$work/cfn-group" 'Key: preserve_client_ip.enabled, Value: "false"' "${g}ByHeader"
	must "$work/cfn-group" 'Key: proxy_protocol_v2.enabled, Value: "true"' "${g}ByHeader"
done
awk '/^resource "aws_lb_target_group" "by_header"/ { f = 1 } f { print } f && /^}/ { exit }' "$tf" | tr -s ' ' >"$work/tf-group"
must "$work/tf-group" 'preserve_client_ip = "false"' "Terraform's by_header"
must "$work/tf-group" 'proxy_protocol_v2 = true' "Terraform's by_header"
must "$cfn" 'InHeaderGroups, { Name: AGENTRQ_RP_PROXY_PROTOCOL_FROM, Value: !Ref LoadBalancerNetworks }' "CloudFormation's trusted networks"
must "$tf" 'join(",", data.aws_subnet.public[*].cidr_block)' "Terraform's trusted networks"
must "$cfn" 'DependsOn: [HttpsListener, HttpListener, TaskFromTasks]' "the listeners change before the service"
must "$tf" 'depends_on = [aws_lb_listener.this, aws_vpc_security_group_ingress_rule.task_from_tasks]' "the listeners change before the service"
# Only the tasks reach the ports between them, and nobody reaches the app.
if grep -nE '(FromPort|ToPort|from_port|to_port)[ :=]+3000' "$cfn" "$tf" >&2; then
	echo "parity: agentrq-pro's port 3000 is never opened" >&2
	failed=1
fi

# Names and descriptions of AWS resources are plain ASCII: some services
# refuse an em dash.
if grep -n '—' "$cfn" terraform/*.tf >&2; then
	echo "parity: an em dash in a template" >&2
	failed=1
fi

# The guide's commands are pasted into a terminal, and an interactive zsh, a
# Mac's, runs a comment as a command: the words go above the block.
if awk '/^ *```sh$/ { f = 1; next } /^ *```/ { f = 0 } f && /(^|[ 	;&|])#/' README.md | grep . >&2; then
	echo "parity: a comment in a command block of README.md" >&2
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
