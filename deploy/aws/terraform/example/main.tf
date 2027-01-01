# Copyright 2026 Contextual, Inc. https://agentrq.com
# This notice may not be modified or removed.
# SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

# An example deployment. Copy it, set the values, and keep the state in an
# encrypted backend (S3 with SSE-KMS, say): no secret is in it, but the
# names of every resource are.
#
#   export TF_VAR_rp_licence_key=$(cat agentrq-rp.key)
#   terraform init && terraform apply

terraform {
  required_version = ">= 1.11"
}

provider "aws" {
  region = "eu-west-1"
}

variable "rp_licence_key" {
  type      = string
  ephemeral = true
}

module "agentrq" {
  # From GitHub, pinned to a release:
  # source = "github.com/agentrq/agentrq-pro//deploy/aws/terraform?ref=v0.27.16"
  source = "../"

  domain         = "agentrq.example.com"
  admin_email    = "admin@example.com"
  image          = "docker.io/agentrq/agentrq-rp-pro:latest"
  rp_licence_key = var.rp_licence_key
  # stop-first for the first apply over an earlier module's deployment, to go
  # back to an older image, and to change database_address (../../README.md).
  rollout = "rolling"
  # An earlier module's deployment: source first (../../README.md, "The
  # client's address").
  client_address = "header"
  # true for a new deployment; an existing one: docs/SIGN-IN-UPGRADE.md first.
  sign_in_enabled = true

  vpc_id             = "vpc-0123456789abcdef0"
  public_subnet_ids  = ["subnet-0aaaaaaaaaaaaaaa1", "subnet-0aaaaaaaaaaaaaaa2"]
  private_subnet_ids = ["subnet-0bbbbbbbbbbbbbbb1", "subnet-0bbbbbbbbbbbbbbb2"]
  hosted_zone_id     = "Z0123456789ABCDEFGHIJ"
}

# For a change of the encryption key (deploy/aws/README.md).
output "key_change" {
  value = module.agentrq.key_change
}

output "database" {
  value = module.agentrq.database
}

output "admin_console" {
  value = module.agentrq.admin_console
}

output "load_balancer_dns_name" {
  value = module.agentrq.load_balancer_dns_name
}
