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
  C[Clients] -->|443, 80| NLB[Network Load Balancer<br/>TCP, PROXY protocol v2]
  NLB -->|8080, 8081| T[ECS Fargate: two tasks<br/>agentrq-rp-pro, two zones]
  T <-->|9191, 9192| T
  T -->|TLS verify-full| RDS[(RDS PostgreSQL<br/>Multi-AZ)]
  T -->|task role| S3[(S3, private)]
  T -.->|at start| SM[Secrets Manager]
  T --> CW[CloudWatch Logs]
```

## What it makes

| Part | What | Why |
|---|---|---|
| ECS on Fargate | **Two** tasks or more, spread over the zones, each the proxy with agentrq-pro beside it | One serves while another is updated or has failed. No host to patch or log in to. ARM64 (Graviton) by default. |
| Network Load Balancer | TCP 443 → 8080, TCP 80 → 8081, the client named in a PROXY protocol v2 header | The proxy serves TLS itself, and limits each client by its address: the load balancer passes the bytes on and says whose they are ([The client's address](#the-clients-address)). |
| RDS for PostgreSQL | Multi-AZ unless you turn it off, encrypted, TLS required, 35 days of backups, deletion protection | agentrq-pro reaches it with `verify-full`, against AWS's RDS CAs, which the image carries. |
| S3 | One private bucket: Block Public Access, SSE-KMS, versioning, TLS only | Skills, artifacts, Pano files, hooks, pictures, and the proxy's certificate. Every file link is the server's, which redirects to a link signed for the moment. |
| Secrets Manager | The licence keys, the database password, and agentrq-pro's own secrets | Given to the task as environment variables at its start; never in the task definition or a log. |
| IAM | A task role for the bucket alone; an execution role for the image, the logs and the secrets | The deployment holds no access key; only SMTP with Amazon SES adds one ([Email](#email)). |
| KMS | One key, rotated yearly | The bucket, the database, the secrets and the logs. |
| CloudWatch Logs | Encrypted, kept a year by default | The proxy's and agentrq-pro's logs, the audit lines (`"audit": 1`) included. |

**Several tasks.** The tasks find each other through the database and pass
each other's requests on: port 9192 (the proxies, over mutual TLS) and 9191
(signed internal calls), open among the tasks and to nobody else. They share
a secret the stack makes, `ClusterSecret`: **whoever holds it can act as any
account**, so keep it as you keep the database's password. agentrq-pro's own
port, 3000, is never opened.

**The certificate** is Let's Encrypt's, obtained and renewed by the proxy
over HTTP-01 and kept in the bucket: no ACM certificate and no DNS token.
DNS must point at the load balancer before it can be issued.

## Update a deployment from an earlier template

> **Stop the old task before the new one starts.** An image or template from
> before this one runs a task that cannot share its database. A new task beside
> it takes the whole service down. So the first update is **`Rollout=stop-first`**
> (`rollout = "stop-first"`), and only the second is `rolling`.

**It is one outage of about 4 minutes.** In one such move it took 3 min 47 s
from the last answer to the first: the old task is stopped completely before
the new one starts, and ECS sends the stop signal only once the load balancer
has let the old one go. Plan it, and tell the people who use it.

`Rollout` has no default, so this update cannot be made without choosing.
`stop-first` also runs **one task, whatever `TaskCount` says**: ECS counts
running tasks against 100% of the count, so a count that rose in the same
update would let a new task start beside the old one.

1. Take an RDS snapshot.
2. **Update the template and the image together, with `stop-first`.** The
   image must be one with cluster mode (below), and the template needs it: an
   earlier image refuses to start on its settings, and ECS rolls back.

   ```sh
   aws cloudformation deploy --stack-name agentrq --capabilities CAPABILITY_IAM \
     --template-file deploy/aws/cloudformation/agentrq-rp-pro.yaml \
     --parameter-overrides \
       Image=docker.io/agentrq/agentrq-rp-pro@sha256:<digest> Rollout=stop-first \
       ClientAddress=source
   ```

   With Terraform, set the module's new `ref`, the `image`,
   `rollout = "stop-first"` and `client_address = "source"`, then apply. The service is down from the old
   task's stop to the new one's first healthy check.

   **On a class below db.t4g.medium, add `DbConnectionsPerTask` here**
   (`db_connections_per_task`), at [the value it keeps](#the-database): 10 on a
   micro, 30 or less on a small, with two tasks. The task of this step keeps its
   connections while step 4 starts others beside it, so the template refuses
   here already what step 4 could not hold.
3. Wait until the service is steady and `https://app.<domain>` answers.
4. **Then set `Rollout=rolling`** (`rollout = "rolling"`), changing nothing
   else. The other task starts beside the first, without an outage.
5. Later, whenever you like: [change over to the
   header](#the-clients-address), also without an outage.

If you deploy step 2 with `rolling` by mistake, the service goes down each
time ECS tries a new task. Cancel the update (`aws cloudformation
cancel-update-stack --stack-name agentrq`; with Terraform, apply again) and
start again at step 2.

## What you need

- An **agentrq-rp-pro image with cluster mode**: one whose agentrq-rp release
  is newer than v0.7.0. An earlier one refuses to start with
  `AGENTRQ_RP_CLUSTER`, which these templates set. For `ClientAddress` other
  than `source`, one whose agentrq-rp release is v0.10.0 or newer.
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
  before, set it on the admin's License tab and force a new deployment: a key given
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

## The client's address

The proxy limits and logs each client by its address. `ClientAddress`
(`client_address`) says how it learns that address, and has no default:

- **`header`, for a new deployment.** The load balancer connects from its own
  addresses, and names the client in a PROXY protocol v2 header. The proxy
  believes that header from the load balancer's networks alone. CloudFormation
  cannot read those from the subnets, so give them in **`LoadBalancerNetworks`**:

  ```sh
  aws ec2 describe-subnets --subnet-ids subnet-a subnet-b --query 'Subnets[].CidrBlock' --output text
  ```

  Separate them with commas. Terraform reads them itself.
- **`source`, as earlier templates did it.** The load balancer passes the
  client's address on as the connection's own. It has an address in each zone,
  and a client whose router uses one port for a connection to two of them
  reaches one task twice from the same address and port. The second connection
  then hangs for some seconds. That is rare with few clients behind one router,
  and less so with many. AWS describes it under ["Intermittent TCP connection
  establishment
  failure"](https://docs.aws.amazon.com/elasticloadbalancing/latest/network/load-balancer-troubleshooting.html).

**Changing a deployment over**, without an outage. The two ways have target
groups of their own, and the tasks are in both for a while. First bring the
template and the image up to date with `ClientAddress=source`, and wait until
every task runs that image: an older agentrq-rp does not start with the header's
setting. Then two updates with `Rollout=rolling`, each to its end, changing
nothing else:

| | Set | What happens |
|---|---|---|
| 1 | `ClientAddress=source-and-header`, and `LoadBalancerNetworks` | New tasks join the second pair of target groups, which gets no connections yet. A wrong network shows here: the tasks are not healthy there, and ECS rolls back. |
| 2 | `ClientAddress=header` | New connections go to the second pair, then new tasks leave the first. |

Then look at the log: the addresses are those of clients, and none is in the
load balancer's networks.

**The way back** is two updates as well: `ClientAddress=header-and-source`, then
`ClientAddress=source`. **Before you go back to an image whose agentrq-rp does
not read the header, do both**, and change the image in an update after them.

Never go from `source` to `header`, or back, in one update: new connections
would go to target groups no task is in yet.

The steps of the change-over were run on AWS, without an outage, on a test
deployment made from another template with the same parts. **The Terraform
module itself has not been run through them**, nor has this CloudFormation
template. Try them on a test deployment of your own first.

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
    SignInEnabled=true Rollout=rolling \
    VpcId=vpc-... PublicSubnetIds=subnet-a,subnet-b PrivateSubnetIds=subnet-c,subnet-d \
    ClientAddress=header LoadBalancerNetworks=10.0.0.0/24,10.0.1.0/24 \
    HostedZoneId=Z...
```

Or upload the template in the console, which asks for each parameter. The
licence keys are `NoEcho`: CloudFormation never shows them back.

### A first deploy that failed

A new stack that failed cannot be deployed again, and two things stand in the
way of one with the same name: the database's deletion protection stops its
removal, and the log group is kept, under a name the next stack needs. **Only
for a stack that never served anyone.** Read why it failed first, in the
stack's events and in the log group `/agentrq/<stack>`, which the last command
deletes:

```sh
stack=agentrq
db=$(aws cloudformation describe-stack-resource --stack-name "$stack" --logical-resource-id Database \
  --query StackResourceDetail.PhysicalResourceId --output text) &&
  aws rds modify-db-instance --db-instance-identifier "$db" --no-deletion-protection \
    --apply-immediately >/dev/null
aws cloudformation delete-stack --stack-name "$stack" &&
  aws cloudformation wait stack-delete-complete --stack-name "$stack" &&
  aws logs delete-log-group --log-group-name "/agentrq/$stack"
```

A database that was never made gives an error from the first command, which is
fine. Then deploy again. The bucket, the KMS key and a last snapshot of the
database stay, and cost a little until you delete them; the key last, since the
other two are encrypted with it. These commands have not been run on AWS.

## Terraform

```hcl
module "agentrq" {
  source = "github.com/agentrq/agentrq-pro//deploy/aws/terraform?ref=<release>"

  domain         = "agentrq.example.com"
  admin_email    = "admin@example.com"
  image          = "docker.io/agentrq/agentrq-rp-pro@sha256:<digest>"
  rp_licence_key = var.rp_licence_key # ephemeral

  sign_in_enabled = true      # an existing deployment: see "The sign-in setting"
  rollout         = "rolling" # an earlier module's deployment: "stop-first" first
  client_address  = "header"  # an earlier module's deployment: "source" first

  vpc_id             = "vpc-..."
  public_subnet_ids  = ["subnet-a", "subnet-b"]
  private_subnet_ids = ["subnet-c", "subnet-d"]
  hosted_zone_id     = "Z..."
}
```

It needs Terraform 1.11 or later. Every secret goes to Secrets Manager as a
write-only value, so none is in the state or a plan; the licence keys are
ephemeral variables (`TF_VAR_rp_licence_key`). To install new licence keys,
raise `licence_version` and apply, then force a new deployment, which
replaces every task (`aws ecs update-service --cluster <cluster> --service
<service> --force-new-deployment`).
Keep the state in an encrypted backend all the same.

## After the first deploy

1. Wait for the service's tasks to be healthy: the first start runs
   agentrq's migrations, and a task is ready only once it has the certificate.
   With a hosted zone the stack makes the names itself, and there is nothing to
   do.

   **Without one, point `app.<domain>` and `mcp.<domain>` at the load balancer
   while the stack is being made.** The load balancer exists long before the
   tasks do, and this names it (the `LoadBalancerDNSName` output, or
   `load_balancer_dns_name`, only once it is made):

   ```sh
   aws elbv2 describe-load-balancers --query 'LoadBalancers[].[LoadBalancerName,DNSName]' --output text
   ```

   Pointed in time, the first try for a certificate succeeds. After a failed
   try the proxy waits 10 minutes, then 20, then 40, so pointing late costs
   that wait. ECS leaves a task 30 minutes before it replaces it, and gives up
   after about an hour with two tasks, 90 minutes with one. CloudFormation then
   rolls the new stack back ([delete it and start
   again](#a-first-deploy-that-failed)); after `terraform apply`, point the names
   and force a new deployment.
2. Open `https://app.<domain>/admin/login` and sign in with the root access
   token, which is in Secrets Manager (the `RootAccessTokenSecret` output,
   or `root_access_token_secret_arn`). Read it in the console rather than
   printing it to a terminal.
3. agentrq keeps its own settings in its database from its first start: from
   then on, change them on `/admin/config`. Changing the JWT secret in
   Secrets Manager does nothing. A new root access token there counts from the
   service's next task. **Never edit the encryption key**, the secret behind
   `AGENTRQ_SECRETS_ENCRYPTION_KEY` (`EncryptionKeySecret`, or
   `encryption-key`), on its own: it encrypts those settings, and without
   it they cannot be read. To change it, see
   [Change the encryption key](#change-the-encryption-key).
4. To let people sign in with Google, GitHub or your own provider, turn on
   **Sign-in** (called Authn before v0.9.0): tasks with it and without it must
   not run together. Deploy with
   `Rollout=stop-first`, turn it on on `/admin/config`, force a new deployment
   (`aws ecs update-service --cluster <cluster> --service <service>
   --force-new-deployment`; changing `Rollout` alone starts no new task), and
   once it serves deploy `rolling` (see [Sign-in](../../authn/README.md)).

## Email

The server emails team invitations and notifications, and sends nothing until
it has a mail server: set **SMTP** on `/admin/config`, then restart the tasks
(`aws ecs update-service --cluster <cluster> --service <service>
--force-new-deployment`). Any mail server will do. With Amazon SES, in the
stack's Region:

1. **Make the domain an identity.** `MailDomain=example.com` (Terraform:
   `mail_domain`) makes it, with DKIM and the MAIL FROM domain
   `bounce.example.com`. Leave it empty if the domain is an identity there
   already: a second one is refused. Removing the parameter later keeps the
   CloudFormation identity, and deletes Terraform's.
2. **Add its DNS records**, which the SES console lists under the identity:
   three DKIM CNAMEs, which verify the domain, and an MX and a TXT record for
   `bounce.example.com`. Until those two are there, mail goes with Amazon's own
   MAIL FROM.
3. **Create SMTP credentials** (SES console, SMTP settings). On
   `/admin/config`: host `email-smtp.<region>.amazonaws.com`, port `587`, that
   user name and password, and a From address at the domain. These are the
   long-lived key of an IAM user that may send as any identity: add a
   `ses:FromAddress` condition for your domain to its policy, and rotate them
   as your other keys.

### A new SES account is in test mode

Every new account starts in the sandbox, in each Region of its own: mail goes
only to addresses and domains verified in SES, at most 200 a day and 1 a
second. SES refuses mail to anyone else, and the log group `/agentrq/<stack>`
says so:

```
554 "Message rejected: Email address is not verified. The following identities failed the check in region ..."
```

Past the daily or per-second limit SES answers `454 Throttling failure`
instead. Either is the `error` of `[memq] processing task failed` (a
notification, which is not sent again) or of `team invitation email not sent;
the inviter has only the link` (an invitation: the inviter can still pass the
link on). To find them (`stack` is the stack's name; with Terraform, the
module's `name`):

```sh
stack=agentrq
aws logs filter-log-events --log-group-name "/agentrq/$stack" \
  --filter-pattern '?"Message rejected" ?"Throttling failure"' \
  --query 'events[].message' --output text
```

**Ask Amazon for production access**: SES console, Account dashboard, Request
production access. Say the mail is transactional, give `https://app.<domain>`
as the website and an address you read for their answer, which first comes
within 96 hours. With the request you promise to send only to people who have
asked for it, and to have a process for bounces and complaints; say what your
users do to be invited or notified. SES's account-level suppression list,
which newer accounts have on, stops sending to an address that bounced or
complained.

## Updating

Set the new image digest and deploy (the `Image` parameter, or `image`), with
`Rollout=rolling`. ECS starts new tasks, waits until the load balancer finds
them healthy, then stops the old ones; if the new ones never become healthy,
it rolls back. A task's logs are in the log group the stack names. In one such
update of two tasks, with a request every half second, none failed; agents'
connections were not part of that trial. A setting saved on `/admin/config`
that applies at a restart, such as who can sign in, takes effect with the next
update: look at `https://app.<domain>/api/v1/auth/config` before and after.

Use `stop-first` instead, then `rolling` in a second deploy, for:

- the first update from an earlier template ([above](#update-a-deployment-from-an-earlier-template));
- **going back to an older image**;
- turning [Sign-in](../../docs/SIGN-IN-UPGRADE.md) on;
- changing the database's address ([Run on a restored database](#run-on-a-restored-database)).

**Not while the encryption key is being changed with an earlier template or
module.** This one has none of its settings for that (`KeyChange`,
`RestoredKeySecretArn`; `key_changes`, `key_changing`, `key_rollout`,
`restored_key`), and would give the tasks one key alone. Finish the change
first, as the guide of that release says, then update and leave these settings
out. The earlier keys it copied stay in Secrets Manager, outside the stack or
module: [old backups need them](#a-restored-database-from-before-a-change-of-the-key).

**An image whose agentrq-rp does not read the PROXY protocol header** (older
than v0.10.0) needs `ClientAddress=source` first ([The client's
address](#the-clients-address)).

**An image from before cluster mode needs the template from before it too.**
Deploy this template with `stop-first` and the same image, so that one task
runs (with `DatabaseAddress=`, or without `database_address`, if you have [put a
restored database into the deployment's
own](#put-a-restored-database-into-the-deployments-own)), then deploy the earlier template or module with the older image. When
you go back across [Sign-in](#the-sign-in-setting), set `SignInEnabled=false`
(`sign_in_enabled = false`) in the first of these too: left `true`, it moves
the accounts again.

**Turn [Sign-in](../../authn/README.md#before-the-upgrade) on after an update,
never with it.** Its first start moves the accounts to where an older release
does not look. If that start then failed, ECS would bring the older image back
on its own, and everyone would get a new, empty account there. Update first
with Sign-in off, wait until the service is steady, snapshot the database, then
turn Sign-in on, as step 4 of [After the first deploy](#after-the-first-deploy)
says. **Do that on a release from v0.5.0 to
v0.6.1, before an image built on agentrq v0.31.0 or later** (there the page calls it Authn, as every release
before v0.9.0 does): earlier ones have
no Sign-in add-on, and from that one on only root can sign in while it is off.

To go back to an older image after Sign-in is on, follow the order in the [upgrade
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

## How an update or a failed task goes unnoticed

| Setting | Value |
|---|---|
| Load balancer check, 443 | `GET /readyz` on 9090: the task's agentrq-pro answers and the others list it |
| Load balancer check, 80 | `GET /healthz` on 9090: never `/readyz`, or a new deployment could not get its certificate |
| Checks | every 10 s, out after 3 failures, back after 2 |
| Deregistration delay | 60 s before a stopping task gets its signal, at least: in one trial it served for almost 2 minutes first |
| Stop timeout | 70 s: the drain delay (5 s), agentrq-pro handing its accounts over (about 15 s), the proxy's shutdown (30 s at most) |
| Health check grace | 180 s with `rolling`, 360 s with `stop-first`, for a first start that moves accounts. Without a hosted zone 30 minutes, to point the names; a new image that never becomes ready then takes about an hour to be rolled back with two tasks, 90 minutes with one |
| Deployment | minimum healthy 100%, maximum 200%, circuit breaker with rollback; `stop-first`: 0% and 100% |

A task that dies leaves its accounts' requests held until the others drop it
from their list, and then they are served elsewhere. Clients reconnect their
event streams by themselves. Each task keeps its own count for the per-address
limits, so a client that reaches two tasks gets up to twice each limit.

**Webhook retries do not survive their task.** The [Webhooks
add-on](../../webhook/README.md) keeps what waits to be sent on the task's own
disk, which goes with the task, and the tasks share none. So **every update**,
a scale-in, a move between zones and a task that fails lose the deliveries that
task still had waiting: mostly retries for an endpoint that was failing, which
may be due up to about 18 hours after their event, and on a busy server some
not yet tried. They are not sent later, and nothing says so: the delivery's row
keeps the status of its last try (0 if there was none). After an outage of its
own a receiver can read from the API what still exists, but it cannot get every
missed event back: the delivery log keeps no message to send again, and what an
event was about may have changed or gone since.

## The database

**Multi-AZ** (`DbMultiAz`, `db_multi_az`) is on by default and costs about
twice as much as a single instance. Without it, the zone the database is in is
a single point of failure however many tasks run. With it, a failover still
takes a minute or two. After about 25 s without the database every task
answers 503, and goes on by itself once it is back. Away for longer than about
5 minutes, the tasks fail their health checks and ECS replaces them. A new
task is ready only once the database is back.

**Connections.** `DbConnectionsPerTask` (`db_connections_per_task`, 50) is
the most each task opens (`AGENTRQ_POSTGRES_MAX_OPEN_CONNS`). Each task also
holds 5 outside that pool, and a rolling update runs twice as many tasks, so
this must hold:

> (connections per task + 5) × task count × 2 + 20 to spare ≤ the database's
> `max_connections`

The defaults, 2 tasks of 50, need at most 240 during an update, of about 400 on
the default db.t4g.medium. The sum is the same with `stop-first`, though it runs
one task: that task's connections are still there when the next `rolling` update
starts tasks beside it.

**A change of class comes before a bigger pool.** A database has the
connections of the class it runs at, not of the one asked for. Changing the
class restarts it, so tasks are not ready for some minutes.

- CloudFormation changes the class in the same update, and updates the tasks
  only when the database is done.
- The Terraform module applies a change to the database at once
  (`apply_immediately`), not in the maintenance window, and reads the class it
  then runs at. If that is still the old one, the apply stops before the tasks
  change: apply again once the database shows the new class. A change left
  waiting for the window by an earlier module: apply it in RDS first.
- To a smaller class: lower the pool in one update, and the class in the next.

`terraform apply` does not wait for the service, and ECS may have rolled the
first of those two back. Before the second, this must print the new pool,
nothing else and no error (`agentrq` there is the module's `name`;
CloudFormation waits by itself, and fails when ECS rolls back):

```sh
cluster=agentrq service=agentrq
aws ecs wait services-stable --cluster "$cluster" --services "$service" &&
for s in RUNNING STOPPED; do
  aws ecs list-tasks --cluster "$cluster" --desired-status "$s" --query 'taskArns[]' --output text
done | xargs -n 100 aws ecs describe-tasks --cluster "$cluster" --output text \
    --query "tasks[?group=='service:$service' && lastStatus!='STOPPED'].taskDefinitionArn" --tasks |
  xargs -n 1 aws ecs describe-task-definition --output text \
    --query "taskDefinition.containerDefinitions[0].environment[?name=='AGENTRQ_POSTGRES_MAX_OPEN_CONNS'].value" \
    --task-definition | sort -u
```

RDS derives `max_connections` from the instance's memory
(`LEAST({DBInstanceClassMemory/9531392}, 5000)`), and its share of that memory
is less than the class's: one db.t4g.micro gave 79. The templates count with
80 on a `micro`, 180 on a `small`, 400 on a `medium` and 850 on a `large` of
db.t3 and db.t4g, and refuse what does not fit. With CloudFormation the change
set of `aws cloudformation deploy` is made all the same; executing it rolls a
new stack back before anything is made, with this in its events (`create-stack`
says the same):

> Parameter validation failed: assertion error: TaskCount tasks with
> DbConnectionsPerTask connections each do not fit this DbInstanceClass during
> an update. Take a larger class, or lower one of the two
> (deploy/aws/README.md, "The database").. Rollback requested by user.

The empty stack stays in `ROLLBACK_COMPLETE`: delete it
(`aws cloudformation delete-stack --stack-name agentrq`) and deploy again with
numbers that fit. An update of a running stack was not tried. The most tasks:

| Connections per task | micro | small | medium | large |
|---|---|---|---|---|
| 10 | 2 | 5 | 12 | 27 |
| 20 | 1 | 3 | 7 | 16 |
| 30 | - | 2 | 5 | 11 |
| 50 | - | 1 | 3 | 7 |
| 80 | - | - | 2 | 4 |
| 100 | - | - | 1 | 3 |

A larger or another class is not checked: ask it with `SHOW max_connections`,
and count with the formula. An image from before agentrq-pro read the setting
opens up to 100 per task, whatever the template says. Watch the
`DatabaseConnections` metric.

## Run on a restored database

The stack makes and keeps its own database. To run on another one, restored
from a snapshot or to a point in time, restore it beside that database, then
give its address to the stack. What was written after the restore point is not
in it. Files in the bucket are not rolled back.

**This has not been run on AWS.**

**1. Name what you have.** For CloudFormation:

```sh
out() { aws cloudformation describe-stacks --stack-name agentrq \
  --query "Stacks[0].Outputs[?OutputKey=='$1'].OutputValue" --output text; }
db=$(out DatabaseIdentifier) subnets=$(out DbSubnetGroupName)
params=$(out DbParameterGroupName) sg=$(out DatabaseSecurityGroupId)
```

For Terraform, pass the module's `database` output out of your configuration,
as the example does:

```sh
out() { terraform output -json database | jq -r ".$1"; }
db=$(out identifier) subnets=$(out subnet_group)
params=$(out parameter_group) sg=$(out security_group_id)
```

**2. Restore** into the same subnets, security group and parameter group, with
your own `DbInstanceClass`, and `--no-multi-az` if `DbMultiAz` is off:

```sh
aws rds restore-db-instance-from-db-snapshot \
  --db-instance-identifier agentrq-restored --db-snapshot-identifier <snapshot> \
  --db-instance-class db.t4g.medium --multi-az --no-publicly-accessible \
  --db-subnet-group-name "$subnets" --vpc-security-group-ids "$sg" \
  --db-parameter-group-name "$params" --copy-tags-to-snapshot \
  --deletion-protection --enable-cloudwatch-logs-exports postgresql
aws rds wait db-instance-available --db-instance-identifier agentrq-restored
aws rds modify-db-instance --db-instance-identifier agentrq-restored \
  --backup-retention-period 35 --apply-immediately
aws rds describe-db-instances --db-instance-identifier agentrq-restored \
  --query 'DBInstances[0].Endpoint.Address' --output text
```

For a point in time, start with `aws rds
restore-db-instance-to-point-in-time --source-db-instance-identifier "$db"
--target-db-instance-identifier agentrq-restored --restore-time <UTC time>`
and the same network options.

**3. Point the deployment at it**, with `stop-first`: a task on the old
database beside one on the new would split your data.

```sh
aws cloudformation deploy --stack-name agentrq --capabilities CAPABILITY_IAM \
  --template-file deploy/aws/cloudformation/agentrq-rp-pro.yaml \
  --parameter-overrides Rollout=stop-first DatabaseAddress=<address>
```

```hcl
# Terraform, in the module block: then terraform apply
rollout          = "stop-first"
database_address = "<address>"
```

**4. Check**, then deploy `Rollout=rolling` (`rollout = "rolling"`).

**While `DatabaseAddress` is set, do not deploy an earlier template.** It has
no such setting, and would put the tasks back on the stack's first database.
To go back that far, first [put this database into the deployment's
own](#put-a-restored-database-into-the-deployments-own).

The stack keeps its first database, which you still pay for and which is
protected against deletion. It never changes or deletes the restored one: its
backups, size and upgrades are yours to manage. If the snapshot is from before
a change of the encryption key, give the key too, [as
below](#a-restored-database-from-before-a-change-of-the-key).

## Put a restored database into the deployment's own

For a release from before cluster mode, whose template has no
`DatabaseAddress`: one task copies the restored database into the deployment's
own. Its address stays, so every template and module finds it, and
CloudFormation and Terraform see no change. **It replaces everything in the
deployment's own database.**

**These commands have been run only against a stand-in for AWS, never on AWS.**
They need `jq`.

**1. Stop the service and keep what you are about to replace.** `db` is the
deployment's own database, as in step 1 of [Run on a restored
database](#run-on-a-restored-database). Terraform names the cluster and the
service after the module's `name`; for CloudFormation:

```sh
of() { aws cloudformation describe-stack-resource --stack-name agentrq --logical-resource-id "$1" \
  --query StackResourceDetail.PhysicalResourceId --output text; }
cluster=$(of Cluster) service=$(of Service)
```

For Terraform:

```sh
cluster=agentrq service=agentrq
```

Then, for both:

```sh
aws ecs update-service --cluster "$cluster" --service "$service" --desired-count 0 >/dev/null &&
  aws ecs wait services-stable --cluster "$cluster" --services "$service"
aws rds create-db-snapshot --db-instance-identifier "$db" --db-snapshot-identifier agentrq-before-copy &&
  aws rds wait db-snapshot-available --db-snapshot-identifier agentrq-before-copy
```

**2. Restore the backup beside it**, as `agentrq-restored`: step 2 of [Run on a
restored database](#run-on-a-restored-database). If the deployment already runs
on a restored database, that one is the source: give its identifier for
`agentrq-restored` below.

**3. Copy it.** The task is made from the service's own, with PostgreSQL's
tools in place of the server and the same password. It reads the whole database
before it drops anything.

```sh
cat > copy.sh <<'EOF'
set -e
[ "$FROM" != "$TO" ]
wget -qO /tmp/rds.pem https://truststore.pki.rds.amazonaws.com/global/global-bundle.pem
export PGSSLMODE=verify-full PGSSLROOTCERT=/tmp/rds.pem
pg_dump -h "$FROM" -U agentrq -d agentrq -Fc -f /tmp/db.dump
dropdb -h "$TO" -U agentrq --maintenance-db=postgres --force --if-exists agentrq
createdb -h "$TO" -U agentrq --maintenance-db=postgres agentrq
pg_restore -h "$TO" -U agentrq -d agentrq --exit-on-error /tmp/db.dump
echo copied
EOF
address() { aws rds describe-db-instances --db-instance-identifier "$1" \
  --query 'DBInstances[0].Endpoint.Address' --output text; }
major=$(aws rds describe-db-instances --db-instance-identifier "$db" \
  --query 'DBInstances[0].EngineVersion' --output text) major=${major%%.*}
def=$(aws ecs describe-services --cluster "$cluster" --services "$service" \
  --query 'services[0].taskDefinition' --output text)
net=$(aws ecs describe-services --cluster "$cluster" --services "$service" \
  --query 'services[0].networkConfiguration' --output json)
aws ecs describe-task-definition --task-definition "$def" --query taskDefinition |
  jq --arg from "$(address agentrq-restored)" --arg to "$(address "$db")" \
    --arg image "public.ecr.aws/docker/library/postgres:$major-alpine" --rawfile script copy.sh '
    .containerDefinitions[0] as $server |
    {family: "agentrq-copy-database", requiresCompatibilities, networkMode, runtimePlatform,
     executionRoleArn, cpu: "1024", memory: "4096", ephemeralStorage: {sizeInGiB: 100},
     containerDefinitions: [{
       name: "copy", image: $image, essential: true, command: ["sh", "-c", $script],
       environment: [{name: "FROM", value: $from}, {name: "TO", value: $to}],
       secrets: [$server.secrets[] | select(.name == "AGENTRQ_POSTGRES_PASSWORD") | .name = "PGPASSWORD"],
       logConfiguration: ($server.logConfiguration | .options["awslogs-stream-prefix"] = "copy")}]}
    | with_entries(select(.value != null))' > copy.json
copy=$(aws ecs register-task-definition --cli-input-json file://copy.json \
  --query 'taskDefinition.taskDefinitionArn' --output text)
task=$(aws ecs run-task --cluster "$cluster" --task-definition "$copy" --launch-type FARGATE \
  --network-configuration "$net" --query 'tasks[0].taskArn' --output text)
case $task in
  arn:*)
    until aws ecs wait tasks-stopped --cluster "$cluster" --tasks "$task"; do sleep 10; done
    aws logs tail "$(jq -r '.containerDefinitions[0].logConfiguration.options["awslogs-group"]' copy.json)" \
      --since 3h --log-stream-names "copy/copy/${task##*/}"
    aws ecs describe-tasks --cluster "$cluster" --tasks "$task" \
      --query 'tasks[0].containers[0].exitCode' --output text ;;
  *) echo "no task was started" ;;
esac
```

The log must end with `copied` and the exit code be 0. If not, the source is as
it was: put right what the log says and run the task again. A database that
does not fit the task's 100 GiB of storage needs more `sizeInGiB`, up to 200.

**4. Go on**, with the service still at 0:

- If the encryption key was changed after the backup was made, first do steps 2
  to 5 of [A restored database from before a change of the
  key](#a-restored-database-from-before-a-change-of-the-key), on this release,
  with `DatabaseAddress=` in place of the address (Terraform: without
  `database_address`); then set the count to 0 again.
- To go back a release, do **all four** steps of the AWS list in [Going
  back](../../docs/SIGN-IN-UPGRADE.md#going-back), whatever the backup's date.
  A release with sign-in that has started on the copy, in the step above or
  before, has moved its accounts, even if the backup is from before sign-in.
  Where nothing was moved, step 2 changes nothing and says so.

  **The revisions of steps 2 and 3 must use the deployment's own database.**
  The service's task definition still names the restored instance if
  `DatabaseAddress` was set, and step 2 would then put the accounts back there,
  not on the copy. So make step 2's revision and run it with this, which names
  the database itself:

  ```sh
  task= own=$(address "$db") && [ -n "$own" ] &&
  def=$(aws ecs describe-services --cluster "$cluster" --services "$service" \
    --query 'services[0].taskDefinition' --output text) &&
  aws ecs describe-task-definition --task-definition "$def" --query taskDefinition |
    jq --arg host "$own" '
      .containerDefinitions[0] |= (del(.healthCheck, .command)
        | .entryPoint = ["/agentrq"]
        | .environment |= map(select(.name != "AGENTRQ_POSTGRES_HOST" and .name != "AGENTRQ_AUTHN_RESTORE_ACCOUNTS"))
          + [{name: "AGENTRQ_POSTGRES_HOST", value: $host}, {name: "AGENTRQ_AUTHN_RESTORE_ACCOUNTS", value: "true"}])
      | {family: "agentrq-restore-accounts", containerDefinitions, requiresCompatibilities, networkMode,
         runtimePlatform, executionRoleArn, taskRoleArn, cpu, memory, volumes}
      | with_entries(select(.value != null))' > restore.json &&
  restore=$(aws ecs register-task-definition --cli-input-json file://restore.json \
    --query 'taskDefinition.taskDefinitionArn' --output text) &&
  task=$(aws ecs run-task --cluster "$cluster" --task-definition "$restore" --launch-type FARGATE \
    --network-configuration "$net" --query 'tasks[0].taskArn' --output text)
  case $task in
    arn:*)
      until aws ecs wait tasks-stopped --cluster "$cluster" --tasks "$task"; do sleep 10; done
      aws logs tail "$(jq -r '.containerDefinitions[0].logConfiguration.options["awslogs-group"]' restore.json)" \
        --since 1h --log-stream-name-prefix "$(jq -r '.containerDefinitions[0].logConfiguration.options["awslogs-stream-prefix"]' restore.json)/agentrq/${task##*/}"
      aws ecs describe-tasks --cluster "$cluster" --tasks "$task" \
        --query 'tasks[0].containers[0].exitCode' --output text ;;
    *) echo "no task was started" ;;
  esac
  ```

  Go on only when the exit code is 0 and the log says `put the accounts back in
  the users table` or `the accounts are in the users table already`. Before you
  point the service at step 3's revision, check which database it names:

  ```sh
  host_of() { aws ecs describe-task-definition --task-definition "$1" --output text \
    --query "taskDefinition.containerDefinitions[0].environment[?name=='AGENTRQ_POSTGRES_HOST'].value"; }
  own=$(address "$db") && named=$(host_of <revision>) && [ -n "$own" ] && [ "$named" = "$own" ] &&
    echo "on the deployment's own database" || echo "STOP: not shown to be on the deployment's own database"
  ```

  If `DatabaseAddress` was set, also give `DatabaseAddress=` (Terraform: remove
  `database_address`) to every deploy of this template from here on, the extra
  `stop-first` one too: it still holds the restored instance's address.
- To stay on this release, deploy `DatabaseAddress=` (Terraform: remove
  `database_address`) if it was set, and set the count back:
  `aws ecs update-service --cluster "$cluster" --service "$service" --desired-count 2`.

**5. Tidy up** once the service is right: delete `agentrq-restored`, which you
pay for until then, deregister the copy's task definition
(`aws ecs deregister-task-definition --task-definition "$copy"`), and keep
`agentrq-before-copy` for as long as you may want what was in it.

## Change the encryption key

You edit one secret, `EncryptionKeySecret` (Terraform: `encryption-key`). While
the key changes it holds two keys with only a comma between them: the server
writes with the first and reads with either, so no step stops the service.

**Before you start:** the service runs this release or a later one and is
steady, and you have an RDS snapshot. Until the last step, do not go back to an
older image: it does not start with two keys.

**Keep the old key** in a secret of its own, for as long as you keep a snapshot
or backup from before the change: it opens with that key only, and Secrets
Manager soon drops an earlier value of a secret.

Make the new key with `openssl rand -hex 16`. Edit the secret in the Secrets
Manager console (**Retrieve secret value**, **Edit**). Each key is 32 bytes, with
no space or line break. `redeploy` and `rekey_task` are below.

| | The secret | Then |
|---|---|---|
| 1 | `<old>,<new>` | `rekey_task '["rekey","--check"]'`: everything under **Current key**, 0 under **Neither key**. Then `redeploy` |
| 2 | `<new>,<old>` | `redeploy && rekey_task '["rekey"]' && rekey_task '["rekey","--check"]'`: 0 under **Other key** and **Neither key** |
| 3 | `<new>` | `redeploy` |

**Go on to the next row only when the one before did what it says**: a task
that starts with one key cannot read what the other wrote. If `redeploy` fails,
ECS went back to the tasks before: read the service's events, put it right and
run it again. `rekey` changes every value or none, so it can be run again too.
To undo row 1, put `<old>` back and `redeploy`; from row 2 on, finish.

`redeploy` is **Force new deployment** in the ECS console. In one shell, for
CloudFormation:

```sh
out() { aws cloudformation describe-stacks --stack-name agentrq \
  --query "Stacks[0].Outputs[?OutputKey=='$1'].OutputValue" --output text; }
cluster=$(out ClusterName) service=$(out ServiceName) group=$(out LogGroup)
subnets=$(out TaskSubnets) sg=$(out TaskSecurityGroupId) rekey=$(out RekeyTaskDefinition)
```

For Terraform (it needs `jq`; pass the module's `key_change` output out of your
configuration, as [the example](terraform/example/main.tf) does):

```sh
out() { terraform output -json key_change | jq -r ".$1"; }
cluster=$(out cluster) service=$(out service) group=$(out log_group)
subnets=$(out task_subnets) sg=$(out task_security_group) rekey=$(out rekey_task)
```

Then, for both. `redeploy` fails when ECS went back to the tasks before, and
`rekey_task` when its task did, or when there was none:

```sh
primary() { aws ecs describe-services --cluster "$cluster" --services "$service" \
  --query "services[0].deployments[?status=='PRIMARY'].id" --output text; }
redeploy() {
  local id
  id=$(aws ecs update-service --cluster "$cluster" --service "$service" --force-new-deployment \
    --query "service.deployments[?status=='PRIMARY'].id" --output text) && [ -n "$id" ] &&
  aws ecs wait services-stable --cluster "$cluster" --services "$service" &&
  [ "$(primary)" = "$id" ] && echo "deployed"
}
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
```

If a `rekey_task` log has no end and the exit code is `none`, the task may
still be running: wait with `aws ecs wait tasks-stopped --cluster "$cluster"
--tasks "$task"` before you start another.

### A restored database from before a change of the key

It opens with the key of its time, `<earlier>`: the server does not start on it,
and its log says `cannot decrypt it with auth.secretsEncryptionKey`. That key is
in the secret you kept it in. If the change was made with an earlier template or
module, it is in the secret that one made: its description has "earlier
encryption key", and of several it is the first one made after the snapshot. The
server keeps its own key, `<current>`:

1. Restore it, steps 1 and 2 of [Run on a restored
   database](#run-on-a-restored-database).
2. Set the secret to `<current>,<earlier>`.
3. Do the other steps there, which give the deployment the database's address.
4. **Set the shell's variables above now, or again**: the `rekey` task has a new
   definition, and the one before reaches the other database. Then run row 2's
   `rekey` and `rekey --check`.
5. Set the secret to `<current>`, and `redeploy`.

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

- A `stop-first` update and a database failover are each a time without service.
- A Network Load Balancer cannot carry AWS WAF. Put CloudFront or Global
  Accelerator in front of it if you need one; that is outside this template.
- The database password does not rotate by itself: agentrq-pro reads it at
  start. Rotating it is a change to the secret and the database, then new
  tasks.
- The cluster secret is made once. To change it, see agentrq-rp's README: it
  takes three updates, and these templates have no setting for the earlier one.
