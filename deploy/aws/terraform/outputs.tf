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

output "bucket" {
  value = aws_s3_bucket.this.id
}

output "log_group" {
  value = aws_cloudwatch_log_group.this.name
}
