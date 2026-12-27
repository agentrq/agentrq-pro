<!--
Copyright 2026 Contextual, Inc. https://agentrq.com
This notice may not be modified or removed.
SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

# agentrq-rp-pro on AWS

The published **agentrq-rp-pro** image, run as is on AWS with no script and
no server to log in to. You get the same deployment from either:

- `cloudformation/agentrq-rp-pro.yaml`, one stack;
- `terraform/`, a module, with an example in `terraform/example/`.

`test/parity.sh` checks that both give the task the same settings.

```mermaid
flowchart LR
  C[Clients] -->|443, 80| NLB[Network Load Balancer<br/>TCP, client IP kept]
  NLB -->|8080, 8081| T[ECS Fargate: one task<br/>agentrq-rp-pro]
  T -->|TLS verify-full| RDS[(RDS PostgreSQL<br/>Multi-AZ)]
  T -->|task role| S3[(S3, private)]
  T -.->|at start| SM[Secrets Manager]
  T --> CW[CloudWatch Logs]
```

## What it makes

| Part | What | Why |
|---|---|---|
| ECS on Fargate | **One** task: the proxy, with agentrq-pro beside it on loopback | No host to patch or log in to; ECS restarts a task that fails. ARM64 (Graviton) by default. |
| Network Load Balancer | TCP 443 → 8080, TCP 80 → 8081, client IP preservation on | The proxy serves TLS itself, and limits each client by its address: the load balancer passes bytes and keeps the address. |
| RDS for PostgreSQL | Multi-AZ, encrypted, TLS required, 35 days of backups, deletion protection | agentrq-pro reaches it with `verify-full`, against AWS's RDS CAs, which the image carries. |
| S3 | One private bucket: Block Public Access, SSE-KMS, versioning, TLS only | Skills, artifacts, Pano files, hooks, pictures, and the proxy's certificate. Every file link is the server's, which redirects to a link signed for the moment. |
| Secrets Manager | The licence keys, the database password, and agentrq-pro's own secrets | Given to the task as environment variables at its start; never in the task definition or a log. |
| IAM | A task role for the bucket alone; an execution role for the image, the logs and the secrets | No access key anywhere. |
| KMS | One key, rotated yearly | The bucket, the database, the secrets and the logs. |
| CloudWatch Logs | Encrypted, kept a year by default | The proxy's and agentrq-pro's logs, the audit lines (`"audit": 1`) included. |

**Why one task.** The image runs one agentrq-pro. A second task on the same
database is an agentrq-pro its proxy cannot reach, and neither is ready
while both are up. So an update stops the old task before it starts the new
one: about a minute without service. Several agentrq-pro behind one
agentrq-rp is a different layout.

**The certificate** is Let's Encrypt's, obtained and renewed by the proxy
over HTTP-01 and kept in the bucket: no ACM certificate and no DNS token.
DNS must point at the load balancer before it can be issued.

## What you need

- An **agentrq-rp-pro image built from agentrq v0.27.17 and agentrq-rp
  v0.6.5 or later**: earlier ones need S3 keys and a mounted database CA.
- A **VPC**, with two or more public subnets for the load balancer and two
  or more private subnets with a route out (NAT) for the task and the
  database. The task reaches Let's Encrypt, the image's registry, S3 and
  Secrets Manager. An S3 gateway endpoint on the private subnets' route
  tables keeps the bucket's traffic off the NAT.
- A **domain**. With a Route 53 hosted zone the stack creates `app.<domain>`
  and `mcp.<domain>`; otherwise point both at the load balancer's DNS name.
- The **agentrq-rp licence key**, and agentrq-pro's own with its edition if
  you have one. **With the sign-in setting `true`, people other than root need
  it to sign in**: give it here for a new deployment. For one that has started
  before, set it on the admin's License tab and start a new task: a key given
  here is no longer read.

**Verify the image** before you deploy it, and deploy it by digest, so the
task runs exactly what you checked. Copy it into your own ECR if you prefer:

```sh
cosign verify docker.io/agentrq/agentrq-rp-pro@sha256:<digest> \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  --certificate-identity-regexp '^https://github\.com/agentrq/agentrq-(rp/\.github/workflows/docker\.yml@refs/tags/v.+|pro/\.github/workflows/release\.yml@refs/heads/main)$'
```

## The sign-in setting

`SignInEnabled` (`sign_in_enabled`) turns on agentrq-pro's sign-in add-on, and
has no default. A new deployment sets it `true`. **Updating an existing one,
set it `false` with the new template and image, and `true` only in a later
deploy**, after an RDS snapshot: its first start moves every account, and ECS
must not be able to roll back to an older image across it. Do both on a release from
v0.5.0 to v0.6.1, before an image built on agentrq v0.31.0 or later, which
signs in only root while the setting is `false`. Read the
[upgrade guide](../../docs/SIGN-IN-UPGRADE.md) first. People other than root
need agentrq-pro's license key, on the admin's License tab, to sign in with it.

## CloudFormation

```sh
aws cloudformation deploy \
  --stack-name agentrq \
  --template-file deploy/aws/cloudformation/agentrq-rp-pro.yaml \
  --capabilities CAPABILITY_IAM \
  --parameter-overrides \
    Domain=agentrq.example.com AdminEmail=admin@example.com \
    Image=docker.io/agentrq/agentrq-rp-pro@sha256:<digest> \
    RpLicenseKey="$(cat agentrq-rp.key)" \
    SignInEnabled=true \
    VpcId=vpc-... PublicSubnetIds=subnet-a,subnet-b PrivateSubnetIds=subnet-c,subnet-d \
    HostedZoneId=Z...
```

Or upload the template in the console, which asks for each parameter. The
licence keys are `NoEcho`: CloudFormation never shows them back.

## Terraform

```hcl
module "agentrq" {
  source = "github.com/agentrq/agentrq-pro//deploy/aws/terraform?ref=<release>"

  domain         = "agentrq.example.com"
  admin_email    = "admin@example.com"
  image          = "docker.io/agentrq/agentrq-rp-pro@sha256:<digest>"
  rp_licence_key = var.rp_licence_key # ephemeral

  sign_in_enabled = true # an existing deployment: see "The sign-in setting"

  vpc_id             = "vpc-..."
  public_subnet_ids  = ["subnet-a", "subnet-b"]
  private_subnet_ids = ["subnet-c", "subnet-d"]
  hosted_zone_id     = "Z..."
}
```

It needs Terraform 1.11 or later. Every secret goes to Secrets Manager as a
write-only value, so none is in the state or a plan; the licence keys are
ephemeral variables (`TF_VAR_rp_licence_key`). To install new licence keys,
raise `licence_version` and apply, then let the service start a new task.
Keep the state in an encrypted backend all the same.

## After the first deploy

1. Wait for the service's task to be healthy: the first start runs
   agentrq's migrations. The certificate is issued within a minute of DNS
   pointing at the load balancer.
2. Open `https://app.<domain>/admin/login` and sign in with the root access
   token, which is in Secrets Manager (the `RootAccessTokenSecret` output,
   or `root_access_token_secret_arn`). Read it in the console rather than
   printing it to a terminal.
3. agentrq keeps its own settings in its database from its first start: from
   then on, change them on `/admin/config`. Changing the JWT secret in
   Secrets Manager does nothing. A new root access token there counts from the
   service's next task. **Never edit the encryption key**, the secret behind
   `AGENTRQ_SECRETS_ENCRYPTION_KEY` (`WorkspaceTokenKeySecret`, or
   `workspace-token-key`), on its own: it encrypts those settings, and without
   it they cannot be read. To change it, see
   [Change the encryption key](#change-the-encryption-key).
4. To let people sign in with Google, GitHub or your own provider, turn on
   **Sign-in** on `/admin/config`, then let the service start a new task (see
   [Sign-in](../../authn/README.md)).

## Updating

Set the new image digest and deploy (the `Image` parameter, or `image`).
ECS stops the old task and starts the new one; if the new one never becomes
healthy, it rolls back. A task's logs are in the log group the stack names.

The task gets the encryption key under two names, from the one secret:
`AGENTRQ_SECRETS_ENCRYPTION_KEY`, its current name, and
`AGENTRQ_AUTH_WORKSPACE_TOKEN_KEY`, its old one, for images before agentrq-pro
v0.4.5, which you may go back to. A newer server's log says the old one can be
removed; leave it in the template. A stack or module updated from an earlier
template keeps its secret and its value: only the task definition changes.

**Turn [Sign-in](../../authn/README.md#before-the-upgrade) on after an update,
never with it.** Its first start moves the accounts to where an older release
does not look. If that start then failed, ECS would bring the older image back
on its own, and everyone would get a new, empty account there. Update first
with Sign-in off, wait until the service is steady, snapshot the database, then
turn Sign-in on and let a new task start. **Do that on a release from v0.5.0 to
v0.6.1, before an image built on agentrq v0.31.0 or later**: earlier ones have
no Sign-in add-on, and from that one on only root can sign in while it is off.

To go back to an older image after that, follow the order in the [upgrade
guide](../../docs/SIGN-IN-UPGRADE.md#going-back): deploying the older image
while the count is 0 starts the newer one first. [Put the accounts
back](../../authn/README.md#going-back-to-an-older-release) first. If
Sign-in was turned on on `/admin/config`, turn **Enabled** off there, or the next
update would start with it on. Set the service's desired count to 0. Register a revision of the current task
definition with the container's `entryPoint` set to `["/agentrq"]` and
`AGENTRQ_AUTHN_RESTORE_ACCOUNTS=true` added to its environment, and run it
once as a task of its own, in the service's subnets and security group. When
its container has ended with exit code 0, point the service at the older image
with the count still 0 (step 3 in the guide), then deploy that image, with
`SignInEnabled=false` (`sign_in_enabled = false`): left `true`, the next update
would move the accounts in the same deploy as its new image.

## Change the encryption key

The key is changed in this order. The key of before is copied into a secret of
its own first, the server reads with either while `rekey` encrypts everything
again, and no step prints a key or passes one on a command line.

**Before you start**

- The service runs **agentrq-pro v0.7.0 or later**, and is steady. An older
  image does not know `rekey`: its task would start a second server on your
  database instead.
- The stack or module is this release's.
- Take an RDS snapshot.
- Until the last step, change nothing else in the stack or the module: no other
  update, new image or tag. A stack update then could copy the new key over the
  old one in the earlier key's secret.

**1. Begin.** The copy is made, the server gets both keys (the same value, for
now) and a `rekey` task definition is added. Wait until the service is steady.

```sh
# CloudFormation: the other parameters stay as they are
aws cloudformation deploy --stack-name agentrq --capabilities CAPABILITY_IAM \
  --template-file deploy/aws/cloudformation/agentrq-rp-pro.yaml \
  --parameter-overrides KeyChange=yes
```

```hcl
# Terraform, in the module block: then terraform apply
key_changes  = 1 # one more than last time
key_changing = true
```

Pass the module's `key_change` output out of your configuration (as
[the example](terraform/example/main.tf) does).

**2. Name what you have.** In one shell, for CloudFormation:

```sh
out() { aws cloudformation describe-stacks --stack-name agentrq \
  --query "Stacks[0].Outputs[?OutputKey=='$1'].OutputValue" --output text; }
cluster=$(out ClusterName) service=$(out ServiceName) group=$(out LogGroup)
subnets=$(out TaskSubnets) sg=$(out TaskSecurityGroupId) rekey=$(out RekeyTaskDefinition)
key=$(out EncryptionKeySecret) earlier=$(out EarlierKeySecret)
```

For Terraform (it needs `jq`):

```sh
out() { terraform output -json key_change | jq -r ".$1"; }
cluster=$(out cluster) service=$(out service) group=$(out log_group)
subnets=$(out task_subnets) sg=$(out task_security_group) rekey=$(out rekey_task)
key=$(out key_secret) earlier=$(out earlier_key_secret)
```

Then, for both. `rekey_task` runs one task and shows what it said, and it fails
when the task did, or when there was none; `$task` is the last one's name.
`same_key` fails unless the two secrets hold the same key. It reads both, and
keeps only a digest of each.

```sh
steady() { aws ecs wait services-stable --cluster "$cluster" --services "$service"; }
rekey_task() {
  local code=
  task=$(aws ecs run-task --cluster "$cluster" --task-definition "$rekey" --launch-type FARGATE \
    --network-configuration "awsvpcConfiguration={subnets=[$subnets],securityGroups=[$sg],assignPublicIp=DISABLED}" \
    --overrides "{\"containerOverrides\":[{\"name\":\"agentrq\",\"command\":$1}]}" \
    --query 'tasks[0].taskArn' --output text) || return 1
  aws ecs wait tasks-stopped --cluster "$cluster" --tasks "$task" &&
  code=$(aws ecs describe-tasks --cluster "$cluster" --tasks "$task" \
    --query 'tasks[0].containers[0].exitCode' --output text)
  aws logs tail "$group" --since 1h --log-stream-names "rekey/agentrq/${task##*/}"
  echo "exit code: ${code:-none}"
  [ "$code" = 0 ]
}
digest() {
  local v
  v=$(aws secretsmanager get-secret-value --secret-id "$1" \
    --query SecretString --output text) && printf %s "$v" | sha256sum
}
same_key() {
  local now was
  now=$(digest "$key") && was=$(digest "$earlier") && [ "$now" = "$was" ]
}
```

**3. Check, before the new key is made.**

```sh
steady && rekey_task '["rekey","--check"]' &&
  same_key && echo "the copy is of the key in use"
```

It must end with exit code 0, everything under **Current key** and 0 under
**Neither key**, and then say `the copy is of the key in use`. If values are
under **Neither key**, find out why first: they cannot be read now. If values
are under **Other key**, a change stopped before: finish it from step 5.

**If it does not say so, and nothing is under Other key, stop here.** The copy
is of an earlier key (`key_changes` was not raised, or step 7 of the last
change was not done), and step 4 would change nothing while seeming to. Deploy
`KeyChange=no` (Terraform: raise `key_changes` by one, and apply), and begin
again at step 1.

If the log has no end and the exit code is `none`, the task may still be
running: wait with `aws ecs wait tasks-stopped --cluster "$cluster" --tasks
"$task"` before you start another. A log that shows a server starting means the
image is older than v0.7.0: stop it with `aws ecs stop-task`.

**4. Make the new key**, once. The first command fails unless the copy is
there. The token is made from the copy's name, so running this again cannot
put a third key over the second.

```sh
aws secretsmanager describe-secret --secret-id "$earlier" >/dev/null &&
LC_ALL=C tr -dc A-Za-z0-9 </dev/urandom | head -c 32 |
  aws secretsmanager put-secret-value --secret-id "$key" \
    --secret-string file:///dev/stdin \
    --client-request-token "$(printf %s "$earlier" | sha256sum | cut -c1-64)"
```

On a second run it says the version exists already: the new key is in, go on.

**5. Restart the service**, so that it writes with the new key and reads with
both.

```sh
aws ecs update-service --cluster "$cluster" --service "$service" --force-new-deployment >/dev/null && steady
```

**6. Encrypt everything again, and check.**

```sh
rekey_task '["rekey"]' && rekey_task '["rekey","--check"]'
```

Both must end with exit code 0, and the second with 0 under **Other key**.
`rekey` changes every value or none: if it fails or is stopped, run it again.
**Go on only when both did**: step 7 takes the old key away from the server.

**7. End.** `KeyChange=no` (`key_changing = false`; leave `key_changes` as it
is), and deploy. The server has the new key alone.

The earlier key's secret stays: a backup or snapshot from before the change
opens only with it ([how](#restore-a-database-from-before-a-change-of-the-key)),
and RDS keeps 35 days of them. Delete it only when you have no such backup
left. To go back to an older image after the change, nothing
more is needed: it reads with the new key. Do not go back in the middle of one.

**Stopped on the way?** After any step the server reads everything it stored:
go on from the step that did not finish. Through step 3 nothing has changed but
the copy, so `KeyChange=no` undoes it. After step 4, finish: the data is under
the old key until step 6, and only the server with both reads it.

## Restore a database from before a change of the key

**This has not been run on AWS.** The templates are linted and validated, and
`rekey` is the same as above.

A snapshot from before a change holds a database under the earlier key, which
the stack kept in a secret of its own. Name that secret, and the server reads
with it too, while its own key stays where it is. No secret is written.

**1. Find the secret**: the first one made after the snapshot was taken. With
none made since, the server's key opens the snapshot, and there is nothing to
do. A snapshot taken while a change was under way may need the last one made
before it, or hold values under both: then steps 3 to 5 are done twice, first
with the secret that opens `_app_configurations`, then with the other.

```sh
aws rds describe-db-snapshots --db-snapshot-identifier <snapshot> \
  --query 'DBSnapshots[0].SnapshotCreateTime' --output text
```

```sh
aws secretsmanager list-secrets --output text --query \
  "SecretList[?starts_with(Description || '', 'agentrq-rp-pro agentrq:')].[CreatedDate, ARN]"
```

That is for a CloudFormation stack named `agentrq`. Terraform's are named
`<name>/earlier-key-<number>-…`, one number for each change:

```sh
aws secretsmanager list-secrets --output text --query \
  "SecretList[?starts_with(Name, '<name>/earlier-key-')].[CreatedDate, Name]"
```

**2. Restore** the snapshot, and make the deployment's database the restored one
([upgrade guide](../../docs/SIGN-IN-UPGRADE.md#or-restore-the-backup)). Keep the
image the deployment has: to go back a release as well, do that after step 5,
as under [Going back](../../docs/SIGN-IN-UPGRADE.md#going-back). The
templates have no setting for the database's address: the server and the
`rekey` task both use the stack's own, and a task definition edited by hand is
put back by step 3. So the restored instance has to take the old one's address,
by taking its identifier, and Terraform, which still tracks the old instance,
has to import it. On its own key, the server does not start on such a database:
the log says `cannot decrypt it with auth.secretsEncryptionKey`.

**3. Give the deployment the key**, and wait until the service is steady, with a
desired count of 1.

```sh
aws cloudformation deploy --stack-name agentrq --capabilities CAPABILITY_IAM \
  --template-file deploy/aws/cloudformation/agentrq-rp-pro.yaml \
  --parameter-overrides KeyChange=no RestoredKeySecretArn=<its ARN>
```

```hcl
# Terraform, in the module block: then terraform apply
restored_key = 1 # the <number> in its name
```

With the wrong secret, the new task does not start either, and nothing is
changed in the database. CloudFormation may then stop at
`UPDATE_ROLLBACK_FAILED`, as the task before cannot start on this database
either: run `aws cloudformation continue-update-rollback --stack-name agentrq
--resources-to-skip Service`, then deploy with the right one.

**4. Encrypt everything again.** Name what you have as in step 2 of [Change the
encryption key](#change-the-encryption-key) (`earlier` stays empty on
CloudFormation), then:

```sh
steady && rekey_task '["rekey","--check"]'
```

It must show 0 under **Neither key**. If it does not, the secret is another
change's: go back to step 1. Go on all the same only when none of those values
is in `_app_configurations`, and either the other secret of step 1 is for them,
or they could not be read before the snapshot either: then give `rekey`
`"--skip-unreadable"` too. Then:

```sh
rekey_task '["rekey"]' && rekey_task '["rekey","--check"]'
```

The second must show 0 under **Other key**.

**5. End.** Only when it does: deploy `RestoredKeySecretArn=` (Terraform:
`restored_key = 0`). The server has its own key alone. The earlier key's secret
stays, as the snapshot still needs it.

## For an audit

- **No access to hosts.** Fargate has no host to reach, the service has ECS
  Exec off, and there is no SSH or bastion. Administration is the web app's
  admin console, behind the root access token.
- **Changes are code.** The template or module is the deployment; every
  change is a stack update or an apply, in CloudTrail.
- **Encryption.** In transit: TLS from clients to the proxy, from agentrq-pro
  to the database (verified), to S3 (the bucket refuses anything else) and
  to Secrets Manager. At rest: one customer-managed KMS key for the bucket,
  the database, its backups, the secrets and the logs.
- **Credentials.** The task uses its IAM role's short-lived credentials;
  the only long-lived secrets are in Secrets Manager.
- **Logs.** CloudWatch, a year by default (`LogRetentionDays`), with the
  application's audit lines (sign-ins, admin actions) labelled `"audit": 1`.
- **Backups.** RDS keeps 35 days of point-in-time recovery; the bucket keeps
  every object's earlier versions for 30 days.

## Limits

- One task: an update or a task's failure is about a minute without
  service. The database is Multi-AZ; the task starts again in another zone.
- A Network Load Balancer cannot carry AWS WAF. Put CloudFront or Global
  Accelerator in front of it if you need one; that is outside this template.
- The database password does not rotate by itself: agentrq-pro reads it at
  start. Rotating it is a change to the secret and the database, then a new
  task.
