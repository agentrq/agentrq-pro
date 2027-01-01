# Copyright 2026 Contextual, Inc. https://agentrq.com
# This notice may not be modified or removed.
# SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

variable "name" {
  description = "A name for this deployment's resources."
  type        = string
  default     = "agentrq"

  validation {
    condition     = can(regex("^[a-z][a-z0-9-]{0,30}$", var.name))
    error_message = "1 to 31 of a-z, 0-9 and -, starting with a letter."
  }
}

variable "domain" {
  description = "The deployment's domain: it serves https://app.<domain> and https://mcp.<domain>."
  type        = string

  validation {
    condition     = can(regex("^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\\.)+[a-z]{2,}$", var.domain))
    error_message = "A domain name, lower case."
  }
}

variable "admin_email" {
  description = "The contact for the TLS certificate's ACME account."
  type        = string
}

variable "image" {
  description = "The agentrq-rp-pro image, best by digest (docker.io/agentrq/agentrq-rp-pro@sha256:...), or your own ECR copy of it. Verify it with cosign first."
  type        = string
  default     = "docker.io/agentrq/agentrq-rp-pro:latest"
}

# No default: an apply over an earlier module's deployment has to answer it.
variable "rollout" {
  description = "How this apply replaces tasks. stop-first stops every task before it starts one, a few minutes without service: REQUIRED for the first apply over a deployment from an earlier module, to go back to an older image, and to change database_address. It runs one task, whatever task_count says, until the next apply with rolling. rolling starts new tasks beside the old ones: for a new deployment and every other apply."
  type        = string
  nullable    = false

  validation {
    condition     = contains(["rolling", "stop-first"], var.rollout)
    error_message = "rolling or stop-first."
  }
}

variable "task_count" {
  description = "How many tasks run with rollout rolling. Two or more, so that an update or a failed task does not stop the service. See db_connections_per_task before you raise it."
  type        = number
  default     = 2
  nullable    = false

  validation {
    condition     = var.task_count >= 1 && floor(var.task_count) == var.task_count
    error_message = "task_count is a whole number, 1 or more."
  }
}

variable "rp_licence_key" {
  description = "The agentrq-rp licence key. It goes to Secrets Manager only, never the state."
  type        = string
  ephemeral   = true
}

variable "pro_licence_key" {
  description = "agentrq-pro's own licence key, if any. Secrets Manager only, never the state."
  type        = string
  default     = null
  ephemeral   = true
}

variable "pro_licence_edition" {
  description = "The edition of agentrq-pro's licence key."
  type        = string
  default     = ""
}

# No default: a deployment from an earlier module is never turned on unasked.
variable "sign_in_enabled" {
  description = "The new sign-in (AGENTRQ_AUTHN_ENABLED). true for a new deployment. Updating an existing one, set false with the new module and image, and true only in a later apply (docs/SIGN-IN-UPGRADE.md): it moves every account. While it is false, an image built on agentrq v0.31.0 or later signs in only root. It needs a license key, without which only root can sign in. Keep it true once the accounts have moved."
  type        = bool
  nullable    = false
}

variable "licence_version" {
  description = "Raise it to write new licence keys to Secrets Manager; the task reads them at its next start."
  type        = number
  default     = 1
}

variable "vpc_id" {
  type = string
}

variable "client_address" {
  description = "How a task learns a client's address. header for a new deployment: the load balancer names the client in a PROXY protocol v2 header. source is how earlier modules did it, and can lose a new connection now and then: for the first apply over a deployment from one, and for an image whose agentrq-rp does not read the header. From source to header go through source-and-header, and back through header-and-source, each an apply of its own (../README.md, \"The client's address\")."
  type        = string
  nullable    = false

  validation {
    condition     = contains(["header", "source", "source-and-header", "header-and-source"], var.client_address)
    error_message = "header, source, source-and-header or header-and-source."
  }
}

variable "public_subnet_ids" {
  description = "Two or more public subnets, in different zones, for the load balancer."
  type        = list(string)
}

variable "private_subnet_ids" {
  description = "Two or more private subnets, in different zones, with a route out (NAT), for the task and the database."
  type        = list(string)
}

variable "hosted_zone_id" {
  description = "A Route 53 hosted zone for the domain, to create app.<domain> and mcp.<domain>. Null to point DNS at the load balancer yourself (../README.md, \"After the first deploy\")."
  type        = string
  default     = null
}

variable "cpu_architecture" {
  type    = string
  default = "ARM64"

  validation {
    condition     = contains(["ARM64", "X86_64"], var.cpu_architecture)
    error_message = "ARM64 or X86_64."
  }
}

variable "task_cpu" {
  type    = number
  default = 2048
}

variable "task_memory" {
  description = "MiB, within what Fargate allows for task_cpu."
  type        = number
  default     = 4096
}

variable "db_instance_class" {
  type    = string
  default = "db.t4g.medium"
}

variable "db_multi_az" {
  description = "A standby of the database in a second zone, at about twice the database's price. With false, one zone failing stops the whole service, however many tasks run."
  type        = bool
  default     = true
  nullable    = false
}

variable "db_connections_per_task" {
  description = "The most connections each task opens to the database (AGENTRQ_POSTGRES_MAX_OPEN_CONNS). Each also holds 5 outside that pool. (The number + 5) times twice task_count (an update runs both sets), and 20 to spare, must fit the database's max_connections: about 80 on a db.t4g.micro, 180 on a small, 400 on a medium and 850 on a large. A plan refuses what does not fit a db.t3 or db.t4g class up to large. An older image ignores this and opens up to 100."
  type        = number
  default     = 50
  nullable    = false

  validation {
    condition     = var.db_connections_per_task >= 10 && floor(var.db_connections_per_task) == var.db_connections_per_task
    error_message = "db_connections_per_task is a whole number, 10 or more."
  }
}

variable "database_address" {
  description = "Null for the module's own database. Else the address of the database to use instead, such as an instance restored from a snapshot, on the same port and with the same password. Change it only with rollout stop-first (../README.md, \"Run on a restored database\")."
  type        = string
  default     = null

  validation {
    condition     = var.database_address == null || can(regex("^[a-z0-9][a-z0-9.-]*$", var.database_address))
    error_message = "A host name, or null."
  }
}

variable "db_allocated_storage" {
  description = "GiB, gp3, to begin with."
  type        = number
  default     = 50
}

variable "db_max_allocated_storage" {
  description = "GiB the database's storage may grow to by itself."
  type        = number
  default     = 500
}

variable "db_engine_version" {
  description = "PostgreSQL 14 or later."
  type        = string
  default     = "16"
}

variable "log_retention_days" {
  type    = number
  default = 365
}

variable "acme_directory" {
  description = "The CA's ACME directory. Let's Encrypt's staging one to try the deployment."
  type        = string
  default     = "https://acme-v02.api.letsencrypt.org/directory"
}

variable "tags" {
  type    = map(string)
  default = {}
}

variable "mail_domain" {
  description = "Makes an Amazon SES identity for this domain in this region, with DKIM and the MAIL FROM domain bounce.<this domain>. Empty makes none; leave it empty if the identity is there already. The mail server is set on /admin/config (../README.md, \"Email\")."
  type        = string
  default     = ""

  validation {
    condition     = can(regex("^$|^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\\.)+[a-z]{2,}$", var.mail_domain))
    error_message = "A domain name, lower case, or empty."
  }
}
