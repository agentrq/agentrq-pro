# Copyright 2026 Contextual, Inc. https://agentrq.com
# This notice may not be modified or removed.
# SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

output "load_balancer_dns_name" {
  description = "Point app.<domain> and mcp.<domain> here (CNAME, or an alias in Route 53)."
  value       = aws_lb.this.dns_name
}

output "app_url" {
  value = "https://app.${var.domain}"
}

output "admin_console" {
  description = "Sign in with the root access token."
  value       = "https://app.${var.domain}/admin/login"
}

output "root_access_token_secret_arn" {
  description = "The root access token, in Secrets Manager."
  value       = aws_secretsmanager_secret.this["root-access-token"].arn
}

# What "Run on a restored database" in ../README.md needs.
output "database" {
  value = {
    identifier        = aws_db_instance.this.identifier
    subnet_group      = aws_db_subnet_group.this.name
    parameter_group   = aws_db_parameter_group.this.name
    security_group_id = aws_security_group.database.id
  }
}

output "bucket" {
  value = aws_s3_bucket.this.id
}

output "log_group" {
  value = aws_cloudwatch_log_group.this.name
}

# What "Change the encryption key" and "Restore a database from before a change
# of the key" in ../README.md need; null outside both.
output "key_change" {
  value = local.second_key > 0 ? {
    cluster             = aws_ecs_cluster.this.name
    service             = aws_ecs_service.this.name
    task_subnets        = join(",", var.private_subnet_ids)
    task_security_group = aws_security_group.task.id
    key_secret          = aws_secretsmanager_secret.this["workspace-token-key"].arn
    earlier_key_secret  = local.other_key_arns[0]
    rekey_task          = aws_ecs_task_definition.rekey[0].arn
    log_group           = aws_cloudwatch_log_group.this.name
  } : null
}
