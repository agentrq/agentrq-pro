# Copyright 2026 Contextual, Inc. https://agentrq.com
# This notice may not be modified or removed.
# SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

# agentrq-rp-pro on AWS, as is: ECS Fargate tasks behind a Network Load
# Balancer, RDS for PostgreSQL, a private S3 bucket and Secrets Manager, the
# same as ../cloudformation/agentrq-rp-pro.yaml. ../README.md says what each
# part is for, and what to set when an earlier module's deployment is updated.

data "aws_caller_identity" "current" {}
data "aws_partition" "current" {}
data "aws_region" "current" {}

locals {
  account      = data.aws_caller_identity.current.account_id
  partition    = data.aws_partition.current.partition
  region       = data.aws_region.current.region
  log_group    = "/agentrq/${var.name}"
  pro_licensed = var.pro_licence_edition != ""
  stops_first  = var.rollout == "stop-first"
  # About what RDS allows on a db.t3 or db.t4g class up to large; a bigger or
  # another class is not checked.
  db_small_class     = try(regex("^db\\.t(?:3|4g)\\.(micro|small|medium|large)$", var.db_instance_class)[0], "")
  db_max_connections = lookup({ micro = 80, small = 180, medium = 400, large = 850 }, local.db_small_class, 100000)
}

# ---- one key for everything at rest: the bucket, the database, the secrets
# and the logs.
resource "aws_kms_key" "this" {
  description         = "agentrq-rp-pro ${var.name}: the bucket, the database, the secrets, the logs"
  enable_key_rotation = true
  tags                = var.tags

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Sid       = "TheAccountsIAMPolicies"
        Effect    = "Allow"
        Principal = { AWS = "arn:${local.partition}:iam::${local.account}:root" }
        Action    = "kms:*"
        Resource  = "*"
      },
      {
        Sid       = "TheLogGroup"
        Effect    = "Allow"
        Principal = { Service = "logs.${local.region}.amazonaws.com" }
        Action    = ["kms:Encrypt*", "kms:Decrypt*", "kms:ReEncrypt*", "kms:GenerateDataKey*", "kms:Describe*"]
        Resource  = "*"
        Condition = {
          ArnLike = { "kms:EncryptionContext:aws:logs:arn" = "arn:${local.partition}:logs:${local.region}:${local.account}:log-group:${local.log_group}" }
        }
      },
    ]
  })
}

resource "aws_kms_alias" "this" {
  name          = "alias/agentrq-${var.name}"
  target_key_id = aws_kms_key.this.key_id
}

# ---- the bucket: private, every link to a file is the server's, which
# redirects to one signed for the moment.
resource "aws_s3_bucket" "this" {
  bucket_prefix = "${var.name}-"
  tags          = var.tags
}

resource "aws_s3_bucket_public_access_block" "this" {
  bucket                  = aws_s3_bucket.this.id
  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

resource "aws_s3_bucket_ownership_controls" "this" {
  bucket = aws_s3_bucket.this.id
  rule {
    object_ownership = "BucketOwnerEnforced"
  }
}

resource "aws_s3_bucket_server_side_encryption_configuration" "this" {
  bucket = aws_s3_bucket.this.id
  rule {
    bucket_key_enabled = true
    apply_server_side_encryption_by_default {
      sse_algorithm     = "aws:kms"
      kms_master_key_id = aws_kms_key.this.arn
    }
  }
}

resource "aws_s3_bucket_versioning" "this" {
  bucket = aws_s3_bucket.this.id
  versioning_configuration {
    status = "Enabled"
  }
}

resource "aws_s3_bucket_lifecycle_configuration" "this" {
  bucket = aws_s3_bucket.this.id
  rule {
    id     = "old-versions"
    status = "Enabled"
    filter {}
    noncurrent_version_expiration {
      noncurrent_days = 30
    }
    abort_incomplete_multipart_upload {
      days_after_initiation = 7
    }
  }
}

resource "aws_s3_bucket_policy" "this" {
  bucket = aws_s3_bucket.this.id
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Sid       = "TLSOnly"
      Effect    = "Deny"
      Principal = "*"
      Action    = "s3:*"
      Resource  = [aws_s3_bucket.this.arn, "${aws_s3_bucket.this.arn}/*"]
      Condition = { Bool = { "aws:SecureTransport" = "false" } }
    }]
  })
  depends_on = [aws_s3_bucket_public_access_block.this]
}

# ---- the secrets: the licence keys given, the rest made here. Each is
# written once, as a write-only value: none is in the state or a plan.
# agentrq keeps its own in its database from the first start: change one
# later on /admin/config, not here.
ephemeral "random_password" "db" {
  length  = 40
  special = false
}

ephemeral "random_password" "jwt" {
  length  = 48
  special = false
}

# Exactly 32 bytes: agentrq encrypts its settings with it. A higher version, or
# another address without a moved block, makes a new key, which cannot read the
# database there is.
ephemeral "random_password" "encryption_key" {
  length  = 32
  special = false
}

ephemeral "random_password" "root_access_token" {
  length  = 40
  special = false
}

# What the tasks know each other by: whoever holds it can act as any account.
ephemeral "random_password" "cluster" {
  length  = 48
  special = false
}

# Exactly 32 characters: the proxy refuses another length.
ephemeral "random_password" "prometheus_token" {
  length  = 32
  special = false
}

locals {
  secrets = {
    rp-licence        = { description = "The agentrq-rp licence key.", env = "AGENTRQ_RP_LICENSE_KEY" }
    db-password       = { description = "The database's password.", env = "AGENTRQ_POSTGRES_PASSWORD" }
    jwt               = { description = "agentrq-pro's JWT secret.", env = "AGENTRQ_AUTH_JWT_SECRET" }
    encryption-key    = { description = "agentrq-pro's encryption key.", env = "AGENTRQ_SECRETS_ENCRYPTION_KEY" }
    root-access-token = { description = "The admin console's root access token (https://app.<domain>/admin/login).", env = "AGENTRQ_AUTH_ROOT_ACCESS_TOKEN" }
    prometheus-token  = { description = "The token for the /metrics/ paths.", env = "AGENTRQ_PROMETHEUS_TOKEN" }
    cluster           = { description = "The secret the tasks share to reach each other.", env = "AGENTRQ_CLUSTER_SECRET" }
  }
}

resource "aws_secretsmanager_secret" "this" {
  for_each    = local.secrets
  name_prefix = "${var.name}/${each.key}-"
  description = each.value.description
  kms_key_id  = aws_kms_key.this.arn
  tags        = var.tags

  # The encryption key had another name: an apply must not replace it.
  lifecycle {
    ignore_changes = [name_prefix]
  }
}

moved {
  from = aws_secretsmanager_secret.this["workspace-token-key"]
  to   = aws_secretsmanager_secret.this["encryption-key"]
}

resource "aws_secretsmanager_secret_version" "rp_licence" {
  secret_id                = aws_secretsmanager_secret.this["rp-licence"].id
  secret_string_wo         = var.rp_licence_key
  secret_string_wo_version = var.licence_version
}

# The keys that an earlier module copied when a key was changed, and kept: an
# old backup opens only with one of them. They stay in Secrets Manager, and the
# module lets go of them. Without this, an apply would delete them.
removed {
  from = aws_secretsmanager_secret.earlier_key

  lifecycle {
    destroy = false
  }
}

removed {
  from = aws_secretsmanager_secret_version.earlier_key

  lifecycle {
    destroy = false
  }
}

# Not RDS's managed password: that rotates, and agentrq-pro reads its
# password at start only.
resource "aws_secretsmanager_secret_version" "db_password" {
  secret_id                = aws_secretsmanager_secret.this["db-password"].id
  secret_string_wo         = ephemeral.random_password.db.result
  secret_string_wo_version = 1
}

resource "aws_secretsmanager_secret_version" "jwt" {
  secret_id                = aws_secretsmanager_secret.this["jwt"].id
  secret_string_wo         = ephemeral.random_password.jwt.result
  secret_string_wo_version = 1
}

resource "aws_secretsmanager_secret_version" "encryption_key" {
  secret_id                = aws_secretsmanager_secret.this["encryption-key"].id
  secret_string_wo         = ephemeral.random_password.encryption_key.result
  secret_string_wo_version = 1
}

moved {
  from = aws_secretsmanager_secret_version.workspace_token_key
  to   = aws_secretsmanager_secret_version.encryption_key
}

resource "aws_secretsmanager_secret_version" "root_access_token" {
  secret_id                = aws_secretsmanager_secret.this["root-access-token"].id
  secret_string_wo         = ephemeral.random_password.root_access_token.result
  secret_string_wo_version = 1
}

resource "aws_secretsmanager_secret_version" "prometheus_token" {
  secret_id                = aws_secretsmanager_secret.this["prometheus-token"].id
  secret_string_wo         = ephemeral.random_password.prometheus_token.result
  secret_string_wo_version = 1
}

resource "aws_secretsmanager_secret_version" "cluster" {
  secret_id                = aws_secretsmanager_secret.this["cluster"].id
  secret_string_wo         = ephemeral.random_password.cluster.result
  secret_string_wo_version = 1
}

# With pro_licence_edition set: agentrq-pro's own licence key.
resource "aws_secretsmanager_secret" "pro_licence" {
  count       = local.pro_licensed ? 1 : 0
  name_prefix = "${var.name}/pro-licence-"
  description = "agentrq-pro's licence key."
  kms_key_id  = aws_kms_key.this.arn
  tags        = var.tags
}

resource "aws_secretsmanager_secret_version" "pro_licence" {
  count                    = local.pro_licensed ? 1 : 0
  secret_id                = aws_secretsmanager_secret.pro_licence[0].id
  secret_string_wo         = var.pro_licence_key
  secret_string_wo_version = var.licence_version
}

# ---- the network: the load balancer is the only way in. Its security group
# stands for the clients, whether AWS keeps their addresses or not.
resource "aws_security_group" "load_balancer" {
  name_prefix = "${var.name}-lb-"
  description = "agentrq-rp-pro load balancer"
  vpc_id      = var.vpc_id
  tags        = var.tags
}

resource "aws_security_group" "task" {
  name_prefix = "${var.name}-task-"
  description = "agentrq-rp-pro task"
  vpc_id      = var.vpc_id
  tags        = var.tags
}

resource "aws_security_group" "database" {
  name_prefix = "${var.name}-db-"
  description = "agentrq-rp-pro database"
  vpc_id      = var.vpc_id
  tags        = var.tags
}

resource "aws_vpc_security_group_ingress_rule" "lb_https" {
  security_group_id = aws_security_group.load_balancer.id
  ip_protocol       = "tcp"
  from_port         = 443
  to_port           = 443
  cidr_ipv4         = "0.0.0.0/0"
  description       = "HTTPS"
}

resource "aws_vpc_security_group_ingress_rule" "lb_http" {
  security_group_id = aws_security_group.load_balancer.id
  ip_protocol       = "tcp"
  from_port         = 80
  to_port           = 80
  cidr_ipv4         = "0.0.0.0/0"
  description       = "ACME HTTP-01 challenges, and a redirect to HTTPS"
}

resource "aws_vpc_security_group_egress_rule" "lb_to_task" {
  security_group_id            = aws_security_group.load_balancer.id
  ip_protocol                  = "tcp"
  from_port                    = 8080
  to_port                      = 8081
  referenced_security_group_id = aws_security_group.task.id
  description                  = "the proxy"
}

resource "aws_vpc_security_group_egress_rule" "lb_to_probes" {
  security_group_id            = aws_security_group.load_balancer.id
  ip_protocol                  = "tcp"
  from_port                    = 9090
  to_port                      = 9090
  referenced_security_group_id = aws_security_group.task.id
  description                  = "the proxy /readyz"
}

resource "aws_vpc_security_group_ingress_rule" "task_from_lb" {
  security_group_id            = aws_security_group.task.id
  ip_protocol                  = "tcp"
  from_port                    = 8080
  to_port                      = 8081
  referenced_security_group_id = aws_security_group.load_balancer.id
  description                  = "clients, through the load balancer: TLS on 8080, plain HTTP on 8081"
}

resource "aws_vpc_security_group_ingress_rule" "task_probes_from_lb" {
  security_group_id            = aws_security_group.task.id
  ip_protocol                  = "tcp"
  from_port                    = 9090
  to_port                      = 9090
  referenced_security_group_id = aws_security_group.load_balancer.id
  description                  = "health checks from the load balancer; never clients"
}

resource "aws_vpc_security_group_egress_rule" "task_out" {
  security_group_id = aws_security_group.task.id
  ip_protocol       = "-1"
  cidr_ipv4         = "0.0.0.0/0"
  description       = "ACME, the registry, S3, Secrets Manager, the database"
}

resource "aws_vpc_security_group_ingress_rule" "database_from_task" {
  security_group_id            = aws_security_group.database.id
  ip_protocol                  = "tcp"
  from_port                    = 5432
  to_port                      = 5432
  referenced_security_group_id = aws_security_group.task.id
  description                  = "the task"
}

# The tasks reach each other: 9192 the other proxies' requests, over mutual
# TLS, and 9191 the signed internal calls. Nobody else, and never 3000.
resource "aws_vpc_security_group_ingress_rule" "task_from_tasks" {
  security_group_id            = aws_security_group.task.id
  ip_protocol                  = "tcp"
  from_port                    = 9191
  to_port                      = 9192
  referenced_security_group_id = aws_security_group.task.id
  description                  = "the other tasks"
}

# ---- the database
resource "aws_db_subnet_group" "this" {
  name_prefix = "${var.name}-"
  description = "agentrq-rp-pro database"
  subnet_ids  = var.private_subnet_ids
  tags        = var.tags
}

resource "aws_db_parameter_group" "this" {
  name_prefix = "${var.name}-"
  description = "agentrq-rp-pro database"
  family      = "postgres${var.db_engine_version}"
  tags        = var.tags

  parameter {
    name  = "rds.force_ssl"
    value = "1"
  }

  lifecycle {
    create_before_destroy = true
  }
}

resource "aws_db_instance" "this" {
  identifier_prefix                   = "${var.name}-"
  engine                              = "postgres"
  engine_version                      = var.db_engine_version
  instance_class                      = var.db_instance_class
  db_name                             = "agentrq"
  username                            = "agentrq"
  password_wo                         = ephemeral.random_password.db.result
  password_wo_version                 = 1
  db_subnet_group_name                = aws_db_subnet_group.this.name
  parameter_group_name                = aws_db_parameter_group.this.name
  vpc_security_group_ids              = [aws_security_group.database.id]
  publicly_accessible                 = false
  multi_az                            = var.db_multi_az
  storage_type                        = "gp3"
  allocated_storage                   = var.db_allocated_storage
  max_allocated_storage               = var.db_max_allocated_storage
  storage_encrypted                   = true
  kms_key_id                          = aws_kms_key.this.arn
  backup_retention_period             = 35
  copy_tags_to_snapshot               = true
  deletion_protection                 = true
  auto_minor_version_upgrade          = true
  enabled_cloudwatch_logs_exports     = ["postgresql"]
  final_snapshot_identifier           = "${var.name}-final"
  skip_final_snapshot                 = false
  iam_database_authentication_enabled = false
  # A change of class must be done before tasks that count on it start, not
  # wait for the maintenance window.
  apply_immediately = true
  tags              = var.tags
}

# The class the database runs at, read after any change of it.
data "aws_db_instance" "now" {
  db_instance_identifier = aws_db_instance.this.identifier
  depends_on             = [aws_db_instance.this]
}

# ---- the task
resource "aws_cloudwatch_log_group" "this" {
  name              = local.log_group
  retention_in_days = var.log_retention_days
  kms_key_id        = aws_kms_key.this.arn
  tags              = var.tags
}

resource "aws_ecs_cluster" "this" {
  name = var.name
  tags = var.tags

  setting {
    name  = "containerInsights"
    value = "enabled"
  }
}

data "aws_iam_policy_document" "ecs_tasks" {
  statement {
    actions = ["sts:AssumeRole"]
    principals {
      type        = "Service"
      identifiers = ["ecs-tasks.amazonaws.com"]
    }
    condition {
      test     = "StringEquals"
      variable = "aws:SourceAccount"
      values   = [local.account]
    }
  }
}

# Starts the task: pulls the image, writes its logs, reads its secrets.
resource "aws_iam_role" "execution" {
  name_prefix        = "${var.name}-exec-"
  assume_role_policy = data.aws_iam_policy_document.ecs_tasks.json
  tags               = var.tags
}

resource "aws_iam_role_policy_attachment" "execution" {
  role       = aws_iam_role.execution.name
  policy_arn = "arn:${local.partition}:iam::aws:policy/service-role/AmazonECSTaskExecutionRolePolicy"
}

resource "aws_iam_role_policy" "execution_secrets" {
  name = "secrets"
  role = aws_iam_role.execution.id
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect   = "Allow"
        Action   = "secretsmanager:GetSecretValue"
        Resource = concat([for s in aws_secretsmanager_secret.this : s.arn], aws_secretsmanager_secret.pro_licence[*].arn)
      },
      {
        Effect   = "Allow"
        Action   = "kms:Decrypt"
        Resource = aws_kms_key.this.arn
      },
    ]
  })
}

# What the proxy and agentrq-pro do as themselves: the bucket, and no more.
resource "aws_iam_role" "task" {
  name_prefix        = "${var.name}-task-"
  assume_role_policy = data.aws_iam_policy_document.ecs_tasks.json
  tags               = var.tags
}

resource "aws_iam_role_policy" "task_bucket" {
  name = "bucket"
  role = aws_iam_role.task.id
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect   = "Allow"
        Action   = ["s3:GetObject", "s3:PutObject", "s3:DeleteObject"]
        Resource = "${aws_s3_bucket.this.arn}/*"
      },
      # So a missing object is a 404, not a 403.
      {
        Effect   = "Allow"
        Action   = "s3:ListBucket"
        Resource = aws_s3_bucket.this.arn
      },
      {
        Effect   = "Allow"
        Action   = ["kms:Decrypt", "kms:GenerateDataKey"]
        Resource = aws_kms_key.this.arn
      },
    ]
  })
}

locals {
  environment = concat([
    # The proxy
    { name = "AGENTRQ_RP_DOMAIN", value = var.domain },
    { name = "AGENTRQ_RP_HTTP_ADDR", value = ":8081" },
    { name = "AGENTRQ_RP_CERT_SOURCE", value = "s3://${aws_s3_bucket.this.id}" },
    { name = "AGENTRQ_RP_S3_REGION", value = local.region },
    { name = "AGENTRQ_RP_ACME_EMAIL", value = var.admin_email },
    { name = "AGENTRQ_RP_ACME_DIRECTORY", value = var.acme_directory },
    { name = "AGENTRQ_RP_CLUSTER", value = "true" },
    # agentrq-pro: the proxy sets its port, cluster mode, SSL off and the
    # trusted proxy itself.
    { name = "ENV", value = "production" },
    { name = "AGENTRQ_BASE_URL", value = "https://app.${var.domain}" },
    { name = "AGENTRQ_COOKIE_SECURE", value = "true" },
    { name = "AGENTRQ_STORAGE_DIR", value = "/_storage" },
    { name = "AGENTRQ_AUTH_ROOT_LOGIN_ENABLED", value = "true" },
    { name = "AGENTRQ_PROMETHEUS_ENABLED", value = "true" },
    { name = "AGENTRQ_SQLITE_ENABLED", value = "false" },
    { name = "AGENTRQ_POSTGRES_ENABLED", value = "true" },
    { name = "AGENTRQ_POSTGRES_HOST", value = coalesce(var.database_address, aws_db_instance.this.address) },
    { name = "AGENTRQ_POSTGRES_PORT", value = tostring(aws_db_instance.this.port) },
    { name = "AGENTRQ_POSTGRES_USER", value = "agentrq" },
    { name = "AGENTRQ_POSTGRES_DBNAME", value = "agentrq" },
    { name = "AGENTRQ_POSTGRES_SSL_MODE", value = "verify-full" },
    { name = "AGENTRQ_POSTGRES_SSL_ROOT_CERT", value = "/etc/ssl/certs/aws-rds-global-bundle.pem" },
    { name = "AGENTRQ_POSTGRES_MAX_OPEN_CONNS", value = tostring(var.db_connections_per_task) },
    # S3 at AWS's own endpoint, with the task role's credentials.
    { name = "AGENTRQ_S3_REGION", value = local.region },
    { name = "AGENTRQ_S3_BUCKET", value = aws_s3_bucket.this.id },
    { name = "AGENTRQ_SKILLS_STORAGE", value = "s3" },
    { name = "AGENTRQ_ARTIFACTS_STORAGE", value = "s3" },
    { name = "AGENTRQ_PANO_STORAGE", value = "s3" },
    { name = "AGENTRQ_HOOKS_STORAGE", value = "s3" },
    ], local.in_header_groups ? [
    # Whose header is believed. Only the load balancer's security group reaches
    # the ports that read it.
    { name = "AGENTRQ_RP_PROXY_PROTOCOL_FROM", value = join(",", data.aws_subnet.public[*].cidr_block) },
    ] : [], local.pro_licensed ? [
    { name = "AGENTRQ_LICENSE_EDITION", value = var.pro_licence_edition },
    ] : [], var.sign_in_enabled ? [
    { name = "AGENTRQ_AUTHN_ENABLED", value = "true" },
  ] : [])

  container_secrets = concat(
    [for k, s in aws_secretsmanager_secret.this : { name = local.secrets[k].env, valueFrom = s.arn }],
    [for s in aws_secretsmanager_secret.pro_licence : { name = "AGENTRQ_LICENSE_KEY", valueFrom = s.arn }],
  )

  # What `agentrq rekey` is given: the database and the key.
  rekey_environment = [for e in local.environment : e if startswith(e.name, "AGENTRQ_POSTGRES_") || contains(["ENV", "AGENTRQ_SQLITE_ENABLED"], e.name)]
  rekey_secrets     = [for s in local.container_secrets : s if contains(["AGENTRQ_SECRETS_ENCRYPTION_KEY", "AGENTRQ_POSTGRES_PASSWORD"], s.name)]
}

resource "aws_ecs_task_definition" "this" {
  family                   = var.name
  requires_compatibilities = ["FARGATE"]
  network_mode             = "awsvpc"
  cpu                      = var.task_cpu
  memory                   = var.task_memory
  execution_role_arn       = aws_iam_role.execution.arn
  task_role_arn            = aws_iam_role.task.arn
  tags                     = var.tags

  runtime_platform {
    operating_system_family = "LINUX"
    cpu_architecture        = var.cpu_architecture
  }

  container_definitions = jsonencode([{
    name      = "agentrq"
    image     = var.image
    essential = true
    # The drain delay (5 s), agentrq-pro leaving the others (about 15 s),
    # then the proxy's shutdown (30 s at most).
    stopTimeout = 70
    portMappings = [
      { containerPort = 8080, protocol = "tcp", name = "https" },
      { containerPort = 8081, protocol = "tcp", name = "http" },
      { containerPort = 9090, protocol = "tcp", name = "probes" },
      { containerPort = 9191, protocol = "tcp", name = "internal" },
      { containerPort = 9192, protocol = "tcp", name = "peers" },
    ]
    healthCheck = {
      command  = ["CMD", "/agentrq-rp", "health"]
      interval = 10
      timeout  = 5
      retries  = 3
      # The longest ECS allows: an upgrade's first start may move every
      # account before it answers.
      startPeriod = 300
    }
    ulimits = [{ name = "nofile", softLimit = 1048576, hardLimit = 1048576 }]
    # The deploy kit's tuning.yaml: many long-lived connections, and a
    # reconnect of every client at once after a restart.
    systemControls = [
      { namespace = "net.core.somaxconn", value = "8192" },
      { namespace = "net.ipv4.tcp_max_syn_backlog", value = "8192" },
      { namespace = "net.ipv4.ip_local_port_range", value = "10240 65535" },
      { namespace = "net.ipv4.tcp_tw_reuse", value = "1" },
      { namespace = "net.ipv4.tcp_fin_timeout", value = "15" },
      { namespace = "net.ipv4.tcp_keepalive_time", value = "120" },
      { namespace = "net.ipv4.tcp_keepalive_intvl", value = "15" },
      { namespace = "net.ipv4.tcp_keepalive_probes", value = "4" },
    ]
    environment = local.environment
    secrets     = local.container_secrets
    logConfiguration = {
      logDriver = "awslogs"
      options = {
        awslogs-group         = aws_cloudwatch_log_group.this.name
        awslogs-region        = local.region
        awslogs-stream-prefix = "agentrq"
      }
    }
  }])

  # The secrets have their values before the task can read them.
  depends_on = [
    aws_secretsmanager_secret_version.rp_licence,
    aws_secretsmanager_secret_version.pro_licence,
    aws_secretsmanager_secret_version.db_password,
    aws_secretsmanager_secret_version.jwt,
    aws_secretsmanager_secret_version.encryption_key,
    aws_secretsmanager_secret_version.root_access_token,
    aws_secretsmanager_secret_version.prometheus_token,
    aws_secretsmanager_secret_version.cluster,
  ]
}

# `agentrq rekey`, run by hand as a task of its own when the key changes
# (../README.md). The image's own entry point is the proxy.
resource "aws_ecs_task_definition" "rekey" {
  family                   = "${var.name}-rekey"
  requires_compatibilities = ["FARGATE"]
  network_mode             = "awsvpc"
  cpu                      = var.task_cpu
  memory                   = var.task_memory
  execution_role_arn       = aws_iam_role.execution.arn
  tags                     = var.tags

  runtime_platform {
    operating_system_family = "LINUX"
    cpu_architecture        = var.cpu_architecture
  }

  container_definitions = jsonencode([{
    name        = "agentrq"
    image       = var.image
    essential   = true
    entryPoint  = ["/agentrq"]
    command     = ["rekey"]
    environment = local.rekey_environment
    secrets     = local.rekey_secrets
    logConfiguration = {
      logDriver = "awslogs"
      options = {
        awslogs-group         = aws_cloudwatch_log_group.this.name
        awslogs-region        = local.region
        awslogs-stream-prefix = "rekey"
      }
    }
  }])

  depends_on = [aws_secretsmanager_secret_version.encryption_key]
}

# ---- the load balancer: TCP through, the client's address kept.
resource "aws_lb" "this" {
  name_prefix                      = substr(var.name, 0, 6)
  load_balancer_type               = "network"
  internal                         = false
  subnets                          = var.public_subnet_ids
  security_groups                  = [aws_security_group.load_balancer.id]
  enable_cross_zone_load_balancing = true
  tags                             = var.tags
}

locals {
  target_ports = { https = 8080, http = 8081 }
  listen_ports = { https = 443, http = 80 }

  # New connections go to the target groups with the header.
  by_header        = contains(["header", "header-and-source"], var.client_address)
  in_source_groups = var.client_address != "header"
  in_header_groups = var.client_address != "source"
  # Each listener's target groups, and the share of each.
  listener_weights = merge(
    local.in_source_groups ? { source = local.by_header ? 0 : 1 } : {},
    local.in_header_groups ? { header = local.by_header ? 1 : 0 } : {},
  )
  target_group_arns = {
    source = { for k, g in aws_lb_target_group.this : k => g.arn }
    header = { for k, g in aws_lb_target_group.by_header : k => g.arn }
  }
}

# The load balancer's networks, the only ones whose header is believed.
data "aws_subnet" "public" {
  count = length(var.public_subnet_ids)
  id    = var.public_subnet_ids[count.index]
}

resource "aws_lb_target_group" "this" {
  for_each             = local.target_ports
  name_prefix          = substr("${each.key}-", 0, 6)
  target_type          = "ip"
  protocol             = "TCP"
  port                 = each.value
  vpc_id               = var.vpc_id
  preserve_client_ip   = "true"
  deregistration_delay = 60
  tags                 = var.tags

  # 443: ready, so its own agentrq-pro answers and the others list it. 80:
  # alive, never ready: a task is ready only once it has a certificate, and
  # the CA's challenge for one comes in here.
  health_check {
    protocol            = "HTTP"
    port                = "9090"
    path                = each.key == "https" ? "/readyz" : "/healthz"
    interval            = 10
    healthy_threshold   = 2
    unhealthy_threshold = 3
  }

  lifecycle {
    create_before_destroy = true
  }
}

# The same two with the PROXY protocol header. A pair of its own, so that a
# deployment in use changes over without a gap: AWS does not say that two
# attributes of one group change at the same moment. The health checks bring the
# header too, so only a task that reads it is healthy here.
resource "aws_lb_target_group" "by_header" {
  for_each             = local.target_ports
  name_prefix          = each.key == "https" ? "pp443-" : "pp80-"
  target_type          = "ip"
  protocol             = "TCP"
  port                 = each.value
  vpc_id               = var.vpc_id
  preserve_client_ip   = "false"
  proxy_protocol_v2    = true
  deregistration_delay = 60
  tags                 = var.tags

  health_check {
    protocol            = "HTTP"
    port                = "9090"
    path                = each.key == "https" ? "/readyz" : "/healthz"
    interval            = 10
    healthy_threshold   = 2
    unhealthy_threshold = 3
  }

  lifecycle {
    create_before_destroy = true
  }
}

resource "aws_lb_listener" "this" {
  for_each          = local.listen_ports
  load_balancer_arn = aws_lb.this.arn
  protocol          = "TCP"
  port              = each.value

  default_action {
    type = "forward"
    forward {
      dynamic "target_group" {
        for_each = local.listener_weights
        content {
          arn    = local.target_group_arns[target_group.key][each.key]
          weight = target_group.value
        }
      }
    }
  }
}

# With rolling, new tasks are ready before old ones stop. With stop-first, one
# task, and nothing beside it: ECS counts the tasks that run against 100% of
# the count, so the count must not rise in the same apply.
#
# The listeners change before the service does (depends_on): new connections
# never go to a group the tasks are not in, as long as client_address changes in
# the order its description says.
resource "aws_ecs_service" "this" {
  name                               = var.name
  cluster                            = aws_ecs_cluster.this.id
  task_definition                    = aws_ecs_task_definition.this.arn
  launch_type                        = "FARGATE"
  platform_version                   = "LATEST"
  desired_count                      = local.stops_first ? 1 : var.task_count
  deployment_minimum_healthy_percent = local.stops_first ? 0 : 100
  deployment_maximum_percent         = local.stops_first ? 100 : 200
  # Tasks are spread over the subnets' zones, and brought back to that after a
  # zone returns. ECS refuses it with a maximum of 100%.
  availability_zone_rebalancing = local.stops_first ? "DISABLED" : "ENABLED"
  # A first start that moves accounts must not be killed, and turning Sign-in
  # on is a stop-first apply. Without a hosted zone a task is ready only once
  # somebody has pointed the names, and the proxy has its certificate.
  health_check_grace_period_seconds = var.hosted_zone_id == null ? 1800 : (local.stops_first ? 360 : 180)
  enable_execute_command            = false
  propagate_tags                    = "SERVICE"
  tags                              = var.tags

  deployment_circuit_breaker {
    enable   = true
    rollback = true
  }

  network_configuration {
    assign_public_ip = false
    subnets          = var.private_subnet_ids
    security_groups  = [aws_security_group.task.id]
  }

  dynamic "load_balancer" {
    for_each = local.in_source_groups ? local.target_ports : {}
    content {
      container_name   = "agentrq"
      container_port   = load_balancer.value
      target_group_arn = aws_lb_target_group.this[load_balancer.key].arn
    }
  }

  dynamic "load_balancer" {
    for_each = local.in_header_groups ? local.target_ports : {}
    content {
      container_name   = "agentrq"
      container_port   = load_balancer.value
      target_group_arn = aws_lb_target_group.by_header[load_balancer.key].arn
    }
  }

  depends_on = [aws_lb_listener.this, aws_vpc_security_group_ingress_rule.task_from_tasks]

  lifecycle {
    # Twice the count with stop-first too: the one task it runs keeps its
    # connections while the next rolling update starts others beside it.
    precondition {
      condition     = (var.db_connections_per_task + 5) * var.task_count * 2 + 20 <= local.db_max_connections
      error_message = "The tasks, with db_connections_per_task connections each, do not fit this db_instance_class. Take a larger class, or lower db_connections_per_task or task_count (../README.md, \"The database\")."
    }
    precondition {
      condition     = data.aws_db_instance.now.db_instance_class == var.db_instance_class
      error_message = "The database still runs ${data.aws_db_instance.now.db_instance_class}, with the connections of that class. Apply again once it runs ${var.db_instance_class} (../README.md, \"The database\")."
    }
  }
}

# ---- DNS, given a hosted zone
resource "aws_route53_record" "this" {
  for_each = var.hosted_zone_id == null ? toset([]) : toset(["app", "mcp"])
  zone_id  = var.hosted_zone_id
  name     = "${each.key}.${var.domain}"
  type     = "A"

  alias {
    name                   = aws_lb.this.dns_name
    zone_id                = aws_lb.this.zone_id
    evaluate_target_health = false
  }
}

# ---- email: only the identity. The DNS records and the SMTP credentials are
# made by hand (../README.md, "Email").
resource "aws_sesv2_email_identity" "mail" {
  count          = var.mail_domain == "" ? 0 : 1
  email_identity = var.mail_domain
  tags           = var.tags
}

resource "aws_sesv2_email_identity_mail_from_attributes" "mail" {
  count            = var.mail_domain == "" ? 0 : 1
  email_identity   = aws_sesv2_email_identity.mail[0].email_identity
  mail_from_domain = "bounce.${var.mail_domain}"
  # Mail still goes while the MX record of bounce. is missing.
  behavior_on_mx_failure = "USE_DEFAULT_VALUE"
}
