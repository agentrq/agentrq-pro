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
   service's next task. **Never change the encryption key**, the secret behind
   `AGENTRQ_SECRETS_ENCRYPTION_KEY` (`WorkspaceTokenKeySecret`, or
   `workspace-token-key`): it encrypts those settings, and without it they
   cannot be read.
4. To let people sign in with Google, GitHub or your own provider, turn on
   **Authn** on `/admin/config`, then let the service start a new task (see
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

**Turn [Authn](../../authn/README.md#before-the-upgrade) on after an update,
never with it.** Its first start moves the accounts to where an older release
does not look. If that start then failed, ECS would bring the older image back
on its own, and everyone would get a new, empty account there. Update first
with Authn off, wait until the service is steady, snapshot the database, then
turn Authn on and let a new task start. **Do that on a release from v0.5.0 to
v0.6.1, before an image built on agentrq v0.31.0 or later**: earlier ones have
no Authn, and from that one on only root can sign in while it is off.

To go back to an older image after that, follow the order in the [upgrade
guide](../../docs/SIGN-IN-UPGRADE.md#going-back): deploying the older image
while the count is 0 starts the newer one first. [Put the accounts
back](../../authn/README.md#going-back-to-an-older-release) first. If
Authn was turned on on `/admin/config`, turn **Enabled** off there, or the next
update would start with it on. Set the service's desired count to 0. Register a revision of the current task
definition with the container's `entryPoint` set to `["/agentrq"]` and
`AGENTRQ_AUTHN_RESTORE_ACCOUNTS=true` added to its environment, and run it
once as a task of its own, in the service's subnets and security group. When
its container has ended with exit code 0, deploy the older image, with
`SignInEnabled=false` (`sign_in_enabled = false`): left `true`, the next update
would move the accounts in the same deploy as its new image.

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
