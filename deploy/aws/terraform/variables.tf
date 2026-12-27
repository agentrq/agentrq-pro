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

# Both are for a change of the encryption key, in the order of
# ../README.md ("Change the encryption key").
variable "key_changes" {
  description = "How many changes of the encryption key this deployment has begun. Raise it by one to begin one: the module copies the key into a secret of its own before you make the new one, and keeps it. Never lower it. Needs agentrq-pro v0.7.0 or later."
  type        = number
  default     = 0
  nullable    = false

  validation {
    condition     = var.key_changes >= 0 && floor(var.key_changes) == var.key_changes
    error_message = "key_changes is a whole number, 0 or more."
  }
}

variable "key_changing" {
  description = "true only while the encryption key is being changed: the server can then also read with the key of before, and there is a task definition for rekey."
  type        = bool
  default     = false
  nullable    = false

  validation {
    condition     = !var.key_changing || var.key_changes > 0
    error_message = "To begin a change of key, raise key_changes by one as well."
  }
}

variable "restored_key" {
  description = "0, except after a database from before a change of the encryption key was restored: the number of the earlier key's secret (earlier-key-<number>) to read with as well, until rekey has run (../README.md, \"Restore a database from before a change of the key\")."
  type        = number
  default     = 0
  nullable    = false

  validation {
    condition     = var.restored_key >= 0 && floor(var.restored_key) == var.restored_key && var.restored_key <= var.key_changes
    error_message = "restored_key is 0, or the number of a change this deployment has begun: at most key_changes."
  }

  validation {
    condition     = var.restored_key == 0 || !var.key_changing
    error_message = "The server has one second key: set key_changing to false, or restored_key to 0."
  }
}

variable "licence_version" {
  description = "Raise it to write new licence keys to Secrets Manager; the task reads them at its next start."
  type        = number
  default     = 1
}

variable "vpc_id" {
  type = string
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
  description = "A Route 53 hosted zone for the domain, to create app.<domain> and mcp.<domain>. Null to point DNS at the load balancer yourself."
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
